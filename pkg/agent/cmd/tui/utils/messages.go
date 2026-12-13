package utils

// CopiedMsg reports a successful clipboard write; the app turns it into an
// alert.
type CopiedMsg struct{}

// ErrMsg carries an error onto the event loop like any other message.
type ErrMsg error
