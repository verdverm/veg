package cmds

import (
	"github.com/verdverm/veg/catalogs/gen/cli/schema"
)

TuiCommand: schema.Command & {
	Name:  "tui"
	Usage: "tui"
	Short: "a terminal interface to Veg and CUE"
	Long:  Short
	// Hidden: true

	Imports: [
		{Path: "github.com/verdverm/veg/cmd/veg/flags"},
		{Path: "github.com/verdverm/veg/pkg/tui"},
	]

	Body: "err = tui.Run(args, flags.RootPflags)"
}
