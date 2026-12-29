package cmd

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/mattn/go-zglob"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/flow/flow"
	"github.com/verdverm/veg/pkg/runtime"
)

// gen.Runtime extends the common runtime.Runtime
type Runtime struct {
	*runtime.Runtime

	// Setup options
	FlowFlags flags.FlowPflagpole
}

func NewFlowRuntime(RT *runtime.Runtime, cflags flags.FlowPflagpole) *Runtime {
	return &Runtime{
		Runtime:   RT,
		FlowFlags: cflags,
	}

}

func prepRuntime(args []string, rflags flags.RootPflagpole, cflags flags.FlowPflagpole) (*Runtime, error) {
	// unsugar the @flow-names into popts
	var entries, flowArgs, tagArgs []string
	for _, e := range args {
		if strings.HasPrefix(e, "@") {
			flowArgs = append(flowArgs, strings.TrimPrefix(e, "@"))
		} else if strings.HasPrefix(e, "+") {
			tagArgs = append(tagArgs, strings.TrimPrefix(e, "+"))
		} else {
			entries = append(entries, e)
		}
	}

	// update entrypoints and Flow flags
	rflags.Tags = append(rflags.Tags, tagArgs...)
	cflags.Flow = append(cflags.Flow, flowArgs...)

	if rflags.Verbosity > 0 {
		fmt.Println("flow modified inputs", entries, cflags.Flow, rflags.Tags)
	}

	// create our core runtime
	r, err := runtime.New(entries, rflags)
	if err != nil {
		return nil, err
	}

	// upgrade to a generator runtime
	R := NewFlowRuntime(r, cflags)

	err = R.Load()
	if err != nil {
		return R, cuetils.ExpandCueError(err)
	}

	if R.Value.Err() != nil {
		fmt.Println("prepRuntime Error:", R.Value.Err())
		return R, cuetils.ExpandCueError(R.Value.Validate())
	}

	if err = R.Enrich(); err != nil {
		return R, cuetils.ExpandCueError(err)
	}
	R.Workflows = filterWorkflows(R.Workflows, workflowName, cflags.Flow)

	// log cue dirs
	if R.Flags.Verbosity > 1 {
		fmt.Println("CueDirs:", R.CueModuleRoot, R.WorkingDir, R.CwdToRoot)
	}
	if len(R.Workflows) == 0 {
		return R, fmt.Errorf("no workflows found")
	}

	return R, nil
}

func workflowName(w *flow.Flow) string { return w.Veg.Metadata.Name }

func filterWorkflows(items []*flow.Flow, nameFn func(*flow.Flow) string, patterns []string) []*flow.Flow {
	if len(patterns) == 0 {
		return items
	}
	keep := func(name string) bool {
		for _, d := range patterns {
			if strings.HasPrefix(d, "/") && strings.HasSuffix(d, "/") {
				if match, err := regexp.MatchString(d, name); err == nil && match {
					return true
				}
			} else if strings.Contains(d, "*") {
				if match, err := zglob.Match(d, name); err == nil && match {
					return true
				}
			} else if strings.HasPrefix(name, d) {
				return true
			}
		}
		return false
	}
	out := make([]*flow.Flow, 0, len(items))
	for _, item := range items {
		if keep(nameFn(item)) {
			out = append(out, item)
		}
	}
	return out
}
