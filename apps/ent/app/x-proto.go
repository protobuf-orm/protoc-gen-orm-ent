package app

import (
	"fmt"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
)

func xProto(w *work.FileWork) {
	w.P("func (e *", w.Ident.GoName, ") Proto() *", w.Ident, "{")
	w.P("	x := &", w.Ident, "{}")
	fs := w.Root.Fields
	msg := w.Entity.FullName()
	for p := range w.Entity.Props() {
		name := work.Name(p.Name())

		switch p := p.(type) {
		case graph.Field:
			// ent's member for it, `Id` for the key whatever it is called.
			v := "e." + work.EntName(p).Ent()

			is_nillable := p.IsNullable() && p != w.Entity.Key()
			if is_nillable {
				w.P("	if ", v, " != nil {")
				switch p.Type() {
				case ormpb.Type_TYPE_UUID:
					// uuid.UUID is an array not a slice so `v[:]` just work without deref.
				case ormpb.Type_TYPE_JSON:

				default:
					v = "*" + v
				}
			}
			if !p.IsList() {
				// A single value of some types is kept as another Go type than
				// the proto's -- a uuid.UUID, a time.Time, an int32 -- and is
				// converted here. A list is kept as a JSON array of the proto's
				// own element type whatever its type says, so it is handed over
				// as it is.
				switch p.Type() {
				case ormpb.Type_TYPE_ENUM:
					v = work.FromEnt(p, v, w.QualifiedGoIdent)
				case ormpb.Type_TYPE_UUID:
					v = v + "[:]"
				case ormpb.Type_TYPE_TIME:
					v = fmt.Sprintf("%s(%s)", w.QualifiedGoIdent(work.PkgProtoTimestamp.Ident("New")), v)
				}
			}
			w.P("	x.", fs.Set(msg, p.Name()), "(", v, ")")
			if is_nillable {
				w.P("	}")
			}

		case graph.Edge:
			w.P("	if v := e.Edges.", name.Ent(), "; v != nil {")
			w.P("		x.", fs.Set(msg, p.Name()), "(v.Proto())")

			// And when nobody loaded it, the key -- which this row is holding
			// either way, in the column the edge is kept in.
			//
			// It answers with a **reference**: the neighbour's identifier and
			// nothing else. That is not a half-loaded row pretending to be one.
			// It is the only thing this row actually knows about its neighbour,
			// and it is what a client that keeps its own copy of both needs in
			// order to join them without asking again.
			//
			// A list edge has no key here -- it is kept on the other table --
			// so there is nothing to answer with and the loaded case is all
			// there is.
			if !p.IsList() {
				to := p.Target()
				key := to.Key()

				// `*new(T)` rather than a literal, because the key's type is
				// whatever the target declared and only its zero value is the
				// same question in every one of them.
				// As ent holds it: an enum is an `int32` there.
				zero := fmt.Sprintf("*new(%s)", work.EntGoType(key, w.QualifiedGoIdent))

				v := "v"
				if key.Type() == ormpb.Type_TYPE_UUID {
					v = "v[:]"
				} else {
					v = work.FromEnt(key, v, w.QualifiedGoIdent)
				}

				w.P("	} else if v := e.", work.EdgeFieldGo(p.Name()), "; v != ", zero, " {")
				w.P("		r := &", w.Root.Ident(to), "{}")
				w.P("		r.", fs.Set(to.FullName(), key.Name()), "(", v, ")")
				w.P("		x.", fs.Set(msg, p.Name()), "(r)")
			}

			w.P("	}")
		default:
			panic("unknown type of graph prop")
		}
	}
	w.P("	return x")
	w.P("}")
}
