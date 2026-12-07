// Copyright 2025 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/google/uuid"
	"google.golang.org/genai"
	"gorm.io/gorm"

	"google.golang.org/adk/v2/session"
)

// databaseService is an database implementation of sessionService.Service.
// It owns one canonical localSession for each composite session key.
type sessionKey struct {
	appName   string
	userID    string
	sessionID string
}

type databaseService struct {
	db *gorm.DB

	mu       sync.Mutex
	sessions map[sessionKey]*localSession
}

// NewSessionService creates a new [session.Service] implementation that uses a
// relational database (e.g., PostgreSQL, Spanner, SQLite) via the GORM library.
//
// It requires a [gorm.Dialector] to specify the database connection and
// accepts optional [gorm.Option] values for further GORM configuration.
//
// It returns the new [session.Service] or an error if the database connection
// [gorm.Open] fails.
func NewSessionService(dialector gorm.Dialector, opts ...gorm.Option) (session.Service, error) {
	db, err := gorm.Open(dialector, opts...)
	if err != nil {
		return nil, fmt.Errorf("error creating database session service: %w", err)
	}
	return &databaseService{db: db, sessions: make(map[sessionKey]*localSession)}, nil
}

// NewSessionServiceGorm creates a new [session.Service] implementation that uses a
// relational database (e.g., PostgreSQL, Spanner, SQLite) via an already initialized GORM DB.
// This allows reusing the same database across multiple ADK services and your application.
//
// It requires a an initialized [*gorm.DB] to specify the database connection.
//
// It returns the new [session.Service]. Error is always nil, but may be used in the future.
func NewSessionServiceGorm(db *gorm.DB) (session.Service, error) {
	return &databaseService{db: db, sessions: make(map[sessionKey]*localSession)}, nil
}

// AutoMigrate runs the GORM auto-migration tool to ensure the database schema
// matches the internal storage models (e.g., storageSession, storageEvent).
//
// NOTE: This function relies on a type assertion to the concrete *databaseService
// implementation. It will return an error if the provided session.Service is
// a different implementation.
func AutoMigrate(service session.Service) error {
	dbservice, ok := service.(*databaseService)
	if !ok {
		return fmt.Errorf("invalid session service type")
	}
	err := dbservice.db.AutoMigrate(&storageSession{}, &storageEvent{}, &storageAppState{}, &storageUserState{}, &storagePrompt{})
	if err != nil {
		return fmt.Errorf("auto migrate failed: %w", err)
	}
	return nil
}

func (s *databaseService) canonical(appName, userID, sessionID string) *localSession {
	key := sessionKey{appName: appName, userID: userID, sessionID: sessionID}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess := s.sessions[key]; sess != nil {
		return sess
	}
	sess := &localSession{appName: appName, userID: userID, sessionID: sessionID}
	if s.sessions == nil {
		s.sessions = make(map[sessionKey]*localSession)
	}
	s.sessions[key] = sess
	return sess
}

func (s *databaseService) canonicalFor(sess session.Session) (*localSession, bool) {
	if view, ok := sess.(*sessionView); ok {
		return view.core, true
	}
	local, ok := sess.(*localSession)
	return local, ok
}

// lockCanonical locks a session for an operation. An externally constructed
// session retains its own optimistic-concurrency token, but shares the
// canonical session's operation lock. Locks are ordered by address.
func (s *databaseService) lockCanonical(sess *localSession) (unlock func()) {
	canonical := s.canonical(sess.appName, sess.userID, sess.sessionID)
	if canonical == sess {
		sess.opMu.Lock()
		return sess.opMu.Unlock
	}
	first, second := canonical, sess
	if uintptr(unsafe.Pointer(second)) < uintptr(unsafe.Pointer(first)) {
		first, second = second, first
	}
	first.opMu.Lock()
	second.opMu.Lock()
	return func() {
		second.opMu.Unlock()
		first.opMu.Unlock()
	}
}

func (s *databaseService) invalidate(appName, userID, sessionID string, expected *localSession) {
	key := sessionKey{appName: appName, userID: userID, sessionID: sessionID}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[key] == expected {
		delete(s.sessions, key)
	}
}

func filterMap(m map[string]any) map[string]any {
	result := make(map[string]any)
	for k, v := range m {
		if v == nil {
			continue
		}
		switch val := v.(type) {
		case string:
			if val != "" {
				result[k] = v
			}
		case *string:
			if val != nil && *val != "" {
				result[k] = v
			}
		default:
			if v != nil {
				// Keep all other types
				result[k] = v
			}
		}
	}
	return result
}

