package web

import (
	"errors"
	"fmt"
)

var (
	ErrNotSupported          = errors.New("veg/web: operation not supported by provider")
	ErrProviderNotFound      = errors.New("veg/web: provider not found in registry")
	ErrProviderNotConfigured = errors.New("veg/web: provider referenced by group but not configured")
	ErrBrowserNotAvailable   = errors.New("veg/web: browser not available on this machine")
	ErrAuthMissing           = errors.New("veg/web: required credentials not set — check env vars")
	ErrAuthFailed            = errors.New("veg/web: authentication failed")
	ErrRateLimited           = errors.New("veg/web: rate limited by provider")
	ErrTimeout               = errors.New("veg/web: request timed out")
	ErrSSRFBlocked           = errors.New("veg/web: request blocked — private/internal IP")
)

type ProviderError struct {
	Provider string
	Err      error
	Detail   string
}

func (e *ProviderError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("veg/web: %s: %s: %v", e.Provider, e.Detail, e.Err)
	}
	return fmt.Sprintf("veg/web: %s: %v", e.Provider, e.Err)
}

func (e *ProviderError) Unwrap() error {
	return e.Err
}

func WrapProviderError(provider, detail string, err error) error {
	if err == nil {
		return nil
	}
	return &ProviderError{
		Provider: provider,
		Err:      err,
		Detail:   detail,
	}
}
