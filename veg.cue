package veg

import (
	"github.com/verdverm/veg/catalogs/gen/cli/gen"

	"github.com/verdverm/veg/design"
)

Cli: gen.Generator & {
	@gen(cli,veg)
	Outdir: "./"
	Cli:    design.CLI
}
