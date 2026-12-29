// Package enrich performs pure feature decode and node collection over
// already-loaded veg nodes. It must not import pkg/runtime or pkg/gen/cmd.
package enrich

import (
	"time"

	"cuelang.org/go/cue"

	"github.com/verdverm/veg/pkg/agent"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/datamodel"
	"github.com/verdverm/veg/pkg/env"
	"github.com/verdverm/veg/pkg/flow/flow"
	"github.com/verdverm/veg/pkg/gen"
	"github.com/verdverm/veg/pkg/veg"
)

// Options supplies explicit inputs for eager enrichment. Every pass runs
// unconditionally over all collected features.
type Options struct {
	// Cwd is the working directory used to locate cfg.EmbedDir for templates.
	// Defaults to "." when empty.
	Cwd string
	// RootModuleName is recorded on enriched generators.
	RootModuleName string
	// Value is the root CUE value after Load, used for datamodel fill-back and
	// generator decoding.
	Value cue.Value
	// Gen supplies generator decode settings.
	Gen GenOptions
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
	Timings       map[string]time.Duration
}

// All runs one unconditional enrichment pass in feature dependency order:
// agentic, env/flow collection, datamodel, then generator decode.
func All(nodes []*veg.Node[any], opts Options) (*Result, error) {
	timings := make(map[string]time.Duration)

	start := time.Now()
	agentics := Agentics(nodes)
	cfg := agentconfig.NewConfig()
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
	timings["enrich/agent"] = time.Since(start)

	start = time.Now()
	envs := Envs(nodes)
	timings["enrich/env"] = time.Since(start)

	start = time.Now()
	flows := Flows(nodes)
	timings["enrich/flow"] = time.Since(start)

	start = time.Now()
	dms := Datamodels(nodes)
	rootVal, err := DecodeDatamodels(dms, opts.Value)
	if err != nil {
		return nil, err
	}
	timings["enrich/data"] = time.Since(start)

	start = time.Now()
	if opts.Gen.RootModuleName == "" {
		opts.Gen.RootModuleName = opts.RootModuleName
	}
	gens := Generators(nodes, opts.RootModuleName)
	gens, err = DecodeGenerators(gens, rootVal, opts.Gen)
	if err != nil {
		return nil, err
	}
	timings["enrich/gen"] = time.Since(start)

	return &Result{
		Agentics:      agentics,
		AgenticConfig: cfg,
		Envs:          envs,
		Flows:         flows,
		Datamodels:    dms,
		Generators:    gens,
		Value:         rootVal,
		Timings:       timings,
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
