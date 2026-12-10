package cmds

import "github.com/verdverm/veg/catalogs/gen/cli/schema"

WikiCommand: schema.Command & {
	Name:  "wiki"
	Usage: "wiki"
	Short: "manage local knowledge sources and indexes"
	Long:  "Manage local knowledge sources, indexes, search, and mechanical wiki operations."

	OmitRun: true

	Commands: [{
		Name:  "init"
		Usage: "init"
		Short: "initialize wiki configuration"
		Long:  Short
	}, {
		Name:  "list"
		Usage: "list"
		Short: "list configured sources"
		Long:  Short
	}, {
		Name:  "show"
		Usage: "show <name>"
		Short: "show resolved source configuration"
		Long:  Short
	}, {
		Name:  "create"
		Usage: "create <name>"
		Short: "create a source"
		Long:  Short
	}, {
		Name:  "remove"
		Usage: "remove <name>"
		Short: "remove source configuration"
		Long:  Short
	}, {
		Name:  "rename"
		Usage: "rename <old> <new>"
		Short: "rename a source"
		Long:  Short
	}, {
		Name:  "include"
		Usage: "include <name> <patterns...>"
		Short: "include source patterns"
		Long:  Short
	}, {
		Name:  "exclude"
		Usage: "exclude <name> <patterns...>"
		Short: "exclude source patterns"
		Long:  Short
	}, {
		Name:    "ref"
		Usage:   "ref"
		Short:   "manage wiki aggregation references"
		Long:    Short
		OmitRun: true
		Commands: [{
			Name:  "add"
			Usage: "add <wiki> <source>"
			Short: "add a wiki source reference"
			Long:  Short
		}, {
			Name:  "list"
			Usage: "list <wiki>"
			Short: "list wiki source references"
			Long:  Short
		}, {
			Name:  "rm"
			Usage: "rm <wiki> <source>"
			Short: "remove a wiki source reference"
			Long:  Short
		}]
	}, {
		Name:  "update"
		Usage: "update"
		Short: "scan, chunk, and index sources"
		Long:  Short
	}, {
		Name:  "embed"
		Usage: "embed"
		Short: "embed and index source content"
		Long:  Short
	}, {
		Name:  "cleanup"
		Usage: "cleanup"
		Short: "remove index data for deleted files"
		Long:  Short
	}, {
		Name:  "status"
		Usage: "status"
		Short: "show source and index health"
		Long:  Short
	}, {
		Name:  "get"
		Usage: "get <path-or-pattern>"
		Short: "retrieve indexed content"
		Long:  Short
	}, {
		Name:  "search"
		Usage: "search <query>"
		Short: "search local indexed sources"
		Long:  Short
	}, {
		Name:  "export"
		Usage: "export <name> [--output <dir>]"
		Short: "export a mechanical OKF bundle"
		Long:  Short
	}, {
		Name:  "graph"
		Usage: "graph <name> [--format dot|mermaid|json]"
		Short: "generate the wiki link graph"
		Long:  Short
	}, {
		Name:  "lint"
		Usage: "lint <name>"
		Short: "run structural and OKF checks"
		Long:  Short
	}, {
		Name:  "doctor"
		Usage: "doctor <name> [--fix]"
		Short: "diagnose wiki configuration and indexes"
		Long:  Short
	}]
}
