package yagu

// Dependency-direction test helpers.
//
// The helper computes a package's transitive dependency closure; it knows
// nothing about what a subsystem's allow list should contain. Each subsystem
// keeps its own policy in its own test file and passes it in.

import (
	"os/exec"
	"slices"
	"strings"
)

// TestingT is the slice of testing.TB these helpers need, declared here so the
// testing package stays out of this file.
type TestingT interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
}

// DepDirectionRule is the import-direction contract for a set of packages.
//
// Packages are go list patterns (e.g. "./pkg/foo", "./pkg/foo/...").
// Allow and Deny are import path prefixes. Stdlib is always permitted, and the
// packages under test are always permitted themselves. Deny wins over Allow.
type DepDirectionRule struct {
	// Name labels the rule in failure output.
	Name string

	// Packages are the go list patterns to check.
	Packages []string

	// Allow lists prefixes permitted in the dependency closure.
	Allow []string

	// Deny lists prefixes forbidden in the dependency closure.
	Deny []string
}

// CheckDependencyDirection asserts the rule over the full transitive dependency
// closure of the packages under test. Anything neither stdlib, the package
// itself, nor on the allow list fails, so a new dependency forces a conscious
// decision.
func CheckDependencyDirection(tb TestingT, rule DepDirectionRule) {
	tb.Helper()

	name := rule.Name
	if name == "" {
		name = strings.Join(rule.Packages, ",")
	}

	self, err := ResolveImports(rule.Packages...)
	if err != nil {
		tb.Fatalf("%s: %v", name, err)
	}
	if len(self) == 0 {
		tb.Fatalf("%s: no packages matched %v", name, rule.Packages)
	}

	std, err := StdlibPackages()
	if err != nil {
		tb.Fatalf("%s: %v", name, err)
	}

	deps, err := TransitiveDeps(rule.Packages...)
	if err != nil {
		tb.Fatalf("%s: %v", name, err)
	}

	for _, dep := range deps {
		switch {
		case HasAnyPrefix(dep, rule.Deny):
			tb.Errorf("%s must not depend on %s", name, dep)
		case HasAnyPrefix(dep, self) || std[dep]:
			// the packages under test, or stdlib
		case HasAnyPrefix(dep, rule.Allow):
			// permitted
		default:
			tb.Errorf("%s depends on %s, which is not on the allow list", name, dep)
		}
	}
}

// ResolveImports maps go list patterns to the import paths they match.
func ResolveImports(pkgs ...string) ([]string, error) {
	return goList(append([]string{"list", "-e", "-f", "{{.ImportPath}}"}, pkgs...)...)
}

// TransitiveDeps returns the sorted, de-duplicated transitive dependency
// closure of the given go list patterns, excluding stdlib.
func TransitiveDeps(pkgs ...string) ([]string, error) {
	return goList(append([]string{"list", "-deps", "-e", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}"}, pkgs...)...)
}

// StdlibPackages asks the toolchain for its own std list rather than guessing:
// Go has versioned paths (crypto/internal/entropy/v1.0.0) that a "no dot means
// stdlib" heuristic gets wrong.
func StdlibPackages() (map[string]bool, error) {
	lines, err := goList("list", "std")
	if err != nil {
		return nil, err
	}
	std := make(map[string]bool, len(lines))
	for _, line := range lines {
		std[line] = true
	}
	return std, nil
}

// HasAnyPrefix reports whether s starts with any of the given prefixes.
func HasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// goList runs go and returns the non-empty, sorted, de-duplicated output lines.
func goList(args ...string) ([]string, error) {
	out, err := exec.Command("go", args...).Output()
	if err != nil {
		return nil, err
	}
	lines := strings.Fields(string(out))
	slices.Sort(lines)
	return slices.Compact(lines), nil
}
