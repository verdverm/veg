package tui

import (
	"fmt"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/agent/models"
)

const modelsDialogMaxWidth = 100

// modelEntry is one configured model with its fetched upstream metadata,
// resolved when the dialog opens. Info may be nil (not fetched / unknown).
type modelEntry struct {
	name string
	id   string
	info *models.ModelInfo
}

type modelsDialogModel struct {
	entries  []modelEntry
	viewport viewport.Model
	width    int
	height   int
}

func newModelsDialog(entries []modelEntry) *modelsDialogModel {
	return &modelsDialogModel{
		entries:  entries,
		viewport: viewport.New(),
	}
}

func (d *modelsDialogModel) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	d.viewport, cmd = d.viewport.Update(msg)
	return cmd
}

func (d *modelsDialogModel) SetSize(width, height int) {
	d.width = max(0, width)
	d.height = max(0, height)
	if d.width < 4 || d.height < 5 {
		return
	}

	dialogWidth := min(d.width, modelsDialogMaxWidth)
	innerWidth := max(1, dialogWidth-4)
	content := lipgloss.NewStyle().Width(innerWidth).Render(d.renderEntries())
	dialogHeight := min(d.height, lipgloss.Height(content)+4)

	d.viewport.SetWidth(innerWidth)
	d.viewport.SetHeight(max(1, dialogHeight-4))
	d.viewport.SetContent(content)
}

func (d *modelsDialogModel) View() string {
	if d.width < 4 || d.height < 5 {
		return ""
	}

	dialogWidth := min(d.width, modelsDialogMaxWidth)
	footer := "esc close"
	if d.viewport.TotalLineCount() > d.viewport.Height() {
		footer = fmt.Sprintf("%s | up/down scroll | %3.0f%%", footer, d.viewport.ScrollPercent()*100)
	}
	footer = lipgloss.NewStyle().
		Width(max(1, dialogWidth-4)).
		Align(lipgloss.Right).
		Render(footer)

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("5")).
		Width(dialogWidth-2).
		Padding(0, 1).
		Render(d.viewport.View() + "\n" + footer)
}

// renderEntries shows one model and its details per line. Missing
// metadata keeps the "?" placeholders instead of failing.
func (d *modelsDialogModel) renderEntries() string {
	nameStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	detailStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

	lines := make([]string, 0, len(d.entries))
	for _, e := range d.entries {
		name := e.name
		if e.id != "" && e.id != e.name {
			name += " (" + e.id + ")"
		}

		maxCtx, maxOut := "?", "?"
		inCost, cacheCost, outCost := "?", "?", "?"
		if e.info != nil {
			if e.info.ContextWindow > 0 {
				maxCtx = fmtTokens64(e.info.ContextWindow)
			}
			if e.info.MaxOutputTokens > 0 {
				maxOut = fmtTokens64(e.info.MaxOutputTokens)
			}
			inCost = fmtCostPerMTok(e.info.InputCostPerToken)
			cacheCost = fmtCostPerMTok(e.info.CacheReadCostPerToken)
			outCost = fmtCostPerMTok(e.info.OutputCostPerToken)
		}

		detail := fmt.Sprintf("max ctx %s · max out %s · in %s · cache %s · out %s",
			maxCtx, maxOut, inCost, cacheCost, outCost)
		lines = append(lines, nameStyle.Render(name)+" "+detailStyle.Render(detail))
	}
	if len(lines) == 0 {
		lines = append(lines, "no models configured")
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// fmtCostPerMTok renders a per-token rate as USD per 1M tokens, or "?" when
// the upstream did not report pricing.
func fmtCostPerMTok(perToken float64) string {
	if perToken == 0 {
		return "?"
	}
	return fmt.Sprintf("$%.2f/M", perToken*1e6)
}
