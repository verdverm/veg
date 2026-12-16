package policy

import (
	"fmt"
	"sync"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
)

var tokenizerState struct {
	sync.RWMutex
	tokens Truncator
}

func init() {
	tokenizerState.tokens = models.DefaultTokenizer()
}

// Tokenizer returns the single veg-wide tokenizer.
func Tokenizer() Truncator {
	tokenizerState.RLock()
	defer tokenizerState.RUnlock()
	return tokenizerState.tokens
}

// ConfigureTokenizer selects the single veg-wide implementation. HTTP uses
// the named model's resolved endpoint/auth; local supports model lookup with
// an explicit encoding fallback.
func ConfigureTokenizer(cfg config.TokenizerConfig, resolved map[string]config.Model) error {
	provider := cfg.Provider
	if provider == "" {
		provider = "local"
	}
	var tokens Truncator
	switch provider {
	case "local":
		local, err := models.NewLocalTokenizer("", cfg.Local.Encoding)
		if err != nil {
			return fmt.Errorf("configure local tokenizer: %w", err)
		}
		tokens = local
	case "http":
		m, ok := resolved[cfg.HTTP.Model]
		if !ok {
			return fmt.Errorf("http tokenizer model %q not found", cfg.HTTP.Model)
		}
		endpoint := cfg.HTTP.Endpoint
		if endpoint == "" {
			endpoint = m.BaseURL
		}
		tokens = models.NewHTTPTokenizer(m.Id, endpoint, models.NewHeaderConfig(m))
	default:
		return fmt.Errorf("unknown tokenizer provider %q", provider)
	}
	tokenizerState.Lock()
	tokenizerState.tokens = tokens
	tokenizerState.Unlock()
	return nil
}
