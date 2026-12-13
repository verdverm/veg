package models

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

const gatewayPayload = `{
 "object": "list",
 "data": [
  {"id":"gemma-dense","object":"model","owned_by":"vllm","created":1796437643,"metadata":{"context_window":262144}},
  {"id":"opencode_go/glm-5.3","object":"model","owned_by":"opencode_go","created":1796437643,
   "metadata":{
    "display_name":"GLM-5.3","modes":["chat"],"categories":["text_generation"],
    "context_window":1000000,"max_output_tokens":128000,
    "capabilities":{"function_calling":true,"prompt_caching":true,"reasoning":true,"structured_output":true},
    "pricing":{"currency":"USD","input_per_mtok":1.4,"output_per_mtok":4.4,"cached_input_per_mtok":0.26}
   }},
  {"id":"opencode_go/kimi-k3.1-pro","object":"model","owned_by":"opencode_go","created":1796437643,
   "metadata":{
    "display_name":"kimi-k3.1-pro","modes":["chat"],
    "context_window":1000000,"max_output_tokens":262144,
    "capabilities":{"function_calling":true,"prompt_caching":true,"reasoning":true},
    "pricing":{"currency":"USD","input_per_mtok":2,"output_per_mtok":10,"cached_input_per_mtok":0.2,"cache_write_per_mtok":2}
   }},
  {"id":"small","object":"model","owned_by":"vllm","created":1796437643}
 ]
}`

func TestParseModelInfoGatewayShape(t *testing.T) {
	var parsed upstreamModels
	if err := json.Unmarshal([]byte(gatewayPayload), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	infos := map[string]*ModelInfo{}
	for _, m := range parsed.Data {
		if m.ID == "" {
			continue
		}
		infos[m.ID] = m.modelInfo()
	}

	glm := infos["opencode_go/glm-5.3"]
	if glm == nil {
		t.Fatal("missing opencode_go/glm-5.3")
	}
	if glm.ContextWindow != 1_000_000 {
		t.Errorf("ContextWindow = %d, want 1000000", glm.ContextWindow)
	}
	if glm.MaxOutputTokens != 128_000 {
		t.Errorf("MaxOutputTokens = %d, want 128000", glm.MaxOutputTokens)
	}
	if glm.InputCostPerToken != 1.4e-6 {
		t.Errorf("InputCostPerToken = %g, want 1.4e-6", glm.InputCostPerToken)
	}
	if glm.OutputCostPerToken != 4.4e-6 {
		t.Errorf("OutputCostPerToken = %g, want 4.4e-6", glm.OutputCostPerToken)
	}
	if glm.CacheReadCostPerToken != 0.26e-6 {
		t.Errorf("CacheReadCostPerToken = %g, want 0.26e-6", glm.CacheReadCostPerToken)
	}
	if !glm.Reasoning {
		t.Errorf("Reasoning = false, want true")
	}

	kimi := infos["opencode_go/kimi-k3.1-pro"]
	if kimi == nil {
		t.Fatal("missing opencode_go/kimi-k3.1-pro")
	}
	if kimi.CacheWriteCostPerToken != 2e-6 {
		t.Errorf("CacheWriteCostPerToken = %g, want 2e-6", kimi.CacheWriteCostPerToken)
	}

	gemma := infos["gemma-dense"]
	if gemma == nil {
		t.Fatal("missing gemma-dense")
	}
	if gemma.ContextWindow != 262_144 {
		t.Errorf("ContextWindow = %d, want 262144", gemma.ContextWindow)
	}
	if gemma.InputCostPerToken != 0 {
		t.Errorf("InputCostPerToken = %g, want 0 (unreported)", gemma.InputCostPerToken)
	}

	small := infos["small"]
	if small == nil {
		t.Fatal("missing small")
	}
	if small.ContextWindow != 0 || small.InputCostPerToken != 0 {
		t.Errorf("plain entry should have no metadata, got %+v", *small)
	}
}

func TestFetchModelInfosLive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %q, want /v1/models", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(gatewayPayload))
	}))
	defer srv.Close()

	// dedup: same URL twice yields one entry
	out := FetchModelInfos(context.Background(), []Upstream{
		{BaseURL: srv.URL + "/v1"},
		{BaseURL: srv.URL + "/v1/"},
	})
	infos, ok := out[srv.URL+"/v1"]
	if !ok {
		t.Fatalf("missing entry for %q; got %v", srv.URL+"/v1", out)
	}
	if len(infos) != 4 {
		t.Errorf("len(infos) = %d, want 4", len(infos))
	}

	// failing upstream is skipped, not fatal
	out = FetchModelInfos(context.Background(), []Upstream{{BaseURL: srv.URL + "/v1"}, {BaseURL: "http://127.0.0.1:1/v1"}})
	if _, ok := out[srv.URL+"/v1"]; !ok {
		t.Error("working upstream dropped when another failed")
	}
}

func TestFetchModelInfosAuthHeader(t *testing.T) {
	const envVar = "VEG_TEST_INFO_AUTH"
	var got string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r.Header.Get("Authorization")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()
	t.Setenv(envVar, "secret-key")

	headers := HeaderConfig{
		AuthHeader: "Authorization",
		AuthEnvVar: envVar,
		AuthPrefix: "Token ",
		Headers:    map[string]string{"X-Extra": "yes"},
	}
	_ = FetchModelInfos(context.Background(), []Upstream{{BaseURL: srv.URL + "/v1", Headers: headers}})

	mu.Lock()
	defer mu.Unlock()
	if got != "Token secret-key" {
		t.Errorf("Authorization = %q, want %q", got, "Token secret-key")
	}
}
