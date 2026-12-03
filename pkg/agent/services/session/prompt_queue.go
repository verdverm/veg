package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	adksession "google.golang.org/adk/v2/session"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Prompt is an application-level durable prompt record.
type Prompt struct {
	ID        string
	AppName   string
	UserID    string
	SessionID string
	Sequence  int64
	Payload   json.RawMessage
	Status    PromptStatus
	Error     string
	CreatedAt time.Time
}

type EnqueuePromptRequest struct {
	AppName   string
	UserID    string
	SessionID string
	Payload   any
}

type ClaimPromptRequest struct {
	AppName   string
	UserID    string
	SessionID string
}

type CompletePromptRequest struct {
	AppName, UserID, SessionID, PromptID string
}

type FailPromptRequest struct {
	AppName, UserID, SessionID, PromptID string
	Error                                error
}

type ListPromptsRequest struct {
	AppName, UserID, SessionID string
}

type RecoverPromptsRequest struct {
	AppName, UserID string
	Error           error
}

type PromptSession struct {
	AppName, UserID, SessionID string
}

// PromptQueue contains veg-owned queue operations, separate from ADK's service.
// A single server owns execution; clients only enqueue and observe prompts.
type PromptQueue interface {
	EnqueuePrompt(context.Context, EnqueuePromptRequest) (*Prompt, error)
	ClaimNextPrompts(context.Context, ClaimPromptRequest) ([]*Prompt, error)
	CompletePrompt(context.Context, CompletePromptRequest) error
	FailPrompt(context.Context, FailPromptRequest) error
	ListPrompts(context.Context, ListPromptsRequest) ([]*Prompt, error)
	RecoverRunningPrompts(context.Context, RecoverPromptsRequest) ([]*Prompt, error)
	ListQueuedSessions(context.Context, string) ([]PromptSession, error)
}

func promptFromStorage(p *storagePrompt) *Prompt {
	return &Prompt{
		ID: p.ID, AppName: p.AppName, UserID: p.UserID, SessionID: p.SessionID,
		Sequence: p.Sequence, Payload: json.RawMessage(p.Payload), Status: p.Status,
		Error: p.Error, CreatedAt: p.CreatedAt,
	}
}

func (s *databaseService) EnqueuePrompt(ctx context.Context, req EnqueuePromptRequest) (*Prompt, error) {
	if req.AppName == "" || req.UserID == "" || req.SessionID == "" {
		return nil, fmt.Errorf("app_name, user_id, and session_id are required")
	}
	payload, err := json.Marshal(req.Payload)
	if err != nil {
		return nil, fmt.Errorf("marshal prompt payload: %w", err)
	}

	var record storagePrompt
	// Concurrent clients can enqueue into the same session. SQLite cannot lock
	// a nonexistent maximum row, so retry the transaction on sequence conflicts.
	for attempt := 0; attempt < 20; attempt++ {
		err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var count int64
			if err := tx.Model(&storageSession{}).Where("app_name = ? AND user_id = ? AND id = ?", req.AppName, req.UserID, req.SessionID).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				return adksession.ErrNotFound
			}

			var last storagePrompt
			result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("app_name = ? AND user_id = ? AND session_id = ?", req.AppName, req.UserID, req.SessionID).Order("sequence DESC").Limit(1).Find(&last)
			if result.Error != nil {
				return result.Error
			}
			record = storagePrompt{
				ID: uuid.NewString(), AppName: req.AppName, UserID: req.UserID,
				SessionID: req.SessionID, Sequence: last.Sequence + 1,
				Status: PromptQueued, Payload: dynamicJSON(payload), CreatedAt: time.Now().UTC(),
			}
			return tx.Create(&record).Error
		})
		if err == nil {
			return promptFromStorage(&record), nil
		}
		if errors.Is(err, adksession.ErrNotFound) {
			return nil, fmt.Errorf("session %q: %w", req.SessionID, err)
		}
		if !isPromptRetryable(err) || ctx.Err() != nil {
			return nil, fmt.Errorf("enqueue prompt: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 5 * time.Millisecond):
		}
	}
	return nil, fmt.Errorf("enqueue prompt: %w", err)
}

func isPromptRetryable(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "duplicate") || strings.Contains(text, "unique constraint") || strings.Contains(text, "database is locked") || strings.Contains(text, "database table is locked") || strings.Contains(text, "deadlock") || strings.Contains(text, "serialization")
}

