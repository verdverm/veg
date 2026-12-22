package policy

import (
	"reflect"
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func permissionsBool(v bool) (*bool, error) {
	return &v, nil
}

func TestExecCommands(t *testing.T) {
	commands, err := execCommands("git status | cat && echo done || echo failed; printf '%s' ok", config.ExecFeatures{AllowPipelines: true, AllowAndOr: true, AllowSequences: true})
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
		if _, err := execCommands(script, config.ExecFeatures{}); err == nil {
			t.Fatalf("heredoc was accepted: %q", script)
		}
	}
}

func TestExecCommandsRejectsInvalidScripts(t *testing.T) {
	if _, err := execCommands("echo &&", config.ExecFeatures{}); err == nil {
		t.Fatal("invalid script was accepted")
	}
}

func TestExecCommandsAllowsConfiguredHeredocs(t *testing.T) {
	commands, err := execCommands("cat <<EOF\nhello\nEOF", config.ExecFeatures{AllowHeredocs: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 1 {
		t.Fatalf("commands = %#v", commands)
	}
}

func TestAuthorizeExecAllowsConfiguredHeredocs(t *testing.T) {
	p, err := Compile(config.Policy{Permissions: config.Permissions{
		"exec": {
			Features: config.ExecFeatures{AllowHeredocs: true},
			Patterns: []config.PermissionPattern{{Pattern: `(?s)^cat`, Effect: config.PermissionAllow}},
		},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !permissive(p.Authorize("exec", "cat <<EOF\nhello\nEOF")) {
		t.Fatal("configured heredoc was denied")
	}
}

func TestExecFeatures(t *testing.T) {
	tests := []struct {
		name, script string
		enable       func(*config.ExecFeatures)
	}{
		{"command substitution", "echo $(id)", func(f *config.ExecFeatures) { f.AllowCommandSubstitution = true }},
		{"backtick substitution", "echo `id`", func(f *config.ExecFeatures) { f.AllowCommandSubstitution = true }},
		{"process substitution", "cat <(printf x)", func(f *config.ExecFeatures) { f.AllowProcessSubstitution = true }},
		{"subshell", "(echo x)", func(f *config.ExecFeatures) { f.AllowSubshells = true }},
		{"group", "{ echo x; }", func(f *config.ExecFeatures) { f.AllowSubshells = true }},
		{"if", "if true; then echo x; fi", func(f *config.ExecFeatures) { f.AllowControlFlow = true }},
		{"for", "for x in a; do echo x; done", func(f *config.ExecFeatures) { f.AllowControlFlow = true }},
		{"while", "while false; do echo x; done", func(f *config.ExecFeatures) { f.AllowControlFlow = true }},
		{"case", "case x in x) echo x;; esac", func(f *config.ExecFeatures) { f.AllowControlFlow = true }},
		{"function", "f() { echo x; }", func(f *config.ExecFeatures) { f.AllowFunctions = true }},
		{"background", "echo x &", func(f *config.ExecFeatures) { f.AllowBackground = true }},
		{"pipeline", "echo x | cat", func(f *config.ExecFeatures) { f.AllowPipelines = true }},
		{"and", "true && echo x", func(f *config.ExecFeatures) { f.AllowAndOr = true }},
		{"or", "false || echo x", func(f *config.ExecFeatures) { f.AllowAndOr = true }},
		{"sequence", "echo x; echo y", func(f *config.ExecFeatures) { f.AllowSequences = true }},
		{"input redirect", "cat <in", func(f *config.ExecFeatures) { f.AllowInputRedirects = true }},
		{"output redirect", "echo x >out", func(f *config.ExecFeatures) { f.AllowOutputRedirects = true }},
		{"all redirections", "cat <in >out", func(f *config.ExecFeatures) { f.AllowRedirections = true }},
		{"arithmetic", "echo $((1 + 1))", func(f *config.ExecFeatures) { f.AllowArithmetic = true }},
		{"redirection", "echo x >out", func(f *config.ExecFeatures) { f.AllowRedirections = true }},
		{"expansion", "echo ${HOME}", func(f *config.ExecFeatures) { f.AllowExpansions = true }},
		{"eval", "eval echo x", func(f *config.ExecFeatures) { f.AllowEvaluation = true }},
		{"exec", "exec echo x", func(f *config.ExecFeatures) { f.AllowEvaluation = true }},
		{"source", "source file", func(f *config.ExecFeatures) { f.AllowEvaluation = true }},
		{"dot", ". file", func(f *config.ExecFeatures) { f.AllowEvaluation = true }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := execCommands(tc.script, config.ExecFeatures{}); err == nil {
				t.Fatal("disabled feature was allowed")
			}
			var features config.ExecFeatures
			tc.enable(&features)
			if _, err := execCommands(tc.script, features); err != nil {
				t.Fatalf("enabled feature was denied: %v", err)
			}
		})
	}
}

func TestAuthorizeExecDecomposesScript(t *testing.T) {
	p, err := Compile(config.Policy{Permissions: config.Permissions{
		"exec": {
			Features: config.ExecFeatures{AllowPipelines: true, AllowAndOr: true},
			Patterns: []config.PermissionPattern{
				{Pattern: `^git status$`, Effect: config.PermissionAllow},
				{Pattern: `^cat$`, Effect: config.PermissionAllow},
				{Pattern: `^echo`, Effect: config.PermissionAllow},
			},
		},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !permissive(p.Authorize("exec", "git status | cat && echo done")) {
		t.Fatal("allowed subcommands were denied")
	}
	if permissive(p.Authorize("exec", "git status | cat && rm -rf build")) {
		t.Fatal("unmatched subcommand was allowed")
	}
	if permissive(p.Authorize("exec", "cat <<EOF\nsecret\nEOF")) {
		t.Fatal("heredoc was allowed")
	}
}

func TestAuthorizeExecFeaturesWithoutPatterns(t *testing.T) {
	p, err := Compile(config.Policy{Permissions: config.Permissions{
		"exec": {
			Features: config.ExecFeatures{AllowPipelines: true, AllowSequences: true},
		},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !permissive(p.Authorize("exec", "git status | head; echo done")) {
		t.Fatal("features-only policy blocked scripts using allowed features")
	}
	if permissive(p.Authorize("exec", "echo x > out")) {
		t.Fatal("features-only policy allowed a disabled feature")
	}
	if !permissive(p.Authorize("exec", "echo hi")) {
		t.Fatal("features-only policy blocked an allowed plain command")
	}
}

func TestEnforceFSPermissionsGatesPostExecChecks(t *testing.T) {
	fs, _ := permissionsBool(true)
	p, err := Compile(config.Policy{Permissions: config.Permissions{
		"exec":   {Features: config.ExecFeatures{}, EnforceFS: fs},
		"fs_*":   {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: config.PermissionAllow}}},
		"fs_del": {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: config.PermissionDenyStrict}}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.EnforceFSPermissions() {
		t.Fatal("explicit true did not survive")
	}
	if d, _ := p.AuthorizeExecPaths([]string{"/tmp/x"}); len(d) == 0 {
		t.Fatal("checks were skipped with enforcement enabled")
	}

	off := false
	p, err = Compile(config.Policy{Permissions: config.Permissions{
		"exec":   {Features: config.ExecFeatures{}, EnforceFS: &off},
		"fs_del": {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: config.PermissionDenyStrict}}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.EnforceFSPermissions() {
		t.Fatal("enforceFSPermissions: false was ignored")
	}
	if d, strict := p.AuthorizeExecPaths([]string{"/tmp/x"}); len(d) != 0 || strict {
		t.Fatal("checks were enforced with enforcement disabled")
	}

	p, err = Compile(config.Policy{Permissions: config.Permissions{
		"exec":   {Features: config.ExecFeatures{}},
		"fs_del": {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: config.PermissionDenyStrict}}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.EnforceFSPermissions() {
		t.Fatal("enforceFSPermissions did not default to true")
	}
}
