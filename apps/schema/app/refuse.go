package app

import (
	"errors"
	"fmt"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
	"google.golang.org/protobuf/compiler/protogen"
)

// Refuse answers every reason an entity of the files this plugin generates
// cannot be written as an ent schema, or nil. It is asked before anything is
// written, and each reason names the field, the edge or the index, what it
// meets, and what to do. They were panics of the schema app's, with a stack
// that buried the sentence, and the first one found was the only one said.
//
//   - A prop named as an edge's key, `tenant_id` beside `tenant`: see
//     refuseEdgeKeys.
//   - A prop named `id` beside a key named otherwise: see refuseEntKey.
//   - Two indexes stored as one name, of one entity or of two, and a declared
//     name too long for PostgreSQL: see refuseIndexKeys.
//   - A default its field's type does not read: see work.Default.
//   - A field typed as a message, or encoded as a group: see refuseTypes.
//   - An edge with a default, or an on_delete this generator does not know:
//     see refuseEdges.
//   - The list side of an edge to its own kind named as another prop: see
//     refuseInverseNames.
//   - An entity whose name ent writes to a file Go does not build, or that
//     another entity's builders have: see refuseEntNames.
//   - Two entities of one table: see sharedTable.
//   - Two foreign keys of one name: see refuseSymbols.
func Refuse(p *protogen.Plugin, g *graph.Graph) error {
	errs := []error{}
	// The entities already asked about, in the order they are declared: what
	// two entities meet in is said of the second, naming the first.
	seen := []graph.Entity{}
	keys := indexKeys{}
	symbols := fkSymbols{}
	for _, f := range p.Files {
		for _, m := range f.Messages {
			e, ok := g.Entities[m.Desc.FullName()]
			if !ok {
				continue
			}
			errs = append(errs,
				refuseEntNames(seen, e),
				refuseInverseNames(e),
				refuseEdgeKeys(e),
				refuseEntKey(e),
			)
			// Not both: every index and foreign key is named after its table, so
			// two entities of one table would be told of each that they share.
			if err := sharedTable(seen, e); err != nil {
				errs = append(errs, err)
			} else {
				errs = append(errs, refuseIndexKeys(keys, e), refuseSymbols(symbols, e))
			}
			errs = append(errs,
				refuseDefaults(e),
				refuseTypes(e),
				refuseEdges(e),
			)
			seen = append(seen, e)
		}
	}
	return errors.Join(errs...)
}

// refuseEdgeKeys refuses a field or an edge named as the field a single edge
// keeps its key in, `<edge>_id` ([xEdgeFields]): the table would have two
// columns of one name.
func refuseEdgeKeys(e graph.Entity) error {
	errs := []error{}
	for ed := range e.Edges() {
		if ed.IsList() {
			continue
		}
		name := work.EdgeField(ed.Name())
		for q := range e.Props() {
			if q.Name() != name {
				continue
			}
			kind := "field"
			if _, ok := q.(graph.Edge); ok {
				kind = "edge"
			}
			errs = append(errs, fmt.Errorf(
				"%s.%s: protoc-gen-orm-ent keeps the key of the edge %s in a field %s, and this %s is called that; name the %s otherwise",
				e.FullName(), name, ed.Name(), name, kind, kind))
		}
	}
	return errors.Join(errs...)
}

// refuseEntKey refuses a field or an edge named `id` of an entity whose key is
// named otherwise: ent calls the key `id` whatever the schema calls it
// ([work.EntName]), and the schema would have two of the name.
func refuseEntKey(e graph.Entity) error {
	k := e.Key()
	if k.Name() == work.EntKey {
		return nil
	}
	errs := []error{}
	for q := range e.Props() {
		if q.Name() != work.EntKey {
			continue
		}
		kind := "field"
		if _, ok := q.(graph.Edge); ok {
			kind = "edge"
		}
		errs = append(errs, fmt.Errorf(
			"%s.%s: ent calls the key of every entity %s, and the key of this one, %s, is written as that; name the %s otherwise, or name the key %s",
			e.FullName(), q.Name(), work.EntKey, k.Name(), kind, work.EntKey))
	}
	return errors.Join(errs...)
}

// refuseDefaults refuses a default its field's type does not read
// ([work.Default]).
func refuseDefaults(e graph.Entity) error {
	errs := []error{}
	for f := range e.Fields() {
		if _, _, err := work.DefaultOf(f); err != nil {
			errs = append(errs, fmt.Errorf(
				"%s: %w; say a default the field's type reads, or none",
				f.FullName(), err))
		}
	}
	return errors.Join(errs...)
}

// refuseTypes refuses a field whose type no column is written for: one said
// to be a message, which a message field is not -- a message is kept as
// JSON, and `type` left out says so -- and one encoded as a group.
func refuseTypes(e graph.Entity) error {
	errs := []error{}
	for f := range e.Fields() {
		switch f.Type() {
		case ormpb.Type_TYPE_MESSAGE:
			errs = append(errs, fmt.Errorf(
				"%s: type TYPE_MESSAGE is no type protoc-gen-orm-ent writes a column of; leave `type` out, and a message is kept as JSON",
				f.FullName()))
		case ormpb.Type_TYPE_GROUP:
			errs = append(errs, fmt.Errorf(
				"%s: a group, or a message encoded as one (DELIMITED), is no type protoc-gen-orm-ent writes a column of; encode it as a message (LENGTH_PREFIXED)",
				f.FullName()))
		}
	}
	return errors.Join(errs...)
}

// refuseEdges refuses an edge with a default, which nothing could say the
// row of, and an on_delete that is none of the three [onDeleteOf] writes.
func refuseEdges(e graph.Entity) error {
	errs := []error{}
	for ed := range e.Edges() {
		if ed.HasDefault() {
			errs = append(errs, fmt.Errorf(
				"%s: an edge has no default in protoc-gen-orm-ent; leave `default` out, and say `nullable` if the edge may be absent",
				ed.FullName()))
		}
		switch v := ed.OnDelete(); v {
		case ormpb.OnDelete_ON_DELETE_UNSPECIFIED,
			ormpb.OnDelete_ON_DELETE_RESTRICT,
			ormpb.OnDelete_ON_DELETE_CASCADE,
			ormpb.OnDelete_ON_DELETE_SET_NULL:
		default:
			errs = append(errs, fmt.Errorf(
				"%s: on_delete %d is none protoc-gen-orm-ent knows; say ON_DELETE_RESTRICT, ON_DELETE_CASCADE or ON_DELETE_SET_NULL",
				ed.FullName(), v))
		}
	}
	return errors.Join(errs...)
}