// Create generates a session and inserts it to the db, implements session.Service
func (s *databaseService) Create(ctx context.Context, req *session.CreateRequest) (*session.CreateResponse, error) {
	if req.AppName == "" || req.UserID == "" {
		return nil, fmt.Errorf("app_name and user_id are required")
	}

	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = uuid.NewString()
	}

	stateMap := req.State
	if stateMap == nil {
		stateMap = make(map[string]any)
	}
	now := time.Now().UTC()
	val := s.canonical(req.AppName, req.UserID, sessionID)
	val.opMu.Lock()
	defer val.opMu.Unlock()
	val.replace(stateMap, nil, now)
	createdSession, err := createStorageSession(val)
	if err != nil {
		return nil, err
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		storageApp, err := fetchStorageAppState(tx, req.AppName)
		if err != nil {
			return fmt.Errorf("error on create session: %w", err)
		}
		storageUser, err := fetchStorageUserState(tx, req.AppName, req.UserID)
		if err != nil {
			return fmt.Errorf("error on create session: %w", err)
		}

		appDelta, userDelta, sessionState := extractStateDeltas(req.State)

		// apply state delta
		if len(appDelta) > 0 {
			maps.Copy(storageApp.State, appDelta)
			storageApp.State = filterMap(storageApp.State)
			if err := tx.Save(&storageApp).Error; err != nil {
				return fmt.Errorf("failed to save app state: %w", err)
			}
		}
		if len(userDelta) > 0 {
			maps.Copy(storageUser.State, userDelta)
			storageUser.State = filterMap(storageUser.State)
			if err := tx.Save(&storageUser).Error; err != nil {
				return fmt.Errorf("failed to save user state: %w", err)
			}
		}
		createdSession.State = filterMap(sessionState)

		if err := tx.Save(createdSession).Error; err != nil {
			return fmt.Errorf("error creating session on database: %w", err)
		}

		val.replace(mergeStates(storageApp.State, storageUser.State, sessionState), nil, createdSession.UpdateTime.UTC())
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &session.CreateResponse{
		Session: val,
	}, nil
}

