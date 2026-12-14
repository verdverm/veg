package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPTokenizer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tokenize" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		var request struct {
			Model            string `json:"model"`
			Prompt           string `json:"prompt"`
			AddSpecialTokens bool   `json:"add_special_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Model != "qwen" || request.Prompt != "hello" || request.AddSpecialTokens {
			t.Fatalf("request = %+v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"count": 2}`)
	}))
	defer server.Close()

	tokenizer := NewHTTPTokenizer("qwen", server.URL+"/v1", HeaderConfig{})
	count, err := tokenizer.CountTokens(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}
}

// A codec that fails to load must degrade to a byte-based tokenizer rather than
// leaving a nil codec behind and panicking on the first use.
func TestTokenizerDegradesWhenCodecFailsToLoad(t *testing.T) {
	original := newLocalTokenizer
	defer func() { newLocalTokenizer = original }()
	newLocalTokenizer = func(string, string) (*LocalTokenizer, error) {
		return nil, errors.New("codec unavailable")
	}

	fallback := DefaultTokenizer()
	if fallback == nil {
		t.Fatal("DefaultTokenizer returned nil")
	}
	count, err := fallback.CountTokens(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if count != len("hello") {
		t.Fatalf("byte fallback count = %d, want %d", count, len("hello"))
	}
	kept, counted, originalCount, err := fallback.Truncate(context.Background(), "héllo world", 3)
	if err != nil {
		t.Fatal(err)
	}
	if kept != "hé" || counted != 3 || originalCount != len("héllo world") {
		t.Fatalf("byte fallback truncate = %q, %d, %d", kept, counted, originalCount)
	}

	httpTokenizer := NewHTTPTokenizer("qwen", "http://example.invalid", HeaderConfig{})
	if httpTokenizer.local == nil {
		t.Fatal("HTTP tokenizer kept a nil local codec")
	}
	if _, _, _, err := httpTokenizer.Truncate(context.Background(), "hello world", 1); err != nil {
		t.Fatalf("HTTP tokenizer truncate with fallback codec: %v", err)
	}
}
