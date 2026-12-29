package cmd

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
	"github.com/verdverm/veg/pkg/consts"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/runtime"
)

func SessionExport(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole, cflags flags.Agent__ChatPflagpole, format string) error {
	args, _ = cuetils.PercentSplitArgs(args)
	if len(args) < 1 {
		return fmt.Errorf("usage: veg agent chat export <sid>...")
	}

	R, AR, err := prepRuntime(nil, rflags, runtime.Needs{Agent: true})
	if err != nil {
		return err
	}

	var errs []error
	for _, sid := range args {
		sess, err := common.SessionGet(R.Ctx, AR, consts.VEG_DEFAULT_USER, sid)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", sid, err))
			continue
		}

		outPath, err := vegsession.Export(sess, filepath.Join(".sessions", "veg"), format)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", sid, err))
			continue
		}
		fmt.Println(outPath)
	}
	return errors.Join(errs...)
}