// Get retrieves a single session from the database using its composite primary key.
func (s *databaseService) Get(ctx context.Context, req *session.GetRequest) (*session.GetResponse, error) {
	// Ensure all parts of the composite key are provided.
	appName, userID, sessionID := req.AppName, req.UserID, req.SessionID
	if appName == "" || userID == "" || sessionID == "" {
		return nil, fmt.Errorf("app_name, user_id, session_id are required, got app_name: %q, user_id: %q, session_id: %q", appName, userID, sessionID)
	}

	responseSession := s.canonical(appName, userID, sessionID)
	responseSession.opMu.Lock()
	defer responseSession.opMu.Unlock()

	var foundSession storageSession
	result := s.db.WithContext(ctx).
		Where(&storageSession{
			AppName: appName,
			UserID:  userID,
			ID:      sessionID,
		}).
		Limit(1).Find(&foundSession)
	if result.Error != nil {
		return nil, fmt.Errorf("database error while fetching session: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return nil, fmt.Errorf("%w: %q", session.ErrNotFound, sessionID)
	}

	// Fetch events
	eventQuery := s.db.WithContext(ctx).
		Model(&storageEvent{}).
		Where("app_name = ?", appName).
		Where("user_id = ?", userID).
		Where("session_id = ?", sessionID)

	eventQuery = eventQuery.Order("timestamp DESC")

	var storageEvents []storageEvent
	if err := eventQuery.Find(&storageEvents).Error; err != nil {
		// This is a system failure, not a "not found"
		return nil, fmt.Errorf("database error while fetching events: %w", err)
	}

	// fetch app and user states
	storageApp, err := fetchStorageAppState(s.db.WithContext(ctx), appName)
	if err != nil {
		return nil, fmt.Errorf("error on get session: %w", err)
	}
	storageUser, err := fetchStorageUserState(s.db.WithContext(ctx), appName, userID)
	if err != nil {
		return nil, fmt.Errorf("error on get session: %w", err)
	}

	// We fetched in DESC order to get the most recent ones (due to LIMIT).
	// Now we reverse them to be in chronological ASC order for the response.
	// Convert storage events to response events
	responseEvents := make([]*session.Event, 0, len(storageEvents))
	for i := len(storageEvents) - 1; i >= 0; i-- {
		evt, err := createEventFromStorageEvent(&storageEvents[i])
		if err != nil {
			return nil, fmt.Errorf("failed to map storage event: %w", err)
		}
		responseEvents = append(responseEvents, evt)
	}
	responseSession.replace(
		mergeStates(storageApp.State, storageUser.State, foundSession.State),
		responseEvents,
		foundSession.UpdateTime.UTC(),
	)
	var resultSession session.Session = responseSession
	if !req.After.IsZero() || req.NumRecentEvents > 0 {
		resultSession = &sessionView{core: responseSession, after: req.After, numRecentEvents: req.NumRecentEvents}
	}

	return &session.GetResponse{
		Session: resultSession,
	}, nil
}

// List retrieves sessions from the database using its appName and optional UserID
func (s *databaseService) List(ctx context.Context, req *session.ListRequest) (*session.ListResponse, error) {
	appName, userID := req.AppName, req.UserID
	if appName == "" {
		return nil, fmt.Errorf("app_name is required, got app_name: %q", req.AppName)
	}

	var foundSessions []storageSession
	listQuery := s.db.WithContext(ctx).
		Where(&storageSession{
			AppName: appName,
		})

	if userID != "" {
		listQuery = listQuery.Where(&storageSession{
			UserID: userID,
		})
	}

	err := listQuery.Find(&foundSessions).Error
	if err != nil {
		// Specifically check if the error is "record not found".
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// This is not a system failure. The record simply doesn't exist.
			return &session.ListResponse{
				Sessions: make([]session.Session, 0),
			}, nil
		}
		// For any other error (e.g., connection lost), return it as a system error.
		return nil, fmt.Errorf("database error while fetching session: %w", err)
	}

	storageApp, err := fetchStorageAppState(s.db.WithContext(ctx), appName)
	if err != nil {
		return nil, fmt.Errorf("error on list sessions: %w", err)
	}

	var userStates map[string]*storageUserState
	if userID != "" {
		userState, err := fetchStorageUserState(s.db.WithContext(ctx), appName, userID)
		if err != nil {
			return nil, fmt.Errorf("error on list sessions: %w", err)
		}
		userStates = map[string]*storageUserState{userID: userState}
	} else {
		userStates, err = fetchAllAppStorageUserState(s.db.WithContext(ctx), appName)
		if err != nil {
			return nil, fmt.Errorf("error on list sessions: %w", err)
		}
	}

	// Create response sessions, transform the storageSessions into
	responseSessions := make([]session.Session, 0, len(foundSessions))
	for _, storage := range foundSessions {
		sess := s.canonical(storage.AppName, storage.UserID, storage.ID)
		sess.opMu.Lock()
		userState, ok := userStates[sess.UserID()]
		if !ok {
			userState = &storageUserState{AppName: appName, UserID: storage.UserID, State: make(map[string]any)}
		}
		sess.replace(mergeStates(storageApp.State, userState.State, storage.State), sess.EventsSnapshot(), storage.UpdateTime.UTC())
		sess.opMu.Unlock()
		responseSessions = append(responseSessions, sess)
	}

	return &session.ListResponse{
		Sessions: responseSessions,
	}, nil
}

// SessionSummary contains session-list metadata without loading event records.
type SessionSummary struct {
	Session session.Session
	// EventCount is every stored event, including state-delta and tool events.
	EventCount int64
	// PromptCount is a cheap approximation of the user turns: user-authored
	// events that carry content. State-delta events (setState, $agent/$model,
	// environ prep) are authored "user" but store no content, so they are
	// excluded here without needing to inspect the content JSON.
	PromptCount int64
}

