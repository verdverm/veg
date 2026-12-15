package filesys

import (
	"testing"

	"github.com/verdverm/veg/pkg/agent/services/environ"
)

// A read that stops at the environment's line cap must report where paging
// resumes. TruncatedAtLine is the last line included in Content, so the next
// read starts at TruncatedAtLine+1.
func TestReadResultTruncatedAtLine(t *testing.T) {
	rangeResult := environ.FileRange{
		Content:   "a\nb\nc\n",
		StartLine: 5,
		EndLine:   7,
		Truncated: true,
	}
	got := readResultFromRange(0, "file.txt", rangeResult)
	if got.Content != rangeResult.Content {
		t.Fatalf("original content not returned: %q", got.Content)
	}
	if !got.Truncated {
		t.Fatal("truncation not reported")
	}
	if got.TruncatedAtLine != 7 {
		t.Fatalf("truncatedAtLine = %d, want 7 (next read starts at 8)", got.TruncatedAtLine)
	}

	full := readResultFromRange(0, "file.txt", environ.FileRange{
		Content: "a\nb\n", StartLine: 1, EndLine: 2,
	})
	if full.Truncated || full.TruncatedAtLine != 0 {
		t.Fatalf("untruncated read reported truncation: %+v", full)
	}
}
