package app

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protobuf-orm/graph/gogen"
	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// xAdd emits Add, and AddMany beside it when the entity asked for one, both of
// them writing a row the one way [fileWork.xAddCreate] builds it; and the rule
// a layer in front puts on the two of them at once ([fileWork.xAddRule]).
func (w *fileWork) xAdd() {
	w.xAddCreate()
	w.xAddOne()
	if w.Entity.Rpcs().HasAddMany() {
		w.xAddMany()
	}
	w.xAddRule()
}

// xAddCreate emits `create`: the row an Add of one request writes, as a
// builder not yet saved, and what the answer says about its edges.
//
// It is a method of its own because there are two writes of it. An item of an
// AddMany is an Add's request, and it has to become the row an Add of it would
// have been -- the same defaults, the same key, the same refusals -- which two
// copies of this would agree on only until one of them was changed.
func (w *fileWork) xAddCreate() {
	name := w.Ident.GoName
	w.P("// create is the row an Add of `req` writes, as a builder not yet saved,")
	w.P("// and what the answer says about its edges. Add and AddMany both write")
	w.P("// with it, so that an item of an AddMany is the row an Add of it would be.")
	w.P("func (st ", name, "ServiceServer) create(",
		/* */ "ctx ", work.PkgContext.Ident("Context"), ",",
		/* */ "req *", w.Src.GoImportPath.Ident(name+"AddRequest"),
		") (*", w.ent.Ident(work.EntBuilder(w.Entity, "Create")), ", []func(v *", w.Ident, "), error) {")

	edges := slices.Collect(w.Entity.Edges())
	if len(edges) > 0 {
		w.P("	ds := make([]func(v *", w.Ident, "), 0, ", len(edges), ")")
	} else {
		w.P("	var ds []func(v *", w.Ident, ")")
	}
	w.P("	q := st.Db.", name, ".Create()")
	fs := w.Root.Fields
	req := w.contract("AddRequest")
	for p := range w.Entity.Props() {
		// A row is added alive, so there is nothing to set: null is alive. The
		// request has no field for it either -- protoc-gen-orm-service leaves
		// it out of an AddRequest -- so this skip is what makes the emitted
		// code compile as much as it is a rule.
		//
		// It is here rather than in the switch below, where the version field
		// is handled, because the erased field is nullable and so optional: by
		// the time the switch runs, the `if req.HasX() {` that wraps an
		// optional prop has already been written and a `continue` past it would
		// leave the brace open. The version field is never optional, so the one
		// down there is safe.
		if f, ok := p.(graph.Field); ok && f.IsErased() {
			continue
		}

		// The key of a uuid-keyed entity is the one prop an app is given a say
		// in, since it is the one the server would otherwise make up out of
		// nothing. See the Minter hook in apps/store.
		//
		// Only when the schema said the server may make one up. A key declared
		// without a default is one the request has to carry, and handing that
		// case to a minter would turn a missing key into a made-up one.
		if f, ok := p.(graph.Field); ok && p.HasDefault() &&
			f.Type() == ormpb.Type_TYPE_UUID && p.Name() == w.Entity.Key().Name() {
			w.xAddKey(f)
			continue
		}

		name := work.Name(p.Name())
		// What ent calls it, which a `Set…` is made of: `Id` for the key,
		// whatever it is called. An edge's is its own name.
		ent := name
		if f, ok := p.(graph.Field); ok {
			ent = work.EntName(f)
		}

		// The version is the server's to stamp, and the request has no field
		// for it -- protoc-gen-orm-service leaves it out of an AddRequest --
		// so it is handled before anything asks for one. It is never
		// optional, so nothing has been opened that this would leave open.
		if f, ok := p.(graph.Field); ok && f.IsVersion() {
			switch f.Type() {
			case ormpb.Type_TYPE_TIME:
				w.P("	q.Set", ent.Ent(), "(st.now())")

			default:
				panic("version with type other than time not supported yet")
			}
			continue
		}

		u := "req." + fs.Get(req, p.Name()) + "()"

		if p.IsOptional() {
			if graph.IsCollection(p) {
				w.P("	if u := ", u, "; len(u) > 0 {")
				u = "u"
			} else {
				w.P("	if req.", fs.Has(req, p.Name()), "() {")
			}
		}

		switch p := p.(type) {
		case graph.Field:
			set := func(v string) {
				w.P("	q.Set", ent.Ent(), "(", v, ")")
			}

			t := p.Type()

			// A list is kept as the proto holds it, whatever its type says,
			// so it is handed over as it is: see the schema's fieldBuilder.
			if p.IsList() {
				set(u)
				break
			}

			switch t {
			case ormpb.Type_TYPE_UUID:
				w.P("	if v, err := ", work.PkgEntUuid.Ident("FromBytes"), "(", u, "); err != nil {")
				w.P("		return nil, nil, ", work.PkgGrpcStatus.Ident("Errorf"), "(", work.PkgGrpcCodes.Ident("InvalidArgument"), ", \"", name, ": %s\", err)")
				w.P("	} else {")
				set("v")
				w.P("	}")
			case ormpb.Type_TYPE_TIME:
				// Cut as a stamp is, so that the answer -- the row as built
				// here, of which only the key is read back -- is what the
				// database keeps. See the store's `written`.
				set("written(" + u + ".AsTime())")
			default:
				set(work.ToEnt(p, u))
			}

		case graph.Edge:
			// The key as ent holds it, which is what GetKey answers with, and
			// as the target's message holds it for the answer.
			m := p.Target()
			k := w.xKeyGoValue("k", m.Key())

			w.P("	if k, err := ", m.Name(), "GetKey(ctx, st.Db, req.", fs.Get(req, p.Name()), "()); err != nil {")
			w.P("		return nil, nil, err")
			w.P("	} else {")
			w.P("		q.Set", name.Ent(), "Id(k)")
			w.P("		ds = append(ds, func(v *", w.Ident, "){")
			w.P("			v.", fs.Set(w.Entity.FullName(), p.Name()), "(", w.Src.GoImportPath.Ident(m.Name()+"_builder"), "{", fs.Builder(m.FullName(), m.Key().Name()), ": ", k, "}.Build())")
			w.P("		})")
			w.P("	}")
		default:
			panic("unknown type of graph prop")
		}
		if p.HasDefault() {
			w.P("	} else {")
			w.Pf("		q.Set%s(", ent.Ent())
			switch p_ := p.(type) {
			case graph.Field:
				// What the option said, which the schema gives the column too
				// (`work.Default`). It was the zero value here whatever the
				// option said.
				if d, ok := work.Default(p_); ok {
					w.Pf("%s", d)
					break
				}

				t := p_.Type()

				// The empty list, asked before the type, which is what the
				// elements are: by the type alone a list of times was given
				// `st.now()`.
				//
				// Empty and not nil: a nil list is stored as JSON `null`,
				// which is neither NULL nor a list. An Apply that appends to
				// it lost the element on SQLite, and on PostgreSQL kept it
				// after one nobody wrote, `["", "a"]`.
				//
				// Not for a list of messages kept as JSON, which is given the
				// nil below as it always has been: writing it otherwise would
				// change what the rows of a schema that works today hold.
				if p_.IsList() && t != ormpb.Type_TYPE_JSON {
					w.Pf("%s{}", w.goListType(p_))
					break
				}

				// And a default that is made rather than written.
				switch t {
				case ormpb.Type_TYPE_UUID:
					w.Pf("%s()", work.PkgUuid.Ident("New"))
				case ormpb.Type_TYPE_TIME:
					w.Pf("st.now()")
				default:
					if t.Decay() != ormpb.Type_TYPE_MESSAGE {
						panic(fmt.Errorf("default value for type %s is not implemented", t))
					}
					w.Pf("nil")
				}

			case graph.Edge:
				panic("default value for edge is not implemented")
			default:
				panic("unknown type of graph prop")
			}
			w.P(")")
		}

		if p.IsOptional() {
			w.P("	}")
		}
	}
	w.P("	return q, ds, nil")
	w.P("}")
	w.P("")
}

