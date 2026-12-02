package work

import (
	"fmt"

	"github.com/protobuf-orm/protobuf-orm/graph"
)

// RefKeys answers the keys that are a member of the entity's reference,
// `<Entity>Ref`, in the order the entity has them: [graph.Entity.Keys] less
// the hidden indexes. It is the set protoc-gen-orm-service writes the
// reference from and protoc-gen-orm-go writes `Ref`, `Picks` and the `By…`
// constructors for, read the way they read it, and everything this generator
// writes for a key is written from it: a case of the reference's `Which` in
// `<Entity>Pick`, and the targets a Pick by an index over an edge composes.
//
// A hidden index is written to the schema, and is a unique index of the table
// like any other, but it is not a way to name a row: the reference has no
// member and no `RefBy…` message for it, so nothing is written for it here
// either. A disabled index is not among the graph's indexes at all.
//
// A unique edge among the keys is refused, by name, as the other two refuse
// it: none of them writes an edge as a way to name a row.
func RefKeys(e graph.Entity) ([]graph.Elem, error) {
	vs := []graph.Elem{}
	for p := range e.Keys() {
		switch p := p.(type) {
		case graph.Field:
		case graph.Edge:
			return nil, fmt.Errorf("%s.%s: the edge is unique, and this generator does not write an edge as a way to name a row", e.FullName(), p.Name())
		case graph.Index:
			if p.IsHidden() {
				continue
			}
		default:
			panic("unknown type of graph prop")
		}
		vs = append(vs, p)
	}
	return vs, nil
}

// MustRefKeys is [RefKeys] for what is written after the handler refused
// what it refuses: its error is raised as a [Refusal].
func MustRefKeys(e graph.Entity) []graph.Elem {
	vs, err := RefKeys(e)
	if err != nil {
		panic(Refusal{err})
	}
	return vs
}
