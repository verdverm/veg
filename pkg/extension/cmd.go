package extension

import (
	"fmt"
	"os"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	aruntime "github.com/verdverm/veg/pkg/agent/runtime"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/runtime"
)

func Run(args []string, rflags flags.RootPflagpole) error {
	// create our core runtime
	r, err := runtime.New(args, rflags)
	if err != nil {
		return fmt.Errorf("failed to create veg runtime: %v", err)
	}

	err = r.Load()
	if err != nil {
		return cuetils.ExpandCueError(err)
	}

	// fmt.Println("R.Agentics:", len(r.Agentics))

	err = r.InitServices()
	if err != nil {
		return fmt.Errorf("failed to init services: %v", err)
	}

	err = r.EnrichAgentic(nil, AgenticEnricher)
	if err != nil {
		return err
	}

	cfg := agentconfig.NewConfig()
	if err := agentconfig.DecodeAgentics(cfg, r.Agentics); err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	if err := agentconfig.PrepareTemplates(cfg, cwd); err != nil {
		return err
	}
	ar, err := aruntime.NewRuntime(aruntime.Params{
		DB:     r.DB,
		Config: cfg,
	})
	if err != nil {
		return fmt.Errorf("failed to create agent runtime: %v", err)
	}
	if err := ar.SetupModels(); err != nil {
		return err
	}
	if err := ar.SetupTokenizer(); err != nil {
		ar.Close()
		return err
	}
	if err := ar.RecoverPrompts(r.Ctx); err != nil {
		ar.Close()
		return fmt.Errorf("failed to recover interrupted prompts: %v", err)
	}
	ar.StartModelInfoFetch()

	// fmt.Println("BR.Agentics:", len(ar.Agentics))
	// TODO(runtime-cleanup): extension/API/WS serving is unused and disabled.
	// Delete the ws/ar.Run block when veg server supersedes pkg/extension.
	// ws.SetupHandlers(ar)
	// return ar.Run()
	return nil
}

func AgenticEnricher(R *runtime.Runtime, e *agent.Agentic) error {
	// no-op for now
	return nil
}
