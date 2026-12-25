package enrich

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/mattn/go-zglob"
)

// KeepPattern matches a metadata name using the legacy filter conventions:
// /regexp/, *glob*, or plain string prefix.
func KeepPattern(name string, patterns []string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, d := range patterns {
		if strings.HasPrefix(d, "/") && strings.HasSuffix(d, "/") {
			match, err := regexp.MatchString(d, name)
			if err != nil {
				fmt.Println("error:", err)
				return false
			}
			if match {
				return true
			}
		} else if strings.Contains(d, "*") {
			match, err := zglob.Match(d, name)
			if err != nil {
				fmt.Println("error:", err)
				return false
			}
			if match {
				return true
			}
		} else if strings.HasPrefix(name, d) {
			return true
		}
	}
	return false
}

// FilterNames returns a new slice retaining items whose name matches patterns.
func FilterNames[T any](items []T, name func(T) string, patterns []string) []T {
	if len(patterns) == 0 {
		return items
	}
	out := make([]T, 0, len(items))
	for _, item := range items {
		if KeepPattern(name(item), patterns) {
			out = append(out, item)
		}
	}
	return out
}
