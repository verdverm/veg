package cmd

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"cuelang.org/go/cue"
	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	aruntime "github.com/verdverm/veg/pkg/agent/runtime"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/runtime"
)

type agentFilter func(*agent.Agentic) bool

// ErrNoMatches is returned by commonStart when no agentics match the
// given args and flags. Callers that operate on configured defaults
// (chat) can ignore it and use the agent runtime directly.
var ErrNoMatches = errors.New("no matches found for given args and flags")

func prepRuntime(args []string, rflags flags.RootPflagpole) (*runtime.Runtime, *aruntime.Runtime, error) {

	// create our core runtime
	r, err := runtime.New(args, rflags)
	if err != nil {
		return nil, nil, err
	}

	err = r.Load()
	if err != nil {
		return nil, nil, cuetils.ExpandCueError(err)
	}

	err = r.InitServices()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to init services: %v", err)
	}

	err = r.EnrichAgentic(nil, AgenticEnricher)
	if err != nil {
		return nil, nil, err
	}

	if err := r.DaggerInit(); err != nil {
		return nil, nil, fmt.Errorf("failed to init dagger: %w", err)
	}
	cfg := agentconfig.NewConfig()
	if err := agentconfig.DecodeAgentics(cfg, r.Agentics); err != nil {
		return nil, nil, err
	}
	cwd, _ := os.Getwd()
	if err := agentconfig.PrepareTemplates(cfg, cwd); err != nil {
		return nil, nil, err
	}
	ar, err := aruntime.NewRuntime(aruntime.Params{
		Ctx:     context.Background(),
		AppName: "veg",
		DB:      r.DB,
		Config:  cfg,
		Dagger:  r.DAG,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create agent runtime: %v", err)
	}
	if err := ar.SetupModels(); err != nil {
		return nil, nil, err
	}
	if err := ar.SetupTokenizer(); err != nil {
		return nil, nil, err
	}
	ar.StartModelInfoFetch()

	// TODO(runtime-cleanup): WS handlers and server startup are disabled;
	// the TUIs call common.SessionChat directly in-process. Delete the ws
	// wiring when veg server supersedes extension serving.
	// ws.SetupHandlers(ar)
	return r, ar, nil
}

func AgenticEnricher(R *runtime.Runtime, e *agent.Agentic) error {
	// no-op for now
	return nil
}

func commonStart(
	args []string,
	rflags flags.RootPflagpole,
	aflags flags.AgentPflagpole,
	filters ...agentFilter,
) (
	R *runtime.Runtime,
	AR *aruntime.Runtime,
	matches []*agent.Agentic,
	err error,
) {
	args, cueargs := cuetils.PercentSplitArgs(args)

	// check the runtime first before starting dagger
	R, AR, err = prepRuntime(cueargs, rflags)
	if err != nil {
		return R, AR, nil, err
	}

	agentics := R.Agentics

	pkg := R.CueConfig.Package
	if pkg == "" {
		pkg = R.BuildInstances[0].PkgName
	}

	if len(rflags.Expression) > 0 {
		disco := make(map[int]*agent.Agentic)
		for _, ex := range rflags.Expression {
			v := cuetils.GetValByEx(ex, pkg, R.Value)
			if v.Exists() {
				switch ik := v.IncompleteKind(); ik {
				case cue.StructKind:
					vp := v.Path().String()
					for i, ev := range agentics {
						ep := ev.Value.Path().String()
						if strings.HasPrefix(ep, vp) {
							if _, ok := disco[i]; !ok {
								disco[i] = ev
							}
						}
					}
				}
			}
		}
		agentics = slices.Collect(maps.Values(disco))
	}

	// fmt.Println("env.commonStart:", args, pkg, rflags.Expression, len(envs))

	matches = make([]*agent.Agentic, 0)
	for _, e := range agentics {
		// filter for @env() or show all
		if !aflags.ShowAll && !e.Veg.AtMade {
			continue
		}
		name, kind, mname := extractMeta(e)
		if name == "" {
			name = mname
		}
		if name == "" {
			continue
		}
		if name == "hide" || name == "hidden" {
			continue
		}

		if !matchValRegexp(mname, args) {
			continue
		}
		if !matchValRegexp(kind, aflags.Kind) {
			continue
		}

		if len(filters) > 0 {
			ok := false
			for _, f := range filters {
				if f(e) {
					ok = true
					break
				}
			}

			if !ok {
				continue
			}
		}

		// plan to run the thing
		matches = append(matches, e)
	}

	if len(matches) == 0 {
		return R, AR, nil, fmt.Errorf("%w: for given args and flags", ErrNoMatches)
	}

	if len(aflags.Sort) > 0 {
		sort.Slice(matches, func(i, j int) bool {
			lhs, rhs := matches[i], matches[j]
			_, lhsKind, lhsMname := extractMeta(lhs)
			_, rhsKind, rhsMname := extractMeta(rhs)

			for _, s := range aflags.Sort {
				s = strings.ToLower(s)
				var lhsVal, rhsVal string
				var desc bool
				s = strings.TrimPrefix(s, "+")
				if c, cut := strings.CutPrefix(s, "-"); cut {
					s = c
					desc = true
				}
				switch s {
				case "name":
					lhsVal, rhsVal = lhsMname, rhsMname
				case "kind":
					lhsVal, rhsVal = lhsKind, rhsKind
				case "path":
					lhsVal, rhsVal = lhs.Veg.Path, rhs.Veg.Path
				case "z":
					if lhs.Veg.Z != rhs.Veg.Z {
						if desc {
							return lhs.Veg.Z > rhs.Veg.Z
						} else {
							return lhs.Veg.Z < rhs.Veg.Z
						}
					}
				default:
					fmt.Printf("WARN: unknown sort field %q ignored", s)
					continue
				}

				if lhsVal != rhsVal {
					if desc {
						return lhsVal > rhsVal
					} else {
						return lhsVal < rhsVal
					}
				}
			}
			return false
		})
	}

	return R, AR, matches, err
}

func extractMeta(a *agent.Agentic) (aname, akind, mname string) {
	akind = a.Veg.Agentic.Kind
	aname = a.Veg.Agentic.Name
	mname = a.Veg.Metadata.Name
	if aname == "" {
		aname = mname
	}
	if strings.HasPrefix(aname, "\"") && strings.HasSuffix(aname, "\"") {
		aname, _ = strconv.Unquote(aname)
	}
	if strings.HasPrefix(mname, "\"") && strings.HasSuffix(mname, "\"") {
		mname, _ = strconv.Unquote(mname)
	}
	return aname, akind, mname
}

// tries to match val against a list of regexp
// if list is empty, true is returned
func matchValRegexp(val string, res []string) bool {
	if len(res) == 0 {
		return true
	}
	for _, rs := range res {
		re, err := regexp.Compile(rs)
		if err == nil && re.MatchString(val) {
			return true
		}
	}
	return false
}

func isDaggerQueryError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	if !strings.HasPrefix(s, `Post "`) {
		return false
	}
	// find the first quote after Post "
	endIdx := strings.Index(s[6:], `"`)
	if endIdx == -1 {
		return false
	}
	uriStr := s[6 : 6+endIdx]
	u, err := url.Parse(uriStr)
	if err != nil {
		return false
	}
	return u.Path == "/query"
}
