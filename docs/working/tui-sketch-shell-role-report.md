# What `pkg/tui/shell` does, whether it is needed, and the name

Follow-up to `tui-sketch-pointer-dispatch-report.md`. The pointer report argues
about what the shell should not do. This one covers what it does, whether the
package has to exist, and whether `shell` is the right name.

## 1. What `pkg/tui/shell` is

`shell/app.go` is 710 lines and one type, `App`, the only `tea.Model` that
returns `tea.View`.

| Concern | Code | Frame owner's job? |
| --- | --- | --- |
| Header and status content | `chromeHeight`, `View` | No. `components/chrome` renders the strings; `App` only calls them. |
| Frame assembly | `View` | Yes. One compositor per frame, measured stacking, absolute `Offsets`. |
| Pointer hit test | `View.OnMouse`, `updateHit` | Yes for the coordinate→layer lookup. No for deciding who may receive it (pointer report). |
| Page area size | `pageArea`, `forwardSize` | Yes. Only it measures chrome and knows the remainder. |
| Cursor resolution | `pageCursor`, `dialogs.Cursor` | Yes. Only it has the absolute offsets. |
| Terminal declarations | `View` (`AltScreen`, `MouseMode`, `WindowTitle`) | Yes. Only the root can set them. |
| Routing and navigation | `router`, `resolve`, `show`, `inited` | Yes. It owns the `core.Router` instance, retained pages, history. |
| Dialog lifecycle | `dialogs core.DialogManager` | Yes as a manager. No as an input gate. |
| Key dispatch | `updateKey` (six ordered rules) | Partly. The order is a real job; `EditorClaimed`'s switch on `'d','k','q'` guesses a child's keys. |
| Theme | `theme`, `forwardTheme` | Yes. One owner, pushed to retained pages. |
| Registry folding | `modules`, `dialogSpecs`, `commands`, `help`, `status` | Yes at construction. `help` folded once at `New` is a documented limitation. |
| Status and error slots | `msg`, `err` | Yes. |

Two thirds of the file is work that must happen once per process, in the only
place that has the assembled frame. The rest is policy (§2).

No document says this. The pointer report argues about one method and treats the
package as given; `tui-sketch-report-1-c.md` §3 lists `app.go` as "shell model and
terminal declarations" and moves on to contracts. A reader can finish the
pointer report without knowing what would be lost if the package were deleted.

## 2. Is it needed

Six things have to be owned by someone:

1. The single `tea.Model`.
2. The single `tea.View`: `AltScreen`, `MouseMode`, `WindowTitle`, `Cursor`,
   `OnMouse`. A page cannot set these (`docs/refs/charm/tui-architecture.md` §2).
3. Measured layout: `core.StackLayers` and `core.Offsets`, page area =
   `height - chrome`.
4. Retention and routing: pages kept per pattern+params, history stack, `Init`
   runs once per page key.
5. One theme value with a push to retained pages and the open dialog
   (`forwardTheme`, `Router.SetTheme`).
6. Folding module contributions: dialogs, commands, help, status.

None of the six can move into `core`. `core` is imported by `components`, and
`components` (chrome, dialogs, palette) is imported by the model, so the model
cannot live in `core`. `deps_test.go` enforces that direction. The package exists
because of that import edge.

The wrong part is the boundary:

- **Modal mouse reachability is in the shell.** `updateHit`'s `IsOpen` return,
  `DialogManager.Update`'s mouse drop, the ID-clearing in `View`. None of this
  is geometry. It is a rule about a component subtree, and it is what the
  pointer report objects to.
- **Key scoping is in the shell.** `updateKey`'s order is fine. `core.EditorClaimed`
  and `core.HelpKeyMatches` (`core/keymap.go`) name a child's behaviour by key
  code and by dialog ID. Same problem as the pointer path.
- **The registry is flat.** `dialogSpecs`, `commands`, `help`, `status` sit on `App`
  as slices; `pageDialogSpecs` re-folds the page's specs on every keystroke. Fine
  at this size, and it is why `App` is 710 lines doing six jobs.

Answer: yes for the frame, no for the policy. Remove the modal-mouse rules and
the key claims from `App`, and what remains is one frame, one theme, one route,
one size, and the measurement for them.

**Merging into `pkg/tui/app.go`** is the other option. `app.go` is 49 lines
(`Modules()`, `Run`, `New`) and already imports `modules/*` and `shell`; nothing
in `deps_test.go` forbids combining them. The reason to keep them apart is test
isolation: golden and headless tests import the package defining `App`, and
merging would put `Modules()` in scope, so a test could not build a frame over
fake modules without importing the real composition. That reason is not written
down anywhere.

## 3. The name

<!-- It's the "runtime" -->

`shell` already means an OS shell in this tree (`pkg/agent/policy/shell.go`,
`allowSubshells` in `schemas/agentic/policy.cue`), and it meant the old root
model in `pkg/agent/cmd/tui/views/doc.go` ("The shell in the parent package routes
tea.Msg to App.Update") and `components/messages/doc.go`. Naming the new package
`shell` makes it read as the ported `views.Model`, which is the shape the pointer
report says should not be carried over.

What the package is: the frame. One `tea.View`, measured layout, the page area,
absolute offsets, the router instance, the theme.

| Name | Reason |
| --- | --- |
| `frame` | Best fit. Already the vocabulary: `core/frame.go`, the plan's "Frame assembly". Used nowhere else. |
| `root` | The Elm term, and `tui-architecture.md` §1 uses it. Also the word for the old `views.Model`, so it carries the same risk. |
| `app` | Taken by `pkg/tui/app.go`. Renaming both removes the reason for two packages. |
| `window` | Too close to `tea.WindowSizeMsg`. |

The rename touches `pkg/tui/shell/` (three files), one import in `pkg/tui/app.go`,
one in `deps_test.go`, and the tests in the package itself. Grep finds `shell`
in `deps_test.go`, `app.go`, `golden_test.go`, `headless_test.go`, and the two
shell test files. If the pointer change lands in the same pass (it edits
`shell/app.go` anyway), do the rename there: `frame.App`.

## 4. Doc comments to add

1. Package comment on `shell/app.go`: the six responsibilities from §2, and one
   sentence stating the boundary — the frame decides geometry and terminal
   declarations, and does not decide whether an event may reach a region. The
   pointer change depends on that sentence being the contract.
2. Why two packages: `core` is imported by `components`, `components` by the
   model, so the model cannot live in `core`; the composition root stays
   separate so tests can build a frame over fake modules.
3. In `tui-sketch-port-chat-report.md` and the plan, note the rename and stop
   using "shell" for the old root model, which is deleted with the old tree.
