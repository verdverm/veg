package config

import (
	"encoding/json"
	"fmt"
	"sort"
)

func (t *ToolLimitConfig) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("tool limits: %w", err)
	}
	t.Rules = make(map[string]ToolLimitRule)
	for name, value := range raw {
		if name == "limits" {
			if err := json.Unmarshal(value, &t.Limits); err != nil {
				return fmt.Errorf("default tool limits: %w", err)
			}
			continue
		}
		var rule ToolLimitRule
		if err := json.Unmarshal(value, &rule); err != nil {
			return fmt.Errorf("tool limit selector %q: %w", name, err)
		}
		t.Rules[name] = rule
	}
	return nil
}

func (t ToolLimitConfig) MarshalJSON() ([]byte, error) {
	raw := make(map[string]any, len(t.Rules)+1)
	raw["limits"] = t.Limits
	for name, rule := range t.Rules {
		raw[name] = rule
	}
	return json.Marshal(raw)
}

func (t *ToolGuidanceConfig) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("tool guidance: %w", err)
	}
	t.Rules = make(map[string]ToolGuidanceRule)
	for name, value := range raw {
		if name == "guidance" {
			if err := json.Unmarshal(value, &t.Guidance); err != nil {
				return fmt.Errorf("default tool guidance: %w", err)
			}
			continue
		}
		var rule ToolGuidanceRule
		if err := json.Unmarshal(value, &rule); err != nil {
			return fmt.Errorf("tool guidance selector %q: %w", name, err)
		}
		t.Rules[name] = rule
	}
	return nil
}

func (t ToolGuidanceConfig) MarshalJSON() ([]byte, error) {
	raw := make(map[string]any, len(t.Rules)+1)
	raw["guidance"] = t.Guidance
	for name, rule := range t.Rules {
		raw[name] = rule
	}
	return json.Marshal(raw)
}

// OrderedToolSelectors applies the same precedence as permissions: broad
// groups first, exact tool names last.
func OrderedToolSelectors[T any](tool string, rules map[string]T) []string {
	candidates := []string{"*"}
	if len(tool) > 3 && tool[:3] == "fs_" {
		candidates = append(candidates, "fs_*")
		switch tool {
		case "fs_read", "fs_list", "fs_glob", "fs_grep":
			candidates = append(candidates, "fs_ro")
		default:
			candidates = append(candidates, "fs_rw")
		}
	}
	candidates = append(candidates, tool)
	ordered := make([]string, 0, len(candidates))
	for _, selector := range candidates {
		if _, ok := rules[selector]; ok {
			ordered = append(ordered, selector)
		}
	}
	return ordered
}

func validateUnit(name string, unit UnitLimits) error {
	for field, value := range map[string]*int{
		"maxOutputTokens": unit.MaxOutputTokens,
		"maxBatchSize":    unit.MaxBatchSize,
		"maxToolCalls":    unit.MaxToolCalls,
	} {
		if value != nil && *value < -1 {
			return fmt.Errorf("%s.%s must be -1 or greater", name, field)
		}
	}
	return nil
}

func ValidateLimits(l Limits) error {
	fields := []struct {
		name string
		unit UnitLimits
	}{
		{"session.limits", l.Session.Limits.UnitLimits},
		{"session.turn", l.Session.Turn.UnitLimits},
		{"session.event", l.Session.Event},
		{"tools.limits", l.Tools.Limits},
	}
	selectors := make([]string, 0, len(l.Tools.Rules))
	for selector := range l.Tools.Rules {
		selectors = append(selectors, selector)
		if !ValidToolSelector(selector) {
			return fmt.Errorf("invalid tool limit selector %q", selector)
		}
	}
	sort.Strings(selectors)
	for _, selector := range selectors {
		if err := validateUnit("tools."+selector, l.Tools.Rules[selector].Limits); err != nil {
			return err
		}
	}
	for _, field := range fields {
		if err := validateUnit(field.name, field.unit); err != nil {
			return err
		}
	}
	for name, value := range map[string]*int{
		"session.limits.maxTurns": l.Session.Limits.MaxTurns,
		"session.limits.maxSteps": l.Session.Limits.MaxSteps,
		"session.turn.maxSteps":   l.Session.Turn.MaxSteps,
	} {
		if value != nil && *value < -1 {
			return fmt.Errorf("%s must be -1 or greater", name)
		}
	}
	return nil
}

func ValidateGuidance(g Guidance) error {
	for selector := range g.Tools.Rules {
		if !ValidToolSelector(selector) {
			return fmt.Errorf("invalid tool guidance selector %q", selector)
		}
	}
	return nil
}

func ValidToolSelector(selector string) bool {
	switch selector {
	case "*", "fs_*", "fs_ro", "fs_rw", "exec",
		"fs_read", "fs_list", "fs_glob", "fs_grep", "fs_write", "fs_edit", "fs_del":
		return true
	default:
		return false
	}
}
