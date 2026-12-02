# Charm v2 Docs Review: Second Input

Review scope: the three new working docs - `charm-v2-missed-changes.md`,
`charm-v2-layout-mouse-gap.md`, `charm-v2-layout-migration-plan.md` - evaluated
purely as documents. The question is whether they give a complete and correct
explanation of what changed in Charm v2 and an accurate, actionable plan for
fixing the upgrade. Code-state commentary beyond what the docs themselves claim
is out of scope.

Every factual claim in the three docs was checked against the pinned
upstream sources (`charm.land/bubbletea/v2@v2.2.0`,
`charm.land/bubbles/v2@v2.2.2`, `charm.land/lipgloss/v2@v2.1.1`,
`charm.land/glamour/v2@v2.0.1` module caches and the `.extern/charmbracelet`
checkouts) and against the upstream upgrade guides' full section lists.

## Verdict

The three docs are correct in what they say. Every upstream claim checked -
the `"space"` string, paste message types, cursor contract, renderer removal,
mouse API overhaul, layer/compositor/OnMouse mechanics, native viewport wheel,
button renames, `MouseWheelDelta` default - matches the pinned sources. The
layout incident narrative (section 0 of missed-changes, the gap doc, and the
migration plan's per-file audit) is coherent and correctly prioritized.

The gap is completeness, not accuracy. The missed-changes document positions
itself as the definitive audit ("sections 1-5 are the remaining significant
misses"), but a full pass over the upstream upgrade guides surfaces additional
v2 changes that no doc records, and the migration plan does not absorb the
missed-changes findings into its own steps or acceptance criteria.

## A. Verified correct

- Section 0 (rendering contract): `tea.View` field list, `OnMouse` invoked from
  the last rendered frame, `Compositor.Hit` highest-z-first walk with empty-ID
  layers ignored (layer.go:289-306), clickable example as reference pattern.
  All verified.
- Item 1 (space): UPGRADE_GUIDE_V2 "Space bar changed"; ultraviolet `key.go`.
  Verified.
- Item 2 (paste): `PasteMsg`/`PasteStartMsg`/`PasteEndMsg`,
  `DisableBracketedPasteMode`, removed `EnableBracketedPaste` commands.
  Verified against guide and paste.go.
- Item 3 (cursor): `View.Cursor`, removed `HideCursor`/`ShowCursor`,
  `Cursor()` accessors, `VirtualCursor`, `SetCursorColumn`, `IsBlinked`/`Blink()`.
  Verified.
- Item 4 (renderer removal/downsampling): guide sections "Renderer Removal",
  "Printing and Color Downsampling", whitespace option consolidation,
  `Color` as function. Verified.
- Item 5 (mouse API): interface + split types + constant renames + `Mouse`
  struct + `View.MouseMode`. Verified against mouse.go and the guide.
- Migration plan framework facts: Hit semantics, native wheel
  (viewport.go:66,150,693), table/textarea lacking mouse handling, measurable
  layer stacking. Verified.
- Per-file audit in migration plan section 2: matches the described code.

## B. v2 changes no document records (audit completeness gaps)

Ordered by relevance to the veg TUI. The missed-changes document should absorb
these or explicitly mark them checked-and-inapplicable; right now silence reads
as unexamined.

1. **New key fields and key-matching semantics.** The guides add
   `ShiftedCode`, `BaseCode`, `IsRepeat`, and `Keystroke()`, plus an explicit
   ctrl+letter matching section (`msg.Code` + `msg.Mod` vs `msg.String()`).
   `IsRepeat` changes auto-repeat delivery (Kitty protocol / Windows Console),
   which matters for chat text input feel. Not mentioned anywhere.

2. **Removed commands, program methods, and renamed APIs.** The Bubble Tea
   guide has three full tables not reflected in any doc:
   removed commands (`EnterAltScreen`, `EnableMouseCellMotion`,
   `HideCursor`/`ShowCursor`, `SetWindowTitle`, bracketed-paste and
   report-focus pairs), removed program methods (`p.Start`,
   `p.SetWindowTitle`, the mouse/alt-screen method family), and renames
   (`tea.Sequentially` -> `tea.Sequence`, `tea.WindowSize()` ->
   `tea.RequestWindowSize`). veg should be recorded as not using these, but an
   upgrade audit that omits three removal tables is incomplete by its own
   standard.

3. **New program options `WithColorProfile` and `WithWindowSize`.** Directly
   relevant to the headless TUI test strategy referenced in
   `docs/research/tui-test-validation.md` and to the migration plan's
   validation sections; neither mentions them.

4. **Viewport's non-breaking v2 feature set.** The migration plan adopts only
   native wheel scrolling. The guide also adds soft wrapping (`SoftWrap`),
   left gutter, highlights (`SetHighlights`/`HighlightNext`), `SetContentLines`,
   `StyleLineFunc`, `FillHeight`, and horizontal wheel. Several of these are
   plausible remediation tools for the chat rendering path (soft wrap and
   per-line styling interact directly with the event-offset mapping work the
   plan's Phase on selection describes). The plan never surveys them, so its
   "viewport.Update forwarding is sufficient" framing understates what the
   component now offers for exactly the problems it is trying to fix.

5. **Viewport's `HighPerformanceRendering` removal.** Small, but it is in the
   guide's per-component "Removed" list and no doc records it.

6. **Help model API changes.** The docs cover `help.DefaultStyles(isDark)` but
   omit `model.Width = 80` -> `SetWidth(80)` and `NewModel()` -> `New()`. veg
   sizes the help model, so the setter change applies.

7. **Lip Gloss API surface beyond colors.** Not recorded: `GetForeground` and
   friends now return `color.Color` (veg reads frame sizes such as
   `GetVerticalFrameSize`, whose return semantics should be re-confirmed);
   underline API changes; new style methods (`Hyperlink`,
   `BorderForegroundBlend`, `PaddingChar`/`MarginChar`). Also the lip gloss
   `tree` subpackage as an alternative to the bubbles tree for the history
   dialog - the docs commit to bubbles tree without noting the alternative
   exists in the same stack.

8. **Glamour guide sections beyond import paths.** "Remove Overline Styles",
   "Update Custom Style Definitions", "Text wrapping issues" (the common-issues
   entry on wrapping is directly relevant to `WithWordWrap(m.viewport.Width())`
   usage). The report's claim that Glamour v2 "retains the APIs used" is true
   for the calls veg makes, but the doc should say the remaining guide sections
   were checked and found inapplicable, rather than not existing as a topic.

9. **Bubbles "Removed `NewModel` aliases" (2e) and the list/paginator/spinner/
   progress/timer/stopwatch/filepicker per-component sections.** veg does not
   use most of these, but the audit's coverage matrix implies whole-guide
   coverage; it covers only the components veg uses and should say so.

## C. Migration plan accuracy and absorption

1. **Premise error.** The plan states "the interim mouse code stays functional
   until the step that replaces it lands, then is deleted in the same step".
   The interim code does not compile as written, so the plan's step sequencing
   assumption (interim remains usable during migration) is already false at
   step 1. The plan should open with the actual state of the tree it is
   migrating, not an assumed one.

2. **The plan does not absorb the missed-changes findings.** The audit doc
   ends with a coverage matrix showing items 1-5 unremediated; the migration
   plan's steps, grep acceptance checks ("no hand-derived screen-row
   constant"), and section 7 "related gaps" record cursor as a symptom only.
   Items 1, 2, 4, 5 never appear in any plan's steps or acceptance criteria.
   A fix plan that leaves the audit's silent-break findings unassigned is not
   complete; each needs either a step (paste routing rules, cursor surfacing),
   an acceptance check (space string), or an explicit "won't fix, rationale"
   entry.

3. **Test plan omissions.** The plan's focused test list (7 areas) has no test
   topic for paste delivery under focus/blur/modal states, no cursor-visibility
   assertion, and no light/dark re-render check - even though those are the
   silent-break classes the audit says are the danger. The test list should be
   extended to match the audit's own risk list.

4. **`mouse.go` doctrine.** The interim file's header comment argues the zone
   design is sound ("cannot go stale", "no framework-level routing"), which is
   the position the gap doc and plan reject. The docs never flag that the
   file itself contains a competing explanation of the architecture. A later
   reader auditing `mouse.go` without the plan in hand gets the opposite
   conclusion. The gap doc should note the file's self-justification as part
   of the incident record.

5. **Explicit decisions are good but some are undesignated.** The plan marks
   the sizing `-1` shrink and dialog-backdrop parity as explicit decisions with
   a required record; good. The `CHAT_HEIGHT_TRIM_LENGTH = 6` item says "note
   it, do not bundle it" but no document is named as where the note lives -
   section 7 is "not part of this migration" with no owner. Minor.

## D. Content corrections for the original docs

These are corrections to what the original docs currently say, kept strictly
forward-looking: they should describe v2 and the work required, with no
narration of what happened, when, or in what order - git tracks that. Any
statement in them that exists to record execution history should be deleted
rather than corrected.

1. **`charm-v2-report.md` status paragraph.** The paragraph asserting the
   baseline upgrade is complete and builds pass is a history claim, not
   upgrade guidance. Delete it. The report's remaining content (verified
   versions, import paths, API changes) is unaffected.

2. **`charm-v2-plan.md` framing.** The plan should be a specification of work
   to be done, nothing more: no execution markers, no "done / not done"
   language, no commit-history framing. The regression contract is the
   current code's required behavior, not a chronicle of how it got there.

3. **Terminology.** "Upgrade", "migration", and "port" are used
   interchangeably across the four docs for two distinct work items: the
   API surface change and the layout/mouse architecture change. Define both
   terms once, at the top of the report, and use them consistently. Do not
   add narrative explaining the distinction's origin.

## Recommended edits (documents only)

For `charm-v2-missed-changes.md`:
- Add the section B items, or record each as checked-and-inapplicable, so the
  coverage matrix is genuinely exhaustive.
- Reconcile severity ordering with the fact that items 2 (paste) and 3
  (cursor) are active UX defects, not just latent risks.

For `charm-v2-layout-migration-plan.md`:
- Correct the "stays functional" premise to state, as a plain assumption of
  the plan, the tree the migration starts from.
- Absorb missed-changes items 1-5 into steps/acceptance criteria or a named
  "decisions needed" section with owners.
- Extend the focused test plan with paste, cursor, and theme cases.

For `charm-v2-layout-mouse-gap.md`:
- Add a pointer to the missed-changes doc so the layout miss is read in the
  context of the other silent breaks.

For `charm-v2-report.md` and `charm-v2-plan.md`:
- Remove execution-history and status claims (section D). State what v2 is
  and what the code must do, without narrating what was or was not done.
- Add the terminology definitions from section D.3.

Standing rule for all working docs: they describe the target state and the
work required to reach it. They do not record change history, execution
status, or incident timelines; git does that.

## Sources checked for this review

- `charm.land/bubbletea/v2@v2.2.0/UPGRADE_GUIDE_V2.md` (all sections
  including the three removal/renames tables and quick reference)
- `charm.land/bubbles/v2@v2.2.2/UPGRADE_GUIDE_V2.md` (all per-component
  sections, viewport feature list)
- `charm.land/lipgloss/v2@v2.1.1/UPGRADE_GUIDE_V2.md` (all sections including
  whitespace, underline, style API changes, tree subpackage)
- `charm.land/glamour/v2@v2.0.1/UPGRADE_GUIDE_V2.md` (all sections including
  common issues)
- `charm.land/lipgloss/v2@v2.1.1/layer.go` (Hit), `charm.land/bubbletea/v2@v2.2.0/mouse.go`,
  `tea.go` (Model interface, View struct), `bubbles/v2@v2.2.2/viewport/viewport.go`
  (wheel), `textarea/textarea.go` (Blink, Cursor)
- The four working docs themselves.
