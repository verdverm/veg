# Charm v2: Significant Changes the Working Docs Missed

Companion to `docs/working/charm-v2-report.md`, `charm-v2-plan.md`,
`charm-v2-layout-mouse-gap.md`, and `charm-v2-layout-migration-plan.md`.

The original report and plan enumerated the v2 upgrade as an API port
(imports, `View() tea.View`, `KeyPressMsg`, viewport options, styles) and
missed the changes below. Section 0 is the original miss that triggered this
audit; sections 1-5 are the remaining significant misses, ordered by
severity. Silent behavior changes (no compile error) come first.

All upstream citations were verified against the local checkouts under
`.extern/charmbracelet/` and the pinned module-cache sources
(`charm.land/bubbletea/v2@v2.2.0`, `charm.land/bubbles/v2@v2.2.2`,
`charm.land/lipgloss/v2@v2.1.1`,
`github.com/charmbracelet/ultraviolet@v0.0.0-20261008173134-6b8d4baf91b4`).

---

## 0. THE ORIGINAL MISS: v2 changed the rendering contract, not just the API

This is the problem that gave rise to this document and to
`charm-v2-layout-mouse-gap.md`. The original report
(`charm-v2-report.md`, "Required changes in veg", items 1-6) and plan
(`charm-v2-plan.md`, Phase 1) treated `View() tea.View` as a return-type
rename: wrap the old string in `tea.NewView(content)` and move on. That
framing was wrong. `tea.View` is a structured rendering contract:

- `tea.View` carries `Content`, `Cursor`, `MouseMode`, `OnMouse`,
  `AltScreen`, `ReportFocus`, `WindowTitle`, `KeyboardEnhancements`, and
  more - the entire terminal-feature surface that v1 controlled through
  program options and imperative commands.
  - `.extern/charmbracelet/bubbletea/tea.go:84-126` (View struct, OnMouse),
    `:128-131` (Cursor), `:180-192` (AltScreen), `:203-208`
    (DisableBracketedPasteMode, MouseMode).
  - `.extern/charmbracelet/bubbletea/UPGRADE_GUIDE_V2.md`, sections
    "The Big Idea: Declarative Views" and "View Returns a `tea.View` Now"
    (full View-field table).
- Layout and hit-testing are framework responsibilities in v2:
  `lipgloss.Layer` (ID/X/Y/Z, nesting) + `Compositor` measure content and
  compute absolute bounds on every render; `Compositor.Hit(x, y)` returns
  the top-most ID'd layer at a point; `View.OnMouse` runs against the last
  rendered frame.
  - `.extern/charmbracelet/lipgloss/layer.go:22` (`NewLayer`), `:51`
    (`Layer.ID`), `:206` (`NewCompositor`), `:289` (`Compositor.Hit`),
    `:323` (`Compositor.Render`).
  - `.extern/charmbracelet/bubbletea/cursed_renderer.go:928-936`
    (`onMouse` invokes `s.lastView.OnMouse` - hit-testing always references
    the frame on screen).
  - Reference implementation:
    `.extern/charmbracelet/bubbletea/examples/clickable/main.go`.

Consequence: the port kept v1 string-assembly layout
(`fmt.Sprintf("%s\n\n%s\n...")` in `chat.go`, `strings.Builder` accumulation
in `info.go`/`root.go`), so component positions existed only as newline
counts. Mouse support was then bolted on with hand-derived screen-row
offsets (`pkg/agent/cmd/tui/mouse.go` and the zone code in
`chat.go`/`list.go`/`info.go`), including an off-by-one against the chat
border-top and dead info zones. The report mentioned layers only as dialog
primitives (its lines 33 and 222) and never as the layout architecture.

Recorded in: `charm-v2-layout-mouse-gap.md` (problem record) and
`charm-v2-layout-migration-plan.md` (remediation plan, per-file
specification). Those two documents cover this miss; it is listed here
first because it is the root cause, and because the report and plan still
do not acknowledge it.

