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

var (
	filesystemTools = map[string]bool{
		"fs_read": true, "fs_list": true, "fs_glob": true, "fs_grep": true,
		"fs_write": true, "fs_edit": true, "fs_del": true,
	}
	filesystemReadTools = map[string]bool{
		"fs_read": true, "fs_list": true, "fs_glob": true, "fs_grep": true,
	}
	filesystemWriteTools = map[string]bool{
		"fs_write": true, "fs_edit": true, "fs_del": true,
	}
)

// compiledRule is one pattern within a selector.
type compiledRule struct {
	config.PermissionRule
	effect config.PermissionEffect
	regex  *regexp.Regexp
}

// selector holds the patterns configured for one tool selector. A selector
// with no patterns is not configured: its tool is unrestricted, regardless of
// what other selectors say. features belong to exec alone and never arm a
// pattern policy on their own.
type selector struct {
	name  string
	rules []compiledRule
}

func (s *selector) matches(toolName string) bool {
	if s == nil || len(s.rules) == 0 {
		return false
	}
	switch s.name {
	case "*":
		return true
	case "exec":
		return toolName == "exec"
	case "fs_*":
		return filesystemTools[toolName]
	case "fs_ro":
		return filesystemReadTools[toolName]
	case "fs_rw":
		return filesystemWriteTools[toolName]
	default:
		return s.name == toolName
	}
}

// governed reports whether any selector has patterns covering this tool. An
// ungoverned tool is allowed outright, so unrelated selectors cannot deny it.
func (p *Policy) governed(toolName string) bool {
	for _, sel := range p.selectors {
		if sel.matches(toolName) {
			return true
		}
	}
	return false
}

type Policy struct {
	selectors map[string]*selector
	features  config.ExecFeatures
	// enforceFS gates post-exec checks against write, edit, and delete permissions.
	enforceFS bool
}

// apply records decision d from the rule that produced it.
func (d *Decision) apply(rule compiledRule) {
	d.Allowed = rule.effect == config.PermissionAllow
	d.Filter = rule.effect == config.PermissionDenyFilter
	d.Rule = rule.PermissionRule
}

