package cache

import (
	"fmt"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

var errCacheRemoved = fmt.Errorf("cache tools have been removed")

type CacheRemoveArgs struct {
	Key string `json:"key"` // path to a directory
}
type CacheResult struct {
	Key    string `json:"key"`    // path to a directory
	Status string `json:"status"` // "ok" or "error"
	Error  string `json:"error,omitempty"`
}

func cacheError(key string, err error) CacheResult {
	return CacheResult{Key: key, Status: "error", Error: err.Error()}
}

func CacheRemove(name, description string) (tool.Tool, error) {
	handler := func(ctx agent.Context, input CacheRemoveArgs) (CacheResult, error) {
		return cacheError(input.Key, errCacheRemoved), nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

type CacheWriteArgs struct {
	Key   string `json:"key"`   // path to a directory
	Value string `json:"value"` // path to a directory
}

func CacheWrite(name, description string) (tool.Tool, error) {
	handler := func(ctx agent.Context, input CacheWriteArgs) (CacheResult, error) {
		return cacheError(input.Key, errCacheRemoved), nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

type CacheEditArgs struct {
	Key string `json:"key"` // path to a file
	Old string `json:"old_string"`
	New string `json:"new_string"`
	Exp int    `json:"expected replacements,omitempty"` // defaults to 1 if not set
}

func CacheEdit(name, description string) (tool.Tool, error) {
	handler := func(ctx agent.Context, input CacheEditArgs) (CacheResult, error) {
		return cacheError(input.Key, errCacheRemoved), nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}
