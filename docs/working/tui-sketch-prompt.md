# TUI cmd and refactor

./pkg/agent/cmd/[tui/]... has the main tui we use after the major porting at the start of this project.

I want to, at a high level
1. move the core tui code to a ./pkg/tui
2. have the `veg tui` command open a welcome screen
3. there will be many other views or pages, our current agent, list, and info is one, but it is really a tree like any web ui
4. I would not mind drawing inspiration from React / Redux / Tanstack and similar - though charm is based on another idea - perhaps there are examples or guidelines out there for how to structure this well?
5. commands like `veg agent` should open the new core tui to a specific "page" and flags/args help fill in "path" or "query" parameters
5. generally, there are "modules" that correspond to major features, like agent, gen, flow... they should get their own directories and can have their own pages (not all need more than one though)
6. start a placeholder search "module" and "pages" (history, search)
7. we need a way to navigate around the application - ctrl+<space>/k to open main input dialog anywhere and type anything
8. align with cli/functionality "tree" pattern that shows up at a meta level - like a ./modules and ./components directory, dialogs would go in a ./components/dialogs directory

Modules should be able to contribute their own pieces. For example
- `ctrl+?` should open the help dialog anywhere
- each module/page should contribute their help content, much like cobra help builds up through nesting

This all necessitates a natural structure on the code organization as dirs/files and as types and modularity.
I want to also maintain the ability to move around the TUI without disrupting background work.

I also want to introduce tests as we start from minimal and build our way up. Let's not move things to begin with.
Let's get a "tracer bullet" in place so we can iterate in a way you can do a better job validating.
There are initial ideas in ./docs/refs/charm/tui-test-validation.md

