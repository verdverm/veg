package messages

import (
	"strings"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// toolEditStats counts the added and removed lines of an fs_edit's edits.
func toolEditStats(edits []map[string]any) (added, removed int) {
	dmp := diffmatchpatch.New()
	for _, edit := range edits {
		diffs := dmp.DiffMain(ToolString(edit["old"]), ToolString(edit["new"]), false)
		for _, diff := range diffs {
			if diff.Type == diffmatchpatch.DiffEqual || diff.Text == "" {
				continue
			}
			lines := strings.Count(diff.Text, "\n")
			if !strings.HasSuffix(diff.Text, "\n") {
				lines++
			}
			switch diff.Type {
			case diffmatchpatch.DiffInsert:
				added += lines
			case diffmatchpatch.DiffDelete:
				removed += lines
			}
		}
	}
	return added, removed
}
