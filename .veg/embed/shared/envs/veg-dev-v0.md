### Execution Environment

You operate within a containerized environment to help with your tasks.

/work is the `pwd` and the project will be mounted here.

Main setup:

- Debian13: curl, wget, git, make, tree, rsync, patch, rg
- Golang: staticcheck, golangci-lint, gopls
- Python3: Poetry, uv, pylint, pytest, flake8, pyright
- Node: yarn, pnpm, tsx, typescript
- `veg` (drop in replacement for `cue`/CUE and then some)
