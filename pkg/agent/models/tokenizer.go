package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	tiktoken "github.com/tiktoken-go/tokenizer"
)

// Tokenizer counts text with the tokenizer belonging to the selected model.
type Tokenizer interface {
	CountTokens(context.Context, string) (int, error)
}

type Truncator interface {
	Tokenizer
	Truncate(context.Context, string, int) (string, int, int, error)
}

// LocalTokenizer uses an embedded codec and makes no network requests.
type LocalTokenizer struct {
	Codec tiktoken.Codec
}

func NewLocalTokenizer(modelName, encoding string) (*LocalTokenizer, error) {
	var codec tiktoken.Codec
	var err error
	if modelName != "" {
		codec, err = tiktoken.ForModel(tiktoken.Model(modelName))
		if err != nil && !errors.Is(err, tiktoken.ErrModelNotSupported) {
			return nil, err
		}
	}
	if codec == nil {
		if encoding == "" {
			encoding = "o200k_base"
		}
		codec, err = tiktoken.Get(tiktoken.Encoding(encoding))
		if err != nil {
			return nil, err
		}
	}
	return &LocalTokenizer{Codec: codec}, nil
}

// byteTokenizer degrades gracefully when no codec can be loaded: it counts
// bytes and truncates on a rune boundary instead of dereferencing a nil codec.
type byteTokenizer struct{}

func (byteTokenizer) CountTokens(_ context.Context, text string) (int, error) {
	return len(text), nil
}

func (byteTokenizer) Truncate(_ context.Context, text string, max int) (string, int, int, error) {
	original := len(text)
	if max < 0 || original <= max {
		return text, original, original, nil
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut], cut, original, nil
}

// newLocalTokenizer is the codec constructor; tests replace it to exercise
// codec load failures.
var newLocalTokenizer = NewLocalTokenizer

// DefaultTokenizer returns the embedded local tokenizer, degrading to a
// byte-based tokenizer when no codec can be loaded.
func DefaultTokenizer() Truncator {
	if local, err := newLocalTokenizer("", "o200k_base"); err == nil {
		return local
	}
	return byteTokenizer{}
}

func (t *LocalTokenizer) CountTokens(_ context.Context, text string) (int, error) {
	return t.Codec.Count(text)
}

func (t *LocalTokenizer) Truncate(_ context.Context, text string, max int) (string, int, int, error) {
	ids, _, err := t.Codec.Encode(text)
	if err != nil {
		return "", 0, 0, err
	}
	original := len(ids)
	if max < 0 || original <= max {
		return text, original, original, nil
	}
	truncated, err := t.Codec.Decode(ids[:max])
	return truncated, max, original, err
}

// HTTPTokenizer can count remotely. Prefix truncation uses a local codec so
// tool output handling does not require repeated network round trips.
type HTTPTokenizer struct {
	local   Truncator
	model   string
	baseURL string
	client  *http.Client
}

func NewHTTPTokenizer(modelName, baseURL string, headers HeaderConfig) *HTTPTokenizer {
	client := &http.Client{Transport: middlewareTransport{config: headers, base: http.DefaultTransport}}
	client.Timeout = 30 * time.Second
	var local Truncator
	if t, err := newLocalTokenizer(modelName, "o200k_base"); err == nil {
		local = t
	} else if t, err := newLocalTokenizer("", "o200k_base"); err == nil {
		local = t
	} else {
		local = byteTokenizer{}
	}
	return &HTTPTokenizer{
		local:   local,
		model:   modelName,
		baseURL: strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/v1"),
		client:  client,
	}
}

func (t *HTTPTokenizer) Truncate(ctx context.Context, text string, max int) (string, int, int, error) {
	return t.local.Truncate(ctx, text, max)
}

// CountTokens uses the provider's /tokenize endpoint. Special tokens are disabled for
// isolated tool results; chat template tokens belong to the whole request.
func (t *HTTPTokenizer) CountTokens(ctx context.Context, text string) (int, error) {
	body, err := json.Marshal(map[string]any{
		"model":              t.model,
		"prompt":             text,
		"add_special_tokens": false,
	})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.baseURL+"/tokenize", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("tokenize %s: %s", t.model, resp.Status)
	}
	var result struct {
		Count int `json:"count"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, err
	}
	return result.Count, nil
}
