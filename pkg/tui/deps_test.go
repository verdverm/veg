package tui

// Layer 0 of the plan's test strategy (step 10): the import-direction contract.
//
// core and components are meant to be domain-free — Charm and stdlib only. That
// is what keeps a later phase from wiring a runtime, a database, or a container
// engine into a renderer, so it is asserted over the full transitive closure
// rather than each file's direct imports.

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// bannedPrefixes may never appear in the dependency closure of the packages
// under test, directly or transitively.
var bannedPrefixes = []string{
	"github.com/verdverm/veg/pkg/agent",
	"dagger.io",
	"github.com/dagger",
	"cuelang.org",
	"google.golang.org/adk",
	"github.com/spf13/cobra",
	"glebarez",
	"gorm.io",
}

// selfBanned are packages in this same tree that core/components must not reach:
// the shell and the modules are downstream of them by design.
var selfBanned = []string{
	"github.com/verdverm/veg/pkg/tui/shell",
	"github.com/verdverm/veg/pkg/tui/modules",
	"github.com/verdverm/veg/pkg/tui/internal",
}

// allowedPrefixes is the full permit: stdlib plus Charm and its transitive
// leaves. Anything unlisted fails, which forces a conscious decision when a new
// dependency enters a renderer.
var allowedPrefixes = []string{
	"charm.land/bubbles/v2",
	"charm.land/bubbletea/v2",
	"charm.land/lipgloss/v2",
	"github.com/atotto/clipboard",
	"github.com/charmbracelet/colorprofile",
	"github.com/charmbracelet/ultraviolet",
	"github.com/charmbracelet/x/ansi",
	"github.com/charmbracelet/x/term",
	"github.com/charmbracelet/x/termios",
	"github.com/charmbracelet/x/windows",
	"github.com/clipperhouse/displaywidth",
	"github.com/clipperhouse/uax29/v2",
	"github.com/lucasb-eyer/go-colorful",
	"github.com/mattn/go-runewidth",
	"github.com/muesli/cancelreader",
	"github.com/rivo/uniseg",
	"github.com/xo/terminfo",
	"golang.org/x/sync",
	"golang.org/x/sys",
}

// selfOK are the packages under test themselves.
var selfOK = []string{
	"github.com/verdverm/veg/pkg/tui/core",
	"github.com/verdverm/veg/pkg/tui/components",
}

func TestCoreAndComponentsStayDomainFree(t *testing.T) {
	std := stdlibPackages(t)

	groups := map[string][]string{
		"core":       {"github.com/verdverm/veg/pkg/tui/core"},
		"components": {"github.com/verdverm/veg/pkg/tui/components/..."},
	}

	for name, pkgs := range groups {
		t.Run(name, func(t *testing.T) {
			for _, dep := range listDeps(t, pkgs) {
				switch {
				case startsWithAny(dep, bannedPrefixes), startsWithAny(dep, selfBanned):
					t.Errorf("%s must not depend on %s", name, dep)
				case startsWithAny(dep, selfOK), std[dep]:
					// fine: the package under test, or stdlib
				case startsWithAny(dep, allowedPrefixes):
					// fine
				default:
					t.Errorf("%s depends on %s, which is not on the allow list", name, dep)
				}
			}
		})
	}
}

// TestModulesDoNotDependOnEachOther guards the other half of the claim: modules
// reach core and components, never each other, so a feature area stays a
// directory plus one line in Modules().
func TestModulesDoNotDependOnEachOther(t *testing.T) {
	modules := []string{
		"github.com/verdverm/veg/pkg/tui/modules/home",
		"github.com/verdverm/veg/pkg/tui/modules/agent",
		"github.com/verdverm/veg/pkg/tui/modules/search",
		"github.com/verdverm/veg/pkg/tui/modules/info",
	}

	for _, m := range modules {
		t.Run(m, func(t *testing.T) {
			self := strings.TrimPrefix(m, "github.com/verdverm/veg/pkg/tui/modules/")
			for _, dep := range listDeps(t, []string{m}) {
				if !strings.HasPrefix(dep, "github.com/verdverm/veg/pkg/tui/modules/") {
					continue
				}
				if dep != m && !strings.HasPrefix(dep, m+"/") {
					t.Errorf("module %q depends on another module %q", self, dep)
				}
			}
		})
	}
}

func listDeps(tb testing.TB, pkgs []string) []string {
	tb.Helper()

	args := append([]string{"list", "-deps", "-e", "-f", "{{.ImportPath}}"}, pkgs...)
	out, err := exec.Command("go", args...).Output()
	if err != nil {
		tb.Fatalf("go list: %v", err)
	}

	var deps []string
	for _, line := range strings.Split(string(out), "\n") {
		if line != "" {
			deps = append(deps, line)
		}
	}
	slices.Sort(deps)
	return slices.Compact(deps)
}

// stdlibPackages asks the toolchain for its own std list rather than guessing:
// Go has versioned paths (crypto/internal/entropy/v1.0.0) that a "no dot means
// stdlib" heuristic gets wrong.
func stdlibPackages(tb testing.TB) map[string]bool {
	tb.Helper()

	out, err := exec.Command("go", "list", "std").Output()
	if err != nil {
		tb.Fatalf("go list -std: %v", err)
	}

	std := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		if line != "" {
			std[line] = true
		}
	}
	return std
}

func startsWithAny(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
