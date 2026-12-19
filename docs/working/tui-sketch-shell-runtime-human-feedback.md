# ./pkg/tui/shell - really the Runtime

the same is likely true for "chrome" - this seems like the "layout" package, but we do not have one
- the root should have a layout - it will have a HeaderBar - which pages *may* contribute to in an expanded view
- each page *may* have a layout (eg chat will have a session info at the bottom, file explorer will have a tree on the left) - a list page may not need one - other pages may have something more complex

the same is likely true for "pallet" - first, it is an inaccurate name, second, why is what it is doing cause it to be under the components directory, this seems like core functionality 

## 1. First and foremost this is not following the project patterns

- Primary subsystems have a Runtime type and package.
- Core `veg` has a Runtime that uses and connects subsystem Runtimes.


## 2. It has duplication and thin wrappers just for the sake of it

- ./pkg/tui/app.go has a Modules() function just to return a slice - it is only used in one place
- A public New() function has no value when the Run() calls it and then does more - I expect this to be an entry point, so we don't really need all this
- Router validation and processing, we should be able to use Echo's router (or similar), without doing http handling, there are modules/packages that are purpose built, we should not create an ai slop hack take on one

