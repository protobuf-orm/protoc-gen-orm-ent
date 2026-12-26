package app

import (
	"errors"
	"fmt"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
)

func xEdges(w *work.FileWork) {
	edge := work.PkgEdge

	w.P("func (", w.Ident.GoName, ") Edges() []", work.PkgEnt.Ident("Edge"), " {")
	w.P("	return []", work.PkgEnt.Ident("Edge"), "{")
	for p := range w.Entity.Edges() {
		name_edge := p.Name()
		name_target := p.Target().Name()
		self := isSelfManyToOne(w.Entity, p)
		switch inv := p.Inverse(); {
		case self:
			// ent's many-to-one between two rows of one table: the list side
			// written `To`, and the edge the schema declares written `From`
			// it. ent reads the foreign key's action and its name from the
			// edge written `To`, so both go on the list side.
			//
			// Two statements and not ent's shorthand `To(...).From(...)`:
			// the fork's loader copies the `To` side's storage key onto a
			// `From` written in the same statement (entc/load/schema.go,
			// `ne.StorageKey = ne.Ref.StorageKey`), and its generator then
			// refuses a key said on both ("multiple storage-keys defined",
			// entc/gen/type.go). Written apart, the `From` has none of its own.
			w.Pf("		%s(%q, %s.Type)", edge.Ident("To"), inverseName(name_edge), name_target)
			w.P(".")
			fmt.Fprintf(w, "			StorageKey(%s(%q))", w.QualifiedGoIdent(edge.Ident("Symbol")), selfSymbol(w.Entity, name_edge))
			if v := onDeleteOf(p); v != "" {
				w.P(".")
				fmt.Fprintf(w, "			Annotations(%s(%s))",
					w.QualifiedGoIdent(work.PkgEntSql.Ident("OnDelete")),
					w.QualifiedGoIdent(work.PkgEntSql.Ident(v)))
			}
			w.P(",")
			w.Pf("		%s(%q, %s.Type).Ref(%q)", edge.Ident("From"), name_edge, name_target, inverseName(name_edge))
		case inv == nil:
			w.Pf("		%s(%q, %s.Type)", edge.Ident("To"), name_edge, name_target)
		default:
			name_inv := inv.FullName().Name()
			w.Pf("		%s(%q, %s.Type).Ref(%q)", edge.Ident("From"), name_edge, name_target, name_inv)
		}
		if !p.IsList() {
			w.P(".")
			fmt.Fprint(w, "			Unique()")

			// Bound to the field [xEdgeFields] wrote, which is what makes the
			// key readable at all. Without it ent keeps the same column in an
			// unexported member, and `Proto()` can then only answer with an
			// edge somebody eagerly loaded.
			w.P(".")
			fmt.Fprintf(w, "			Field(%q)", work.EdgeField(name_edge))
		}
		if !p.IsNullable() {
			w.P(".")
			fmt.Fprint(w, "			Required()")
		}
		if p.IsImmutable() {
			w.P(".")
			fmt.Fprint(w, "			Immutable()")
		}
		if v := onDeleteOf(p); v != "" && !self {
			w.P(".")
			fmt.Fprintf(w, "			Annotations(%s(%s))",
				w.QualifiedGoIdent(work.PkgEntSql.Ident("OnDelete")),
				w.QualifiedGoIdent(work.PkgEntSql.Ident(v)))
		}
		w.P(",")
	}
	w.P("	}")
	w.P("}")
	w.P("")
}

// isSelfManyToOne reports whether `p`, an edge of `e`, is a single edge to `e`
// itself that nothing pairs with: no inverse declared on it, and no edge
// declared `from` it.
//
// The schema means by it what the same edge to another entity means, many
// rows naming one. ent has no one-sided form of that between two rows of one
// table: a unique `To` edge to its own type with no back-reference is its
// one-to-one ("spouse"), whose column is UNIQUE and which writes the row it
// names as well. So such an edge is written as ent's two-sided form, the list
// side named by [inverseName]. Nothing but ent's own code knows that side:
// every server, conversion and select walks the proto graph, which has no such
// edge.
//
// A single edge paired with another single edge is a one-to-one the schema
// declares, and one paired with a list is already ent's many-to-one; both are
// written as they are declared.
func isSelfManyToOne(e graph.Entity, p graph.Edge) bool {
	return !p.IsList() &&
		p.Target().FullName() == e.FullName() &&
		p.Inverse() == nil &&
		p.Reverse() == nil
}

// inverseName is the name of the list side ent is given for an edge for which
// [isSelfManyToOne] holds.
func inverseName(edge string) string {
	return edge + "_inverse"
}

