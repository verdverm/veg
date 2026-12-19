// Package flex is a small subset of CSS flexbox for terminal cells.
//
// A layout is a tree of [Box] values. A container arranges its children along
// one axis, a leaf renders a string. Layout computes rectangles for every node
// and renders them into an area of a fixed width and height; nesting is
// unlimited, so a row can hold columns and vice versa.
//
// The vocabulary is the CSS one, reduced to what a TUI actually uses:
//
//   - a direction per container: [DirRow] (left to right) or [DirColumn]
//     (top to bottom);
//   - fixed sizes on either axis via Width and Height;
//   - children with Flex > 0 sharing the space left over along the main axis;
//   - children without a fixed or flex size measured from their content;
//   - on the cross axis a child stretches to fill the container unless it sets
//     an explicit size.
//
// Layout is pure arithmetic: no styling, no state, no I/O. Sizes are integers
// in cells, so callers decide what a zero-width region means.
package flex
