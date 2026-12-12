package utils

import (
	"fmt"
	"strings"
	"time"
)

// FmtTokens64 renders a token count compactly: 1.2M, 3.4k, or the bare
// number below 1000.
func FmtTokens64(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// FmtDuration renders elapsed time as seconds under a minute, else m{m}s{s}.
func FmtDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	mins := int(d.Minutes())
	return fmt.Sprintf("%dm%.0fs", mins, d.Seconds()-float64(mins*60))
}

// TrimEnvRegistry drops the scheme and registry host from an environ URI
// for display, leaving "uuid:tag" (plus any query params).
func TrimEnvRegistry(uri string) string {
	uri = strings.TrimPrefix(uri, "oci://")
	if i := strings.Index(uri, "/"); i >= 0 {
		return uri[i+1:]
	}
	return uri
}

// Abs returns |v|.
func Abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