---

## 1. Space key string changed (silent input break)

**Change.** `msg.String()` returns `"space"` for the space bar, not `" "`.
`Code` is still `' '` (`tea.KeySpace`) and `Text` is still `" "`, so only
string matching breaks.

**Why it matters.** Any `case " ":` switch arm or `key.WithKeys(" ")`
binding silently stops matching. No compile error, no runtime error - the
binding just never fires. This is exactly the class of change an upgrade
report exists to flag.

**Citations.**
- `.extern/charmbracelet/bubbletea/UPGRADE_GUIDE_V2.md`, "Space bar changed"
  and the Quick Reference row `case " ":` -> `case "space":`.
- `.extern/charmbracelet/bubbletea/key.go:187` (`KeySpace = uv.KeySpace`),
  `:195-197` (`KeyPressMsg.String()` delegates to `Key.String()`).
- Pinned ultraviolet
  `~/go/pkg/mod/github.com/charmbracelet/ultraviolet@v0.0.0-20261008173134-6b8d4baf91b4/key.go:391`
  (`Key.String()`), `:446` and `:464` (emits `"space"`), `:617` (parse map).

**Where it applies in veg.** All key matching in `pkg/agent/cmd/tui/` goes
through `msg.String()` / `key.Matches` (`keymaps.go`, `root.go`, `chat.go`,
`list.go`, `info.go`, `dialog_registry.go`). No current binding uses space,
so nothing is broken today - but any future space binding written from v1
habit will silently fail. Requirement: any new binding for a printable key
must match on `msg.Code`/`msg.Text`, not `msg.String()`, or use the
`"space"` string explicitly.

**Missed by.** `charm-v2-report.md` item 2 ("Key events") and
`charm-v2-plan.md` Phase 1 Step 2 ("Key messages") both claim to cover key
changes and list only `KeyPressMsg` and `Code`/`Text`/`Mod`.

---

## 2. Paste is no longer a key event (silent input break)

**Change.** v1 delivered pasted text as `tea.KeyMsg` with `Paste: true` and
the text in `Runes`. v2 delivers dedicated messages:

- `tea.PasteMsg{Content string}` - the pasted text
- `tea.PasteStartMsg` / `tea.PasteEndMsg` - bracketed-paste boundaries

Bracketed paste is enabled by default and controlled declaratively via
`View.DisableBracketedPasteMode` (the v1 `tea.EnableBracketedPaste` /
`tea.DisableBracketedPaste` commands and `tea.WithoutBracketedPaste()`
option are gone).

**Why it matters.** A chat TUI's input path is paste-sensitive. Any
app-level handler that inspected `KeyMsg.Paste` never fires in v2; paste
text arrives as a message type the app may not be forwarding to the focused
component. Bubbles v2 textarea/textinput handle `PasteMsg` internally, so
this works only as long as the message actually reaches the component's
`Update` - which depends on the app's focus/routing logic (in veg, the
root modal gate and `chatModel.Update`'s focused/blurred split).

**Requirement for veg.** A paste handling rule must be specified and
implemented for all three input states (focused, blurred, modal dialog
open): paste while the textarea is focused must reach the textarea's
`Update`; paste while blurred must be explicitly dropped or forwarded by
decision; paste while a modal dialog is open must not leak into background
components. The upgrade checklist must include paste-state tests.

**Citations.**
- `.extern/charmbracelet/bubbletea/UPGRADE_GUIDE_V2.md`, "Paste Messages"
  and "Removed Commands" / "Removed Program Options" tables.
- `.extern/charmbracelet/bubbletea/paste.go:5-11` (`PasteMsg`, `Content`),
  `:16` (`PasteStartMsg`), `:20` (`PasteEndMsg`).
- `.extern/charmbracelet/bubbletea/tea.go:203-204`
  (`DisableBracketedPasteMode`).

