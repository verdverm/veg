package runtime

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/mattn/go-zglob"
)

// KeepPattern reports whether name matches any of patterns.
// An empty pattern list matches everything. Slash-wrapped patterns are passed
// to regexp.MatchString with their slashes retained; patterns containing "*"
// match via glob; otherwise name must have the pattern as a prefix. Invalid
// patterns are printed and rejected.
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

// FilterNames returns the veg items whose Metadata.Name matches patterns.
func FilterNames[T interface{ VegName() string }](items []T, patterns []string) []T {
	if len(patterns) == 0 {
		return items
	}
	out := make([]T, 0, len(items))
	for _, item := range items {
		if KeepPattern(item.VegName(), patterns) {
			out = append(out, item)
		}
	}
	return out
}