// selfSymbol is the name of the foreign key of `edge`, an edge of `e` for which
// [isSelfManyToOne] holds: the name ent gives the key of the same edge written
// one-sided toward another entity, `<table>_<ref table>_<edge>` (the fork's
// unexported fkSymbol), both tables here being `e`'s.
//
// The list side is this generator's device, and nothing a database shows is
// named after it: left to itself ent would name the key after the edge written
// `To`, `<table>_<table>_<edge>_inverse`. The name is written whole; a name too
// long for the database is shortened by the fork when the migration runs
// (Atlas.symbol), as every other symbol is, whether ent made it up or a
// schema gave it.
func selfSymbol(e graph.Entity, edge string) string {
	t := work.TableOf(e)
	return t + "_" + t + "_" + edge
}

// fkSymbols is the edge of the entities asked about so far that each foreign
// key is named after.
type fkSymbols map[string]graph.Edge

// refuseSymbols refuses, naming both, an edge of `e` whose foreign key has the
// name of another's among `symbols`, and adds the keys of `e` to them.
//
// ent names a key after its table, the table it refers to and the edge
// ([selfSymbol] says where), and an underscore in any of the three may move one
// name into the next: `x_y`, an edge of `User` to its own kind, and `y`, one of
// `User_User` to an `X`, are both `user_user_x_y`. ent refuses the two as well,
// by their tables; this says which edges.
func refuseSymbols(symbols fkSymbols, e graph.Entity) error {
	errs := []error{}
	for p := range e.Edges() {
		// A list edge holds no key, and is refused by the handler. An edge
		// with an inverse is written `From` that one, and the key is named
		// after the edge written `To`.
		if p.IsList() || p.Inverse() != nil {
			continue
		}
		owner, ref := work.TableOf(e), work.TableOf(p.Target())
		if rev := p.Reverse(); rev != nil && !rev.IsList() {
			// A one-to-one: the key is in the table of the side written `From`.
			owner, ref = ref, owner
		}
		symbol := owner + "_" + ref + "_" + p.Name()
		was, ok := symbols[symbol]
		if !ok {
			symbols[symbol] = p
			continue
		}
		errs = append(errs, fmt.Errorf(
			"%s: the foreign keys of %s and of this edge are both called %q, after their tables and the edge; name one of the two edges otherwise",
			p.FullName(), was.FullName(), symbol))
	}
	return errors.Join(errs...)
}

// refuseInverseNames refuses an entity that already has a field or an edge of
// the name [inverseName] gives the list side of one of its edges: ent would
// refuse the schema, or the name would mean two things.
func refuseInverseNames(e graph.Entity) error {
	errs := []error{}
	for p := range e.Edges() {
		if !isSelfManyToOne(e, p) {
			continue
		}
		name := inverseName(p.Name())
		for q := range e.Props() {
			if q.Name() != name {
				continue
			}
			kind := "a field"
			if _, ok := q.(graph.Edge); ok {
				kind = "an edge"
			}
			errs = append(errs, fmt.Errorf(
				"%s is an edge to its own kind with no inverse, which protoc-gen-orm-ent writes with a list side named %s, and %s has %s of that name",
				p.FullName(), name, e.FullName(), kind))
		}
	}
	return errors.Join(errs...)
}

// onDeleteOf is the entsql action for the foreign key of the ent edge `p` is
// written as, or "" where the schema says nothing, so that the fork's own
// default holds: SET NULL for a nullable column and NO ACTION otherwise.
//
// protobuf-orm says it on the edge that holds the key, and ent reads it from
// the edge written `To` -- the one that is not an inverse -- whichever table
// the key is in. The two are one edge when the key holder is written `To`:
// a single edge with no inverse. When it is written `From` -- the single side
// of a many-to-one declared from its list, or the side of a one-to-one
// written from the other -- ent reads the action from the edge it is written
// from, the Reverse of the one written `To` here. An edge written `From`
// carries nothing: ent would not read it there. The one exception in form is
// an edge [isSelfManyToOne] holds for: it holds the key and says the action
// itself, and is written `From` a list side written `To` just before it,
// which is where it is put.
func onDeleteOf(p graph.Edge) string {
	if p.Inverse() != nil {
		return ""
	}
	v := p.OnDelete()
	if v == ormpb.OnDelete_ON_DELETE_UNSPECIFIED {
		if rev := p.Reverse(); rev != nil && !rev.IsList() {
			v = rev.OnDelete()
		}
	}
	switch v {
	case ormpb.OnDelete_ON_DELETE_RESTRICT:
		return "Restrict"
	case ormpb.OnDelete_ON_DELETE_CASCADE:
		return "Cascade"
	case ormpb.OnDelete_ON_DELETE_SET_NULL:
		return "SetNull"
	case ormpb.OnDelete_ON_DELETE_UNSPECIFIED:
		return ""
	default:
		panic(fmt.Sprintf("%s: unknown on_delete %s", p.FullName(), v))
	}
}
