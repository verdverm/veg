# TASKS.md

This is a task and planning doc - by and for the user.

Do not edit or commit this file.

## Prompt scratch space

---

IMPORTANT REMINDERS:
- follow every instruction in your system prompt - these are required rules
- do not use the first person, there are tone and prompt rules as well
- the working directory is already /work - only relative paths are allowed
- tool calls schemas use a batch `{ "reqests": [{ ... }] }` format - NO pretty printing - a single line of JSON only
- DO NOT workaround permission denials - they are there to prevent your sloppy approaches - Dedicated tools ONLY for working with files. A single violation from workaround results in termination.

## Current

Explicitly excluding anything with vscode extensions

Selected for Development:

- [x] permissions and limits
- [@] new tui setup
- [@] improve chat interface
- [ ] QoL features
  - [ ] auto title with $title <no-args>
  - [ ] filesystem & diff browser
  - [ ] rewind and fork
  - [ ] shell / lazygit in container
  - [ ] exports, summaries, rendered, detail levels (named setups)
- [ ] first modules
  - [ ] move/port agent/tui
  - [~] port gmd
  - [ ] search & wiki interface

  Big:

  - [@] consolidation
  - [ ] docs, refs, agentsmd
  - [ ] adk-cue and subagents
  - [ ] consolidate adk/flow
  - [ ] tool/env improvements (including host environ provider)

### Current: tui refactor

We are building a new tui from scratch
using charm v2 and the best practices.

Phases:

- [@] sketch out proper code and file organization
- [@] get tracerbullet experience in place (modules, layout, interaction)
- [ ] implement real first modules


Relevant dirs:

- ./refs/charm
- ./pkg/tui

Relevant docs:

- docs/working/tui-cmd-and-refactor.md
- docs/working/tui-cmd-and-refactor-report-a.md
- docs/working/tui-cmd-and-refactor-report-b.md
- docs/working/tui-cmd-and-refactor-report-c.md

### Current: Chat interface improvements

*Note*, a significant change has been merged now, keeping this section because it has items yet to do.
Want to get the TUI refresh in first, port chat over, then move forward on improvements.
A few minor rendering nits may be knocked out along the way.

This is in parallel with the refactor work, but still separate.
The goal is to both enhance the chat module while preparing for
migration to the new refactored tui

- [ ] chat history
  - [x] refactor into own dir ./pkg/agents/cmd/tui/components/chat-history/...
  - [ ] session and event detail level
  - [ ] can we make it so events only render once? (move rerender check to per-event/component (maybe this is update check?)) - ideally updated/rendered once when created/processing, but once in history, only user verbosity changes and direct interactions would cause any expensive calculations - i.e. a smart caching system

- [ ] status line
- [ ] info/list table
- [ ] input (basic vim)
- [ ] config and verbosity for session and chat history
  - [ ] defaults config'd by user
  - [ ] our current verbosity for tool's and thinking
  - [ ] session verbosity (compact,normal,expanded)
  - [ ] per-event state for user changes in, per session verbosity (bookkeeping while live, persisted? (later if so))

Relevant dirs:

- ./refs/charm
- ./pkg/agent/cmd/tui
- ./pkg/config



---

---

## Backlog and Notes

QoL:
- [ ] $title (without arg) and titleModel config to auto generate

tool call in theme:
- [ ] +/- numbers on fs_edit should be green/red, diff content should show with output verbosity (should show how many entries are in the edit tool request/response) (style all tool call/resp with theme)
- [ ] generally better tool call presentation

chat history interaction
- [ ] select does not work while model is working, probably the spinners in multiple places, perhaps we pause the spinners while there is highlights in the history
- [ ] ctrl+[] to jump between messages in the history
- [ ] show right border only when chat history focused, sliding indicator too?

dialogs:
- [ ] dialog real implementations, also use reflow for help text table formatting? we have something that can help here, and dedup the hardcoded help text sections
- [ ] same dialog button should also close the respective dialog

Bug?:

- [ ] do we need to be better about having a go context tree instead of a giant shared one? (maybe that is at play in the tool call interrupt issues?)
- [ ] are we still constructing a "fresh agent per prompt" (I think the clanker means message?) Used to do this, but thought we stopped. We want to have a stable state, but also what if we return to a session, we would need to construct the equivalent anyway, so maybe not a bug. What we don't want is to have the system prompt change, so we should only generate that once and use whatever is in the DB from there forward.

--- at the end of some turns
complete prompt: prompt "54f68964-a2b2-43b2-9f2f-2a925ba27308" is not running
fail prompt: prompt "54f68964-a2b2-43b2-9f2f-2a925ba27308" is not running
---

Major porting tasks:

- [x] update ADK for given code
- [ ] port docs, change tech stack
- [ ] port tests (that make sense), get running in CI
- [ ] CUE SDKs for Dagger and ADK (more thorough / accurate)

Major port-porting tasks:

- [x] refactor `veg` agentic subsystem
- [ ] rewrite the TUI
- [ ] embed/port `gdb` (separate project)
- [ ] integrate SpiceDB for permissions, especially agents
- [ ] regenerate AGENTS.md for project and core dependencies