// ListSessionSummaries retrieves sessions and their event counts in one query.
func (s *databaseService) ListSessionSummaries(ctx context.Context, req *session.ListRequest) ([]SessionSummary, error) {
	appName, userID := req.AppName, req.UserID
	if appName == "" {
		return nil, fmt.Errorf("app_name is required, got app_name: %q", req.AppName)
	}

	events := "events.app_name = sessions.app_name AND events.user_id = sessions.user_id AND events.session_id = sessions.id"
	var rows []struct {
		Storage     storageSession `gorm:"embedded"`
		EventCount  int64
		PromptCount int64
	}
	query := s.db.WithContext(ctx).Model(&storageSession{}).
		Select("sessions.*, "+
			"(SELECT COUNT(*) FROM events WHERE "+events+") AS event_count, "+
			"(SELECT COUNT(*) FROM events WHERE "+events+" AND events.author = 'user' AND events.content IS NOT NULL) AS prompt_count").
		Where("sessions.app_name = ?", appName)
	if userID != "" {
		query = query.Where("sessions.user_id = ?", userID)
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("database error while listing session summaries: %w", err)
	}

	storageApp, err := fetchStorageAppState(s.db.WithContext(ctx), appName)
	if err != nil {
		return nil, fmt.Errorf("error on list sessions: %w", err)
	}
	var userStates map[string]*storageUserState
	if userID != "" {
		userState, err := fetchStorageUserState(s.db.WithContext(ctx), appName, userID)
		if err != nil {
			return nil, fmt.Errorf("error on list sessions: %w", err)
		}
		userStates = map[string]*storageUserState{userID: userState}
	} else {
		userStates, err = fetchAllAppStorageUserState(s.db.WithContext(ctx), appName)
		if err != nil {
			return nil, fmt.Errorf("error on list sessions: %w", err)
		}
	}

	summaries := make([]SessionSummary, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		sess := s.canonical(row.Storage.AppName, row.Storage.UserID, row.Storage.ID)
		sess.opMu.Lock()
		userState, ok := userStates[sess.UserID()]
		if !ok {
			userState = &storageUserState{AppName: appName, UserID: row.Storage.UserID, State: make(map[string]any)}
		}
		sess.replace(mergeStates(storageApp.State, userState.State, row.Storage.State), sess.EventsSnapshot(), row.Storage.UpdateTime.UTC())
		sess.opMu.Unlock()
		summaries = append(summaries, SessionSummary{Session: sess, EventCount: row.EventCount, PromptCount: row.PromptCount})
	}
	return summaries, nil
}

// Delete, deletes a session given a specific id returning error on failure, implements session.Service
func (s *databaseService) Delete(ctx context.Context, req *session.DeleteRequest) error {
	appName, userID, sessionID := req.AppName, req.UserID, req.SessionID
	if appName == "" || userID == "" || sessionID == "" {
		return fmt.Errorf("app_name, user_id, session_id are required, got app_name: %q, user_id: %q, session_id: %q", appName, userID, sessionID)
	}

	canonical := s.canonical(req.AppName, req.UserID, req.SessionID)
	canonical.opMu.Lock()
	defer canonical.opMu.Unlock()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		target := &storageSession{}

		result := tx.Where(&storageSession{
			AppName: req.AppName,
			UserID:  req.UserID,
			ID:      req.SessionID,
		}).Delete(target)

		if result.Error != nil {
			return fmt.Errorf("database error during session deletion: %w", result.Error)
		}

		return nil // Returning nil commits the transaction
	})
	if err == nil {
		s.invalidate(req.AppName, req.UserID, req.SessionID, canonical)
	}
	return err
}