// goListType is the Go type of a list as the proto holds it, `[][]byte` for a
// `repeated bytes` whatever its `type` says, which is what the schema keeps it
// as and so what ent's setter takes: see the schema's fieldBuilder.
func (w *fileWork) goListType(p graph.Field) string {
	d := p.Descriptor()
	t := gogen.GoType(d, ormpb.Type_TYPE_UNSPECIFIED, w.QualifiedGoIdent)
	if d.Kind() == protoreflect.MessageKind {
		t = "*" + t
	}
	return "[]" + t
}

// xAddOne emits Add, which writes the row [fileWork.xAddCreate] builds.
func (w *fileWork) xAddOne() {
	name := w.Ident.GoName
	w.P("func (s ", name, "ServiceServer) Add(",
		/* */ "ctx ", work.PkgContext.Ident("Context"), ",",
		/* */ "req *", w.Src.GoImportPath.Ident(name+"AddRequest"),
		") (*", w.Src.GoImportPath.Ident(name), ", error) {")

	// The row and what a recorder writes about it are one write, so they are
	// done inside one transaction -- and only when there is a recorder, since
	// the row alone is a single statement with nothing to hold it together
	// with. See xJoin.
	w.P(" if s.admission!=nil {ctx=request(ctx,req)}")
	w.xJoin("s.Rec != nil || s.admission != nil")

	w.P("	q, ds, err := st.create(ctx, req)")
	w.P("	if err != nil {")
	w.P("		return nil, err")
	w.P("	}")
	w.P("")

	// Read back only when recording: SQL timestamp precision, database defaults
	// and trigger-produced values belong in the event, not the builder's guess.
	//
	// By the INSERT itself, which answers with the row where the dialect has
	// RETURNING -- ent's `sql/returning` -- so an Add recorded with its image
	// is one statement rather than two. Where it has not, ent reads it with a
	// query of its own, which is what this did everywhere. The edges are not
	// loaded, and need not be: a list edge of a row that did not exist a
	// statement ago has nothing in it, and every other edge's key is in the
	// row.
	w.P("	var stored *", w.ent.Ident(name))
	w.P("	if s.images( ", w.Src.GoImportPath.Ident(name+"Service_Add_FullMethodName"), ").Value {")
	w.P("		q.Stored(&stored)")
	w.P("	}")
	w.P("")
	w.xWriting()
	w.P("	u, err := q.Save(ctx)")
	w.P("	if err != nil {")
	w.xConstraintError()
	w.P("		return nil, err")
	w.P("	}")
	w.P("")

	w.P("	v := u.Proto()")
	w.P("	for _, d := range ds { d(v) }")
	w.P("	var value *", w.Ident)
	w.P("	if stored != nil {")
	w.P("		value = s.image(stored.Proto())")
	w.P("	}")

	// The key is taken from the row rather than from the request: a request
	// may leave it out, and then the one that exists is the one the database
	// or the branch above settled on.
	w.P("	if err := record(ctx, s.Rec, s.admission, st.Db, Change{")
	w.P(" Entity: ", strconv.Quote(string(w.Entity.FullName())), ",")
	w.P("		By: ", w.Src.GoImportPath.Ident(name+"Service_Add_FullMethodName"), ",")
	w.P("		Key: u.Id,")
	w.P("		Value: value,")
	w.P("	}); err != nil {")
	w.P("		return nil, err")
	w.P("	}")
	w.P("	if err := tx.Commit(); err != nil {")
	w.P("		return nil, err")
	w.P("	}")
	w.P("")

	w.P("	return v, nil")
	w.P("}")
	w.P("")
}

