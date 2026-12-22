package policy

import (
	"strings"
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func TestVerdictsCarryReasons(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "docs/**", Effect: "allow"}},
		config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: `^git status$`, Effect: "allow"}},
	)

	allowed := p.Authorize("fs_read", "docs/a.md")
	if allowed.Kind != Allow || allowed.Detail == "" || !strings.Contains(allowed.Detail, "docs/**") {
		t.Fatalf("allowed verdict lacks the matching rule: %+v", allowed)
	}

	denied := p.Authorize("fs_read", "secret/a.md")
	if denied.Kind != Deny || !strings.Contains(denied.Detail, "docs/**") {
		t.Fatalf("unmatched verdict does not name the consulted patterns: %+v", denied)
	}

	malformed := p.Authorize("fs_read", "")
	if malformed.Kind != Deny || !strings.Contains(malformed.Detail, "empty or malformed path") {
		t.Fatalf("malformed resource lost the normalization error: %+v", malformed)
	}
}

func TestAuthorizeExecDiagnostics(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: `^git status$`, Effect: "allow"}},
	)
	p.permissions.features = config.ExecFeatures{AllowPipelines: true}

	feature := p.Authorize("exec", "echo x > out")
	if feature.Kind != Deny || !strings.Contains(feature.Detail, "output redirections are not allowed") {
		t.Fatalf("disabled feature message was discarded: %+v", feature)
	}

	decomposed := p.Authorize("exec", "git status | rm -rf build")
	if decomposed.Kind != Deny || !strings.Contains(decomposed.Detail, "rm -rf build") {
		t.Fatalf("multi-command denial does not name the offending command: %+v", decomposed)
	}
	if decomposed.Resource != "git status | rm -rf build" {
		t.Fatalf("script resource was not preserved: %+v", decomposed)
	}
}

func TestAuthorizeExecPathsNamesTheRefusingTool(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_del", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny"}},
	)
	d, strict := p.AuthorizeExecPaths([]string{"x"})
	if !strict || len(d) != 1 {
		t.Fatalf("%v %v", d, strict)
	}
	if d[0].Tool != "exec" || !strings.Contains(d[0].Detail, "fs_del") {
		t.Fatalf("post-exec denial lost the refusing filesystem tool: %+v", d[0])
	}
}

func TestBatchDenialDetails(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}})
	v, _ := p.CheckToolCall("fs_read", map[string]any{"requests": "x"}, Usage{})
	if v.Kind != Deny || !strings.Contains(v.Detail, "requests") {
		t.Fatalf("malformed batch lost the bad argument location: %+v", v)
	}
}
