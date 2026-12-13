package agentic

import (
	"github.com/verdverm/veg/schemas"
)

Tool: {
	schemas.Veg // needed for reFerences

  #veg: agentic: { root: true, kind: "tool" }

  name: string

}