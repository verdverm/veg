package tui

// Layer 0 of the plan's test strategy (step 10): the import-direction contract.
//
// core and components are meant to be domain-free — Charm and stdlib only. That
// is what keeps a later phase from wiring a runtime, a database, or a container
// engine into a renderer, so it is asserted over the full transitive closure
// rather than each file's direct imports.

import (
	"strings"
	"testing"

	"github.com/verdverm/veg/pkg/yagu"
)

// deniedPrefixes may never appear in the dependency closure of the packages
// under test, directly or transitively.
var deniedPrefixes = []string{
	"github.com/verdverm/veg/pkg/agent",
	"dagger.io",
	"github.com/dagger",
	"cuelang.org",
	"google.golang.org/adk",
	"github.com/spf13/cobra",
	"glebarez",
	"gorm.io",
	// same-tree packages that core/components are upstream of by design
	"github.com/verdverm/veg/pkg/tui/runtime",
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

func TestCoreAndComponentsStayDomainFree(t *testing.T) {
	for name, pkgs := range map[string][]string{
		"core":       {"./pkg/tui/core"},
		"components": {"./pkg/tui/components/..."},
	} {
		t.Run(name, func(t *testing.T) {
			yagu.CheckDependencyDirection(t, yagu.DepDirectionRule{
				Name:     name,
				Packages: pkgs,
				Allow:    allowedPrefixes,
				Deny:     deniedPrefixes,
			})
		})
	}
}

// TestModulesDoNotDependOnEachOther guards the other half of the claim: modules
// reach core and components, never each other, so a feature area stays a
// directory plus one line in the registry.
func TestModulesDoNotDependOnEachOther(t *testing.T) {
	const modulePrefix = "github.com/verdverm/veg/pkg/tui/modules/"

	for _, pkg := range []string{
		"./pkg/tui/modules/home",
		"./pkg/tui/modules/agent",
		"./pkg/tui/modules/search",
		"./pkg/tui/modules/info",
	} {
		t.Run(pkg, func(t *testing.T) {
			self, err := yagu.ResolveImports(pkg)
			if err != nil {
				t.Fatalf("resolve %s: %v", pkg, err)
			}
			if len(self) != 1 {
				t.Fatalf("resolve %s: got %v", pkg, self)
			}

			deps, err := yagu.TransitiveDeps(pkg)
			if err != nil {
				t.Fatalf("transitive deps: %v", err)
			}
			for _, dep := range deps {
				if !strings.HasPrefix(dep, modulePrefix) {
					continue
				}
				if dep != self[0] && !strings.HasPrefix(dep, self[0]+"/") {
					t.Errorf("module %q depends on another module %q", self[0], dep)
				}
			}
		})
	}
}
