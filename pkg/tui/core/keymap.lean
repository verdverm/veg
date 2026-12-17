-- Modeling the TUI's scoped key dispatch order (pkg/tui/core/keymap.go and
-- pkg/tui/shell/app.go updateKey).

inductive Key where
  | ctrlSpace | ctrlSlash | esc | ctrlC | ctrlD | q | k | i | other
  deriving DecidableEq, Repr

inductive Scope where
  | dialog | focusedEditor | pageDeclared | global | pageFallback
  deriving DecidableEq, Repr

/-- The shell's dispatch order, in the same precedence as the Go comments. -/
def route (dialogOpen : Bool) (editorFocused : Bool) (pageDeclares : Bool)
    (key : Key) : Scope :=
  if dialogOpen then .dialog
  else if key = .ctrlSpace then .global
  else if key = .ctrlSlash then .global
  else if key = .ctrlC then .global
  else if editorFocused then .focusedEditor
  else if pageDeclares then .pageDeclared
  else if key = .q || key = .ctrlD || key = .k then .global
  else .pageFallback

/-- An open dialog is modal: every key is delivered to it. -/
theorem dialog_consumes_all (editorFocused pageDeclares : Bool) (key : Key) :
    route true editorFocused pageDeclares key = .dialog := by
  cases key <;> simp [route]

/-- ctrl+space is reachable from every non-dialog scope: no editor may claim it. -/
theorem ctrl_space_always_global (editorFocused pageDeclares : Bool) :
    route false editorFocused pageDeclares .ctrlSpace = .global := by
  simp [route]

/-- An editor owns q, ctrl+d and ctrl+k while focused: the shell must not quit,
    open the palette, or hand them on. -/
theorem focused_editor_owns_claimed_keys (pageDeclares : Bool) :
    route false true pageDeclares .q = .focusedEditor ∧
    route false true pageDeclares .ctrlD = .focusedEditor ∧
    route false true pageDeclares .k = .focusedEditor := by
  simp [route]

/-- The same keys are shell globals only when nothing is focused. -/
theorem globals_when_unfocused :
    route false false false .q = .global ∧
    route false false false .ctrlD = .global ∧
    route false false false .k = .global := by
  simp [route]

/-- A page-declared binding beats a shell alias only with no focused editor. -/
theorem page_declared_beats_alias (key : Key)
    (h : key ≠ .ctrlSpace ∧ key ≠ .ctrlSlash ∧ key ≠ .ctrlC) :
    route false false true key = .pageDeclared := by
  obtain ⟨h1, h2, h3⟩ := h
  simp [route, h1, h2, h3]

-- Decidable, so the model can be exercised directly:
#eval route false false false .ctrlSpace
#eval route true true true .q
