@extern(embed)
package gen

import (
	"list"
	"strings"

	veg "github.com/verdverm/veg/schemas/gen"

	"github.com/verdverm/veg/catalogs/gen/cli/schema"
)

_templates: _ @embed(glob="templates/*",type=text)
_partials:  _ @embed(glob="partials/*",type=text)


Generator: veg.Generator & {
	Cli:     schema.Cli
	Outdir?: string | *"./"

	OutdirConfig: {
		CliOutdir:   string | *"cmd/\(In.CLI.cliName)"
		CmdOutdir:   string | *"cmd/\(In.CLI.cliName)/cmd"
		FlagsOutdir: string | *"cmd/\(In.CLI.cliName)/flags"
	}

	// Internal
	In: {
		CLI: Cli
	}

	basedir: "cmd/\(In.CLI.cliName)"

	// trim dir prefixes to simplify names below
	EmbeddedTemplates: {
		for path, content in _templates {
			let p = strings.TrimPrefix(path, "templates/")
			(p): { Content: content }
		}
	}
	EmbeddedPartials: {
		for path, content in _partials {
			let p = strings.TrimPrefix(path, "partials/")
			(p): { Content: content }
		}
	}
	EmbeddedStatics: {}

	// Combine everything together and output files that might need to be generated
	// We simulate recursive tree walk, unrolled with vars, we might find a loopy way to do this, from abuse of cue
	All: [
		for _, F in OnceFiles {F},
		for _, F in S1_Cmds {F},
		for _, F in S2_Cmds {F},
		for _, F in S3_Cmds {F},
		for _, F in S4_Cmds {F},
		for _, F in S5_Cmds {F},
		for _, F in S1_Flags {F},
		for _, F in S2_Flags {F},
		for _, F in S3_Flags {F},
		for _, F in S4_Flags {F},
		for _, F in S5_Flags {F},
	]

	Out: [...veg.File] & All

	// Files that are not repeatedly used, they are generated once for the whole CLI
	OnceFiles: [...veg.File] & [
		{
			TemplatePath: "go.mod"
			Filepath:     "go.mod"
		}, {
			TemplatePath: "main.go"
			Filepath:     "\(OutdirConfig.CliOutdir)/main.go"
		}, {
			TemplatePath: "root.go"
			Filepath:     "\(OutdirConfig.CmdOutdir)/root.go"
		}, {
			TemplatePath: "flags.go"
			Filepath:     "\(OutdirConfig.FlagsOutdir)/root.go"
		}, {
			if (In.CLI.VersionCommand & true) != _|_ {
				TemplatePath: "version.go"
				Filepath:     "\(OutdirConfig.CmdOutdir)/version.go"
			}
		}, {
			if (In.CLI.VersionCommand & true) != _|_ {
				TemplatePath: "verinfo.go"
				Filepath:     "\(OutdirConfig.CliOutdir)/verinfo/verinfo.go"
			}
		}, {
			if (In.CLI.Updates & true) != _|_ {
				TemplatePath: "update.go"
				Filepath:     "\(OutdirConfig.CmdOutdir)/update.go"
			}
		}, {
			if (In.CLI.CompletionCommands & true) != _|_ {
				TemplatePath: "completions.go"
				Filepath:     "\(OutdirConfig.CmdOutdir)/completions.go"
			}
		},

	]

	// Sub command tree
	S1_Cmds: [...veg.File] & [
		for _, C in Cli.Commands {
			In: {
				CMD: {
					C
					PackageName: "cmd"
				}
			}
			TemplatePath: "cmd.go"
			Filepath:     "\(OutdirConfig.CmdOutdir)/\(In.CMD.Name).go"
		},
	]

	S2C: list.FlattenN([for P in S1_Cmds if len(P.In.CMD.Commands) > 0 {
		[for C in P.In.CMD.Commands {C, Parent: {Name: P.In.CMD.Name}}]
	}], 1)
	S2_Cmds: [...veg.File] & [ // List comprehension
		for _, C in S2C {
			In: {
				CMD: C
			}
			TemplatePath: "cmd.go"
			Filepath:     "\(OutdirConfig.CmdOutdir)/\(C.Parent.Name)/\(C.Name).go"
		},
	]

	S3C: list.FlattenN([for P in S2_Cmds if len(P.In.CMD.Commands) > 0 {
		[for C in P.In.CMD.Commands {C, Parent: {Name: P.In.CMD.Name, Parent: P.In.CMD.Parent}}]
	}], 1)
	S3_Cmds: [...veg.File] & [ // List comprehension
		for _, C in S3C {
			In: {
				CMD: C
			}
			TemplatePath: "cmd.go"
			Filepath:     "\(OutdirConfig.CmdOutdir)/\(C.Parent.Parent.Name)/\(C.Parent.Name)/\(C.Name).go"
		},
	]

	S4C: list.FlattenN([for P in S3_Cmds if len(P.In.CMD.Commands) > 0 {
		[for C in P.In.CMD.Commands {C, Parent: {Name: P.In.CMD.Name, Parent: P.In.CMD.Parent}}]
	}], 1)
	S4_Cmds: [...veg.File] & [ // List comprehension
		for _, C in S4C {
			In: {
				CMD: C
			}
			TemplatePath: "cmd.go"
			Filepath:     "\(OutdirConfig.CmdOutdir)/\(C.Parent.Parent.Parent.Name)/\(C.Parent.Parent.Name)/\(C.Parent.Name)/\(C.Name).go"
		},
	]

	S5C: list.FlattenN([for P in S4_Cmds if len(P.In.CMD.Commands) > 0 {
		[for C in P.In.CMD.Commands {C, Parent: {Name: P.In.CMD.Name, Parent: P.In.CMD.Parent}}]
	}], 1)
	S5_Cmds: [...veg.File] & [ // List comprehension
		for _, C in S5C {
			In: {
				CMD: C
			}
			TemplatePath: "cmd.go"
			Filepath:     "\(OutdirConfig.CmdOutdir)/\(C.Parent.Parent.Parent.Parent.Name)/\(C.Parent.Parent.Parent.Name)/\(C.Parent.Parent.Name)/\(C.Parent.Name)/\(C.Name).go"
		},
	]

	// Persistent Flags
	S1_Flags: [...veg.File] & [ // List comprehension
		for _, C in Cli.Commands if C.Pflags != _|_ || C.Flags != _|_ {
			In: {
				// CLI
				CMD: {
					C
					PackageName: "flags"
				}
			}
			TemplatePath: "flags.go"
			Filepath:     "\(OutdirConfig.FlagsOutdir)/\(In.CMD.Name).go"
		},
	]

	S2F: list.FlattenN([for P in S1_Cmds if len(P.In.CMD.Commands) > 0 {
		[for C in P.In.CMD.Commands if C.Pflags != _|_ || C.Flags != _|_ {C, Parent: {Name: P.In.CMD.Name}}]
	}], 1)
	S2_Flags: [...veg.File] & [ // List comprehension
		for _, C in S2F {
			In: {
				CMD: {
					C
					PackageName: "flags"
				}
			}
			TemplatePath: "flags.go"
			Filepath:     "\(OutdirConfig.FlagsOutdir)/\(C.Parent.Name)__\(C.Name).go"
		},
	]

	S3F: list.FlattenN([for P in S2_Cmds if len(P.In.CMD.Commands) > 0 {
		[for C in P.In.CMD.Commands if C.Pflags != _|_ || C.Flags != _|_ {C, Parent: {Name: P.In.CMD.Name, Parent: P.In.CMD.Parent}}]
	}], 1)
	S3_Flags: [...veg.File] & [ // List comprehension
		for _, C in S3F {
			In: {
				CMD: {
					C
					PackageName: "flags"
				}
			}
			TemplatePath: "flags.go"
			Filepath:     "\(OutdirConfig.FlagsOutdir)/\(C.Parent.Parent.Name)__\(C.Parent.Name)__\(C.Name).go"
		},
	]

	S4F: list.FlattenN([for P in S3_Cmds if len(P.In.CMD.Commands) > 0 {
		[for C in P.In.CMD.Commands if C.Pflags != _|_ || C.Flags != _|_ {C, Parent: {Name: P.In.CMD.Name, Parent: P.In.CMD.Parent}}]
	}], 1)
	S4_Flags: [...veg.File] & [ // List comprehension
		for _, C in S4F {
			In: {
				CMD: {
					C
					PackageName: "flags"
				}
			}
			TemplatePath: "flags.go"
			Filepath:     "\(OutdirConfig.FlagsOutdir)/\(C.Parent.Parent.Parent.Name)__\(C.Parent.Parent.Name)__\(C.Parent.Name)__\(C.Name).go"
		},
	]

	S5F: list.FlattenN([for P in S4_Cmds if len(P.In.CMD.Commands) > 0 {
		[for C in P.In.CMD.Commands if C.Pflags != _|_ || C.Flags != _|_ {C, Parent: {Name: P.In.CMD.Name, Parent: P.In.CMD.Parent}}]
	}], 1)
	S5_Flags: [...veg.File] & [ // List comprehension
		for _, C in S5F {
			In: {
				CMD: {
					C
					PackageName: "flags"
				}
			}
			TemplatePath: "flags.go"
			Filepath:     "\(OutdirConfig.FlagsOutdir)/\(C.Parent.Parent.Parent.Parent.Name)__\(C.Parent.Parent.Parent.Name)__\(C.Parent.Parent.Name)__\(C.Parent.Name)__\(C.Name).go"
		},
	]

	...
}
