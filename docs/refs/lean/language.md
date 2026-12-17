# Lean 4 language notes

Module naming, modeling style, proof patterns, test commands, and proof
validation, for Lean 4.37.0 with `Init` and `Std`. Sources:
`.extern/lean-reference-manual/Manual/{SourceFiles,Tactics,Simp,Interaction,Axioms,ValidatingProofs,Linters,Types,Defs,Terms}.lean`.

## Modules and imports

A source file's import name is its path from a root directory, dot-separated,
without `.lean` (`Manual/SourceFiles.lean`):

| File | Import name |
|---|---|
| `MyLib/Basic.lean` | `MyLib.Basic` |
| `pkg/tui/core/keymap.lean` | `pkg.tui.core.keymap` |

Case and directory structure are significant. `import Foo` makes `Foo`'s
public declarations available.

Source files are UTF-8; line endings are normalized. Comments: `--` line,
`/- ... -/` block (nestable), `/-- ... -/` doc comment, `/-! ... -/` module
doc comment. Whitespace is space, newline, or comment; tabs and lone carriage
returns are not whitespace.

Identifiers are dot-separated components; a component starts with a letter,
letter-like character, or `_`, and continues with letters, `_`, `!`, `?`,
subscripts, or `'`. `_` alone is not an identifier. `«...»` quotes identifiers
that are keywords or contain other characters.

## Modeling style

- Represent state as a `structure` of plain data.
- Derive `DecidableEq, Repr` on modeled types; `#eval`, `decide`, `#guard`,
  and `#guard_msgs` then operate on the model.
- Represent discrete kinds (keys, scopes, message categories) as `inductive`
  types rather than strings.
- Write transitions as total functions on the state, so preservation theorems
  take the form `Invariant s → Invariant (step s)`.
- State invariants as `def Invariant (s : State) : Prop := ...` over the state
  and prove one preservation theorem per transition.

## Proof patterns

### `simp only` + `omega` for `Nat` bounds

`omega` decides linear arithmetic over `Nat` and `Int`. Two requirements:

1. The relevant inequality must be in context as a hypothesis. Projections of
   a `Prop`-valued definition are not in context until bound:
   ```lean
   have hr' : r.cursor ≤ r.paths.length := hr
   ```
2. Use `simp only [...]` to rewrite the goal into arithmetic, rather than
   plain `simp`:
   ```lean
   have hr' : r.cursor ≤ r.paths.length := hr
   unfold navigate
   split
   · simp only [Valid, keep_length]
     omega
   · simp only [Valid, keep_length, List.length_append, List.length_singleton]
     omega
   ```

### `split` for `if`, then a branch tactic

`split` replaces an `if`-expression goal with one goal per branch. When the
condition is a decidable proposition with a proof binder (`if h : p then`),
`split` keeps the hypothesis. `ite_false` and `ite_true` rewrite in the
negated and positive cases; `if_false` is deprecated in 4.37.

### `cases <inductive> <;> simp [...]`

For a proposition about a function over a finite inductive (routing tables,
state-machine transitions), `cases` enumerates the constructors and `simp`
closes each case:

```lean
theorem dialog_consumes_all (a b : Bool) (key : Key) :
    route true a b key = .dialog := by
  cases key <;> simp [route]
```

### `obtain` and `simp` with hypotheses

For a conjunction of decidable inequalities:

```lean
obtain ⟨h1, h2, h3⟩ := h
simp [route, h1, h2, h3]
```

### `simpa [...] using h` for an unchanged-state branch

When a branch returns the state unchanged, reusing the hypothesis avoids
re-deriving it:

```lean
· simpa [Valid] using hr
```

### Helper lemmas as equalities

A helper stated as an equality about a definition can be passed to
`simp only`:

```lean
theorem keep_length (r : Router) :
    (keep r).length = min (r.cursor + 1) r.paths.length := by
  simp [keep]
```

## `Init`/`Std` notes (Lean 4.37.0)

- `Array` has `arr[i]? : Option α`; `get!` is not defined. `List` has
  `l[i]?` and `List.length_append`, `List.length_singleton`, `List.take`.
- `simp` (without `only`) uses the default simp set from `Init`/`Std` and the
  listed lemmas; it can rewrite more than intended. `simp only` restricts the
  rewrite to named lemmas.
- `#eval` requires `Repr` (or an `Eval` instance) and prints `info:` output
  during `lake build`.

## Tests

- `#eval e` prints the value of `e`.
- `#guard e` (a Boolean expression) fails elaboration when it evaluates to
  `false`. A library test driver makes `lake test` treat any elaboration error
  as a test failure (`Manual/BuildTools/Lake/Drivers.lean`).
- `#guard_msgs` compares the messages a command produces with an expected
  block, configurable with filters, whitespace strategies, and ordering
  (`Manual/Interaction.lean`). `set_option guard_msgs.diff true` selects
  line-by-line diffs on failure.
- `#check`, `#check_failure`, `#print`, `#reduce`, `#synth` for inspection.

## Axioms and validation

From `Manual/ValidatingProofs.lean` and `Manual/Axioms.lean`:

- A successful build means the kernel accepted each theorem as written,
  relative to the imported libraries.
- `#print axioms <thm>` lists the axioms the theorem and its dependencies use.
  `propext`, `Classical.choice`, `Quot.sound` are the standard axioms.
  `sorryAx` indicates `sorry` or an incomplete proof; a name containing
  `_native` indicates `native_decide`; any other name is a declared axiom.
- `lean4checker --fresh` replays `.olean` files through the kernel; run it on
  the module containing the theorem. Recommended in CI.
- `comparator` checks a solution against a challenge from exports, in a
  sandbox; it requires a `lake-manifest.json`.
- `#guard_msgs` with `#print axioms` pins the axiom set for a theorem.

## Linter options encountered in practice

- `linter.unusedVariables` — an unused local binding; name it `_x` or remove
  it.
- `linter.constructorNameAsVariable` — a local variable name matches a
  constructor name; rename the variable or write the constructor qualified.
- Options are set per command with `set_option <opt> false in`, per section
  with `set_option <opt> false`, or package-wide via `leanOptions`
  (`docs/refs/lean/lake.md`).
