package permissions

import (
	"bytes"
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/verdverm/veg/pkg/agent/config"
)

// execCommands returns the individually executable commands in a script.
// Binary command expressions are split recursively so every part must be
// authorized independently. Other shell constructs remain intact.
func execCommands(script string, features config.ShellFeatures) ([]string, error) {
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
			case syntax.RdrIn, syntax.RdrInOut:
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
			}
		case *syntax.ProcSubst:
			if !features.AllowProcessSubstitution {
				featureErr = fmt.Errorf("process substitution is not allowed")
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
				word := node.Args[0]
				if len(word.Parts) == 1 {
					if literal, ok := word.Parts[0].(*syntax.Lit); ok {
						switch literal.Value {
						case "eval", "exec", "source", ".":
							featureErr = fmt.Errorf("shell evaluation is not allowed")
						}
					}
				}
			}
		}
		return featureErr == nil
	})
	if featureErr != nil {
		return nil, featureErr
	}
	var commands []string
	printer := syntax.NewPrinter()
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
		var buf bytes.Buffer
		if err := printer.Print(&buf, command); err != nil {
			return fmt.Errorf("print shell command: %w", err)
		}
		commands = append(commands, buf.String())
		return nil
	}
	addStmt = func(stmt *syntax.Stmt) error {
		if stmt.Background && !features.AllowBackground {
			return fmt.Errorf("background jobs are not allowed")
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
	return commands, nil
}
