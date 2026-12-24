package policy

import (
	"bytes"
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"

	"github.com/verdverm/veg/pkg/agent/config"
)

// NeedsExecEnv reports whether pre-exec script checks benefit from the
// container's current environment variables.
func (p *Policy) NeedsExecEnv() bool {
	return p.permissions.governed("exec")
}

// AuthorizeExec authorizes a shell script using environment pairs
// ("KEY=VALUE") from the container at the moment the script is about to run,
// attaching a DenialTrace describing every stage and what was checked.
func (p *Policy) AuthorizeExec(script string, envPairs []string) Verdict {
	return p.authorizeExecTraced(script, envPairs)
}

func (p *Policy) authorizeExecTraced(script string, envPairs []string) Verdict {
	tr := &DenialTrace{Stage: "feature_gate", EnvVars: len(envPairs), BatchIndex: -1}
	v := p.Authorize("exec", script)
	tr.Decomposed, tr.CommandsChecked = execDecompositionCounts(script, p.permissions.features)
	if !v.Allowed() {
		tr.PatternsChecked = p.countExecPatterns()
		if v.Rule.Pattern == "<invalid shell script>" {
			tr.Stage = "feature_gate"
			tr.Notes = append(tr.Notes, "rejected by shell syntax or feature gate before pattern matching: "+v.Detail)
		} else {
			tr.Stage = "pattern"
			tr.Notes = append(tr.Notes,
				fmt.Sprintf("shell syntax and enabled-feature gate passed (%d decomposed commands, %d total simple commands)", tr.Decomposed, tr.CommandsChecked),
				fmt.Sprintf("command failed pattern check after consulting %d exec regex rules", tr.PatternsChecked),
			)
		}
		v.Trace = tr
		return v
	}
	if !p.permissions.governed("exec") {
		return v
	}
	tr.Stage = "expanded_pattern"
	tr.PatternsChecked = p.countExecPatterns()
	expandedList, assignCount := expandWordsInScript(script, envPairs)
	tr.Assignments = assignCount
	for _, expanded := range expandedList {
		if expanded == "" {
			continue
		}
		tr.ExpandedChecked++
		ev := p.authorizeExec(expanded)
		if !ev.Allowed() {
			ev.Tool = "exec"
			ev.Resource = script
			ev.Detail = fmt.Sprintf("expanded command %q refused after variable expansion", expanded)
			tr.Notes = append(tr.Notes,
				fmt.Sprintf("feature gate passed; %d decomposed commands (%d simple commands total) passed %d pattern rules", tr.Decomposed, tr.CommandsChecked, tr.PatternsChecked),
				fmt.Sprintf("variable expansion produced %d additional command form(s) from %d container env vars and %d script assignments", tr.ExpandedChecked, len(envPairs), assignCount),
				fmt.Sprintf("expanded form %q was refused by %s rule %q", expanded, ev.Rule.Effect, ev.Rule.Pattern),
			)
			ev.Trace = tr
			return ev
		}
	}
	return v
}

func (p *Policy) countExecPatterns() int {
	n := 0
	for _, sel := range p.selectorsFor("exec") {
		n += len(sel.rules)
	}
	return n
}

func execDecompositionCounts(script string, features config.ExecFeatures) (int, int) {
	cmds, err := execCommands(script, features)
	if err != nil {
		return 0, 0
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return len(cmds), len(cmds)
	}
	calls := 0
	syntax.Walk(file, func(n syntax.Node) bool {
		if _, ok := n.(*syntax.CallExpr); ok {
			calls++
		}
		return true
	})
	return len(cmds), calls
}

// expandWordsInScript expands simple-command words against container envPairs
// plus literal assignments (FOO=bar) made earlier in the script. It never
// executes command substitutions or consults the host filesystem. It also
// returns how many literal assignments were tracked.
func expandWordsInScript(script string, envPairs []string) ([]string, int) {
	file, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return nil, 0
	}
	overrides := map[string]string{}
	for _, kv := range envPairs {
		if k, v, ok := strings.Cut(kv, "="); ok {
			overrides[k] = v
		}
	}
	cfg := expand.Config{Env: expand.FuncEnviron(func(name string) string {
		return overrides[name]
	})}
	printer := syntax.NewPrinter()
	printStr := func(node syntax.Node) string {
		var buf bytes.Buffer
		if err := printer.Print(&buf, node); err != nil {
			return ""
		}
		return buf.String()
	}
	var out []string
	assignments := 0
	var visitList func([]*syntax.Stmt)
	var visitCmd func(syntax.Command)
	visitCmd = func(cmd syntax.Command) {
		switch c := cmd.(type) {
		case *syntax.CallExpr:
			if len(c.Args) == 0 {
				break
			}
			hasSubst := false
			syntax.Walk(c, func(n syntax.Node) bool {
				switch n.(type) {
				case *syntax.CmdSubst, *syntax.ProcSubst:
					hasSubst = true
					return false
				}
				return true
			})
			if hasSubst {
				break
			}
			args := make([]string, 0, len(c.Args))
			okAll := true
			for _, w := range c.Args {
				s, err := expand.Literal(&cfg, w)
				if err != nil {
					okAll = false
					break
				}
				args = append(args, s)
			}
			if okAll {
				if joined := strings.Join(args, " "); joined != "" && joined != printStr(c) {
					out = append(out, joined)
				}
			}
		case *syntax.BinaryCmd:
			visitList([]*syntax.Stmt{c.X, c.Y})
		case *syntax.Subshell:
			visitList(c.Stmts)
		case *syntax.Block:
			visitList(c.Stmts)
		case *syntax.IfClause:
			visitList(c.Cond)
			visitList(c.Then)
			if c.Else != nil {
				visitCmd(c.Else)
			}
		case *syntax.WhileClause:
			visitList(c.Cond)
			visitList(c.Do)
		case *syntax.ForClause:
			visitList(c.Do)
		case *syntax.CaseClause:
			for _, item := range c.Items {
				visitList(item.Stmts)
			}
		case *syntax.FuncDecl:
			visitCmd(c.Body.Cmd)
		case *syntax.TimeClause:
			if c.Stmt != nil {
				visitCmd(c.Stmt.Cmd)
			}
		}
	}
	visitList = func(stmts []*syntax.Stmt) {
		for _, st := range stmts {
			visitCmd(st.Cmd)
			if call, ok := st.Cmd.(*syntax.CallExpr); ok && len(call.Args) == 0 {
				for _, a := range call.Assigns {
					if a.Value != nil && a.Name != nil {
						if val, err := expand.Literal(&cfg, a.Value); err == nil {
							overrides[a.Name.Value] = val
							assignments++
						}
					}
				}
			}
		}
	}
	visitList(file.Stmts)
	return out, assignments
}
