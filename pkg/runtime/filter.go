package runtime

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/mattn/go-zglob"
)

func keepPattern(name string, patterns []string) bool {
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

func filterNames[T any](items []T, nameFn func(T) string, patterns []string) []T {
	if len(patterns) == 0 {
		return items
	}
	out := make([]T, 0, len(items))
	for _, item := range items {
		if keepPattern(nameFn(item), patterns) {
			out = append(out, item)
		}
	}
	return out
}