**Where it applies in veg.** `chatModel.Update` forwards messages to
`m.textarea.Update` only when focused, and `root.go` gates key input while
a dialog is active. Paste behavior under blur/modal states must be
specified and tested by the plan's verification checklist.

**Missed by.** All four working docs. The word "paste" appears in none of
them.

---

## 3. Cursor rendering contract changed (missing hardware cursor)

**Change.** v1 components drew a styled *virtual* cursor into the view
string (reverse-video cell). v2 makes the cursor renderer metadata:

- `tea.View.Cursor *tea.Cursor` carries position, shape, color, and blink;
  the renderer draws the real terminal cursor. `View.Cursor = nil` hides it
  (replaces `tea.HideCursor` / `tea.ShowCursor`).
- Bubbles components switched from an embedded `cursor.Model` field to
  `Cursor() *tea.Cursor` plus a virtual-cursor toggle:
  - `textarea.Model.Cursor()` - `.extern/charmbracelet/bubbles/textarea/textarea.go:1798`
  - `textinput.Model.Cursor()` - `.extern/charmbracelet/bubbles/textinput/textinput.go:926`
  - `textarea.Model.VirtualCursor()` / `SetVirtualCursor(bool)` -
    `.extern/charmbracelet/bubbles/textarea/textarea.go:492-498`
    (default `true`, `:417`)
  - `SetCursor(col)` renamed `SetCursorColumn(col)` -
    `.extern/charmbracelet/bubbles/textarea/textarea.go:777`
- `cursor.Model`: `Blink` field -> `IsBlinked`
  (`.extern/charmbracelet/bubbles/cursor/cursor.go:76-78`), `BlinkCmd()` ->
  `Blink()`.

**Why it matters.** A v2 app that never sets `View.Cursor` has no visible
input cursor unless the component's virtual cursor is doing the drawing.
The veg TUI never sets `View.Cursor` anywhere, so the hardware cursor is
absent in chat input; whether the textarea's virtual cursor renders depends
on its style/focus state. This is a visible UX regression, not a
compile-visible API change.

**Citations.**
- `.extern/charmbracelet/bubbletea/UPGRADE_GUIDE_V2.md`, View-field table
  (`Cursor`) and "Removed Commands" (`tea.HideCursor`/`tea.ShowCursor`).
- `.extern/charmbracelet/bubbletea/tea.go:128-131` (`View.Cursor`),
  `cursor.go` (`tea.Cursor`, `NewCursor`).
- `.extern/charmbracelet/bubbles/UPGRADE_GUIDE_V2.md`, "Cursor", "Textarea"
  (Cursor subsection), "Textinput", and the Removed Symbols table rows for
  `cursor`, `textarea`, `textinput`.

**Where it applies in veg.** `root.go` `View()` builds `tea.NewView(...)`
and sets only `AltScreen` and `MouseMode`; no `Cursor` assignment exists in
`pkg/agent/cmd/tui/`.

**Requirement for veg.** The chat input cursor must be surfaced: either set
`View.Cursor` from the textarea's `Cursor()` accessor in the root view, or
make an explicit decision that the textarea's virtual cursor is the only
cursor and verify its rendering in both focus states. Whichever is chosen,
the decision must be recorded in the plan's "decisions needed" section and
the cursor must be visible in chat input.

**Missed by.** The report and plan never mention cursors.
`charm-v2-layout-migration-plan.md` section 8 records the *symptom*
("`View.Cursor` is never set") as a side note, but not the contract change
or the component API changes behind it; the remediation is owned in that
plan's section 6, item 3.

---

## 4. Lip Gloss renderer removed; downsampling moved to the output layer

**Change.** Three related breaking changes in Lip Gloss v2:

1. **Renderer removal.** `lipgloss.Renderer`, `NewRenderer`,
   `DefaultRenderer`, `SetDefaultRenderer`, `ColorProfile()`,
   `SetColorProfile()`, and `renderer.NewStyle()` are gone. `Style` is a
   plain value type.
