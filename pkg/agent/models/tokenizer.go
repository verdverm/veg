package models

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Tokenizer counts text with the tokenizer belonging to the selected model.
type Tokenizer interface {
	CountTokens(context.Context, string) (int, error)
}

type HTTPTokenizer struct {
	model   string
	baseURL string
	client  *http.Client
}

func NewHTTPTokenizer(modelName, baseURL string, headers HeaderConfig) *HTTPTokenizer {
	client := &http.Client{Transport: middlewareTransport{config: headers, base: http.DefaultTransport}}
	client.Timeout = 30 * time.Second
	return &HTTPTokenizer{
		model:   modelName,
		baseURL: strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/v1"),
		client:  client,
	}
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
