package permissions

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/verdverm/veg/pkg/agent/config"
)

var filesystemTools = map[string]bool{
	"fs_read": true, "fs_list": true, "fs_glob": true, "fs_grep": true,
	"fs_write": true, "fs_edit": true, "fs_del": true,
}

type compiledRule struct {
	config.PermissionRule
	effect config.PermissionEffect
	regex  *regexp.Regexp
}

type Policy struct {
	rules      []compiledRule
	configured bool
	features   config.ShellFeatures
}

type Decision struct {
	Allowed  bool
	Filter   bool
	Tool     string
	Resource string
	Rule     config.PermissionRule
}

func Compile(project config.Permissions, agent *config.Permissions) (*Policy, error) {
	ruleset := project
	if agent != nil {
		ruleset = *agent
	}
	var selectors []string
	for selector := range ruleset {
		selectors = append(selectors, selector)
	}
	slices.Sort(selectors)

	var rules []config.PermissionRule
	for _, selector := range selectors {
		for _, pattern := range ruleset[selector].Patterns {
			rules = append(rules, config.PermissionRule{Tool: selector, PermissionPattern: pattern})
		}
	}
	p := &Policy{configured: len(ruleset) > 0, rules: make([]compiledRule, len(rules)), features: ruleset["exec"].ExecFeatures}
	for i, rule := range rules {
		if rule.Tool != "exec" && rule.Tool != "fs_*" && rule.Tool != "*" && !filesystemTools[rule.Tool] {
			return nil, fmt.Errorf("permission rule %d: invalid tool selector %q", i, rule.Tool)
		}
		effect := rule.Effect
		if effect == config.PermissionDeny {
			effect = config.PermissionDenyStrict
		}
		if effect != config.PermissionAllow && effect != config.PermissionDenyStrict && effect != config.PermissionDenyFilter {
			return nil, fmt.Errorf("permission rule %d: invalid effect %q", i, rule.Effect)
		}
		cr := compiledRule{PermissionRule: rule, effect: effect}
		if rule.Tool == "exec" || rule.Tool == "*" {
			re, err := regexp.Compile(rule.Pattern)
			if err != nil && rule.Tool == "exec" {
				return nil, fmt.Errorf("permission rule %d: invalid exec regexp: %w", i, err)
			}
			cr.regex = re
		}
		if rule.Tool != "exec" && !doublestar.ValidatePattern(rule.Pattern) {
			if rule.Tool != "*" || cr.regex == nil {
				return nil, fmt.Errorf("permission rule %d: invalid filesystem glob %q", i, rule.Pattern)
			}
		}
		if rule.Tool == "*" && cr.regex == nil && !doublestar.ValidatePattern(rule.Pattern) {
			return nil, fmt.Errorf("permission rule %d: invalid pattern", i)
		}
		p.rules[i] = cr
	}
	return p, nil
}

func NormalizePath(resource string) (string, error) {
	if resource == "" || strings.ContainsRune(resource, '\x00') {
		return "", fmt.Errorf("empty or malformed path")
	}
	return path.Clean(strings.ReplaceAll(resource, "\\", "/")), nil
}

func filesystemSpecificity(pattern string) int {
	components := strings.Split(pattern, "/")
	specificity := 0
	for _, component := range components {
		if component != "**" {
			specificity++
		}
	}
	return specificity
}

func (p *Policy) Authorize(toolName, resource string) Decision {
	d := Decision{Allowed: true, Tool: toolName, Resource: resource}
	if p == nil || !p.configured || (toolName != "exec" && !filesystemTools[toolName]) {
		return d
	}
	if toolName == "exec" {
		commands, err := execCommands(resource, p.features)
		if err != nil {
			d.Allowed = false
			d.Rule = config.PermissionRule{Pattern: "<invalid shell script>", Effect: config.PermissionDenyStrict}
			return d
		}
		for _, command := range commands {
			d = p.authorizeExec(command)
			if !d.Allowed {
				d.Resource = resource
				return d
			}
		}
		d.Resource = resource
		return d
	}
	normalized, err := NormalizePath(resource)
	if err != nil {
		d.Allowed = false
		d.Rule = config.PermissionRule{Pattern: "<malformed resource>", Effect: config.PermissionDenyStrict}
		return d
	}
	d.Resource = normalized
	var matchedRule *compiledRule
	matchedSpecificity := -1
	for i := range p.rules {
		rule := &p.rules[i]
		if rule.Tool != "*" && rule.Tool != toolName && !(rule.Tool == "fs_*" && filesystemTools[toolName]) {
			continue
		}
		matched := false
		if doublestar.ValidatePattern(rule.Pattern) {
			matched, _ = doublestar.Match(rule.Pattern, d.Resource)
		}
		if matched {
			specificity := filesystemSpecificity(rule.Pattern)
			if specificity < matchedSpecificity {
				continue
			}
			if specificity > matchedSpecificity {
				matchedRule = nil
				matchedSpecificity = specificity
			}
			if rule.effect == config.PermissionDenyStrict {
				matchedRule = rule
				continue
			}
			if matchedRule == nil || matchedRule.effect != config.PermissionDenyStrict {
				matchedRule = rule
			}
		}
	}
	if matchedRule != nil {
		d.Allowed = matchedRule.effect == config.PermissionAllow
		d.Filter = matchedRule.effect == config.PermissionDenyFilter
		d.Rule = matchedRule.PermissionRule
		return d
	}
	d.Allowed = false
	d.Rule = config.PermissionRule{Pattern: "<unmatched>", Effect: config.PermissionDenyStrict}
	return d
}

