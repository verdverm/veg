// Package models provides model constructors for the agent runtime.
//
// Models are OpenAI-compatible: the LLM traffic goes to a user-run gateway
// that holds the credentials. veg itself never talks to Google auth.
package models

import (
	"context"
	"os"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/openaimodel"
)

// OpenAI returns an upstream OpenAI-compatible model using the Responses API
// against the given gateway base URL. Responses exposes reasoning streams and
// tool calls through one persistent response. Credentials live at the gateway,
// so the API key here is only a placeholder unless the gateway passes one
// through.
func OpenAI(ctx context.Context, modelName, baseURL string, headers HeaderConfig) (model.LLM, error) {
	apiKey := ""
	if headers.AuthHeader == "Authorization" && headers.AuthEnvVar != "" {
		apiKey = os.Getenv(headers.AuthEnvVar)
	}
	return openaimodel.NewModel(ctx, modelName, &openaimodel.ClientConfig{
		APIKey:     apiKey,
		BaseURL:    baseURL,
		API:        openaimodel.APIResponses,
		HTTPClient: newHTTPClient(headers),
	})
}
