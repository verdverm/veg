package cmds

import "github.com/verdverm/veg/catalogs/gen/cli/schema"

ActxCommand: schema.Command & {
	Name:  "actx"
	Usage: "actx"
	Short: "manage agent context"
	Long:  "Manage AGENTS.md reference documents, agent skill templates, and agent role definitions."

	OmitRun: true

	Pflags: [...schema.Flag] & [{
		Name:    "Global"
		Long:    "global"
		Short:   ""
		Type:    "bool"
		Default: "false"
		Help:    "target global (home directory) scope instead of project-local"
	}]

	Commands: [{
		Name:  "status"
		Usage: "status"
		Short: "show installed skills and available context items"
		Long:  Short
	}, {
		Name:  "install"
		Usage: "install <name>..."
		Short: "write skill templates to agent discovery paths"
		Long:  Short
		Flags: [...schema.Flag] & [{
			Name:    "Target"
			Long:    "target"
			Short:   ""
			Type:    "string"
			Default: "\"all\""
			Help:    "agent target [claude,codex,opencode,all]"
		}]
	}, {
		Name:  "uninstall"
		Usage: "uninstall <name>..."
		Short: "remove skill templates from agent discovery paths"
		Long:  Short
		Flags: [...schema.Flag] & [{
			Name:    "Target"
			Long:    "target"
			Short:   ""
			Type:    "string"
			Default: "\"all\""
			Help:    "agent target [claude,codex,opencode,all]"
		}]
	}, {
		Name:  "list"
		Usage: "list"
		Short: "list all context items"
		Long:  Short
	}, {
		Name:  "show"
		Usage: "show <name>"
		Short: "output the full content of a context item"
		Long:  Short
	}, {
		Name:    "agents"
		Usage:   "agents"
		Short:   "view agent role definitions"
		Long:    Short
		OmitRun: true
		Commands: [{
			Name:  "list"
			Usage: "list"
			Short: "list agent role definitions"
			Long:  Short
		}, {
			Name:  "show"
			Usage: "show <name>"
			Short: "output an agent role definition"
			Long:  Short
		}]
	}, {
		Name:    "agentsmd"
		Usage:   "agentsmd"
		Short:   "view AGENTS.md reference documents"
		Long:    Short
		OmitRun: true
		Commands: [{
			Name:  "list"
			Usage: "list"
			Short: "list AGENTS.md reference documents"
			Long:  Short
		}, {
			Name:  "show"
			Usage: "show <detail>"
			Short: "output an AGENTS.md reference document"
			Long:  Short
		}]
	}, {
		Name:    "skills"
		Usage:   "skills"
		Short:   "view agent skill templates"
		Long:    Short
		OmitRun: true
		Commands: [{
			Name:  "list"
			Usage: "list"
			Short: "list agent skill templates"
			Long:  Short
		}, {
			Name:  "show"
			Usage: "show <name>"
			Short: "output an agent skill template"
			Long:  Short
		}]
	}]
}
