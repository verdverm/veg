# Human code review 1: session and tool limits

PR: [#51 — (feat): session and tool policies (limits & permissions)](https://github.com/verdverm/veg/pull/51)
Branch: `session-and-tool-limits` → `main`
Commit reviewed: `7db8562`
Reviewer: verdverm
Review submitted: 2026-12-15

## Comments

### 1. `pkg/agent/agents/context.go` — line 25

> down with this rename, more literate variable names will help the clankers

### 2. `pkg/agent/agents/cue.go` — file-level comment

> I like what I see here, good omens for the rest of the files and an actually well designed subsystem for policies. The high level appears to be here and the usage of policy appears to indicate that the policy package is isolated and idempotent

### 3. `pkg/agent/policy/limits.go` — line 130 (`ResponseUsage`)

> this switch statement seems off
> 1. A step is a round trip, so a response would always be one step, yes? Can we just set that at creation time?
> 2. We are not handling text/thinking parts, nor any output here. Is that intentional or an oversight?

### 4. `pkg/agent/policy/permissions.go` — file-level comment

> I really like the policy breakdown into a plan, run what passes, then reassemble the results

### 5. `pkg/agent/tools/exec/exec.go` — line 90 (`execResultsFromResponse`)

> we need to maintain all the information here, higher up level system are supposed to make these trimming calls - here we are losing actual status and error, no way to know if there is one higher up if truncated

### 6. `pkg/agent/tools/filesys/filesys.go` — line 235 (`readFiles`)

> same here, we always want to return original content and truncation information to the callers further up to make these decisions
>
> I would like to also count how many newlines are in the content and truncated, so we can return an indication of where to start next (TruncatedAtLine) - the last line that got cut by truncation
>
> This applies generally to the other tools too. We want to enrich the return, not modify what was in the code prior to our policy work. One day we may wish to ask the user permission to bypass (eg) - but generally tools should not be making decisions about what the agent will see from their output. That belongs higher up. The tools job is to let those systems know.