2. **Downsampling relocated.** In v1, `Style.Render()` downsampled colors
   via its renderer. In v2, `Render()` always emits full-fidelity ANSI;
   downsampling happens at print time through `lipgloss.Print/Println/
   Printf/Sprint/...` or a `colorprofile` writer (`lipgloss.Writer`).
   Inside Bubble Tea v2 the program handles it; outside, `fmt.Print` of a
   rendered string emits raw truecolor.
3. **Color type system.** `lipgloss.Color` is now a function returning
   `image/color.Color` (was a string type); `TerminalColor` is removed;
   `AdaptiveColor`/`CompleteColor` moved to `compat` or `LightDark`/
   `Complete` helpers. `WithWhitespaceForeground/Background` became
   `WithWhitespaceStyle(Style)`.

**Why it matters.** The report covered only the `AdaptiveColor` slice of
this (its item 5) and stated "Bubble Tea v2 handles terminal color
downsampling" - true for the TUI, but it never flagged that *any styled
output printed outside the Bubble Tea program* (CLI output, logs, glamour
results printed with `fmt.Print`) now needs the lipgloss writers or a
`colorprofile` writer, and that `TerminalColor`-typed code no longer
compiles. Glamour v2's own guide makes the same point ("Glamour is now
pure"; use `lipgloss.Print`).

**Citations.**
- `.extern/charmbracelet/lipgloss/UPGRADE_GUIDE_V2.md`, sections "Color
  System", "Renderer Removal", "Printing and Color Downsampling",
  "Whitespace Options", and the "Removed APIs" table.
- `.extern/charmbracelet/lipgloss/color.go:68` (`func Color(s string)
  color.Color`), `:200` (`LightDark`).
- `.extern/charmbracelet/lipgloss/writer.go:14` (`Writer`), `:26-53`
  (`Println/Printf/Print`), `:110-152` (`Sprint/Sprintln/Sprintf`).
- `.extern/charmbracelet/lipgloss/style.go:268` (`Style.Render` - no
  renderer, no downsampling).
- `.extern/charmbracelet/lipgloss/whitespace.go:65` (`WithWhitespaceStyle`).
- `.extern/charmbracelet/glamour/UPGRADE_GUIDE_V2.md`, "Handle Color
  Downsampling Explicitly" and "Common Issues: Colors look wrong".

**Where it applies in veg.** The TUI itself is covered by Bubble Tea. The
remaining Lip Gloss API changes are applicable where the TUI reads style
frame sizes (`GetVerticalFrameSize`/`GetHorizontalFrameSize` return values
must be re-confirmed against the v2 `Style` value semantics) and where any
future code uses `GetForeground`-style getters (now `color.Color`) or the
whitespace options (consolidated to `WithWhitespaceStyle`). Verified: no
styled output exists outside `pkg/agent/cmd`, so the standalone
`lipgloss.Writer` path currently has no consumers; the requirement is only
that any future CLI-side rendering of glamour/lipgloss strings goes through
`lipgloss.Writer` or a `colorprofile` writer.

**Missed by.** `charm-v2-report.md` item 5 (partial: AdaptiveColor only)
and item 6 (Glamour: claims the only change is the import path).

---

## 5. Mouse message API overhaul (omitted from the report's change list)

**Change.** The v1 mouse API was replaced wholesale:

- `tea.MouseMsg` is now an **interface**; concrete events arrive as
  distinct types: `MouseClickMsg`, `MouseReleaseMsg`, `MouseWheelMsg`,
  `MouseMotionMsg` (each defined as `type ... Mouse`).
- The `MouseEvent` struct is gone; the data struct is `tea.Mouse`
  (`X`, `Y`, `Button`, `Mod`), reached via `msg.Mouse()` on the interface
  (the concrete types expose the fields directly).
