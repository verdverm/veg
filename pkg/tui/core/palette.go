package core

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbletea/v2"
)

// PaletteItem is one palette entry: navigation or a (mock) command.
type PaletteItem struct {
	Label    string
	Path     string // non-empty: navigating to it emits NavigateMsg
	Command  string // non-empty: a mock command name
	KeysHint string // e.g. "home"
}

// Item returns the display string (filter target).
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

// PaletteDialog is the ctrl+space command & navigation palette. It is just
// another dialog, contributed entries filtered by a fuzzy match on the input.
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

// rebuild aggregates palette items: modules that implement
// PaletteContributor, plus one navigation item per registered route.
func (p *PaletteDialog) rebuild() {
	p.items = nil
	for _, m := range p.shell.module {
		if pc, ok := m.(PaletteContributor); ok {
			p.items = append(p.items, pc.PaletteItems(p.shell)...)
		}
	}
	// navigation over registered routes (from the raw patterns)
	seen := map[string]bool{}
	for _, item := range p.shell.routeItems() {
		if !seen[item.Text()] {
			seen[item.Text()] = true
			p.items = append(p.items, item)
		}
	}
	p.refilter()
}

// fuzzyMatch is a simple subsequence match: every rune of query appears in
// order in the target (case-insensitive).
func fuzzyMatch(target, query string) bool {
	target = strings.ToLower(target)
	query = strings.ToLower(query)
	ti := 0
	for _, qr := range query {
		found := false
		for ; ti < len(target); ti++ {
			rt, _ := utf8DecodeRuneInString(target, ti)
			if rt == qr {
				found = true
				ti++
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func utf8DecodeRuneInString(s string, i int) (rune, int) {
	for size := 1; size <= 4 && i+size <= len(s); size++ {
		r := []rune(s[i : i+size])
		if len(r) > 0 {
			return r[0], size
		}
	}
	return 0, 1
}

// refilter recomputes matches from the query.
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
		if p.sel < len(p.matches) {
			// emit navigation via the shell; the shell closes the dialog on
			// the emitted NavigateMsg
			item := p.items[p.matches[p.sel]]
			if item.Path != "" {
				p.shell.pendingNavigate = &item
			}
		}
	case "backspace":
		if q := []rune(p.query); len(q) > 0 {
			p.query = string(q[:len(q)-1])
			p.refilter()
		}
	default:
		if len(key.Text) > 0 {
			p.query += key.Text
			p.refilter()
		} else if key.Code >= 'a' && key.Code <= 'z' {
			// test-path: synthetic KeyPressMsg has empty Text
			p.query += string(key.Code)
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
	for i, idx := range p.matches {
		label := p.items[idx].Text()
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
	b.WriteString(t.Muted().Render("\u2191\u2193 select \u00b7 enter accept \u00b7 esc close"))
	return tea.NewView(b.String())
}

// MaxItems caps the rendered match list.
const MaxItems = 8

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// sortedCopy returns a sorted copy of route items for stable ordering.
func sortedCopy(items []PaletteItem) []PaletteItem {
	out := append([]PaletteItem(nil), items...)
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

var _ = fmt.Sprintf