// xAddKey emits how the key of a uuid-keyed entity is decided, which is the one
// value in an Add that the server would otherwise invent with nobody able to
// say otherwise.
//
// What the request named, if it named one, is read first and only then handed
// over. So a minter is asked about a key that is already sixteen bytes -- the
// "these are not sixteen bytes" refusal stays here, where it always was, and a
// minter is left with the question that is actually its own: whether this key
// is one this app should store a row of this kind under.
func (w *fileWork) xAddKey(f graph.Field) {
	fs := w.Root.Fields
	req := w.contract("AddRequest")
	has := "req." + fs.Has(req, f.Name()) + "()"

	w.P("	var k ", work.IdentUuid)
	w.P("	if ", has, " {")
	w.P("		if v, err := ", work.PkgEntUuid.Ident("FromBytes"), "(req.", fs.Get(req, f.Name()), "()); err != nil {")
	w.P("			return nil, nil, ", work.PkgGrpcStatus.Ident("Errorf"), "(", work.PkgGrpcCodes.Ident("InvalidArgument"), ", \"", f.Name(), ": %s\", err)")
	w.P("		} else {")
	w.P("			k = v")
	w.P("		}")
	w.P("	}")
	w.P("	if v, err := mint(ctx, st.Mint, ", strconv.Quote(string(w.Entity.FullName())), ", k, ", has, "); err != nil {")
	w.P("		return nil, nil, err")
	w.P("	} else {")
	w.P("		q.Set", work.EntName(f).Ent(), "(v)")
	w.P("	}")
}