Minor side quests:

- [x] (tui): `ctrl+p` to open a dialog in chat, just a "hello from menu" - eventually a menu system
- [x] (tui): `ctrl+t` to open a dialog in chat, that has the session history and can be navigated to select a message or event within a tree
- [x] (tui): contextual help dialog from `?`, components should self register their help section/text so we do not have to maintain lists
- [ ] (tui): $env2host and $host2env to copy/sync diffs (dagger when sourcing diff in env, git when sourcing diff from host - any existing diff in env)
- [ ] (tui): $shell to open shell into currEnv
- [ ] (tui): @... autocomplete filepaths
- [ ] (tui): input area history
- [ ] (tui): support vim input / mode
- [ ] (adk/tui): support streaming response (write thinking to chat)
- [ ] (adk): stream file writes so we get partial if it hangs up in the middle
- [ ] (agent): export session briefs as markdown
- [ ] (agent): title (small) model config and usage
- [ ] (auth): setup some way to tell which header and env key to supply to openai config
- [ ] (auth): extra provider headers, like OpenCode session ID for routing/cache
- [ ] (agent/tui): use OTEL to stream exec, how to stream write? Use the real final when actually done
- [ ] (tui): scroll not working when event output crosses the bottom (and user is not "scrolled" to bottom, need to be within event height, or check before adding to decide)

Major side quests:

- [ ] refactor/rewrite .veg/*.cue
- [ ] context/reference files for dependencies
- [ ] (harness): run benchmarks to see if we improve over the reported model values
- [ ] Docs and examples rework (after the new developer experience is solidified)
- [ ] README Examples section (use details to start most collapsed)
- [ ] subcontainer list / config; commands can say which they need to operate, only those checked / started

Uncategorized:

- [ ] host and none env, appropriate tool swaps
- [ ] ctrl+left/right moves (sub)agents
- [ ] ctrl(+shirt)+arrows (when dialog open, take over these keymaps) to move/jump nodes under forking / time travel / history
- [ ] when the user changes verbosity and is at the bottom, we should auto scroll to the bottom, ideally we could maintain position - generally want to know what text belongs to what message, by indexing lines during construction? possible? what about after resize? click to toggle verbosity on a single tool output?
- [ ] is there a way to make the history composed of multiple components (like a message component) and still have scroll? (ok if large sections cannot copy well, would prefer to get the raw markdown anyway, terminal copying loses formatting, like inline/block code)

## Change tools and system prompt construction

today:

- we construct the system prompt every iteration
- AGENTS.md and other files are injected, these should only be done as tool calls in the session history sequence, what we have today busts the cache
- generally, what is there was written more than a year ago and were made in experimentation / ignorance

Want:

- system prompt created once, at the start, with contextual/environment/configuration related details
- contextual files (like AGENTS.md and glob matching references) should be loaded like fs_read
- The list of prompt files to concat should be in the agent config
- tools and env can populate
- progressive disclosure for all the things, dedicated tool to help with this (search/list/detail-levels for skills/tools/etc)
- all tools should support a list of requests in one call
- agent config in frontmatter, support other formats (dot dirs like .opencode,.agents,.github/whatever,.claude)

Remove:

- cache/memory/subconscious tools

Open?

- can fs_read stay the way it is? Does it both populate the response with content and the internal bookkeeping, so we know all files / context that has been loaded and attached? fs_read does need to change to support reading start->end line numbers, not always the full file
- what about other tool calls?

Addendum:

- fs_list should report file line/word count with the results, so the agent has an idea of how big files are

## Port Docs

tbd... base on tanstack, react, tailwind, cloudflare

- ../verdverm.com as a guideline, but let's use filesystem based routing instead of the dynamic ones there
- similar cloudflare setup, domain should be https://veg.verdverm.com (some pnpm script names should be changed for clarity)

## Port Tests

tbd... but should be running on github actions for now

## CUE SDKs for Dagger and ADK

Develop a `./gen` folder/scripts/package for Dagger and ADK which generates the `veg` internals (CUE & Go) to create more complete mappings from CUE -> veg engine(s) -> respective SDKs. Dagger is already pretty close (iirc), unsure about ADK (might be the start of something) but also ADK has changed. Neither has been done mechanically (aiui).

## Refactor agentic and tui subsystems

- Investigate opencode database schema and session management


---

# Completed

## Update ADK

- DONE: `google.golang.org/adk/v2 v2.8.0` via `.extern/adk` with the minimal Clone/Splice patch; Dagger `v1.0.0-beta.30`; upstream `openaimodel` with `APIChatCompletions`; artifact plumbing removed; session service ported to the v2 contract with veg's durability deviation for partial events.
- Investigation: `docs/working/adk-port-report.md`
- Plan + implementation status: `docs/working/adk-port-plan.md`

The port retains veg's custom session schema, Clone/Splice operations, and shared chat/environment history. It uses upstream OpenAI-compatible models, runner behavior, and plugins, with a minimal v2 patch only for the session interface.
