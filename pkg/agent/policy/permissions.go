package policy

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/consts"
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

// compiledRule is one pattern within a permission selector.
type compiledRule struct {
	config.PermissionRule
	effect config.PermissionEffect
	regex  *regexp.Regexp
}

// permissionSelector holds the patterns configured for one tool selector. A
// selector with no patterns is not configured: its tool is unrestricted,
// regardless of what other selectors say. Features belong to exec alone and
// never arm a pattern policy on their own.
type permissionSelector struct {
	name  string
	rules []compiledRule
}

func (s *permissionSelector) matches(toolName string) bool {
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

type compiledPermissions struct {
	selectors map[string]*permissionSelector
	features  config.ExecFeatures
	// enforceFS gates post-exec checks against write, edit, and delete permissions.
	enforceFS bool
}

// governed reports whether any selector has patterns covering this tool. An
// ungoverned tool is allowed outright, so unrelated selectors cannot deny it.
func (p *compiledPermissions) governed(toolName string) bool {
	for _, sel := range p.selectors {
		if sel.matches(toolName) {
			return true
		}
	}
	return false
}

// apply records the rule that produced the verdict and names the selector and
// pattern that decided it.
func (v *Verdict) apply(rule compiledRule) {
	switch rule.effect {
	case config.PermissionAllow:
		v.Kind = Allow
	case config.PermissionDenyFilter:
		v.Kind = Filter
	default:
		v.Kind = Deny
	}
	v.Rule = rule.PermissionRule
	v.Rule.Effect = rule.effect
	v.Detail = fmt.Sprintf("matched selector %q rule %q", rule.Tool, rule.Pattern)
}

// denyDefault closes a resource that no configured pattern matched, naming
// every pattern that was consulted.
func (v *Verdict) denyDefault(patterns []string) {
	v.Kind = Deny
	v.Rule = config.PermissionRule{Pattern: "<unmatched>", Effect: config.PermissionDenyStrict}
	if len(patterns) == 0 {
		v.Detail = "no configured pattern matched the resource"
		return
	}
	v.Detail = "no configured pattern matched the resource; patterns considered: " + strings.Join(patterns, ", ")
}

func compilePermissions(ruleset config.Permissions) (compiledPermissions, error) {
	var names []string
	for name := range ruleset {
		names = append(names, name)
	}
	slices.Sort(names)

	enforce := true
	if v := ruleset["exec"].EnforceFS; v != nil {
		enforce = *v
	}
	p := compiledPermissions{
		selectors: make(map[string]*permissionSelector, len(names)),
		features:  ruleset["exec"].Features,
		enforceFS: enforce,
	}
	for i, name := range names {
		if name != "exec" && name != "fs_*" && name != "fs_ro" && name != "fs_rw" && name != "*" && !filesystemTools[name] {
			return compiledPermissions{}, fmt.Errorf("permission rule %d: invalid tool selector %q", i, name)
		}
		sel := &permissionSelector{name: name}
		for j, pattern := range ruleset[name].Patterns {
			rule := config.PermissionRule{Tool: name, PermissionPattern: pattern}
			effect := rule.Effect
			if effect == config.PermissionDeny {
				effect = config.PermissionDenyStrict
			}
			if effect != config.PermissionAllow && effect != config.PermissionDenyStrict && effect != config.PermissionDenyFilter {
				return compiledPermissions{}, fmt.Errorf("permission rule %d: invalid effect %q", j, rule.Effect)
			}
			cr := compiledRule{PermissionRule: rule, effect: effect}
			if name == "exec" || name == "*" {
				re, err := regexp.Compile(rule.Pattern)
				if err != nil && name == "exec" {
					return compiledPermissions{}, fmt.Errorf("permission rule %d: invalid exec regexp: %w", j, err)
				}
				cr.regex = re
			}
			if name != "exec" && !doublestar.ValidatePattern(rule.Pattern) {
				if name != "*" || cr.regex == nil {
					return compiledPermissions{}, fmt.Errorf("permission rule %d: invalid filesystem glob %q", j, rule.Pattern)
				}
			}
			if name == "*" && cr.regex == nil && !doublestar.ValidatePattern(rule.Pattern) {
				return compiledPermissions{}, fmt.Errorf("permission rule %d: invalid pattern", j)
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
		if component != "" && component != "**" {
			specificity++
		}
	}
	return specificity
}

// Authorize decides a single resource for a tool. Tools with no configured
// patterns are always allowed: configuring one selector never restricts
// another tool or its unrelated settings.
func (p *Policy) Authorize(toolName, resource string) Verdict {
	v := permissionVerdict(toolName, resource)
	if len(p.permissions.selectors) == 0 || !filesystemTool(toolName) && toolName != "exec" {
		return v
	}
	// Feature checks apply whether or not exec has patterns: they constrain
	// which shell constructs may appear at all.
	if toolName == "exec" {
		commands, err := execCommands(resource, p.permissions.features)
		if err != nil {
			v.Kind = Deny
			v.Rule = config.PermissionRule{Pattern: "<invalid shell script>", Effect: config.PermissionDenyStrict}
			v.Detail = err.Error()
			return v
		}
		if !p.permissions.governed(toolName) {
			v.Detail = "exec has no configured patterns"
			return v
		}
		for _, command := range commands {
			v = p.authorizeExec(command)
			if v.Kind != Allow {
				v.Tool = toolName
				v.Resource = resource
				if len(commands) > 1 {
					v.Detail = fmt.Sprintf("command %q in script: %s", command, v.Detail)
				}
				return v
			}
		}
		v.Resource = resource
		return v
	}
	if !p.permissions.governed(toolName) {
		v.Detail = toolName + " has no configured patterns"
		return v
	}
	normalized, err := NormalizePath(resource)
	if err != nil {
		v.Kind = Deny
		v.Rule = config.PermissionRule{Pattern: "<malformed resource>", Effect: config.PermissionDenyStrict}
		v.Detail = fmt.Sprintf("%s: %s", toolName, err)
		return v
	}
	v.Resource = normalized
	var matchedRule *compiledRule
	matchedSpecificity := -1
	for _, sel := range p.selectorsFor(toolName) {
		for i := range sel.rules {
			rule := &sel.rules[i]
			matched := false
			if doublestar.ValidatePattern(rule.Pattern) {
				matched = matchFilesystemPattern(rule.Pattern, v.Resource)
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
		v.apply(*matchedRule)
		return v
	}
	v.denyDefault(selectorPatterns(p.selectorsFor(toolName)))
	return v
}

// selectorsFor returns applicable selectors from least to most specific. Later
// rules therefore override earlier rules at the same filesystem specificity.
func (p *Policy) selectorsFor(toolName string) []*permissionSelector {
	names := []string{"*", "fs_*", "fs_ro", "fs_rw", toolName}
	selectors := make([]*permissionSelector, 0, len(names))
	for _, name := range names {
		if sel := p.permissions.selectors[name]; sel.matches(toolName) {
			selectors = append(selectors, sel)
		}
	}
	return selectors
}

// authorizeExec matches one command against exec and wildcard selectors.
func (p *Policy) authorizeExec(command string) Verdict {
	v := permissionVerdict("exec", command)
	var matchedRule *compiledRule
	for _, sel := range p.selectorsFor("exec") {
		for i := range sel.rules {
			rule := &sel.rules[i]
			if rule.regex != nil && rule.regex.MatchString(command) {
				if rule.effect == config.PermissionDenyStrict {
					v.Kind = Deny
					v.Rule = rule.PermissionRule
					v.Rule.Effect = rule.effect
					v.Detail = fmt.Sprintf("matched selector %q rule %q", rule.Tool, rule.Pattern)
					return v
				}
				matchedRule = rule
			}
		}
	}
	if matchedRule != nil {
		v.apply(*matchedRule)
		return v
	}
	v.denyDefault(selectorPatterns(p.selectorsFor("exec")))
	return v
}

func filesystemTool(toolName string) bool { return filesystemTools[toolName] }

// DefaultAgentWorkdir is the container working directory relative filesystem
// paths are resolved against for policy matching.
const DefaultAgentWorkdir = "/work"

// matchFilesystemPattern matches a filesystem glob against a path, treating
// paths inside DefaultAgentWorkdir and their workdir-relative forms as
// equivalent. Relative globs (e.g. "**" or "docs/**") match relative to the
// workdir; absolute globs (e.g. "/work/**") match the absolute path.
func matchFilesystemPattern(pattern, resource string) bool {
	if ok, _ := doublestar.Match(pattern, resource); ok {
		return true
	}
	clean := path.Clean(strings.ReplaceAll(resource, "\\", "/"))
	if strings.HasPrefix(pattern, "/") {
		if strings.HasPrefix(clean, "/") {
			ok, _ := doublestar.Match(pattern, clean)
			return ok
		}
		abs := path.Join(DefaultAgentWorkdir, clean)
		ok, _ := doublestar.Match(pattern, abs)
		return ok
	}
	// Relative pattern: if resource is inside DefaultAgentWorkdir, also try
	// its workdir-relative path so "**" and "docs/**" match "/work/docs/a.md".
	if strings.HasPrefix(clean, DefaultAgentWorkdir+"/") {
		rel := strings.TrimPrefix(clean, DefaultAgentWorkdir+"/")
		ok, _ := doublestar.Match(pattern, rel)
		return ok
	}
	return false
}

// selectorPatterns lists the patterns consulted for a tool, in selector order.
func selectorPatterns(selectors []*permissionSelector) []string {
	var out []string
	for _, sel := range selectors {
		for _, rule := range sel.rules {
			out = append(out, fmt.Sprintf("%s:%s", sel.name, rule.Pattern))
		}
	}
	return out
}

func (p *Policy) EnforceFSPermissions() bool {
	return p.permissions.enforceFS
}

// DenialMessage formats the model-facing text for a refused resource. The
// verdict's own reason and the caller's context are both included.
func DenialMessage(v Verdict, detail string) string {
	var msg string
	if v.Rule.Pattern == "<unmatched>" {
		msg = fmt.Sprintf("permission denied: %s resource %q matched no configured pattern", v.Tool, v.Resource)
	} else if strings.HasPrefix(v.Rule.Pattern, "<") && strings.HasSuffix(v.Rule.Pattern, ">") {
		msg = fmt.Sprintf("permission denied: %s resource %q refused by policy (%s)", v.Tool, v.Resource, v.Rule.Pattern)
	} else {
		msg = fmt.Sprintf("permission denied: %s resource %q matched %s rule %q", v.Tool, v.Resource, v.Rule.Effect, v.Rule.Pattern)
	}
	for _, reason := range []string{v.Detail, detail} {
		if reason != "" && !strings.Contains(msg, reason) {
			msg += "; " + reason
		}
	}
	if s := v.Trace.Summary(); s != "" && !strings.Contains(msg, s) {
		msg += "; trace: " + s
	}
	if !strings.HasPrefix(v.Rule.Pattern, "<") {
		msg += "; choose an allowed resource or ask the user to change the policy"
	}
	return msg
}

// FilterPaths partitions paths into allowed and denied by permission rules.
func (p *Policy) FilterPaths(toolName string, paths []string) (allowed []string, denied []Verdict, strict *Verdict) {
	for _, resource := range paths {
		v := p.Authorize(toolName, resource)
		switch v.Kind {
		case Allow:
			allowed = append(allowed, resource)
		case Filter:
			denied = append(denied, v)
		default:
			denied = append(denied, v)
			return nil, denied, &v
		}
	}
	return allowed, denied, nil
}

func (p *Policy) HasFilterRules() bool {
	for _, sel := range p.permissions.selectors {
		for _, rule := range sel.rules {
			if rule.effect == config.PermissionDenyFilter {
				return true
			}
		}
	}
	return false
}

func (p *Policy) AuthorizeExecPaths(paths []string) (denied []Verdict, strict bool) {
	if !p.EnforceFSPermissions() {
		return nil, false
	}
	for _, resource := range paths {
		for _, toolName := range []string{"fs_write", "fs_edit", "fs_del"} {
			v := p.Authorize(toolName, resource)
			if v.Kind == Allow {
				continue
			}
			v.Tool = "exec"
			v.Detail = fmt.Sprintf("filesystem change refused by %s: %s", toolName, v.Detail)
			denied = append(denied, v)
			if v.Kind != Filter {
				strict = true
			}
			break
		}
	}
	return denied, strict
}

// --- batch plans: pure checks, applied by the caller ------------------------

// DeniedRequest is one batch element refused by a deny-filter rule.
type DeniedRequest struct {
	Index   int
	Verdict Verdict
}

// BatchPlan is the pure answer to "what may run from this batch": kept
// elements by original index, filtered-out elements, or a whole-batch refusal.
// The caller applies it where the effect belongs.
type BatchPlan struct {
	Kept      []int
	Denied    []DeniedRequest
	Strict    *Verdict
	Detail    string
	Malformed string // bad argument location, if any
}

// NeedsApply reports whether the plan changes anything about the batch.
func (b *BatchPlan) NeedsApply() bool {
	return b != nil && (len(b.Denied) > 0 || b.Strict != nil || b.Malformed != "")
}

// WholeBatchDenied reports whether the entire batch was refused.
func (b *BatchPlan) WholeBatchDenied() bool {
	return b != nil && (b.Strict != nil || b.Malformed != "")
}

func (b *BatchPlan) verdict(toolName string) Verdict {
	if b.Malformed != "" {
		v := permissionVerdict(toolName, b.Malformed)
		v.Kind = Deny
		v.Scope = "permission"
		v.Rule = config.PermissionRule{Pattern: "<malformed arguments>", Effect: config.PermissionDenyStrict}
		v.Detail = fmt.Sprintf("%s: expected a batch request object with a string value (malformed batch arguments)", b.Malformed)
		v.Notice = DenialMessage(v, "")
		return v
	}
	v := *b.Strict
	v.Tool = toolName
	v.Kind = Deny
	v.Scope = "permission"
	v.Notice = DenialMessage(v, b.Detail)
	return v
}

// planBatch validates the batch arguments of a tool call and computes the
// permission plan for every element, without mutating the arguments.
func (p *Policy) planBatch(toolName string, args map[string]any) (Verdict, *BatchPlan) {
	if len(p.permissions.selectors) == 0 || (!p.permissions.governed(toolName) && toolName != "exec") {
		return allowVerdict(), nil
	}
	raw, ok := args["requests"]
	requests, sliceOK := raw.([]any)
	if !ok || !sliceOK {
		plan := &BatchPlan{Malformed: "requests"}
		return plan.verdict(toolName), plan
	}
	field := "path"
	if toolName == "exec" {
		field = "script"
	} else if toolName == "fs_glob" {
		field = "glob"
	}
	plan := &BatchPlan{Kept: make([]int, 0, len(requests))}
	for i, item := range requests {
		req, ok := item.(map[string]any)
		if !ok {
			plan.Malformed = fmt.Sprintf("requests[%d]", i)
			return plan.verdict(toolName), plan
		}
		value, ok := req[field].(string)
		if !ok {
			plan.Malformed = fmt.Sprintf("requests[%d].%s", i, field)
			return plan.verdict(toolName), plan
		}
		v := p.Authorize(toolName, value)
		switch v.Kind {
		case Allow:
			plan.Kept = append(plan.Kept, i)
		case Filter:
			plan.Denied = append(plan.Denied, DeniedRequest{Index: i, Verdict: v})
		default:
			plan.Strict = &v
			plan.Detail = "the entire batch was rejected before execution"
			return plan.verdict(toolName), plan
		}
	}
	return allowVerdict(), plan
}

// ApplyBatchPlan mutates args and result to reflect a filtered batch: allowed
// requests remain in args with their original indices recorded, and denied
// requests are merged back into the result in original order.
func ApplyBatchPlan(toolName string, args, result map[string]any, plan *BatchPlan) {
	if plan == nil || len(plan.Denied) == 0 {
		return
	}
	requests, ok := args["requests"].([]any)
	if !ok {
		return
	}
	kept := make([]any, 0, len(plan.Kept))
	for _, original := range plan.Kept {
		if original < len(requests) {
			kept = append(kept, requests[original])
		}
	}
	deniedMaps := make([]map[string]any, 0, len(plan.Denied))
	for _, denied := range plan.Denied {
		if denied.Index >= len(requests) {
			continue
		}
		req, ok := requests[denied.Index].(map[string]any)
		if !ok {
			continue
		}
		req["permission"], req["status"], req["index"] = consts.StatusDenied, consts.StatusDenied, denied.Index
		req["error"] = DenialMessage(denied.Verdict, "this request was filtered before execution")
		deniedMaps = append(deniedMaps, req)
	}
	if len(kept) == 0 {
		if result != nil {
			result["results"] = toAnySlice(deniedMaps)
			result["status"], result["permission"] = "filtered", "filtered"
			result["deniedCount"], result["allowedCount"] = len(deniedMaps), 0
		}
		delete(args, "requests")
		return
	}
	for i, item := range kept {
		if req, ok := item.(map[string]any); ok {
			req["permissionOriginalIndex"] = plan.Kept[i]
			if i == 0 {
				req["permissionDeniedRequests"] = deniedMaps
				req["permissionAllowedCount"], req["permissionDeniedCount"] = len(kept), len(deniedMaps)
			}
		}
	}
	args["requests"] = kept
}

func toAnySlice(items []map[string]any) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

// MergeFilteredResults merges filtered-out batch elements back into the result
// map, restoring original indices and sorting.
//
// The denied requests travel in the args map, so they arrive in whatever shape
// the args round-tripped to: the original []map[string]any, or []any of maps
// after a JSON re-encode. Index numbers decode to float64 the same way.
func (p *Policy) MergeFilteredResults(toolName string, args, result map[string]any) {
	requests, ok := args["requests"].([]any)
	if !ok || len(requests) == 0 || result == nil {
		return
	}
	first, ok := requests[0].(map[string]any)
	if !ok {
		return
	}
	denied := deniedRequests(first["permissionDeniedRequests"])
	if len(denied) == 0 {
		return
	}
	items, _ := result["results"].([]any)
	for i, item := range items {
		m, ok := item.(map[string]any)
		if !ok || i >= len(requests) {
			continue
		}
		req, ok := requests[i].(map[string]any)
		if !ok {
			continue
		}
		if original, ok := req["permissionOriginalIndex"]; ok {
			if index, ok := asInt(original); ok {
				m["index"] = index
			}
		}
	}
	items = append(items, denied...)
	for i := len(items) - 1; i >= 0; i-- {
		m, ok := items[i].(map[string]any)
		if !ok {
			continue
		}
		index, ok := asInt(m["index"])
		if !ok {
			continue
		}
		for j := i; j > 0; j-- {
			previous, ok := items[j-1].(map[string]any)
			if !ok {
				continue
			}
			previousIndex, ok := asInt(previous["index"])
			if !ok || previousIndex <= index {
				break
			}
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
	result["results"], result["permission"] = items, "filtered"
	result["deniedCount"], result["allowedCount"] = len(denied), len(requests)
}

// deniedRequests normalizes the stashed denied-request list, whether it is the
// original []map[string]any or the []any a JSON round-trip produces.
func deniedRequests(value any) []any {
	switch set := value.(type) {
	case []map[string]any:
		out := make([]any, len(set))
		for i, item := range set {
			out[i] = item
		}
		return out
	case []any:
		return set
	default:
		return nil
	}
}

// asInt reads an index that may have come back as float64 after a JSON
// round-trip.
func asInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}
