package policy

import (
	"bytes"
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/verdverm/veg/pkg/agent/config"
)

// execCommands returns the individually executable commands in a script.
// Binary command expressions are split recursively so every part must be
// authorized independently. Nested simple commands (inside substitutions,
// subshells, groups, control flow, and function bodies) are also returned so
// an outer allow pattern cannot smuggle an unauthorized inner command.
func execCommands(script string, features config.ExecFeatures) ([]string, error) {
	file, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return nil, fmt.Errorf("invalid shell script: %w", err)
	}
	var featureErr error
	functionBlocks := make(map[*syntax.Block]bool)
	syntax.Walk(file, func(node syntax.Node) bool {
		if function, ok := node.(*syntax.FuncDecl); ok {
			if block, ok := function.Body.Cmd.(*syntax.Block); ok {
				functionBlocks[block] = true
			}
		}
		return true
	})
	syntax.Walk(file, func(node syntax.Node) bool {
		if featureErr != nil {
			return false
		}
		switch node := node.(type) {
		case *syntax.Redirect:
			switch node.Op {
			case syntax.Hdoc, syntax.DashHdoc:
				if !features.AllowHeredocs {
					featureErr = fmt.Errorf("heredocs are not allowed")
				}
			case syntax.WordHdoc, syntax.RdrIn, syntax.RdrInOut:
				if !features.AllowRedirections && !features.AllowInputRedirects {
					featureErr = fmt.Errorf("input redirections are not allowed")
				}
			default:
				if !features.AllowRedirections && !features.AllowOutputRedirects {
					featureErr = fmt.Errorf("output redirections are not allowed")
				}
			}
		case *syntax.BinaryCmd:
			switch node.Op {
			case syntax.Pipe, syntax.PipeAll:
				if !features.AllowPipelines {
					featureErr = fmt.Errorf("pipelines are not allowed")
				}
			case syntax.AndStmt, syntax.OrStmt:
				if !features.AllowAndOr {
					featureErr = fmt.Errorf("AND/OR lists are not allowed")
				}
			}
		case *syntax.CmdSubst:
			if !features.AllowCommandSubstitution {
				featureErr = fmt.Errorf("command substitution is not allowed")
			} else if len(node.Stmts) > 1 && !features.AllowSequences {
				featureErr = fmt.Errorf("command sequences are not allowed")
			}
		case *syntax.ProcSubst:
			if !features.AllowProcessSubstitution {
				featureErr = fmt.Errorf("process substitution is not allowed")
			} else if len(node.Stmts) > 1 && !features.AllowSequences {
				featureErr = fmt.Errorf("command sequences are not allowed")
			}
		case *syntax.Stmt:
			if node.Background && !features.AllowBackground {
				featureErr = fmt.Errorf("background jobs are not allowed")
			}
		case *syntax.Subshell:
			if !features.AllowSubshells {
				featureErr = fmt.Errorf("subshells and command groups are not allowed")
			}
		case *syntax.Block:
			if !features.AllowSubshells && !functionBlocks[node] {
				featureErr = fmt.Errorf("subshells and command groups are not allowed")
			}
		case *syntax.IfClause, *syntax.ForClause, *syntax.WhileClause, *syntax.CaseClause:
			if !features.AllowControlFlow {
				featureErr = fmt.Errorf("control flow is not allowed")
			}
		case *syntax.FuncDecl:
			if !features.AllowFunctions {
				featureErr = fmt.Errorf("function declarations are not allowed")
			}
		case *syntax.ArithmExp:
			if !features.AllowArithmetic {
				featureErr = fmt.Errorf("arithmetic expansion is not allowed")
			}
		case *syntax.ParamExp:
			if !features.AllowExpansions {
				featureErr = fmt.Errorf("variable expansion is not allowed")
			}
		case *syntax.CallExpr:
			if !features.AllowEvaluation && len(node.Args) > 0 {
				name := wordLiteral(node.Args[0])
				if name == "command" || name == "builtin" {
					name = ""
					for _, arg := range node.Args[1:] {
						if next := wordLiteral(arg); strings.HasPrefix(next, "-") && next != "" {
							continue
						}
						name = wordLiteral(arg)
						break
					}
				}
				switch name {
				case "eval", "exec", "source", ".":
					featureErr = fmt.Errorf("shell evaluation is not allowed")
				}
			}
		}
		return featureErr == nil
	})
	if featureErr != nil {
		return nil, featureErr
	}
	if err := checkStmtLists(file.Stmts, features); err != nil {
		return nil, err
	}
	var commands []string
	printer := syntax.NewPrinter()
	printNode := func(node syntax.Node) (string, error) {
		var buf bytes.Buffer
		if err := printer.Print(&buf, node); err != nil {
			return "", fmt.Errorf("print shell command: %w", err)
		}
		return buf.String(), nil
	}
	printCmd := func(command syntax.Command) (string, error) {
		return printNode(command)
	}
	var addStmt func(*syntax.Stmt) error
	var addCommand func(syntax.Command) error
	addCommand = func(command syntax.Command) error {
		if binary, ok := command.(*syntax.BinaryCmd); ok {
			switch binary.Op.String() {
			case "|", "|&", "&&", "||":
				if err := addStmt(binary.X); err != nil {
					return err
				}
				return addStmt(binary.Y)
			}
		}
		s, err := printNode(command)
		if err != nil {
			return err
		}
		commands = append(commands, s)
		return nil
	}
	addStmt = func(stmt *syntax.Stmt) error {
		if stmt.Background && !features.AllowBackground {
			return fmt.Errorf("background jobs are not allowed")
		}
		// Print the full statement (not just stmt.Cmd) so redirections and
		// negation remain visible to regex patterns and strict denials.
		if binary, ok := stmt.Cmd.(*syntax.BinaryCmd); ok {
			switch binary.Op.String() {
			case "|", "|&", "&&", "||":
				return addCommand(stmt.Cmd)
			}
		}
		if len(stmt.Redirs) > 0 || stmt.Negated {
			s, err := printNode(stmt)
			if err != nil {
				return err
			}
			commands = append(commands, s)
			return nil
		}
		return addCommand(stmt.Cmd)
	}
	for i, stmt := range file.Stmts {
		if i > 0 && !features.AllowSequences {
			return nil, fmt.Errorf("command sequences are not allowed")
		}
		if err := addStmt(stmt); err != nil {
			return nil, err
		}
	}
	seen := make(map[string]bool, len(commands))
	for _, c := range commands {
		seen[c] = true
	}
	// Root simple commands of top-level statements were already added as
	// full statements (including redirects/heredocs); only add nested calls.
	rootCalls := make(map[*syntax.CallExpr]bool)
	for _, stmt := range file.Stmts {
		if call, ok := stmt.Cmd.(*syntax.CallExpr); ok {
			rootCalls[call] = true
		}
	}
	var innerErr error
	syntax.Walk(file, func(node syntax.Node) bool {
		call, ok := node.(*syntax.CallExpr)
		if !ok || rootCalls[call] {
			return true
		}
		s, err := printCmd(call)
		if err != nil {
			innerErr = err
			return false
		}
		if !seen[s] {
			seen[s] = true
			commands = append(commands, s)
		}
		return true
	})
	if innerErr != nil {
		return nil, innerErr
	}
	return commands, nil
}

