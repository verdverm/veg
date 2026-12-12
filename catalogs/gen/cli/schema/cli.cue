package schema

import (
	"strings"
)

Cli: {
	Name:     string
	cliName:  strings.ToCamel(Name)
	CliName:  strings.ToTitle(Name)
	CLI_NAME: strings.ToUpper(Name)

	Module:  string
	Package: string | *"\(Module)/cmd/\(Name)"

	Updates:            bool | *true
	VersionCommand:     bool | *true
	CompletionCommands: bool | *true

	ConfigDir: string | *"\(cliName)"

	// Debugging
	EnablePProf: bool | *false

	Common
}
