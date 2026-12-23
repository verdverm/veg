package extension

import (
	"fmt"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent"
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

	ar, err := aruntime.NewRuntime(r)
	if err != nil {
		return fmt.Errorf("failed to create agent runtime: %v", err)
	}
	// fmt.Println("AR.Agentics:", len(ar.Agentics))

	ar.BackfillAgentic()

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