- Button constants renamed: `MouseButtonLeft` -> `MouseLeft`,
  `MouseButtonRight` -> `MouseRight`, `MouseButtonMiddle` -> `MouseMiddle`,
  `MouseButtonWheelUp/Down/Left/Right` -> `MouseWheelUp/Down/Left/Right`.
- v1's `msg.Action` (`MouseActionPress`/`Release`/`Motion`) dispatch is
  replaced by type-switching on the message types.
- Mouse mode moved from `tea.WithMouseCellMotion()` /
  `tea.EnableMouseCellMotion` to `View.MouseMode`.
- Bubbles v2 viewport handles `tea.MouseWheelMsg` natively
  (`MouseWheelEnabled`, `MouseWheelDelta`, including horizontal wheel);
  table and textarea have no mouse handling.

**Why it matters.** The report's "Required changes in veg" section
enumerated key-event changes (item 2) but said nothing about mouse - even
though the plan's non-goals explicitly deferred mouse support. When mouse
work was later requested, no doc had recorded either this message API or
the framework's `OnMouse`/`Hit` routing pattern (section 0), which is how
the interim hand-derived-zone implementation got written.

**Citations.**
- `.extern/charmbracelet/bubbletea/UPGRADE_GUIDE_V2.md`, "Mouse Messages"
  (interface, split types, button rename table) and Quick Reference
  "Mouse Events".
- `.extern/charmbracelet/bubbletea/mouse.go:31-34` (renamed constants),
  `:46` (`MouseMsg` interface), `:71` (`Mouse` struct), `:83`
  (`MouseClickMsg`), `:98` (`MouseReleaseMsg`), `:113` (`MouseWheelMsg`),
  `:128` (`MouseMotionMsg`).
- `.extern/charmbracelet/bubbletea/tea.go:206-208` (`View.MouseMode`),
  `:314-336` (`MouseMode` constants).
- `.extern/charmbracelet/bubbles/viewport/viewport.go:66-69`
  (`MouseWheelEnabled`/`MouseWheelDelta`), `:150-151` (defaults),
  `:693-716` (native wheel handling).

**Where it applies in veg.** `pkg/agent/cmd/tui/mouse.go` and the zone
handlers in `chat.go`/`list.go`/`info.go` use the new types (the code was
written against v2 directly), but the routing architecture is the interim
one being replaced per `charm-v2-layout-migration-plan.md`.

**Missed by.** `charm-v2-report.md` "Required changes in veg" (no mouse
item at all). The layout-migration plan uses the new API and documents
routing, but never records the v1 -> v2 message-API change itself as an
upgrade item.

---

## 6. New key fields and matching semantics

**Change.** Bubble Tea v2 adds key fields with no v1 equivalent:

- `ShiftedCode` - shifted key code (e.g. `'B'` for shift+b)
- `BaseCode` - US PC-101 layout key, for international keyboards
- `IsRepeat` - auto-repeat flag (Kitty protocol / Windows Console)
- `Keystroke()` - `String()` with modifier info always included

The guide also specifies ctrl+letter matching explicitly: `msg.Code == 'c'
&& msg.Mod == tea.ModCtrl`, or `msg.String() == "ctrl+c"`.

**Why it matters.** `IsRepeat` changes held-key behavior in text input
(auto-repeat events are now distinguishable); `ShiftedCode`/`BaseCode`
change how shifted and non-US keys must be matched. Bindings written from
v1 habit using only `msg.String()` may mis-handle shifted or international
keys.

**Citations.** `.extern/charmbracelet/bubbletea/UPGRADE_GUIDE_V2.md`,
sections "Key fields changed", "Space bar changed", "Ctrl+key matching",
"New Key fields".

**Where it applies in veg.** Chat text input (auto-repeat feel), the
`ctrl+?` help matching in `dialog_registry.go` (which must continue to use
`Code`/`ShiftedCode`/`Mod` correctly), and any future printable-key
bindings. Requirement: bindings for printable keys match on `Code`/`Text`,
and the chat input's repeat behavior is verified under a v2 terminal.

