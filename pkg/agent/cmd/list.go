package cmd

import (
	"errors"
	"strings"

	"github.com/olekukonko/tablewriter"
	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent"
	"github.com/verdverm/veg/pkg/yagu"
)

func List(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole) error {
	// some quick setup and early filtering
	R, _, matches, err := commonStart(args, rflags, aflags, false)
	if err != nil && !errors.Is(err, ErrNoMatches) {
		return err
	}

	// gather rows
	var rows = make([][]string, 0, len(R.Agentics))
	// fill with data
	for _, e := range matches {
		_, kind, mname := extractMeta(e)

		path := e.Veg.Path
		// extra := genExtra(e)

		row := []string{mname, kind, path}
		rows = append(rows, row)
	}

	return yagu.PrintAsTable(
		[]string{"Name", "Kind", "Path"},
		func(table *tablewriter.Table) ([][]string, error) {
			return rows, nil
		},
	)
}

func genExtra(a *agent.Agentic) string {
	name, kind, mname := extractMeta(a)
	if mname != "" {
		name = mname
	}

	extra := ""
	switch kind {

	case "agent":
		b := new(strings.Builder)
		// containerExtra(b, a.Value)
		extra = b.String()

	// "name" (HostImage uses this directly)
	case "hostImage":
		extra = "<- " + name
	}

	return extra
}
