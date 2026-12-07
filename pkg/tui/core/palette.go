package core

import (
	"strings"
	"unicode/utf8"

	"charm.land/bubbletea/v2"
)

// PaletteItem is one palette entry: navigation or a (mock) command.
type PaletteItem struct {
	Label    string
	Path     string // non-empty: navigating to it emits NavigateMsg
	Command  string // non-empty: a mock command name
	KeysHint string // e.g. "home"
}

// Text returns the display string and filter target.
func (i PaletteItem) Text() string {
	if i.Path != "" {
		return i.Label + "  (" + i.Path + ")"
	}
	return i.Label + "  [" + i.Command + "]"
}

// PaletteContributor lets modules offer palette entries. The composition
// root also contributes navigation items for every registered route.
type PaletteContributor interface {
	PaletteItems(shell *Shell) []PaletteItem
}

// PaletteDialog is the ctrl+space command & navigation palette.
type PaletteDialog struct {
	theme   Theme
	shell   *Shell
	items   []PaletteItem
	query   string
	matches []int // indices into items
	sel     int   // index into matches
}

func NewPaletteDialog(shell *Shell) *PaletteDialog {
	p := &PaletteDialog{theme: shell.theme, shell: shell}
	p.rebuild()
	return p
}

func (p *PaletteDialog) ID() string { return "palette" }

func (p *PaletteDialog) rebuild() {
	p.items = nil
	for _, m := range p.shell.module {
		if pc, ok := m.(PaletteContributor); ok {
			p.items = append(p.items, pc.PaletteItems(p.shell)...)
		}
	}
	seen := map[string]bool{}
	for _, item := range p.shell.routeItems() {
		if !seen[item.Text()] {
			seen[item.Text()] = true
			p.items = append(p.items, item)
		}
	}

	p.refilter()
}

// fuzzyMatch is a case-insensitive Unicode subsequence match.
func fuzzyMatch(target, query string) bool {
	target = strings.ToLower(target)
	query = strings.ToLower(query)
	for _, qr := range query {
		found := false
		for len(target) > 0 {
			tr, size := utf8.DecodeRuneInString(target)
			target = target[size:]
			if tr == qr {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (p *PaletteDialog) refilter() {
	p.matches = nil
	for i, item := range p.items {
		if p.query == "" || fuzzyMatch(item.Text(), p.query) {
			p.matches = append(p.matches, i)
		}
	}
	if p.sel >= len(p.matches) {
		p.sel = max(0, len(p.matches)-1)
	}
}

func (p *PaletteDialog) Init() tea.Cmd { return nil }

func (p *PaletteDialog) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return p, nil
	}
	switch key.String() {
	case "up", "ctrl+p":
		if p.sel > 0 {
			p.sel--
		}
	case "down", "ctrl+n":
		if p.sel < len(p.matches)-1 {
			p.sel++
		}
	case "enter", "\r":
		if p.sel >= 0 && p.sel < len(p.matches) {
			item := p.items[p.matches[p.sel]]
			if item.Path != "" {
				return p, func() tea.Msg { return NavigateMsg{Path: item.Path} }
			}
		}
	case "backspace":
		if q := []rune(p.query); len(q) > 0 {
			p.query = string(q[:len(q)-1])
			p.sel = 0
			p.refilter()
		}
	default:
		if key.Text != "" {
			p.query += key.Text
			p.sel = 0
			p.refilter()
		} else if key.Code >= 'a' && key.Code <= 'z' {
			// Synthetic key messages used by tests do not always populate Text.
			p.query += string(key.Code)
			p.sel = 0
			p.refilter()
		}
	}
	return p, nil
}

func (p *PaletteDialog) View() tea.View {
	t := p.theme
	var b strings.Builder
	b.WriteString(t.Accent().Bold(true).Render("palette") + " ")
	b.WriteString(t.Text().Render(p.query) + "\n")
	start := max(0, p.sel-maxItems+1)
	end := min(len(p.matches), start+maxItems)
	for i := start; i < end; i++ {
		label := p.items[p.matches[i]].Text()
		if i == p.sel {
			label = t.Selected().Render(label)
		} else {
			label = t.Muted().Render(label)
		}
		b.WriteString(label + "\n")
	}
	if len(p.matches) == 0 {
		b.WriteString(t.Muted().Render("no matches") + "\n")
	}
	b.WriteString(t.Muted().Render("↑↓ select · enter open · esc close"))
	return tea.NewView(b.String())
}

const maxItems = 8
