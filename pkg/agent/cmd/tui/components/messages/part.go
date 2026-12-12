package messages

// Part is one independently rendered message part.
type Part interface {
	View() string
	SetContext(PartContext)
}

// PartContext carries shared presentation options to a part.
type PartContext struct {
	Deps        Deps
	Width       int
	Interrupted bool
	Streaming   bool
}
