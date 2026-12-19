// Package cmd adapts the `veg web` CLI surface to the web operations. It owns
// loading the project `.veg` configuration through the core veg runtime, then
// hands the decoded settings plus the flag values to pkg/web/cli.
package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/runtime"
	webcli "github.com/verdverm/veg/pkg/web/cli"
)

// prepRuntime loads the project `.veg` directory through the core runtime so
// the `web` configuration (schemas/web.#Web, #veg web) is decoded into
// config.Veg.Web. Returns nil when there is no project configuration; callers
// then run on the built-in defaults.
func prepRuntime(rflags flags.RootPflagpole) (*runtime.Runtime, error) {
	root, err := cuetils.FindModuleAbsPath("")
	if err != nil {
		return nil, err
	}
	if root == "" {
		return nil, nil
	}

	vegDir := filepath.Join(root, ".veg")
	if info, err := os.Stat(vegDir); err != nil || !info.IsDir() {
		return nil, nil
	}

	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(cwd, vegDir)
	if err != nil {
		return nil, err
	}
	// CUE needs a leading ./ or ../ relative path
	if !strings.HasPrefix(rel, "./") && !strings.HasPrefix(rel, "../") {
		rel = "./" + rel
	}

	if rflags.Package == "" {
		rflags.Package = "config"
	}

	R, err := runtime.New([]string{rel}, rflags)
	if err != nil {
		return nil, fmt.Errorf("while loading project configuration: %w", err)
	}
	if err := R.Load(); err != nil {
		return nil, cuetils.ExpandCueError(err)
	}

	return R, nil
}

// prepare resolves the runtime, the web settings, and the shared flags.
func prepare(rflags flags.RootPflagpole, wflags flags.WebPflagpole) (*webcli.Settings, webcli.Flags, error) {
	_, err := prepRuntime(rflags)
	if err != nil {
		return nil, webcli.Flags{}, err
	}

	// The runtime decoded `web` into config.Veg.Web during Load, over the
	// built-in defaults. Provider credentials still fall back to env vars.
	settings := webcli.LoadSettings()
	fl := webcli.Flags{
		ProviderGroup:   wflags.ProviderGroup,
		SearchProvider:  wflags.SearchProvider,
		BrowserProvider: wflags.BrowserProvider,
		NoPersist:       wflags.NoPersist,
		PersistDir:      wflags.PersistDir,
		Caller:          wflags.Caller,
	}

	return settings, fl, nil
}

// Search runs `veg web search`.
func Search(args []string, rflags flags.RootPflagpole, wflags flags.WebPflagpole, sflags flags.Web__SearchFlagpole) error {
	if len(args) != 1 {
		return fmt.Errorf("search requires exactly one query argument")
	}

	settings, fl, err := prepare(rflags, wflags)
	if err != nil {
		return err
	}

	params := webcli.SearchParams{
		Query:             args[0],
		Limit:             sflags.Limit,
		Type:              sflags.Type,
		Text:              sflags.Text,
		Highlights:        sflags.Highlights,
		MaxChars:          sflags.MaxChars,
		JSON:              sflags.JSON,
		NoAutoprompt:      sflags.NoAutoprompt,
		Domains:           sflags.Domains,
		ExcludeDomains:    sflags.ExcludeDomains,
		DateStart:         sflags.DateStart,
		DateEnd:           sflags.DateEnd,
		AdditionalQueries: sflags.AdditionalQueries,
		Category:          sflags.Category,
		Dedup:             sflags.Dedup,
	}

	return webcli.Search(context.Background(), os.Stdout, os.Stderr, settings, fl, params)
}

// Fetch runs `veg web fetch`.
func Fetch(args []string, rflags flags.RootPflagpole, wflags flags.WebPflagpole, fflags flags.Web__FetchFlagpole) error {
	if len(args) < 1 {
		return fmt.Errorf("fetch requires at least one URL argument")
	}

	settings, fl, err := prepare(rflags, wflags)
	if err != nil {
		return err
	}

	params := webcli.FetchParams{
		URLs:     args,
		Format:   fflags.Format,
		MaxChars: fflags.MaxChars,
		Output:   fflags.Output,
		Outdir:   fflags.Outdir,
		JSON:     fflags.JSON,
		MaxAge:   fflags.MaxAge,
	}

	return webcli.Fetch(context.Background(), os.Stdout, os.Stderr, settings, fl, params)
}

// Crawl runs `veg web crawl`.
func Crawl(args []string, rflags flags.RootPflagpole, wflags flags.WebPflagpole, cflags flags.Web__CrawlFlagpole) error {
	if len(args) != 1 {
		return fmt.Errorf("crawl requires exactly one URL argument")
	}

	settings, fl, err := prepare(rflags, wflags)
	if err != nil {
		return err
	}

	params := webcli.CrawlParams{
		StartURL:   args[0],
		Depth:      cflags.Depth,
		MaxPages:   cflags.MaxPages,
		SameDomain: cflags.SameDomain,
		Include:    cflags.Include,
		Exclude:    cflags.Exclude,
		JSON:       cflags.JSON,
	}

	return webcli.Crawl(context.Background(), os.Stdout, os.Stderr, settings, fl, params)
}