// wordLiteral joins literal, single-quoted, and simple double-quoted parts so
// quoting tricks like 'eval' or ev"al" cannot disguise the command name.
func wordLiteral(w *syntax.Word) string {
	var b strings.Builder
	var add func(parts []syntax.WordPart) bool
	add = func(parts []syntax.WordPart) bool {
		for _, part := range parts {
			switch p := part.(type) {
			case *syntax.Lit:
				b.WriteString(p.Value)
			case *syntax.SglQuoted:
				b.WriteString(p.Value)
			case *syntax.DblQuoted:
				if !add(p.Parts) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	if !add(w.Parts) {
		return ""
	}
	return b.String()
}

// checkStmtLists applies sequence limits to nested statement lists (blocks,
// subshells, control-flow bodies, and substitutions).
func checkStmtLists(stmts []*syntax.Stmt, features config.ExecFeatures) error {
	if len(stmts) > 1 && !features.AllowSequences {
		return fmt.Errorf("command sequences are not allowed")
	}
	for _, st := range stmts {
		if err := checkCommandLists(st.Cmd, features); err != nil {
			return err
		}
	}
	return nil
}

func checkCommandLists(cmd syntax.Command, features config.ExecFeatures) error {
	switch c := cmd.(type) {
	case *syntax.BinaryCmd:
		if err := checkCommandLists(c.X.Cmd, features); err != nil {
			return err
		}
		return checkCommandLists(c.Y.Cmd, features)
	case *syntax.Subshell:
		return checkStmtLists(c.Stmts, features)
	case *syntax.Block:
		return checkStmtLists(c.Stmts, features)
	case *syntax.IfClause:
		if err := checkStmtLists(c.Cond, features); err != nil {
			return err
		}
		if err := checkStmtLists(c.Then, features); err != nil {
			return err
		}
		if c.Else != nil {
			return checkCommandLists(c.Else, features)
		}
	case *syntax.WhileClause:
		if err := checkStmtLists(c.Cond, features); err != nil {
			return err
		}
		return checkStmtLists(c.Do, features)
	case *syntax.ForClause:
		return checkStmtLists(c.Do, features)
	case *syntax.CaseClause:
		for _, item := range c.Items {
			if err := checkStmtLists(item.Stmts, features); err != nil {
				return err
			}
		}
	case *syntax.FuncDecl:
		return checkCommandLists(c.Body.Cmd, features)
	case *syntax.TimeClause:
		if c.Stmt != nil {
			return checkCommandLists(c.Stmt.Cmd, features)
		}
	}
	return nil
}
