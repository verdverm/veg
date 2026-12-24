package filesys

import (
	"encoding/json"
	"strings"
	"testing"

	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/services/environ"
)

// The edit tool schema must mark old/new required, but leave count optional:
// the runtime defaults a missing or zero count to 1, so the model-facing
// schema must not demand it.
func TestFilesysEditSchemaCountOptional(t *testing.T) {
	tl, err := FilesysEdit("fs_edit", "edit files", nil, nil)
	if err != nil {
		t.Fatalf("FilesysEdit() failed: %v", err)
	}
	declarer, ok := tl.(interface {
		Declaration() *genai.FunctionDeclaration
	})
	if !ok {
		t.Fatalf("%T does not expose a declaration", tl)
	}
	decl := declarer.Declaration()
	if decl == nil || decl.ParametersJsonSchema == nil {
		t.Fatal("fs_edit declaration has no parameter schema")
	}
	raw, err := json.Marshal(decl.ParametersJsonSchema)
	if err != nil {
		t.Fatalf("marshal parameter schema: %v", err)
	}
	var schema any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("unmarshal parameter schema: %v", err)
	}

	required := requiredFields(schema)

	for _, r := range required {
		if strings.HasSuffix(r, ":count") {
			t.Fatalf("fs_edit schema marks count required at %s: %s", r, raw)
		}
	}
	if len(required) == 0 {
		t.Fatalf("fs_edit schema has no required fields at all: %s", raw)
	}
}

// Grep treats path and glob as optional filters in GrepDirectory; only regexp
// is required, so the schema must not demand path or glob.
func TestFilesysGrepSchemaOptionalFilters(t *testing.T) {
	tl, err := FilesysGrep("fs_grep", "grep files", nil, nil)
	if err != nil {
		t.Fatalf("FilesysGrep() failed: %v", err)
	}
	decl := tl.(interface {
		Declaration() *genai.FunctionDeclaration
	}).Declaration()
	raw, err := json.Marshal(decl.ParametersJsonSchema)
	if err != nil {
		t.Fatalf("marshal parameter schema: %v", err)
	}
	var schema any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("unmarshal parameter schema: %v", err)
	}
	required := requiredFields(schema)
	for _, r := range required {
		if strings.HasSuffix(r, ":path") || strings.HasSuffix(r, ":glob") {
			t.Fatalf("fs_grep schema marks optional filter required at %s: %s", r, raw)
		}
	}
	found := false
	for _, r := range required {
		if strings.HasSuffix(r, ":regexp") {
			found = true
		}
	}
	if !found {
		t.Fatalf("fs_grep schema does not mark regexp required: %s", raw)
	}
}

// requiredFields walks a JSON schema value and returns every entry of every
// nested "required" array as "<dot path>:<field>".
func requiredFields(schema any) []string {
	var required []string
	var walk func(v any, path string)
	walk = func(v any, path string) {
		obj, ok := v.(map[string]any)
		if !ok {
			return
		}
		if reqs, ok := obj["required"].([]any); ok {
			for _, r := range reqs {
				if name, ok := r.(string); ok {
					required = append(required, path+":"+name)
				}
			}
		}
		for k, child := range obj {
			walk(child, path+"."+k)
		}
	}
	walk(schema, "")
	return required
}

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