**Missed by.** All four working docs.

---

## 7. Removed commands, program methods, and renamed APIs

**Change.** The Bubble Tea v2 guide carries three removal/renames tables:

- Removed commands: `EnterAltScreen`, `ExitAltScreen`,
  `EnableMouseCellMotion`, `EnableMouseAllMotion`, `DisableMouse`,
  `HideCursor`, `ShowCursor`, `Enable/DisableBracketedPaste`,
  `Enable/DisableReportFocus`, `SetWindowTitle`.
- Removed program methods: `p.Start`, `p.StartReturningModel`,
  `p.Enter/ExitAltScreen`, the `p.Enable/DisableMouse*` family,
  `p.SetWindowTitle`.
- Renamed APIs: `tea.Sequentially` -> `tea.Sequence`,
  `tea.WindowSize()` -> `tea.RequestWindowSize` (returns `Msg`, not `Cmd`).

**Why it matters.** These are compile-time breaks, so they surface during
the port - but an audit claiming full coverage of the guide must record
them as checked.

**Where it applies in veg.** Checked: veg uses none of the removed commands,
program methods, or v1 names; `tea.Sequence` and `tea.RequestBackgroundColor`
are the correct v2 forms already in use. No action required; recorded so the
audit is exhaustive.

---

## 8. New program options for testing

**Change.** Bubble Tea v2 adds `tea.WithColorProfile(p)` (force a color
profile) and `tea.WithWindowSize(w, h)` (set initial terminal size).

**Why it matters.** Both exist for deterministic testing: fixed initial
size makes headless layout tests reproducible, and a forced color profile
makes downsampling assertions possible.

**Where it applies in veg.** The headless TUI test strategy
(`docs/research/tui-test-validation.md`) and the focused test plans in
`charm-v2-plan.md` and `charm-v2-layout-migration-plan.md` should specify
these options for any headless `tea.NewProgram` test harness. Requirement:
headless tests construct programs with `WithWindowSize` (and
`WithColorProfile` where color output is asserted).

**Missed by.** All four working docs.

---

## 9. Viewport v2 feature set and removals

**Change.** Beyond the breaking constructor/accessor changes already
recorded, the v2 viewport removes `HighPerformanceRendering` and adds
non-breaking features:

- `SoftWrap` - virtual soft wrapping instead of hard character wrapping
- `LeftGutterFunc` - line-number/side-gutter rendering
- `SetHighlights`/`HighlightNext`/`HighlightPrevious`/`ClearHighlights`
- `SetContentLines([]string)` and `GetContent()`
- `FillHeight` - pad short content to full height
- `StyleLineFunc` - per-line styling
- Horizontal scrolling and horizontal mouse wheel

**Why it matters.** These are the v2-native tools for exactly the problems
the chat rendering path has: message wrapping widths, per-message offsets
and highlighting, and content measurement. The upgrade plan currently treats
`viewport.Update` forwarding as the extent of viewport work and does not
survey the feature set when specifying the event-offset mapping and
wrapping fixes.

**Citations.** `.extern/charmbracelet/bubbles/UPGRADE_GUIDE_V2.md`,
"Viewport" - "Removed" and "New Features (non-breaking)".

**Where it applies in veg.** Chat message rendering (`msgs.go`,
`chat.go`): the event-offset mapping for selection should be specified
against `GetContent()`/`StyleLineFunc`/highlights rather than string
counting, and word-wrap widths should be re-examined now that `SoftWrap`
exists. Requirement: the plan's selection-mapping step evaluates these
features and records the choice.

---

## 10. Bubbles per-component API changes not previously enumerated

**Change.** The Bubbles v2 guide has per-component sections beyond those
the report/plan covered. Checked against veg's usage (`help`, `key`,
`table`, `textarea`, `textinput`, `viewport`):

