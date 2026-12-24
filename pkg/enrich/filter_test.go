package enrich

import "testing"

func TestKeepPattern(t *testing.T) {
	cases := []struct {
		name     string
		patterns []string
		want     bool
	}{
		{"foo", nil, true},
		{"foobar", []string{"foo"}, true},
		{"barfoo", []string{"foo"}, false},
		{"bar/foo/", []string{"/foo/"}, true},
		{"barfoo", []string{"/foo/"}, false},
		{"foobar", []string{"/foo$"}, false},
		{"foo-gen", []string{"foo*"}, true},
		{"other", []string{"foo*", "bar"}, false},
	}
	for _, tc := range cases {
		if got := KeepPattern(tc.name, tc.patterns); got != tc.want {
			t.Errorf("KeepPattern(%q, %v) = %v, want %v", tc.name, tc.patterns, got, tc.want)
		}
	}
}

func TestAllSkipAgenticConfig(t *testing.T) {
	res, err := All(nil, Options{SkipAgenticConfig: true})
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if res.AgenticConfig != nil {
		t.Fatal("expected nil AgenticConfig when SkipAgenticConfig is set")
	}
	res, err = All(nil, Options{})
	if err != nil {
		t.Fatalf("All default: %v", err)
	}
	if res.AgenticConfig == nil {
		t.Fatal("expected non-nil AgenticConfig by default")
	}
}
