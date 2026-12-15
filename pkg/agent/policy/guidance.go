package policy

import (
	"context"
	"strings"

	"github.com/verdverm/veg/pkg/agent/config"
)

// --- guidance: free-text per limit, resolved most-specific-first -----------

func (p *Policy) customGuidance(scope, limit, tool string) string {
	var out string
	if tool != "" {
		out = unitGuidance(p.guidance.guidance.Tools.Guidance, limit)
		for _, name := range config.OrderedToolSelectors(tool, p.guidance.selectors) {
			if sel := p.guidance.selectors[name]; sel != nil {
				if custom := ruleGuidance(sel.guidance, limit); custom != "" {
					out = custom
				}
			}
		}
	}
	switch scope {
	case "session":
		if limit == "maxTurns" {
			return p.guidance.guidance.Session.MaxTurns
		}
		if limit == "maxSteps" {
			return p.guidance.guidance.Session.MaxSteps
		}
		if custom := unitGuidance(config.UnitGuidance{
			MaxOutputTokens: p.guidance.guidance.Session.MaxOutputTokens,
			MaxBatchSize:    p.guidance.guidance.Session.MaxBatchSize,
			MaxToolCalls:    p.guidance.guidance.Session.MaxToolCalls,
		}, limit); custom != "" {
			out = custom
		}
	case "turn":
		if limit == "maxSteps" {
			return p.guidance.guidance.Turn.MaxSteps
		}
		if custom := unitGuidance(config.UnitGuidance{
			MaxOutputTokens: p.guidance.guidance.Turn.MaxOutputTokens,
			MaxBatchSize:    p.guidance.guidance.Turn.MaxBatchSize,
			MaxToolCalls:    p.guidance.guidance.Turn.MaxToolCalls,
		}, limit); custom != "" {
			out = custom
		}
	case "step":
		if custom := unitGuidance(config.UnitGuidance{
			MaxOutputTokens: p.guidance.guidance.Step.MaxOutputTokens,
			MaxToolCalls:    p.guidance.guidance.Step.MaxToolCalls,
		}, limit); custom != "" {
			out = custom
		}
	}
	return out
}

func unitGuidance(g config.UnitGuidance, limit string) string {
	switch limit {
	case "maxOutputTokens":
		return g.MaxOutputTokens
	case "maxBatchSize":
		return g.MaxBatchSize
	case "maxToolCalls":
		return g.MaxToolCalls
	default:
		return ""
	}
}

func ruleGuidance(g config.ToolGuidanceRule, limit string) string {
	switch limit {
	case "maxOutputTokens":
		return g.MaxOutputTokens
	case "maxBatchSize":
		return g.MaxBatchSize
	case "maxToolCalls":
		return g.MaxToolCalls
	default:
		return ""
	}
}

// notice is the one place a limit notice is formatted: the default guidance
// plus any configured per-limit guidance suffix.
func (p *Policy) notice(scope, limit, tool, detail string) string {
	msg := "limit exceeded (" + limit + "): " + detail + ". " + defaultGuidance
	if custom := strings.TrimSpace(p.customGuidance(scope, limit, tool)); custom != "" {
		msg += " " + custom
	}
	return msg
}

// Notice formats the limit notice for a scope, limit, tool, and detail. It is
// the exported form of the one notice formatter.
func (p *Policy) Notice(scope, limit, tool, detail string) string {
	return p.notice(scope, limit, tool, detail)
}

func (p *Policy) deny(scope, limit, tool, detail string) Verdict {
	return Verdict{
		Kind:      Deny,
		Scope:     scope,
		Limit:     limit,
		Tool:      tool,
		Detail:    detail,
		Notice:    p.notice(scope, limit, tool, detail),
		Keep:      -1,
		Remaining: -1,
	}
}

func (p *Policy) stop(scope, limit, tool, detail string) Verdict {
	verdict := p.deny(scope, limit, tool, detail)
	verdict.Kind = Stop
	return verdict
}

// --- trimming: how to cut when a limit is hit -------------------------------

// TrimText applies the policy's trim rule to out: keep the first N lines or
// the token-bounded prefix, per the inherited trim spec for the scope.
//
// A scope without a trim spec falls back to token truncation at max.
func (p *Policy) TrimText(ctx context.Context, scope, out string, max *int) string {
	if spec, ok := p.TrimSpec(scope); ok {
		return p.TrimUnits(ctx, out, spec.First, spec.Unit)
	}
	if p.truncator == nil || max == nil || *max < 0 {
		return out
	}
	kept, _, _, err := p.truncator.Truncate(ctx, out, *max)
	if err != nil {
		return out
	}
	return kept
}

// TrimUnits keeps the first keep tokens or lines of out, per unit. It is the
// effect a caller applies after a Trim verdict told it how much to retain.
func (p *Policy) TrimUnits(ctx context.Context, out string, keep int, unit string) string {
	switch unit {
	case "lines":
		return FirstLines(out, keep)
	case "tokens":
		if p.truncator == nil || keep < 0 {
			return out
		}
		kept, _, _, err := p.truncator.Truncate(ctx, out, keep)
		if err != nil {
			return out
		}
		return kept
	default:
		return out
	}
}

// FirstLines keeps the first n lines of text, including their newlines.
func FirstLines(text string, n int) string {
	if n <= 0 {
		return ""
	}
	lines := strings.SplitAfter(text, "\n")
	if len(lines) <= n {
		return text
	}
	return strings.Join(lines[:n], "")
}
