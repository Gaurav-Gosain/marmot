package unused

import (
	"go/token"

	"golang.org/x/tools/go/types/objectpath"
)

type ObjectPath struct {
	PkgPath string
	ObjPath objectpath.Path
}

// XXX make sure that node 0 always exists and is always the root

type SerializedGraph struct {
	nodes       []Node
	nodesByPath map[ObjectPath]NodeID
	// XXX deduplicating on position is dubious for `switch x := foo.(type)`, where x will be declared many times for
	// the different types, but all at the same position. On the other hand, merging these nodes is probably fine.
	nodesByPosition map[token.Position]NodeID
}
