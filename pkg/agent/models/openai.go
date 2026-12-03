// Package models provides model constructors for the agent runtime.
//
// Models are OpenAI-compatible: the LLM traffic goes to a user-run gateway
// that holds the credentials. veg itself never talks to Google auth.
package models

import (
	"context"
	"net/http"
	"os"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/openaimodel"
)

// OpenAI returns an upstream OpenAI-compatible model using the Responses API
// against the given gateway base URL. Responses exposes reasoning streams and
// tool calls through one persistent response. Credentials live at the gateway,
// so the API key here is only a placeholder unless the gateway passes one
// through.
func OpenAI(ctx context.Context, modelName, baseURL string) (model.LLM, error) {
	apiKey := os.Getenv("OPENAI_API_KEY")
	return openaimodel.NewModel(ctx, modelName, &openaimodel.ClientConfig{
		APIKey:     apiKey,
		BaseURL:    baseURL,
		API:        openaimodel.APIResponses,
		HTTPClient: &http.Client{Transport: sessionIDTransport{base: http.DefaultTransport}},
	})
}

type sessionIDTransport struct {
	base http.RoundTripper
}

func (t sessionIDTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if identity, ok := agent.IdentityFromContext(req.Context()); ok && identity.SessionID != "" {
		req = req.Clone(req.Context())
		req.Header.Set("X-Session-ID", identity.SessionID)
	}
	return t.base.RoundTrip(req)
}
