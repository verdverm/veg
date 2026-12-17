# Lean 4 resources

Where the documentation is and what each part covers. Toolchain in use:
Lean 4.37.0, Lake 5.0.0-src+8ace68f, prefix `/opt/lean/lean-4.37.0`.

## Local sources

| Source | Contents |
|---|---|
| `.extern/lean-reference-manual/` | Official *Lean Language Reference*, clone of `github.com/leanprover/reference-manual`. Primary reference. Each page is a `.lean` file under `Manual/`, in Verso markdown, so it is searchable with rg. |
| `.extern/lean-reference-manual/Manual/SourceFiles.lean` | Import names from file and directory names, source encoding, comments, identifiers |
| `.extern/lean-reference-manual/Manual/BuildTools/Lake.lean` | Packages, workspaces, targets, build artifacts |
| `.extern/lean-reference-manual/Manual/BuildTools/Lake/Config.lean` | Package configuration: `lakefile.lean` DSL and TOML, `lean_lib`, `lean_exe`, roots, globs, `srcDir`, fields and their defaults |
| `.extern/lean-reference-manual/Manual/BuildTools/Lake/CLI.lean` | `lake` subcommands and options |
| `.extern/lean-reference-manual/Manual/BuildTools/Lake/Drivers.lean` | Test drivers and lint drivers |
| `.extern/lean-reference-manual/Manual/BuildTools/Lake/Cache.lean` | Local and remote artifact caches, release builds |
| `.extern/lean-reference-manual/Manual/BuildTools/Lake/Scripts.lean` | Lake scripts and `ScriptM` |
| `.extern/lean-reference-manual/Manual/Linters.lean` | Built-in linters, linter sets and options, environment linters, custom linters, code-quality metrics |
| `.extern/lean-reference-manual/Manual/ValidatingProofs.lean` | What a build result covers, `#print axioms`, `lean4checker`, `comparator` |
| `.extern/lean-reference-manual/Manual/Interaction.lean` | `#eval`, `#guard_msgs`, `#check_failure`, elaborator interaction |
| `.extern/lean-reference-manual/Manual/BasicTypes/` | `List`, `Array`, `String`, `Nat`, `Int`, `Fin`, `Subtype`, `Maps`, `Range`, `UInt` |
| `/opt/lean/lean-4.37.0/src/lean/Init` | The standard library available to every module |
| `/opt/lean/lean-4.37.0/src/lean/Std` | Standard library extensions |
| `/opt/lean/lean-4.37.0/src/lean/Lean` | Elaborator, parser, metaprogramming API |
| `/opt/lean/lean-4.37.0/bin/` | `lean`, `lake`, `leanc`, `leanchecker`, `leanmake`, `leanexport`, `comparator`, `clang` |

Language Reference sections under `.extern/lean-reference-manual/Manual/`: `Intro.lean`,
`Terms.lean`, `Types.lean`, `Defs.lean`, `Attributes.lean`, `Tactics.lean`,
`Simp.lean`, `Grind.lean`, `Iterators.lean`, `Namespaces.lean`, `Coercions.lean`,
`Type-Classes.lean` (`Classes/`), `RecursiveDefs/`, `NotationsMacros/`,
`Elaboration.lean`, `Meta/`, `IO.lean`, `Monads/`, `Runtime.lean`,
`Axioms.lean`, `ExternalKernels.lean`, `Releases/`.

## Online

| URL | Contents |
|---|---|
| https://lean-lang.org/learn/ | Index of the books and the reference |
| https://lean-lang.org/doc/reference/latest/ | Language Reference, same text as the local clone |
| https://lean-lang.org/theorem_proving_in_lean4/ | *Theorem Proving in Lean 4*: propositions, tactics, quantifiers |
| https://lean-lang.org/functional_programming_in_lean/ | *Functional Programming in Lean*: data types, monads, `do`, IO |
| https://lean-lang.org/doc/api/ | Generated API documentation for `Init`, `Std`, `Lean` |
| https://lean-lang.org/faq | FAQ |
| https://leanprover-community.github.io/ | Community site: Zulip, mathlib, `loogle` lemma search |
| https://github.com/leanprover/lean4 | Lean 4 source and release notes (`RELEASES.md`) |
| https://github.com/leanprover/reference-manual | Source of the Language Reference |
| https://github.com/leanprover-community/repl | Lean REPL for scripted queries |
| https://github.com/leanprover-community/mathlib4 | Mathlib; toolchain-matched versions are published per Lean release |
| https://reservoir.lean-lang.org/ | Package repository for `require` entries |