// Clone returns a copy of this session with a new ID
func (s *databaseService) Clone(ctx context.Context, sess session.Session) (session.Session, error) {
	if sess == nil {
		return nil, fmt.Errorf("session is nil")
	}

	newSessionID := uuid.NewString()
	newSess := s.canonical(sess.AppName(), sess.UserID(), newSessionID)
	newSess.opMu.Lock()
	defer newSess.opMu.Unlock()

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Fetch original storage session
		var srcSession storageSession
		result := tx.Where("app_name = ? AND user_id = ? AND id = ?", sess.AppName(), sess.UserID(), sess.ID()).
			Limit(1).Find(&srcSession)
		if result.Error != nil {
			return fmt.Errorf("failed to fetch source session: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("%w: source session not found", session.ErrNotFound)
		}

		// 2. Create new storage session
		newStorageSess := srcSession
		newStorageSess.ID = newSessionID
		newStorageSess.UpdateTime = time.Now().UTC()
		// Deep copy state map
		newStorageSess.State = maps.Clone(srcSession.State)

		// clone title if available
		title, ok := newStorageSess.State["title"]
		if ok {
			newStorageSess.State["title"] = fmt.Sprintf("%v (cloned)", title)
		} else {
			newStorageSess.State["title"] = fmt.Sprintf(" %v (cloned from %v)", newSessionID, srcSession.ID)
		}

		if err := tx.Create(&newStorageSess).Error; err != nil {
			return fmt.Errorf("failed to create clone session: %w", err)
		}

		// 3. Clone events
		var events []storageEvent
		if err := tx.Where("app_name = ? AND user_id = ? AND session_id = ?", srcSession.AppName, srcSession.UserID, srcSession.ID).Order("timestamp ASC").Find(&events).Error; err != nil {
			return fmt.Errorf("failed to fetch events: %w", err)
		}

		newEvents := make([]storageEvent, len(events))
		for i, ev := range events {
			newEv := ev
			newEv.ID = uuid.NewString()
			newEv.SessionID = newSessionID
			// Actions is []byte (JSON), so it's a slice, need copy?
			// It's a byte slice, copy is needed if we modify it, but we assign to new struct.
			// append/copy is safer.
			if ev.Actions != nil {
				newEv.Actions = make([]byte, len(ev.Actions))
				copy(newEv.Actions, ev.Actions)
			}
			newEvents[i] = newEv
		}

		if len(newEvents) > 0 {
			if err := tx.Create(&newEvents).Error; err != nil {
				return fmt.Errorf("failed to clone events: %w", err)
			}
		}

		// 4. Construct return session
		storageApp, err := fetchStorageAppState(tx, sess.AppName())
		if err != nil {
			return err
		}
		storageUser, err := fetchStorageUserState(tx, sess.AppName(), sess.UserID())
		if err != nil {
			return err
		}

		sessEvents := make([]*session.Event, len(newEvents))
		for i := range newEvents {
			// use pointer to element in slice
			evt, err := createEventFromStorageEvent(&newEvents[i])
			if err != nil {
				return err
			}
			sessEvents[i] = evt
		}
		newSess.replace(
			mergeStates(storageApp.State, storageUser.State, newStorageSess.State),
			sessEvents,
			newStorageSess.UpdateTime,
		)

		return nil
	})

	if err != nil {
		return nil, err
	}
	return newSess, nil
}

// Splice makes in-place modifications to the session
func (s *databaseService) Splice(ctx context.Context, sess session.Session, start, count int, fill session.Events) (session.Session, error) {
	if sess == nil {
		return nil, fmt.Errorf("session is nil")
	}

	canonical, ok := s.canonicalFor(sess)
	if !ok {
		return nil, fmt.Errorf("unexpected session type %T", sess)
	}
	unlock := s.lockCanonical(canonical)
	defer unlock()
	sess = canonical
	updatedSession := canonical

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Fetch existing events ordered by timestamp
		var events []storageEvent
		if err := tx.Where("app_name = ? AND user_id = ? AND session_id = ?", sess.AppName(), sess.UserID(), sess.ID()).Order("timestamp ASC").Find(&events).Error; err != nil {
			return fmt.Errorf("failed to fetch events: %w", err)
		}

		// Calculate slice
		n := len(events)
		if start < 0 {
			start = 0
		}
		if start > n {
			start = n
		}
		if count < 0 {
			count = 0
		}
		if start+count > n {
			count = n - start
		}

		// Identify events to delete
		toDelete := events[start : start+count]
		if len(toDelete) > 0 {
			ids := make([]string, len(toDelete))
			for i, e := range toDelete {
				ids[i] = e.ID
			}
			if err := tx.Where("id IN ?", ids).Delete(&storageEvent{}).Error; err != nil {
				return fmt.Errorf("failed to delete events: %w", err)
			}
		}

		// Insert new events
		// Note: we insert them with their existing timestamps.
		// If the user wants to maintain order, they should ensure timestamps are correct.
		if fill != nil {
			for ev := range fill.All() {
				// We need a dummy localSession to use createStorageEvent?
				// createStorageEvent uses session.ID/AppName/UserID.
				// sess is passed in.
				sev, err := createStorageEvent(sess, ev)
				if err != nil {
					return fmt.Errorf("failed to create storage event: %w", err)
				}
				if err := tx.Create(sev).Error; err != nil {
					return fmt.Errorf("failed to insert event: %w", err)
				}
			}
		}

		// Update session UpdateTime
		if err := tx.Model(&storageSession{}).
			Where("app_name = ? AND user_id = ? AND id = ?", sess.AppName(), sess.UserID(), sess.ID()).
			Update("update_time", time.Now().UTC()).Error; err != nil {
			return fmt.Errorf("failed to update session time: %w", err)
		}

		// Re-fetch everything to return consistent state
		// We could optimize by reusing objects, but re-fetching ensures DB consistency.
		// Reuse Get logic? Get logic is on Service, here we are in Transaction.
		// Let's replicate Get logic roughly or call internal helper?
		// We need to return session.Session.

		// fetch app/user/session state
		storageApp, err := fetchStorageAppState(tx, sess.AppName())
		if err != nil {
			return err
		}
		storageUser, err := fetchStorageUserState(tx, sess.AppName(), sess.UserID())
		if err != nil {
			return err
		}
		var finalStorageSess storageSession
		result := tx.Where("app_name = ? AND user_id = ? AND id = ?", sess.AppName(), sess.UserID(), sess.ID()).
			Limit(1).Find(&finalStorageSess)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("%w: session not found, cannot splice", session.ErrNotFound)
		}

		// Fetch all events again
		var finalEvents []storageEvent
		if err := tx.Where("app_name = ? AND user_id = ? AND session_id = ?", sess.AppName(), sess.UserID(), sess.ID()).Order("timestamp ASC").Find(&finalEvents).Error; err != nil {
			return err
		}

		sessEvents := make([]*session.Event, len(finalEvents))
		for i := range finalEvents {
			evt, err := createEventFromStorageEvent(&finalEvents[i])
			if err != nil {
				return err
			}
			sessEvents[i] = evt
		}
		updatedSession.replace(
			mergeStates(storageApp.State, storageUser.State, finalStorageSess.State),
			sessEvents,
			finalStorageSess.UpdateTime,
		)

		return nil
	})

	if err != nil {
		return nil, err
	}
	return updatedSession, nil
}

