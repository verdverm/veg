# Human Review for chat-tui-better-tweeks-*

branches: `chat-tui-better-tweeks` and `chat-tui-better-tweeks-{lilq,kimi,glm54}`

Each has been given the same task to refactor the older chat tui in preparation for the upcoming broad tui rewrite.

- better code organization on file/dir and interface/component level
- follow best practices and patterns from ./docs/refs/charm/...
- independent implementations, mainly thinking like "react components" and reusable
- we have complexity coming up, so each should have independent logic and rendering
- each will need to have click handlers, ideally there are shared utilities and/or mixins
- tools should be passed both the call and resp, so they can independently decide how to handle
- Session > Message > Part > {event types} is a natural hierchy
- there are the major sections to the chat tui (history, textarea, status), these should be charm utilities
- parallel tool call responses should each update and render completion independently, not when the last one comes in

## Overview


## chat-tui-better-tweeks-kimi



## chat-tui-better-tweeks-lilq


## chat-tui-better-tweeks-glm54
