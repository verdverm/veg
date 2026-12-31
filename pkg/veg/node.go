package veg

import (
	"cuelang.org/go/cue"
)

type Node[T any] struct {
	Veg Veg

	// do not modify, root value containing
	Value cue.Value

	// The wrapping type
	T *T

	// heirarchy of tracked values
	Parent *Node[T]
	// we (this node) are in between
	Children []*Node[T]

	// cue paths to get up/down hierarchy
}

func (n *Node[T]) VegName() string {
	return n.Veg.Metadata.Name
}

func New[T any](label string, val cue.Value, curr *T, parent *Node[T]) *Node[T] {
	n := &Node[T]{
		Veg: Veg{
			Path:  val.Path().String(),
			Label: label,
		},
		Value:    val,
		T:        curr,
		Parent:   parent,
		Children: make([]*Node[T], 0),
	}

	return n
}

func Upgrade[S, T any](src *Node[S], upgrade func(*Node[T]) *T, parent *Node[T]) *Node[T] {
	n := &Node[T]{
		Veg:      src.Veg,
		Value:    src.Value,
		Parent:   parent,
		Children: make([]*Node[T], 0, len(src.Children)),
	}

	n.T = upgrade(n)

	// walk, upgrading children
	for _, c := range src.Children {
		u := Upgrade(c, upgrade, n)
		n.Children = append(n.Children, u)
	}

	return n
}