func (s *databaseService) AppendEvent(ctx context.Context, curSession session.Session, event *session.Event) error {
	if curSession == nil {
		return fmt.Errorf("session is nil")
	}
	if event == nil {
		return fmt.Errorf("event is nil")
	}

	// veg persists partial events for crash durability: a system recovering
	// from downtime wants the most recent state it can get, and the final
	// event finalizes the stored records.

	if event.Timestamp.IsZero() {
		return fmt.Errorf("event timestamp is required")
	}

	// Truncate timestamp to microsecond precision to match database precision and prevent rounding errors.
	event.Timestamp = time.UnixMicro(event.Timestamp.UnixMicro()).UTC()

	// Trim temp state before persisting
	event = trimTempDeltaState(event)

	sess, ok := s.canonicalFor(curSession)
	if !ok {
		return fmt.Errorf("unexpected session type %T", curSession)
	}
	unlock := s.lockCanonical(sess)
	defer unlock()

	// Assign an ID on the caller's event when it arrived without one: an
	// event built as a struct literal never passes through session.NewEvent,
	// and a stored event without a name cannot be referred to by compaction
	// records or anything else that identifies events by ID.
	if event.ID == "" {
		event.ID = uuid.NewString()
	}

	// applyChanges and persist them
	err := s.applyEvent(ctx, sess, event)
	if err != nil {
		return err
	}

	// append it to session
	return sess.appendEvent(event)
}

