package dialogs

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/verdverm/veg/pkg/agent/cmd/tui/utils"
	"github.com/verdverm/veg/pkg/agent/models"
)

const modelsDialogMaxWidth = 120

// Dialog chrome, counted in terminal rows/columns.
const (
	modelsDialogBorderRows  = 2 // top + bottom rounded border
	modelsDialogFooterRows  = 1 // "enter select | esc close" line
	modelsDialogTotalChrome = modelsDialogBorderRows + modelsDialogFooterRows
	modelsDialogPaddingCols = 2 // left + right padding inside the border
	modelsDialogBorderCols  = 2 // left + right border columns
	modelsDialogMinWidth    = 4 // border cols + one usable column
	modelsDialogMinHeight   = 5 // chrome + header + one visible row
)

// SelectMsg reports a dialog's selection back to the app: Name is the
// dialog's title ("agent", "environ", or "model"), Value the entry picked.
type SelectMsg struct {
	Name  string
	Value string
}

// Entry is one configured model with its fetched upstream metadata,
// resolved when the dialog opens. Info may be nil (not fetched / unknown).
type Entry struct {
	Name   string
	ID     string
	Info   *models.ModelInfo
	Hidden bool
}

type modelsDialogModel struct {
	entries []Entry
	table   table.Model
	width   int
	height  int

	enterKey key.Binding
}

func NewModelsDialog(entries []Entry, currModel string) *modelsDialogModel {
	shown := []Entry{}
	for _, e := range entries {
		if !e.Hidden {
			shown = append(shown, e)
		}
	}
	d := &modelsDialogModel{
		entries: shown,
		table: table.New(
			table.WithFocused(true),
		),
		enterKey: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "select"),
		),
	}

	styles := table.DefaultStyles()
	styles.Header = styles.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("240")).
		BorderBottom(true).
		Bold(false)
	styles.Selected = styles.Selected.
		Foreground(lipgloss.Color("229")).
		Background(lipgloss.Color("57")).
		Bold(false)
	d.table.SetStyles(styles)

	// "name (id)" is the first column; context/cost details are the next
	// two. All use per-entry widths so nothing is hand-indented.
	nameW, ctxW, costW := len("model"), len("context/max-out"), len("in/cache/out $/M")
	rows := make([]table.Row, 0, len(shown))
	for _, e := range shown {
		name := e.Name
		if e.ID != "" && e.ID != e.Name {
			name += " (" + e.ID + ")"
		}
		ctx, costs := d.details(e)
		nameW = max(nameW, ansi.StringWidth(name))
		ctxW = max(ctxW, ansi.StringWidth(ctx))
		costW = max(costW, ansi.StringWidth(costs))
		rows = append(rows, table.Row{name, ctx, costs})
	}
	d.table.SetColumns([]table.Column{
		{Title: "model", Width: nameW},
		{Title: "context/max-out", Width: ctxW},
		{Title: "in/cache/out $/M", Width: costW},
	})
	d.table.SetRows(rows)

	// highlight the current model
	for i, e := range shown {
		if e.Name == currModel {
			d.table.SetCursor(i)
			break
		}
	}

	return d
}

// details renders the context and cost summaries for one model. Missing
// metadata keeps the "?" placeholders instead of failing.
func (d *modelsDialogModel) details(e Entry) (string, string) {
	maxCtx, maxOut := "?", "?"
	inCost, cacheCost, outCost := "?", "?", "?"
	if e.Info != nil {
		if e.Info.ContextWindow > 0 {
			maxCtx = utils.FmtTokens64(e.Info.ContextWindow)
		}
		if e.Info.MaxOutputTokens > 0 {
			maxOut = utils.FmtTokens64(e.Info.MaxOutputTokens)
		}
		inCost = fmtCostPerMTok(e.Info.InputCostPerToken)
		cacheCost = fmtCostPerMTok(e.Info.CacheReadCostPerToken)
		outCost = fmtCostPerMTok(e.Info.OutputCostPerToken)
	}
	return maxCtx + "/" + maxOut, inCost + "/" + cacheCost + "/" + outCost
}

func (d *modelsDialogModel) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if key.Matches(msg, d.enterKey) {
			row := d.table.SelectedRow()
			if len(row) == 0 || row[0] == "" {
				return nil
			}
			// rows render "name (id)"; the config key is the name part
			name := strings.TrimSpace(strings.SplitN(row[0], " (", 2)[0])
			return func() tea.Msg { return SelectMsg{Name: "model", Value: name} }
		}
	}
	t, _ := d.table.Update(msg)
	d.table = t
	return nil
}

func (d *modelsDialogModel) SetSize(width, height int) {
	d.width = max(0, width)
	d.height = max(0, height)
	if d.width < modelsDialogMinWidth || d.height < modelsDialogMinHeight {
		return
	}

	dialogWidth := min(d.width, modelsDialogMaxWidth)
	innerWidth := dialogWidth - modelsDialogPaddingCols
	headerH := lipgloss.Height(d.table.View()) - d.table.Height()
	d.table.SetWidth(innerWidth)
	// show all entries when they fit, otherwise fill the dialog and scroll
	maxTableHeight := d.height - modelsDialogTotalChrome
	wantedTableHeight := len(d.entries) + headerH
	d.table.SetHeight(max(1, min(maxTableHeight, wantedTableHeight)))
}

func (d *modelsDialogModel) View() string {
	if d.width < modelsDialogMinWidth || d.height < modelsDialogMinHeight {
		return ""
	}

	dialogWidth := min(d.width, modelsDialogMaxWidth)

	body := "no models configured"
	if len(d.entries) > 0 {
		body = d.table.View()
	}

	footer := "enter select | esc close"
	footer = lipgloss.NewStyle().
		Width(dialogWidth - modelsDialogPaddingCols).
		Align(lipgloss.Right).
		Render(footer)

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("5")).
		Width(dialogWidth-modelsDialogBorderCols).
		Padding(0, 1).
		Render(body + "\n" + footer)
}

// fmtCostPerMTok renders a per-token rate as USD per 1M tokens, or "?" when
// the upstream did not report pricing.
func fmtCostPerMTok(perToken float64) string {
	if perToken == 0 {
		return "?"
	}
	return fmt.Sprintf("$%.2f", perToken*1e6)
}
