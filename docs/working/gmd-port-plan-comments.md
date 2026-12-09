# User annotations...

I generally want to reduce and simplify. Many of the top-level commands do not make sense in veg, yet others would make additions to gaps in veg.

Clear removals:
- agent, llm cmd and anything to do with that, we can skip on any llm/workflow stuff for now too, let's focus on the mechanical parts first - we will do it the veg way after the port(s)
- server, veg already has one, don't add anything from this in yet, keep gmd out of the server and common handlers and such, just for cli for now, tui/agent-tool after the port - keep in mind
- mcp, it has no implementation, just filler
- env, we do that differently there
- in 4.5, everything but the first two lines can be skipped, .gmd/config.cue can become .veg/gmd.cue for now

Add to veg's root:
- context/actx, we will want to expand this to the rest of veg later
- root doctor, also expand in veg
- web and wiki
- search, this is the hybrid across web/wiki, yes?

Collection and Wiki:

- they are very close in concept, let's have a `veg wiki` command and merge the concepts
- init, cleanup, embed, get, update, status, various query/searches tied to collections/wiki

Consolidation:
- merge the runtime into veg's core, same for database, config, and other related things - a wiki should become another #veg
- web and search can stay independent of the #veg system, I expect these to stay largely the same
- typesense and any other servers should go with the other background services/containers veg uses and/or manages
- put all of gmd's docs under ./docs/gmd/... for now
- put .design as ./docs/gmd/design, move other markdown files there as well

I believe this should cover most of the ./cmd and ./pkg

- rename ./pkg/context to ./pkg/actx
- pkg/testutil should be ported over - it is useful
- most should have natural homes now, with the consolidation of collections and wiki, a /pkg/wiki/... seems in order, ./pkg/web/... is already this way