// applyEvent fetches the session, validates it, applies state changes from an
// event, and saves the event atomically.
func (s *databaseService) applyEvent(ctx context.Context, sess *localSession, event *session.Event) error {
	// Wrap database operations in a single transaction.
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Fetch the session object from storage.
		var storageSess storageSession
		err := tx.Where(&storageSession{AppName: sess.AppName(), UserID: sess.UserID(), ID: sess.ID()}).
			Limit(1).Find(&storageSess).Error
		if err != nil {
			return fmt.Errorf("failed to get session: %w", err)
		}
		if storageSess.ID == "" {
			return fmt.Errorf("%w: %q, cannot apply event, storageSess has empty ID", session.ErrNotFound, sess.ID())
		}

		// Both the optimistic-concurrency check and this update run under the
		// session operation lock; no separate mutable timestamp copy exists for
		// sessions returned by this service.
		sess.mu.RLock()
		storageUpdateTime := storageSess.UpdateTime.UnixMicro()
		sessionUpdateTime := sess.updatedAt.UnixMicro()
		sess.mu.RUnlock()
		if storageUpdateTime > sessionUpdateTime {
			return fmt.Errorf(
				"stale session error: last update time from request (%s) is older than in database (%s)",
				time.UnixMicro(sessionUpdateTime).UTC().Format(time.RFC3339Nano),
				time.UnixMicro(storageUpdateTime).UTC().Format(time.RFC3339Nano),
			)
		}

		// Fetch App and User states.
		storageApp, err := fetchStorageAppState(tx, sess.AppName())
		if err != nil {
			return err
		}
		storageUser, err := fetchStorageUserState(tx, sess.AppName(), sess.UserID())
		if err != nil {
			return err
		}

		appDelta, userDelta, sessionDelta := extractStateDeltas(event.Actions.StateDelta)

		// Check for partial accumulation: an incoming partial event continues
		// the previous stored partial from the same author, merging content
		// parts and state deltas into that record. veg persists partial events
		// for crash durability, so the final event finalizes them below.
		var merged bool
		var lastEvent storageEvent
		result := tx.Where("app_name = ? AND user_id = ? AND session_id = ?", sess.AppName(), sess.UserID(), sess.ID()).
			Order("timestamp DESC").Limit(1).Find(&lastEvent)
		if result.Error == nil && result.RowsAffected > 0 {

			isPartial := lastEvent.Partial != nil && *lastEvent.Partial
			if isPartial && lastEvent.Author == event.Author {
				merged = true

				// Merge Content
				if event.Content != nil {
					var lastContent genai.Content
					if len(lastEvent.Content) > 0 {
						if err := json.Unmarshal(lastEvent.Content, &lastContent); err != nil {
							return fmt.Errorf("failed to unmarshal last event content: %w", err)
						}
					}
					// Initialize Parts if nil? append handles nil slice.
					lastContent.Parts = append(lastContent.Parts, event.Content.Parts...)

					contentJSON, err := json.Marshal(lastContent)
					if err != nil {
						return fmt.Errorf("failed to marshal merged content: %w", err)
					}
					lastEvent.Content = contentJSON
				}

				// Merge StateDelta (Actions)
				var lastActions session.EventActions
				if len(lastEvent.Actions) > 0 {
					if err := json.Unmarshal(lastEvent.Actions, &lastActions); err != nil {
						return fmt.Errorf("failed to unmarshal last event actions: %w", err)
					}
				}
				if lastActions.StateDelta == nil {
					lastActions.StateDelta = make(map[string]any)
				}
				for k, v := range event.Actions.StateDelta {
					lastActions.StateDelta[k] = v
				}
				actionsJSON, err := json.Marshal(lastActions)
				if err != nil {
					return fmt.Errorf("failed to marshal merged actions: %w", err)
				}
				lastEvent.Actions = actionsJSON

				lastEvent.Timestamp = event.Timestamp
				p := event.Partial
				lastEvent.Partial = &p
				if event.Interrupted {
					lastEvent.TurnComplete = &event.TurnComplete
					lastEvent.Interrupted = &event.Interrupted
				}

				if err := tx.Save(&lastEvent).Error; err != nil {
					return fmt.Errorf("failed to update last event: %w", err)
				}
			}
		}

		// Merge state deltas and update the storage objects.
		// GORM's .Save() method will correctly perform an INSERT or UPDATE.
		if len(appDelta) > 0 {
			maps.Copy(storageApp.State, appDelta)
			storageApp.State = filterMap(storageApp.State)
			if err := tx.Save(&storageApp).Error; err != nil {
				return fmt.Errorf("failed to save app state: %w", err)
			}
		}
		if len(userDelta) > 0 {
			maps.Copy(storageUser.State, userDelta)
			storageUser.State = filterMap(storageUser.State)
			if err := tx.Save(&storageUser).Error; err != nil {
				return fmt.Errorf("failed to save user state: %w", err)
			}
		}
		if len(sessionDelta) > 0 {
			maps.Copy(storageSess.State, sessionDelta)
			storageSess.State = filterMap(storageSess.State)
			// The session state update will be saved along with the event timestamp update.
		}

		// Create the new event record in the database.
		if !merged {
			// Normal final responses replace their accumulated partials. An
			// interruption has no completed model response to replace them, so
			// preserve their content and mark it terminal.
			if !event.Partial {
				partials := tx.Where("app_name = ? AND user_id = ? AND session_id = ? AND author = ? AND invocation_id = ? AND partial = ?",
					sess.AppName(), sess.UserID(), sess.ID(), event.Author, event.InvocationID, true)
				if event.Interrupted {
					updated := partials.Model(&storageEvent{}).Updates(map[string]any{"partial": false, "turn_complete": true, "interrupted": true})
					if updated.Error != nil {
						return fmt.Errorf("failed to finalize interrupted partial events: %w", updated.Error)
					}
				} else {
					deleted := partials.Delete(&storageEvent{})
					if deleted.Error != nil {
						return fmt.Errorf("failed to finalize partial events: %w", deleted.Error)
					}
				}
			}
			storageEv, err := createStorageEvent(sess, event)
			if err != nil {
				return fmt.Errorf("failed to map event to storage model: %w", err)
			}
			if err := tx.Create(storageEv).Error; err != nil {
				return fmt.Errorf("failed to save event: %w", err)
			}
		}

		storageSess.UpdateTime = event.Timestamp
		// Save the session to update its state and UpdateTime.
		if err := tx.Save(&storageSess).Error; err != nil {
			return fmt.Errorf("failed to save session state: %w", err)
		}

		sess.mu.Lock()
		sess.updatedAt = storageSess.UpdateTime
		sess.mu.Unlock()

		return nil // Returning nil commits the transaction.
	})

	return err
}

