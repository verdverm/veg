package permissions

import (
	"reflect"
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func TestExecCommands(t *testing.T) {
	commands, err := execCommands("git status | cat && echo done || echo failed; printf '%s' ok", config.ShellFeatures{AllowPipelines: true, AllowAndOr: true, AllowSequences: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"git status", "cat", "echo done", "echo failed", "printf '%s' ok"}
	if !reflect.DeepEqual(commands, want) {
		t.Fatalf("commands = %#v, want %#v", commands, want)
	}
}

func TestExecCommandsRejectsHeredocs(t *testing.T) {
	for _, script := range []string{"cat <<EOF\nsecret\nEOF", "cat <<-EOF\nsecret\nEOF"} {
		if _, err := execCommands(script, config.ShellFeatures{}); err == nil {
			t.Fatalf("heredoc was accepted: %q", script)
		}
	}
}

func TestExecCommandsRejectsInvalidScripts(t *testing.T) {
	if _, err := execCommands("echo &&", config.ShellFeatures{}); err == nil {
		t.Fatal("invalid script was accepted")
	}
}

func TestExecCommandsAllowsConfiguredHeredocs(t *testing.T) {
	commands, err := execCommands("cat <<EOF\nhello\nEOF", config.ShellFeatures{AllowHeredocs: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 1 {
		t.Fatalf("commands = %#v", commands)
	}
}

func TestAuthorizeExecAllowsConfiguredHeredocs(t *testing.T) {
	p, err := Compile(config.Permissions{
		"exec": {
			ExecFeatures: config.ShellFeatures{AllowHeredocs: true},
			Patterns:     []config.PermissionPattern{{Pattern: `(?s)^cat`, Effect: config.PermissionAllow}},
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Authorize("exec", "cat <<EOF\nhello\nEOF").Allowed {
		t.Fatal("configured heredoc was denied")
	}
}

func TestShellFeatures(t *testing.T) {
	tests := []struct {
		name, script string
		enable       func(*config.ShellFeatures)
	}{
		{"command substitution", "echo $(id)", func(f *config.ShellFeatures) { f.AllowCommandSubstitution = true }},
		{"backtick substitution", "echo `id`", func(f *config.ShellFeatures) { f.AllowCommandSubstitution = true }},
		{"process substitution", "cat <(printf x)", func(f *config.ShellFeatures) { f.AllowProcessSubstitution = true }},
		{"subshell", "(echo x)", func(f *config.ShellFeatures) { f.AllowSubshells = true }},
		{"group", "{ echo x; }", func(f *config.ShellFeatures) { f.AllowSubshells = true }},
		{"if", "if true; then echo x; fi", func(f *config.ShellFeatures) { f.AllowControlFlow = true }},
		{"for", "for x in a; do echo x; done", func(f *config.ShellFeatures) { f.AllowControlFlow = true }},
		{"while", "while false; do echo x; done", func(f *config.ShellFeatures) { f.AllowControlFlow = true }},
		{"case", "case x in x) echo x;; esac", func(f *config.ShellFeatures) { f.AllowControlFlow = true }},
		{"function", "f() { echo x; }", func(f *config.ShellFeatures) { f.AllowFunctions = true }},
		{"background", "echo x &", func(f *config.ShellFeatures) { f.AllowBackground = true }},
		{"pipeline", "echo x | cat", func(f *config.ShellFeatures) { f.AllowPipelines = true }},
		{"and", "true && echo x", func(f *config.ShellFeatures) { f.AllowAndOr = true }},
		{"or", "false || echo x", func(f *config.ShellFeatures) { f.AllowAndOr = true }},
		{"sequence", "echo x; echo y", func(f *config.ShellFeatures) { f.AllowSequences = true }},
		{"input redirect", "cat <in", func(f *config.ShellFeatures) { f.AllowInputRedirects = true }},
		{"output redirect", "echo x >out", func(f *config.ShellFeatures) { f.AllowOutputRedirects = true }},
		{"all redirections", "cat <in >out", func(f *config.ShellFeatures) { f.AllowRedirections = true }},
		{"arithmetic", "echo $((1 + 1))", func(f *config.ShellFeatures) { f.AllowArithmetic = true }},
		{"redirection", "echo x >out", func(f *config.ShellFeatures) { f.AllowRedirections = true }},
		{"expansion", "echo ${HOME}", func(f *config.ShellFeatures) { f.AllowExpansions = true }},
		{"eval", "eval echo x", func(f *config.ShellFeatures) { f.AllowEvaluation = true }},
		{"exec", "exec echo x", func(f *config.ShellFeatures) { f.AllowEvaluation = true }},
		{"source", "source file", func(f *config.ShellFeatures) { f.AllowEvaluation = true }},
		{"dot", ". file", func(f *config.ShellFeatures) { f.AllowEvaluation = true }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := execCommands(tc.script, config.ShellFeatures{}); err == nil {
				t.Fatal("disabled feature was allowed")
			}
			var features config.ShellFeatures
			tc.enable(&features)
			if _, err := execCommands(tc.script, features); err != nil {
				t.Fatalf("enabled feature was denied: %v", err)
			}
		})
	}
}

func TestAuthorizeExecDecomposesScript(t *testing.T) {
	p, err := Compile(config.Permissions{
		"exec": {
			ExecFeatures: config.ShellFeatures{AllowPipelines: true, AllowAndOr: true},
			Patterns: []config.PermissionPattern{
				{Pattern: `^git status$`, Effect: config.PermissionAllow},
				{Pattern: `^cat$`, Effect: config.PermissionAllow},
				{Pattern: `^echo`, Effect: config.PermissionAllow},
			}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Authorize("exec", "git status | cat && echo done").Allowed {
		t.Fatal("allowed subcommands were denied")
	}
	if p.Authorize("exec", "git status | cat && rm -rf build").Allowed {
		t.Fatal("unmatched subcommand was allowed")
	}
	if p.Authorize("exec", "cat <<EOF\nsecret\nEOF").Allowed {
		t.Fatal("heredoc was allowed")
	}
}
