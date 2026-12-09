package cmds

import "github.com/verdverm/veg/catalogs/gen/cli/schema"

DoctorCommand: schema.Command & {
	Name:  "doctor"
	Usage: "doctor"
	Short: "diagnose project configuration and dependencies"
	Long:  "Diagnose project configuration, wiki sources, and shared infrastructure."
}
