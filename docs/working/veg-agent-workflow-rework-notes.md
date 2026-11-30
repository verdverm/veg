# User Notes

(some of this is general rambling)

## General / main

- we want to maintain the ability to have an abstracted client (sdk,api,tui,cli) to the full veg subsystems, even though we are focused on agent/chat here - the eventual tui rewrite will wrap everything
- the setup/events we produce for/from agent chat / workflows should be available / streamed as needed
- we should support having multiple agents running in the background, probably needs the server - agent updates should happen in the background, session list will need more affordances to whether the agent is done, waiting, running, needs attention, etc...
- there is a database table rework likely needed, re: subagents, forking, time-traveling, hopefully we can avoid that until most of this other work is done (ie those features come later / last)

## The `~/verdverm/agentic` project

The whole repo has a bunch of my stuff, in varying states of maturity and usage (some no longer used).

- `./plugins/opencode/better-*` - a number of ideas for how this should work, some trying to replicate features here too though.
    - `./better-commands` - configured commands (like package.json scripts), idea being that we could remove bash to avoid slop
    - `./better-{context,prompts,skills}` - really one thing here, ideas for how context (system prompt, in-session) can work
- `./overlay/home` - examples of opencode/pi config directories, veg's will look similar, but be CUE and different too. We'll have good defaults built-in (via catalog), that users can alter or define completely.

### How I envision the agent / session workflow

- user creates new session (we need to store some defaults, which the user can change through the `ctrl+*` dialogs)
- live agent created, system prompt generated with configured (concat'd) files, plus dynamic information from selected tools/env/skills/subagents....
- streaming responses and partial results

### Initial system prompt and subsequent auto-injected context as message (parts)

How these work should be well documented for man and machine.
The eventual permission system will play into this as well.

#### System prompt (in order):

- agent prompt, configured extras
- progressive reveal system (details tbd)
- tools/skills/mcp/subagents (minimal)
- project AGENTS/CLAUDE.md  (depending on default/user preference ordering / heuristics / symlinks)

There is also inspiration I want to draw from Scion (and bringing together various concepts/flexible pieces to define the live agent, but not harness flexibility, just this one) and the existing prompt templating system. Some amount of templating probably remains (for their system agent prompts so they can decide where the dynamic pieces are put in the concat of all pieces to get the eventual first agent prompt)

The reference opencode plugins probably had some amount of dynamic data the user could know about when writing their agent prompts

#### After first message:

- AGENTS.md and glob'd references are injected as tool call req/resp parts - we already have some matching code, just need to change how it is used. Not sure if glob'd references are described or documented anywhere - certainly outdated if so, my understanding of context engineering and progressive reveal has evolved and needs to be captured into this workflow.
- ...? much of this probably happens as tool call intercepts and modifications
- how do opencode and pi handle this

### Tools

I want to get a tool refresh in. There are still many I want to add (session history, subagents, more...) and we need to audit the existing as well. There will be an entire section on this, and eventual documentation.
We need to dig into this more before changing anything.

- session history
    - CRU(!D) + search (more later when we bring in `gmd`)
- subagents
    - one tool for working with them, different params for different actions
- progressive reveal for tools/search, the whole thing (not sure what to call this yet)
- filesystem tools that work more like other harnesses
- gmd based tools (the intent is to archive that project and move core functionality here)
- hook into life-cycle (eg. ~/verdverm/agentic/plugins/opencode/better-toolcalls (guardrails))

Related:

- only advance `currEnv` when the filesystem has changed (?) - many calls are read only

### other harness dot dirs, config, and context

- would like to support (with optional user defined priority)
- agent frontmatter
- permissions

### Initial permission system

- support opencode v1/v2, pi extension I am using
- bash parser (others) so we can check (1) chained / piped calls (2) inline scripts (bash,python,js)
    
### Other

- I suspect we will need to change the shape of agent configuration.