func fetchStorageAppState(tx *gorm.DB, appName string) (*storageAppState, error) {
	var storageApp storageAppState
	result := tx.Limit(1).Find(&storageApp, "app_name = ?", appName)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to fetch app state: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return &storageAppState{AppName: appName, State: make(map[string]any)}, nil
	}
	return &storageApp, nil
}

func fetchStorageUserState(tx *gorm.DB, appName, userID string) (*storageUserState, error) {
	var storageUser storageUserState
	result := tx.Limit(1).Find(&storageUser, "app_name = ? AND user_id = ?", appName, userID)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to fetch user state: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return &storageUserState{AppName: appName, UserID: userID, State: make(map[string]any)}, nil
	}
	return &storageUser, nil
}

func fetchAllAppStorageUserState(tx *gorm.DB, appName string) (map[string]*storageUserState, error) {
	var storageUserStates []storageUserState

	if err := tx.Find(&storageUserStates, "app_name = ?", appName).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("failed to fetch user states: %w", err)
		}
		return make(map[string]*storageUserState), nil
	}
	statesByUserId := make(map[string]*storageUserState, len(storageUserStates))
	for _, storageUserState := range storageUserStates {
		statesByUserId[storageUserState.UserID] = &storageUserState
	}
	return statesByUserId, nil
}

// extractStateDeltas splits a single state delta map into three separate maps
// for app, user, and session states based on key prefixes.
// Temporary keys (starting with TempStatePrefix) are ignored.
func extractStateDeltas(delta map[string]any) (
	appStateDelta, userStateDelta, sessionStateDelta map[string]any,
) {
	// Initialize the maps to be returned.
	appStateDelta = make(map[string]any)
	userStateDelta = make(map[string]any)
	sessionStateDelta = make(map[string]any)

	if delta == nil {
		return appStateDelta, userStateDelta, sessionStateDelta
	}

	for key, value := range delta {
		if cleanKey, found := strings.CutPrefix(key, session.KeyPrefixApp); found {
			appStateDelta[cleanKey] = value
		} else if cleanKey, found := strings.CutPrefix(key, session.KeyPrefixUser); found {
			userStateDelta[cleanKey] = value
		} else if !strings.HasPrefix(key, session.KeyPrefixTemp) {
			// This key belongs to the session state, as long as it's not temporary.
			sessionStateDelta[key] = value
		}
	}
	return appStateDelta, userStateDelta, sessionStateDelta
}

// mergeStates combines app, user, and session state maps into a single map
// for client-side responses, adding the appropriate prefixes back.
func mergeStates(appState, userState, sessionState map[string]any) map[string]any {
	// Pre-allocate map capacity for efficiency.
	totalSize := len(appState) + len(userState) + len(sessionState)
	mergedState := make(map[string]any, totalSize)

	// In Go, we create a new map and copy key-value pairs. This is equivalent
	// to the goal of Python's copy.deepcopy() in this context, which is to
	// avoid modifying the original sessionState map.
	maps.Copy(mergedState, filterMap(sessionState))

	for key, value := range filterMap(appState) {
		mergedState[session.KeyPrefixApp+key] = value
	}

	for key, value := range filterMap(userState) {
		mergedState[session.KeyPrefixUser+key] = value
	}

	return mergedState
}
