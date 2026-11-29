We are working on a large port, read AGENTS.md and NOTES.md for context.

## Next

- [ ] (agent): rework tools
- [ ] (agent): change system prompt construction

## Tasks

Major porting tasks:

- [x] update ADK for given code
- [ ] port docs, change tech stack
- [ ] port tests (that make sense), get running in CI
- [ ] CUE SDKs for Dagger and ADK (more thorough / accurate)

Major port-porting tasks:

- [ ] refactor `veg` agentic subsystem
- [ ] rewrite the TUI
- [ ] embed/port `gdb` (separate project)
- [ ] integrate SpiceDB for permissions, especially agents
- [ ] regenerate AGENTS.md for project and core dependencies

Minor side quests:

- [ ] (tui): `ctrl+p` to open a dialog in chat, just a "hello from menu" - eventually a menu system
- [ ] (tui): `ctrl+t` to open a dialog in chat, that has the session history and can be navigated to select a message or event within a tree
- [ ] (tui): support vim input / mode
- [ ] (adk/tui): support streaming response (write thinking to chat)
- [ ] (adk): stream file writes so we get partial if it hangs up in the middle
- [ ] (agent): export session briefs as markdown
- [ ] (agent): title (small) model config and usage
- [ ] (auth): setup some way to tell which header and env key to supply to openai config
- [ ] (auth): extra provider headers, like OpenCode session ID for routing/cache

Major side quests:

- [ ] (harness): run benchmarks to see if we improve over the reported model values

## Update ADK

- DONE: `google.golang.org/adk/v2 v2.8.0` via `../adk2` with the minimal Clone/Splice patch; Dagger `v1.0.0-beta.30`; upstream `openaimodel` with `APIChatCompletions`; artifact plumbing removed; session service ported to the v2 contract with veg's durability deviation for partial events.
- Investigation: `docs/working/adk-port-report.md`
- Plan + implementation status: `docs/working/adk-port-plan.md`

The port retains veg's custom session schema, Clone/Splice operations, and shared chat/environment history. It uses upstream OpenAI-compatible models, runner behavior, and plugins, with a minimal v2 patch only for the session interface.

Next: validate an actual agent session through an OpenAI-compatible gateway (streaming, function tools, MCP, state deltas, Clone/Splice over REST/WS), then remove the `port/` directory at the end of the port.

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