- `help`: `model.Width = 80` -> `SetWidth(80)`; `NewModel()` -> `New()`;
  `DefaultStyles(isDark)`/`DefaultDarkStyles()`/`DefaultLightStyles()`.
  The plan covers only `DefaultStyles`; the setter/constructor changes
  apply wherever the help model is sized.
- `textarea`, `textinput`, `table`, `viewport`: covered in the report/plan
  (styles, keymaps, accessors, constructor); no further items for veg's
  call sites beyond those and the cursor/paste items above.
- `filepicker`, `list`, `paginator`, `progress`, `spinner`, `stopwatch`,
  `timer`: veg does not import these; recorded as checked-not-applicable.
  (Noted for the future menu/dialog work: `list` v2 uses
  `DefaultStyles(isDark)` and consolidated `styles.Filter` textinput
  styles.)

**Missed by.** `charm-v2-report.md` and `charm-v2-plan.md` (help setter
changes and the coverage statement).

---

## 11. Glamour guide sections beyond import paths

**Change.** The Glamour v2 guide has sections the report does not mention:
"Remove Overline Styles" (overline removed from the style schema), "Update
Custom Style Definitions" (style JSON/schema changes), and "Common Issues:
Text wrapping issues".

**Where it applies in veg.** veg uses the built-in `"dark"` style path and
no custom style JSON, so the style-definition sections are
checked-not-applicable. The wrapping note is applicable: `WithWordWrap`
behavior should be re-verified against v2 wrapping changes when the chat
viewport width plumbing is touched (section 9).

---

## Document coverage matrix

| Change | report | plan | gap doc | migration plan |
|---|---|---|---|---|
| 0. View/layout/mouse rendering contract | missed | missed | recorded | remediation |
| 1. `"space"` key string | missed | missed | - | - |
| 2. Paste message types | missed | missed | - | - |
| 3. Cursor contract + component APIs | missed | missed | - | symptom only (s7) |
| 4. Renderer removal / output-layer downsampling | partial (AdaptiveColor only) | partial | - | - |
| 5. Mouse message API overhaul | missed | - | - | uses API, change unrecorded |
| 6. New key fields (`IsRepeat`, `ShiftedCode`, ctrl matching) | missed | missed | - | - |
| 7. Removed commands/methods/renames | missed | missed | - | - |
| 8. `WithColorProfile`/`WithWindowSize` test options | missed | missed | - | - |
| 9. Viewport feature set + `HighPerformanceRendering` removal | missed | missed | - | - |
| 10. Bubbles per-component changes (help setters; N/A components) | partial | partial | - | - |
| 11. Glamour non-import sections | missed | missed | - | - |

Severity note: items 2 (paste) and 3 (cursor) are active UX defects for the
current input path, not merely latent risks; items 1, 6, and 11 are latent
and triggered by future edits; items 7 is compile-time (already resolved by
the port); item 8 applies to the test harness; items 9 and 10 apply to the
selection/rendering work in the layout migration and dialog phases.

## Sources

- `.extern/charmbracelet/bubbletea/UPGRADE_GUIDE_V2.md` (v2.2.0 checkout)
- `.extern/charmbracelet/bubbles/UPGRADE_GUIDE_V2.md` (v2.2.2 checkout)
- `.extern/charmbracelet/lipgloss/UPGRADE_GUIDE_V2.md` (v2.1.1 checkout)
- `.extern/charmbracelet/glamour/UPGRADE_GUIDE_V2.md` (v2.0.1 checkout)
- Local source files and line numbers cited per section above; pinned
  module-cache ultraviolet
  `v0.0.0-20261008173134-6b8d4baf91b4` for the `"space"` string behavior.
- `docs/working/charm-v2-report.md`, `charm-v2-plan.md`,
  `charm-v2-layout-mouse-gap.md`, `charm-v2-layout-migration-plan.md`