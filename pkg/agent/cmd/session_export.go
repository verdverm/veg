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
)

func SessionExport(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole, cflags flags.Agent__ChatPflagpole) error {
	args, _ = cuetils.PercentSplitArgs(args)
	if len(args) != 1 {
		return fmt.Errorf("usage: veg agent chat export <sid>")
	}
	sid := args[0]

	R, AR, _, err := commonStart(nil, rflags, aflags)
	if err != nil && !errors.Is(err, ErrNoMatches) {
		return err
	}

	sess, err := common.SessionGet(R.Ctx, AR, consts.VEG_DEFAULT_USER, sid)
	if err != nil {
		return err
	}

	outPath, err := vegsession.Export(sess, filepath.Join(".sessions", "veg"))
	if err != nil {
		return err
	}
	fmt.Println(outPath)
	return nil
}
