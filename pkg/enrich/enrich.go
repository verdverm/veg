// Package enrich performs pure feature decode and node collection over
// already-loaded veg nodes. It must not import pkg/runtime or pkg/gen/cmd.
package enrich

import (
	"cuelang.org/go/cue"

	"github.com/verdverm/veg/pkg/agent"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/datamodel"
	"github.com/verdverm/veg/pkg/env"
	"github.com/verdverm/veg/pkg/flow/flow"
	"github.com/verdverm/veg/pkg/gen"
	"github.com/verdverm/veg/pkg/veg"
)

// Options supplies explicit inputs for eager enrichment. Node collection is
// unfiltered; datamodel history/value decode and generator decode are enabled
// through explicit options.
type Options struct {
	// Cwd is the working directory used to locate cfg.EmbedDir for templates.
	// Defaults to "" (relative to the process working directory).
	Cwd string
	// RootModuleName is recorded on enriched generators.
	RootModuleName string
	// Value is the root CUE value after Load, used for datamodel fill-back and
	// generator decoding when DecodeDatamodels or Gen is set.
	Value cue.Value
	// DecodeDatamodels runs LoadHistory + CalcDiffs on collected datamodels.
	DecodeDatamodels bool
	// EnrichDatamodelValue also runs EnrichValue and fills enriched values back
	// into Value (used by generator decode). Requires DecodeDatamodels.
	EnrichDatamodelValue bool
	// Gen enables generator DecodeFromCUE when non-nil. Generator collection
	// still happens when nil, without decoding.
	Gen *GenOptions
	// SkipAgenticConfig collects agentic nodes without decoding agentic config
	// or importing templates (for non-agent commands).
	SkipAgenticConfig bool
}

// Result holds enriched collections and the decoded agentic config.
type Result struct {
	Agentics      []*agent.Agentic
	AgenticConfig *agentconfig.Config
	Envs          []*env.Env
	Flows         []*flow.Flow
	Datamodels    []*datamodel.Datamodel
	Generators    []*gen.Generator
	Value         cue.Value
}

// All runs eager enrichment in feature dependency order: agentic, env, flow,
// datamodel (history/diffs and optional value fill-back), then generator decode.
func All(nodes []*veg.Node[any], opts Options) (*Result, error) {
	var cfg *agentconfig.Config
	agentics := Agentics(nodes)
	if !opts.SkipAgenticConfig {
		cfg = agentconfig.NewConfig()
		if err := agentconfig.DecodeAgentics(cfg, agentics); err != nil {
			return nil, err
		}
		cwd := opts.Cwd
		if cwd == "" {
			cwd = "."
		}
		if err := agentconfig.PrepareTemplates(cfg, cwd); err != nil {
			return nil, err
		}
	}

	dms := Datamodels(nodes)
	rootVal := opts.Value
	if opts.DecodeDatamodels {
		var err error
		rootVal, err = DecodeDatamodels(dms, rootVal, opts.EnrichDatamodelValue)
		if err != nil {
			return nil, err
		}
	}

	gens := Generators(nodes, opts.RootModuleName)
	if opts.Gen != nil {
		var err error
		gens, err = DecodeGenerators(gens, rootVal, *opts.Gen)
		if err != nil {
			return nil, err
		}
	}

	return &Result{
		Agentics:      agentics,
		AgenticConfig: cfg,
		Envs:          Envs(nodes),
		Flows:         Flows(nodes),
		Datamodels:    dms,
		Generators:    gens,
		Value:         rootVal,
	}, nil
}

// Agentics collects @agentic root nodes.
func Agentics(nodes []*veg.Node[any]) []*agent.Agentic {
	cs := []*agent.Agentic{}
	for _, node := range nodes {
		if node.Veg.Agentic.Root {
			cs = append(cs, &agent.Agentic{Node: node})
		}
	}
	return cs
}

// Envs collects @env root nodes.
func Envs(nodes []*veg.Node[any]) []*env.Env {
	cs := []*env.Env{}
	for _, node := range nodes {
		if node.Veg.Env.Root {
			cs = append(cs, &env.Env{Node: node})
		}
	}
	return cs
}

// Flows collects @flow root nodes.
func Flows(nodes []*veg.Node[any]) []*flow.Flow {
	fs := []*flow.Flow{}
	for _, node := range nodes {
		if node.Veg.Flow.Root {
			u := veg.Upgrade[any, flow.Flow](node, func(n *veg.Node[flow.Flow]) *flow.Flow {
				return flow.NewFlow(n)
			}, nil)
			f := u.T
			f.Node = u
			fs = append(fs, f)
		}
	}
	return fs
}

// Datamodels collects top-level @datamodel root nodes.
func Datamodels(nodes []*veg.Node[any]) []*datamodel.Datamodel {
	dms := []*datamodel.Datamodel{}
	for _, node := range nodes {
		if node.Veg.Datamodel.Root && node.Parent == nil {
			dm := veg.Upgrade[any, datamodel.Value](node, func(n *veg.Node[datamodel.Value]) *datamodel.Value {
				v := new(datamodel.Value)
				v.Node = n
				v.Snapshot = new(datamodel.Snapshot)
				return v
			}, nil)
			dms = append(dms, &datamodel.Datamodel{Node: dm})
		}
	}
	return dms
}

// Generators collects @gen root nodes without running template discovery
// or watch setup (that stays in generator execution).
func Generators(nodes []*veg.Node[any], rootModuleName string) []*gen.Generator {
	gens := []*gen.Generator{}
	for _, node := range nodes {
		if node.Veg.Gen.Root {
			u := veg.Upgrade[any, gen.Generator](node, func(n *veg.Node[gen.Generator]) *gen.Generator {
				v := gen.NewGenerator(n)
				v.RootModuleName = rootModuleName
				return v
			}, nil)
			g := u.T
			g.Node = u
			gens = append(gens, g)
		}
	}
	return gens
}
