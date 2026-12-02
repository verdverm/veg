package session

import "time"

// PromptStatus is the durable execution state of a queued prompt.
type PromptStatus string

const (
	PromptQueued    PromptStatus = "queued"
	PromptRunning   PromptStatus = "running"
	PromptCompleted PromptStatus = "completed"
	PromptFailed    PromptStatus = "failed"
)

// storagePrompt is the durable queue record. Payload contains the immutable
// chat settings captured when the user submitted the prompt.
type storagePrompt struct {
	ID        string `gorm:"primaryKey"`
	AppName   string `gorm:"uniqueIndex:idx_prompt_session_sequence"`
	UserID    string `gorm:"uniqueIndex:idx_prompt_session_sequence"`
	SessionID string `gorm:"uniqueIndex:idx_prompt_session_sequence;index:idx_prompt_queue,priority:1"`

	Sequence int64        `gorm:"uniqueIndex:idx_prompt_session_sequence;index:idx_prompt_queue,priority:2"`
	Status   PromptStatus `gorm:"index"`
	Payload  dynamicJSON

	CreatedAt   time.Time
	StartedAt   *time.Time
	CompletedAt *time.Time
	Error       string
}

func (storagePrompt) TableName() string { return "session_prompts" }