// denyDefault closes a resource that no configured pattern matched.
func (d *Decision) denyDefault() {
	d.Allowed = false
	d.Rule = config.PermissionRule{Pattern: "<unmatched>", Effect: config.PermissionDenyStrict}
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
	var names []string
	for name := range ruleset {
		names = append(names, name)
	}
	slices.Sort(names)

	enforce := true
	if v := ruleset["exec"].EnforceFS; v != nil {
		enforce = *v
	}
	p := &Policy{selectors: make(map[string]*selector, len(names)), features: ruleset["exec"].Features, enforceFS: enforce}
	for i, name := range names {
		if name != "exec" && name != "fs_*" && name != "fs_ro" && name != "fs_rw" && name != "*" && !filesystemTools[name] {
			return nil, fmt.Errorf("permission rule %d: invalid tool selector %q", i, name)
		}
		sel := &selector{name: name}
		for j, pattern := range ruleset[name].Patterns {
			rule := config.PermissionRule{Tool: name, PermissionPattern: pattern}
			effect := rule.Effect
			if effect == config.PermissionDeny {
				effect = config.PermissionDenyStrict
			}
			if effect != config.PermissionAllow && effect != config.PermissionDenyStrict && effect != config.PermissionDenyFilter {
				return nil, fmt.Errorf("permission rule %d: invalid effect %q", j, rule.Effect)
			}
			cr := compiledRule{PermissionRule: rule, effect: effect}
			if name == "exec" || name == "*" {
				re, err := regexp.Compile(rule.Pattern)
				if err != nil && name == "exec" {
					return nil, fmt.Errorf("permission rule %d: invalid exec regexp: %w", j, err)
				}
				cr.regex = re
			}
			if name != "exec" && !doublestar.ValidatePattern(rule.Pattern) {
				if name != "*" || cr.regex == nil {
					return nil, fmt.Errorf("permission rule %d: invalid filesystem glob %q", j, rule.Pattern)
				}
			}
			if name == "*" && cr.regex == nil && !doublestar.ValidatePattern(rule.Pattern) {
				return nil, fmt.Errorf("permission rule %d: invalid pattern", j)
			}
			sel.rules = append(sel.rules, cr)
		}
		p.selectors[name] = sel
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

// Authorize decides a single resource for a tool. Tools with no configured
// patterns are always allowed: configuring one selector never restricts
// another tool or its unrelated settings.
func (p *Policy) Authorize(toolName, resource string) Decision {
	d := Decision{Allowed: true, Tool: toolName, Resource: resource}
	if p == nil || len(p.selectors) == 0 || !filesystemTool(toolName) && toolName != "exec" {
		return d
	}
	// Feature checks apply whether or not exec has patterns: they constrain
	// which shell constructs may appear at all.
	if toolName == "exec" {
		commands, err := execCommands(resource, p.features)
		if err != nil {
			d.Allowed = false
			d.Rule = config.PermissionRule{Pattern: "<invalid shell script>", Effect: config.PermissionDenyStrict}
			return d
		}
		if !p.governed(toolName) {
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
	if !p.governed(toolName) {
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
	for _, sel := range p.selectorsFor(toolName) {
		for i := range sel.rules {
			rule := &sel.rules[i]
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
	}
	if matchedRule != nil {
		d.apply(*matchedRule)
		return d
	}
	d.denyDefault()
	return d
}

// selectorsFor returns applicable selectors from least to most specific. Later
// rules therefore override earlier rules at the same filesystem specificity.
func (p *Policy) selectorsFor(toolName string) []*selector {
	names := []string{"*", "fs_*", "fs_ro", "fs_rw", toolName}
	selectors := make([]*selector, 0, len(names))
	for _, name := range names {
		if sel := p.selectors[name]; sel.matches(toolName) {
			selectors = append(selectors, sel)
		}
	}
	return selectors
}

// authorizeExec matches one command against exec and wildcard selectors.
func (p *Policy) authorizeExec(command string) Decision {
	d := Decision{Tool: "exec", Resource: command, Allowed: true}
	var matchedRule *compiledRule
	for _, sel := range p.selectorsFor("exec") {
		for i := range sel.rules {
			rule := &sel.rules[i]
			if rule.regex != nil && rule.regex.MatchString(command) {
				if rule.effect == config.PermissionDenyStrict {
					d.Allowed = false
					d.Rule = rule.PermissionRule
					return d
				}
				matchedRule = rule
			}
		}
	}
	if matchedRule != nil {
		d.apply(*matchedRule)
		return d
	}
	d.denyDefault()
	return d
}

func filesystemTool(toolName string) bool { return filesystemTools[toolName] }

func (p *Policy) EnforceFSPermissions() bool {
	if p == nil {
		return true
	}
	return p.enforceFS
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
	if p == nil || len(p.selectors) == 0 || (!p.governed(toolName) && toolName != "exec") {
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
	for i := len(items) - 1; i >= 0; i-- {
		m, ok := items[i].(map[string]any)
		if !ok {
			continue
		}
		index, ok := m["index"].(int)
		if !ok {
			continue
		}
		for j := i; j > 0; j-- {
			previous, ok := items[j-1].(map[string]any)
			if !ok {
				continue
			}
			previousIndex, ok := previous["index"].(int)
			if !ok || previousIndex <= index {
				break
			}
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
	result["results"], result["permission"] = items, "filtered"
	result["deniedCount"], result["allowedCount"] = len(denied), len(requests)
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
	for _, sel := range p.selectors {
		for _, rule := range sel.rules {
			if rule.effect == config.PermissionDenyFilter {
				return true
			}
		}
	}
	return false
}

func (p *Policy) AuthorizeExecPaths(paths []string) (denied []Decision, strict bool) {
	if !p.EnforceFSPermissions() {
		return nil, false
	}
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
