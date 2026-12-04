We are working on a large port and refactor, read AGENTS.md and NOTES.md for context.


## broken

In the chat TUI, we have been struggling with the mouse state tracking and event handling.
We know the issue lies within our own code, because these are the shenanigans all terminal TUIs face.

there are several core experiences we need to get working at the same time without ruining performance
1. click to focus, input or history
2. scroll regardless of focus, input or history
3. select or highlight text, anywhere in the entire TUI

There are several constraints or must be as is
- mouse mode for the charm application - this and the next are tied together through an either-or situation - where more features are harder to implement with other settings, this way it's really just select that is challenging
- mouse movement and release for selection, need the custom toggle / handling

I believe it comes down how we are managing the mouse and focus state, we just haven't been able to work out the clean logic and workflows yet that get all three pieces working together. It is currently working excellently for scrolling and focus, best it has been so far, especially performance wise. We need to keep this.


## Next

first:
- [ ] git info in chat session info (branch * file stats * lines changed)
- [ ] get model info from configured providers (limits,thinking,costs)
- [x] show env snapshot information with chat message completion

after:

- [ ] ctrl+[] to jump between messages in the history
- [ ] +/- numbers on fs_edit should be green/red, diff content should show with output verbosity
- [ ] generally better tool call presentation
- [ ] dialog real implementations, also use reflow for help text table formatting? we have something that can help here, and dedup the hardcoded help text sections
- [ ] redo how we populate .extern in teh container
- [ ] on env creation failure, first user message is lost

## Tasks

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
- [ ] (tui): $shell to open shell into currEnv
- [ ] (tui): @... autocomplete filepaths
- [ ] (tui): support vim input / mode
- [ ] (adk/tui): support streaming response (write thinking to chat)
- [ ] (adk): stream file writes so we get partial if it hangs up in the middle
- [ ] (agent): export session briefs as markdown
- [ ] (agent): title (small) model config and usage
- [ ] (auth): setup some way to tell which header and env key to supply to openai config
- [ ] (auth): extra provider headers, like OpenCode session ID for routing/cache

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
