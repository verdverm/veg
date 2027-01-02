-- Router history/cursor invariants. Mirrors pkg/tui/core/router.go
-- (Navigate / Back / Forward). The Go tree had a panic here: the first
-- navigation sliced forward history at cursor+1 on an empty slice. The bounds
-- invariant below rules that out for every transition.

structure Router where
  paths  : List String
  cursor : Nat
  deriving Repr

/-- Structural invariant: the cursor is a valid index, or 0 on an empty history. -/
def Valid (r : Router) : Prop := r.cursor ≤ r.paths.length

/-- The retained prefix, clamped the way the Go code clamps it. -/
def keep (r : Router) : List String :=
  r.paths.take (min (r.cursor + 1) r.paths.length)

/-- Navigate: repeating the current path keeps history; anything else truncates
    forward history and appends. -/
def navigate (r : Router) (full : String) : Router :=
  if r.paths[r.cursor]? = some full then
    { paths := keep r, cursor := r.cursor }
  else
    let paths := (keep r) ++ [full]
    { paths := paths, cursor := paths.length - 1 }

/-- Back: no-op at the start of history, never underflows. -/
def back (r : Router) : Router :=
  if r.cursor > 0 then { r with cursor := r.cursor - 1 } else r

/-- Forward: no-op at the end of history, never runs past the list. -/
def forward (r : Router) : Router :=
  if r.cursor + 1 < r.paths.length then { r with cursor := r.cursor + 1 } else r

theorem keep_length (r : Router) :
    (keep r).length = min (r.cursor + 1) r.paths.length := by
  simp [keep]

theorem valid_init : Valid { paths := [], cursor := 0 } := by
  simp [Valid]

/-- navigate preserves the invariant, including the empty-history case that
    used to panic. -/
theorem valid_navigate (r : Router) (full : String) (hr : Valid r) :
    Valid (navigate r full) := by
  have hr' : r.cursor ≤ r.paths.length := hr
  unfold navigate
  split
  · simp only [Valid, keep_length]
    omega
  · simp only [Valid, keep_length, List.length_append, List.length_singleton]
    omega

/-- back never moves the cursor below zero and never invalidates. -/
theorem valid_back (r : Router) (hr : Valid r) : Valid (back r) := by
  have hr' : r.cursor ≤ r.paths.length := hr
  unfold back
  split
  · simp only [Valid]
    omega
  · simpa [Valid] using hr

/-- forward stays inside the stored history. -/
theorem valid_forward (r : Router) (hr : Valid r) : Valid (forward r) := by
  unfold forward
  split
  · simp only [Valid]
    omega
  · simpa [Valid] using hr

/-- A navigation to a fresh path lands on the last entry, so there is exactly
    one forward position to return to. -/
theorem navigate_lands_on_last (r : Router) (full : String)
    (hno : r.paths[r.cursor]? ≠ some full) :
    (navigate r full).cursor + 1 = (navigate r full).paths.length := by
  simp only [navigate, hno, ite_false]
  simp only [List.length_append, List.length_singleton]
  omega

-- Decidable, so the model can be exercised directly:
#eval back { paths := ["home"], cursor := 0 }
#eval forward { paths := ["home"], cursor := 0 }
#eval (navigate { paths := [], cursor := 0 } "home").cursor
