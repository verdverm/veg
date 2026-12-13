package config

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestToolPermissionsUnmarshalPatternPairs(t *testing.T) {
	var permissions Permissions
	input := `{"exec":{"patterns":[["^git status$","allow"],["^rm ","deny"]],"features":{"allowPipelines":true}}}`
	if err := json.Unmarshal([]byte(input), &permissions); err != nil {
		t.Fatal(err)
	}
	want := []PermissionPattern{
		{Pattern: "^git status$", Effect: PermissionAllow},
		{Pattern: "^rm ", Effect: PermissionDeny},
	}
	if got := permissions["exec"].Patterns; !reflect.DeepEqual(got, want) {
		t.Fatalf("patterns = %#v, want %#v", got, want)
	}
	if !permissions["exec"].Features.AllowPipelines {
		t.Fatal("features were not decoded")
	}
}

func TestToolPermissionsRejectsObjectPatterns(t *testing.T) {
	var permissions Permissions
	input := `{"exec":{"patterns":[{"pattern":"^git status$","effect":"allow"}]}}`
	if err := json.Unmarshal([]byte(input), &permissions); err == nil {
		t.Fatal("object pattern was accepted")
	}
}