func (p *Policy) authorizeExec(command string) Decision {
	d := Decision{Tool: "exec", Resource: command}
	var matchedRule *compiledRule
	for i := range p.rules {
		rule := &p.rules[i]
		if rule.Tool != "*" && rule.Tool != "exec" {
			continue
		}
		if rule.regex != nil && rule.regex.MatchString(command) {
			if rule.effect == config.PermissionDenyStrict {
				d.Rule = rule.PermissionRule
				return d
			}
			matchedRule = rule
		}
	}
	if matchedRule != nil {
		d.Allowed = matchedRule.effect == config.PermissionAllow
		d.Filter = matchedRule.effect == config.PermissionDenyFilter
		d.Rule = matchedRule.PermissionRule
		return d
	}
	d.Rule = config.PermissionRule{Pattern: "<unmatched>", Effect: config.PermissionDenyStrict}
	return d
}
func Denial(d Decision, detail string) map[string]any {
	msg := fmt.Sprintf("permission denied: %s resource %q matched %s rule %q", d.Tool, d.Resource, d.Rule.Effect, d.Rule.Pattern)
	if detail != "" {
		msg += "; " + detail
	}
	msg += "; choose an allowed resource or ask the user to change the policy"
	return map[string]any{"status": "error", "error": msg, "permission": "denied", "tool": d.Tool, "resource": d.Resource}
}

func (p *Policy) GuardToolCall(toolName string, args map[string]any) map[string]any {
	if p == nil || !p.configured || (toolName != "exec" && !filesystemTools[toolName]) {
		return nil
	}
	raw, ok := args["requests"]
	requests, sliceOK := raw.([]any)
	if !ok || !sliceOK {
		return malformed(toolName, "requests")
	}
	field := "path"
	if toolName == "exec" {
		field = "script"
	} else if toolName == "fs_glob" {
		field = "glob"
	}
	kept := make([]any, 0, len(requests))
	denied := make([]map[string]any, 0)
	for i, item := range requests {
		req, ok := item.(map[string]any)
		if !ok {
			return malformed(toolName, fmt.Sprintf("requests[%d]", i))
		}
		value, ok := req[field].(string)
		if !ok {
			return malformed(toolName, fmt.Sprintf("requests[%d].%s", i, field))
		}
		d := p.Authorize(toolName, value)
		if !d.Allowed && !d.Filter {
			for _, item := range kept {
				delete(item.(map[string]any), "permissionOriginalIndex")
			}
			return Denial(d, "the entire batch was rejected before execution")
		}
		if !d.Allowed {
			req["permission"], req["status"], req["index"] = "denied", "error", i
			req["error"] = Denial(d, "this request was filtered before execution")["error"]
			denied = append(denied, req)
			continue
		}
		kept = append(kept, item)
		req["permissionOriginalIndex"] = i
	}
	if len(denied) == 0 {
		return nil
	}
	if len(kept) == 0 {
		return map[string]any{"results": denied, "status": "filtered", "permission": "filtered", "deniedCount": len(denied), "allowedCount": 0}
	}
	first := kept[0].(map[string]any)
	first["permissionDeniedRequests"], first["permissionAllowedCount"], first["permissionDeniedCount"] = denied, len(kept), len(denied)
	args["requests"] = kept
	return nil
}

func (p *Policy) MergeFilteredResults(toolName string, args, result map[string]any) {
	requests, ok := args["requests"].([]any)
	if !ok || len(requests) == 0 {
		return
	}
	first, ok := requests[0].(map[string]any)
	if !ok {
		return
	}
	denied, ok := first["permissionDeniedRequests"].([]map[string]any)
	if !ok {
		return
	}
	items, _ := result["results"].([]any)
	for i, item := range items {
		m, ok := item.(map[string]any)
		if !ok || i >= len(requests) {
			continue
		}
		req := requests[i].(map[string]any)
		if original, ok := req["permissionOriginalIndex"]; ok {
			m["index"] = original
		}
	}
	for _, d := range denied {
		items = append(items, d)
	}
	result["results"], result["permission"] = items, "filtered"
	result["deniedCount"], result["allowedCount"] = len(denied), len(items)-len(denied)
}

func malformed(tool, resource string) map[string]any {
	return Denial(Decision{Tool: tool, Resource: resource, Rule: config.PermissionRule{Pattern: "<malformed arguments>", Effect: config.PermissionDenyStrict}}, "malformed batch arguments")
}

func (p *Policy) FilterPaths(toolName string, paths []string) (allowed []string, denied []Decision, strict *Decision) {
	for _, resource := range paths {
		d := p.Authorize(toolName, resource)
		if d.Allowed {
			allowed = append(allowed, resource)
			continue
		}
		denied = append(denied, d)
		if !d.Filter {
			copy := d
			return nil, denied, &copy
		}
	}
	return allowed, denied, nil
}

func (p *Policy) HasFilterRules() bool {
	if p == nil {
		return false
	}
	for _, rule := range p.rules {
		if rule.effect == config.PermissionDenyFilter {
			return true
		}
	}
	return false
}

func (p *Policy) AuthorizeExecPaths(paths []string) (denied []Decision, strict bool) {
	for _, resource := range paths {
		for _, toolName := range []string{"fs_write", "fs_edit", "fs_del"} {
			d := p.Authorize(toolName, resource)
			if d.Allowed {
				continue
			}
			d.Tool = "exec"
			denied = append(denied, d)
			if !d.Filter {
				strict = true
			}
			break
		}
	}
	return denied, strict
}