func (s *databaseService) ClaimNextPrompts(ctx context.Context, req ClaimPromptRequest) ([]*Prompt, error) {
	var claimed []*Prompt
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []storagePrompt
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("app_name = ? AND session_id = ? AND status = ?", req.AppName, req.SessionID, PromptQueued)
		if req.UserID != "" {
			query = query.Where("user_id = ?", req.UserID)
		}
		if err := query.Order("sequence ASC").Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		ids := make([]string, len(rows))
		for i := range rows {
			ids[i] = rows[i].ID
		}
		now := time.Now().UTC()
		updated := tx.Model(&storagePrompt{}).Where("id IN ? AND status = ?", ids, PromptQueued).Updates(map[string]any{"status": PromptRunning, "started_at": now, "completed_at": nil, "error": ""})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != int64(len(rows)) {
			return fmt.Errorf("claimed %d of %d queued prompts", updated.RowsAffected, len(rows))
		}
		claimed = make([]*Prompt, len(rows))
		for i := range rows {
			rows[i].Status, rows[i].StartedAt = PromptRunning, &now
			claimed[i] = promptFromStorage(&rows[i])
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("claim prompts: %w", err)
	}
	return claimed, nil
}

func (s *databaseService) CompletePrompt(ctx context.Context, req CompletePromptRequest) error {
	now := time.Now().UTC()
	result := s.db.WithContext(ctx).Model(&storagePrompt{}).Where("id = ? AND app_name = ? AND user_id = ? AND session_id = ? AND status = ?", req.PromptID, req.AppName, req.UserID, req.SessionID, PromptRunning).Updates(map[string]any{"status": PromptCompleted, "completed_at": now, "error": ""})
	if result.Error != nil {
		return fmt.Errorf("complete prompt: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("complete prompt: prompt %q is not running", req.PromptID)
	}
	return nil
}

func (s *databaseService) FailPrompt(ctx context.Context, req FailPromptRequest) error {
	now := time.Now().UTC()
	message := ""
	if req.Error != nil {
		message = req.Error.Error()
	}
	result := s.db.WithContext(ctx).Model(&storagePrompt{}).Where("id = ? AND app_name = ? AND user_id = ? AND session_id = ? AND status = ?", req.PromptID, req.AppName, req.UserID, req.SessionID, PromptRunning).Updates(map[string]any{"status": PromptFailed, "completed_at": now, "error": message})
	if result.Error != nil {
		return fmt.Errorf("fail prompt: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("fail prompt: prompt %q is not running", req.PromptID)
	}
	return nil
}

func (s *databaseService) ListPrompts(ctx context.Context, req ListPromptsRequest) ([]*Prompt, error) {
	var rows []storagePrompt
	if err := s.db.WithContext(ctx).Where("app_name = ? AND user_id = ? AND session_id = ?", req.AppName, req.UserID, req.SessionID).Order("sequence ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list prompts: %w", err)
	}
	prompts := make([]*Prompt, len(rows))
	for i := range rows {
		prompts[i] = promptFromStorage(&rows[i])
	}
	return prompts, nil
}

// RecoverRunningPrompts finalizes rows left running by a previous server
// process. Automatic re-execution is avoided because tool side effects cannot
// be rolled back. Queued rows remain available to claim.
func (s *databaseService) RecoverRunningPrompts(ctx context.Context, req RecoverPromptsRequest) ([]*Prompt, error) {
	now := time.Now().UTC()
	message := "server restarted while prompt was running"
	if req.Error != nil {
		message = req.Error.Error()
	}
	query := s.db.WithContext(ctx).Where("app_name = ? AND status = ?", req.AppName, PromptRunning)
	if req.UserID != "" {
		query = query.Where("user_id = ?", req.UserID)
	}
	var rows []storagePrompt
	if err := query.Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("recover prompts: %w", err)
	}
	update := s.db.WithContext(ctx).Model(&storagePrompt{}).Where("app_name = ? AND status = ?", req.AppName, PromptRunning)
	if req.UserID != "" {
		update = update.Where("user_id = ?", req.UserID)
	}
	if err := update.Updates(map[string]any{"status": PromptFailed, "completed_at": now, "error": message}).Error; err != nil {
		return nil, fmt.Errorf("recover prompts: %w", err)
	}
	recovered := make([]*Prompt, len(rows))
	for i := range rows {
		rows[i].Status, rows[i].Error, rows[i].CompletedAt = PromptFailed, message, &now
		recovered[i] = promptFromStorage(&rows[i])
	}
	return recovered, nil
}

func (s *databaseService) ListQueuedSessions(ctx context.Context, appName string) ([]PromptSession, error) {
	var sessions []PromptSession
	if err := s.db.WithContext(ctx).Model(&storagePrompt{}).Select("app_name, user_id, session_id").Where("app_name = ? AND status = ?", appName, PromptQueued).Group("app_name, user_id, session_id").Scan(&sessions).Error; err != nil {
		return nil, fmt.Errorf("list queued prompt sessions: %w", err)
	}
	return sessions, nil
}
