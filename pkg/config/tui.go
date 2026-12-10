package config

// Tui is the presentation configuration for the terminal UI. It is loaded from
// the CUE `tui` field, so every view gets its own nested scope under Theme and
// projects may override any subset.
type Tui struct {
	Theme ThemeConfig `json:"theme"`
	// Scroll is the behavior scope for viewport scrolling.
	Scroll ScrollConfig `json:"scroll"`
}

// ScrollConfig holds chat history scroll behavior.
type ScrollConfig struct {
	// NearBottomSlack is how many lines above the bottom of the history still
	// count as being at the bottom for auto-follow purposes. New content
	// arriving while effectively-at-bottom keeps the view pinned; a larger
	// value rides out transient scroll offsets during streaming. Values below
	// zero are treated as zero (exact bottom only).
	NearBottomSlack int `json:"nearBottomSlack"`
}

// ThemeConfig holds one scope per top-level TUI area. Views that have no entry
// yet simply add one here when they need theme values.
type ThemeConfig struct {
	Agent ThemeAgent `json:"agent"`
}

// ThemeAgent is the theme scope for the agent TUI: one nested value per view.
type ThemeAgent struct {
	Chat ChatTheme `json:"chat"`
}

// ChatTheme colors the chat session info area and the per-message / per-turn
// summary lines. Every value is an ansi-256 color index.
type ChatTheme struct {
	// first line, left to right
	Src    int         `json:"src"`
	Git    GitTheme    `json:"git"`
	Title  int         `json:"title"`
	Status StatusTheme `json:"status"`

	// second line, left to right
	Agent int `json:"agent"`
	Model int `json:"model"`
	Env   int `json:"env"`

	// the rest of both lines, plus the summary lines in history
	Duration  int `json:"duration"`
	Tokens    int `json:"tokens"`
	CacheRate int `json:"cacheRate"`
	Cost      int `json:"cost"`

	Msg   MsgTheme   `json:"msg"`
	Turn  TurnTheme  `json:"turn"`
	Gauge GaugeTheme `json:"gauge"`
}

// GitTheme colors the branch tag and the working-tree counts. The counts render
// as bare numbers, so the colors are the only thing telling them apart; the
// +add / -del line numbers reuse the matching Files color.
type GitTheme struct {
	Branch int           `json:"branch"`
	Files  GitFilesTheme `json:"files"`
}

// GitFilesTheme colors the del/add/mod counts, for files and for lines alike.
type GitFilesTheme struct {
	Del int `json:"del"`
	Add int `json:"add"`
	Mod int `json:"mod"`
}

// StatusTheme colors the session state word, which sits right-aligned with
// the work duration and the context gauge.
type StatusTheme struct {
	New     int `json:"new"`
	Running int `json:"running"`
	Done    int `json:"done"`
}

// GaugeTheme colors the context-usage percent. Each level is the color once its
// percentage is reached, blending toward the next level as usage climbs.
type GaugeTheme struct {
	Levels []GaugeLevel `json:"levels"`
}

// GaugeLevel is one context-usage threshold and its color.
type GaugeLevel struct {
	Pct   float64 `json:"pct"`
	Color int     `json:"color"`
}

// MsgTheme colors the per-message info line under an agent message.
type MsgTheme struct {
	Marker   int `json:"marker"`
	Cache    int `json:"cache"`
	Down     int `json:"down"`
	Duration int `json:"duration"`
}

// TurnTheme colors the per-turn summary line at the end of an agent turn.
type TurnTheme struct {
	Stats int `json:"stats"`
}

// DefaultTui is the built-in theme tree, one level per TUI area.
func DefaultTui() Tui {
	return Tui{
		Theme:  ThemeConfig{Agent: ThemeAgent{Chat: DefaultChatTheme()}},
		Scroll: ScrollConfig{NearBottomSlack: 2},
	}
}

// DefaultChatTheme is the built-in chat theme: the same values as the defaults
// written in .veg/tui.cue, and what renders for any field left unset there.
func DefaultChatTheme() ChatTheme {
	t := ChatTheme{
		Src:       5,
		Title:     13,
		Agent:     39,
		Model:     45,
		Env:       48,
		Duration:  15,
		Tokens:    15,
		CacheRate: 15,
		Cost:      40,
	}

	t.Git.Branch = 28
	t.Git.Files.Add = 2
	t.Git.Files.Del = 1
	t.Git.Files.Mod = 178

	t.Status.New = 35
	t.Status.Running = 227
	t.Status.Done = 35

	t.Msg.Marker = 15
	t.Msg.Cache = 15
	t.Msg.Down = 15
	t.Msg.Duration = 15

	t.Turn.Stats = 15

	t.Gauge.Levels = []GaugeLevel{
		{Pct: 0, Color: 38},
		{Pct: 25, Color: 227},
		{Pct: 50, Color: 214},
		{Pct: 75, Color: 202},
	}

	return t
}
