package app

import (
	"slices"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
)

func (w *fileWork) xPick() {
	name_x := w.Ident.GoName
	pkg := w.Src.GoImportPath
	x := func(name string) string { return w.entOf(w.Entity, name) }
	predicate := (w.ent + "/predicate").Ident(name_x)

	// A reference is composed **into** another entity's, which is why the
	// erased predicate is here as well as in <Entity>Narrow. A unique index
	// that names an edge emits `Has<Target>With(<Target>Pick(...))`, and that
	// read never reaches a Narrow of the target -- so without this, a child of
	// an erased row is found by naming its parent, and found through the wall,
	// because a wall narrows the child's tenancy path and not the parent's
	// liveness. <Entity>Id has the same shape and the same hole.
	//
	// Narrow keeps its own copy rather than deferring to this one: it is "the
	// one place a read is narrowed" for reads that name the row directly, and
	// a predicate that holds twice costs a pair of parentheses.
	del := w.Entity.GetErasedField()
	name_pick := name_x + "Pick"
	if del != nil {
		name_pick = "pick" + name_x

		w.P("// ", name_x, "Pick answers with the predicate this reference selects on,")
		w.P("// among the rows that are still here.")
		w.P("//")
		w.P("// Erasure is part of the reference and not only part of a read's scope,")
		w.P("// because a reference to a ", name_x, " is composed into the reference of")
		w.P("// whatever names one: an index over an edge asks this for a predicate and")
		w.P("// puts it inside `Has", name_x, "With`, where no narrowing of a ", name_x)
		w.P("// is ever applied. A child of an erased row would otherwise be readable by")
		w.P("// naming its parent.")
		w.P("func ", name_x, "Pick(",
			/* */ "req *", pkg.Ident(name_x), "Ref",
			") (", predicate, ", error) {")
		w.P("	p, err := ", name_pick, "(req)")
		w.P("	if err != nil {")
		w.P("		return nil, err")
		w.P("	}")
		w.P("")
		w.P("	return ", x("And"), "(", x(work.EntName(del).Ent()+"IsNil"), "(), p), nil")
		w.P("}")
		w.P("")
	}

	fs := w.Root.Fields
	ref := w.contract("Ref")
	which, unset := fs.Which(ref, "key")
	w.P("func ", name_pick, "(",
		/* */ "req *", pkg.Ident(name_x), "Ref",
		") (", predicate, ", error) {")
	w.P("	switch req.", which, "() {")
	// A case for each member of the reference and no other: see
	// work.RefKeys. A hidden index has no member, and its case named a
	// constant that is not there.
	for _, p := range work.MustRefKeys(w.Entity) {
		name_p := work.Name(p.Name())
		switch p_ := p.(type) {
		case graph.Field:
			eq := x(work.EntName(p_).Ent() + "EQ")

			get := "req." + fs.Get(ref, p.Name()) + "()"
			w.P("	case ", pkg.Ident(fs.Case(ref, p.Name())), ":")
			t := p_.Type()
			switch t {
			case ormpb.Type_TYPE_UUID:
				w.P("		if v, err := ", work.PkgEntUuid.Ident("FromBytes"), "(", get, "); err != nil {")
				w.P("			return nil, ", work.PkgGrpcStatus.Ident("Errorf"), "(", work.PkgGrpcCodes.Ident("InvalidArgument"), ", \"", name_p, ": %s\", ", "err)")
				w.P("		} else {")
				w.P("			return ", eq, "(v), nil")
				w.P("		}")
			case ormpb.Type_TYPE_TIME:
				w.P("		return ", eq, "(", get, ".AsTime()), nil")
			default:
				w.P("		return ", eq, "(", work.ToEnt(p_, get), "), nil")
			}
		case graph.Index:
			w.P("	case ", pkg.Ident(fs.Case(ref, p.Name())), ":")
			w.P("		k := req.", fs.Get(ref, p.Name()), "()")
			// The message the reference names a row by this index with.
			key := fs.MessageOf(ref, p.Name())
			w.P("		ps := make([]", predicate, ", 0, ", len(slices.Collect(p_.Props())), ")")
			for p := range p_.Props() {
				name := work.Name(p.Name())
				get := "k." + fs.Get(key, p.Name()) + "()"
				switch p_ := p.(type) {
				case graph.Field:
					eq := x(work.EntName(p_).Ent() + "EQ")
					t := p_.Type()
					switch t {
					case ormpb.Type_TYPE_UUID:
						w.P("		if v, err := ", work.PkgEntUuid.Ident("FromBytes"), "(", get, "); err != nil {")
						w.P("			return nil, ", work.PkgGrpcStatus.Ident("Errorf"), "(", work.PkgGrpcCodes.Ident("InvalidArgument"), ", \"", name_p, ".", name, ": %s\", ", "err)")
						w.P("		} else {")
						w.P("			ps = append(ps, ", eq, "(v))")
						w.P("		}")
					case ormpb.Type_TYPE_TIME:
						// Appended like any other field. Returned here, as it once
						// was, it dropped what came before it and never read what
						// came after: a lookup by (desk, starts_at) matched every
						// row at that time, whatever its desk.
						w.P("		ps = append(ps, ", eq, "(", get, ".AsTime()))")
					default:
						w.P("		ps = append(ps, ", eq, "(", work.ToEnt(p_, get), "))")
					}
				case graph.Edge:
					// The Pick is the target's, since it is the target that is
					// being found. The getter and the predicate are the edge's:
					// the reference message names its field after the edge, and
					// so does ent. The two only agree when the edge is named after
					// what it points at.
					name_target := work.Name(p_.Target().Name())
					w.P("		if p, err := ", name_target, "Pick(", get, "); err != nil {")
					w.P("			return nil, ", work.PkgGrpcStatus.Ident("Errorf"), "(", work.PkgGrpcCodes.Ident("InvalidArgument"), ", \"", name_p, ".", name, ": %s\", ", "err)")
					w.P("		} else {")
					w.P("			ps = append(ps, ", x("Has"+name.Go()+"With"), "(p))")
					w.P("		}")
				default:
					panic("unknown type of graph prop")
				}
			}
			w.P("		return ", x("And"), "(ps...) , nil")
		default:
			panic("unknown type of graph prop")
		}
	}
	w.P("	case ", pkg.Ident(unset), ":")
	w.P("		return nil, ", work.PkgGrpcStatus.Ident("Errorf"), "(", work.PkgGrpcCodes.Ident("InvalidArgument"), ", \"key not set: ", name_x, "\")")
	w.P("	default:")
	w.P("		return nil, ", work.PkgGrpcStatus.Ident("Errorf"), "(", work.PkgGrpcCodes.Ident("Unimplemented"), ", \"unknown type of key: %s\", req.", which, "())")
	w.P("	}")
	w.P("}")
	w.P("")
	w.xPickWithin()
}

// xPickWithin emits `<Entity>PickWithin`, the predicate a reference selects on
// with the row and every row the reference goes through narrowed by a scope,
// as a read of each of their entities is.
//
// # Why every step, and not only the row
//
// A reference by name is a path: a unique index over an edge names a row
// through the row at the other end of the edge, and that row may itself be
// named by a name. Each step is a row the name reads, and a name followed
// through a row the scope keeps from the caller answers whether that row is
// there and what it is called -- which is what a scope keeps from the caller.
// Narrowing the row at the end alone leaves the steps unnarrowed wherever the
// row and its step can be in scope apart. Narrowed at every step, a name
// through a row out of scope is a name of no row, and answered as one.
//
// # How it fails
//
// What is not a reference is refused as [<Entity>Pick] refuses it, in its
// words and field path, before any scope is asked; what the scope answers
// with -- a failure to say what the caller may see -- is answered as it is.
func (w *fileWork) xPickWithin() {
	name_x := w.Ident.GoName
	pkg := w.Src.GoImportPath
	x := func(name string) string { return w.entOf(w.Entity, name) }
	predicate := (w.ent + "/predicate").Ident(name_x)
	fs := w.Root.Fields
	ref := w.contract("Ref")
	which, _ := fs.Which(ref, "key")

	w.P("// ", name_x, "PickWithin answers with the predicate `req` selects on, narrowed")
	w.P("// by `scope` as a read of a ", name_x, " is, and with every row `req` names")
	w.P("// it through narrowed by `scope` as a read of that row's entity is. A name")
	w.P("// through a row `scope` keeps from the caller selects no row.")
	w.P("func ", name_x, "PickWithin(",
		/* */ "ctx ", work.IdentContext, ", ",
		/* */ "scope Scope, ",
		/* */ "req *", pkg.Ident(name_x), "Ref",
		") (", predicate, ", error) {")
	w.P("	p, err := ", name_x, "Pick(req)")
	w.P("	if err != nil {")
	w.P("		return nil, err")
	w.P("	}")

	through := false
	for _, k := range work.MustRefKeys(w.Entity) {
		idx, ok := k.(graph.Index)
		if !ok {
			continue
		}
		edges := false
		for p := range idx.Props() {
			if _, ok := p.(graph.Edge); ok {
				edges = true
			}
		}
		if !edges {
			continue
		}
		if !through {
			w.P("	switch req.", which, "() {")
			through = true
		}
		// The index's own predicate, made again with each edge's target
		// narrowed. Its fields are as Pick has them, and Pick has already
		// said the reference is one.
		w.P("	case ", pkg.Ident(fs.Case(ref, idx.Name())), ":")
		w.P("		k := req.", fs.Get(ref, idx.Name()), "()")
		key := fs.MessageOf(ref, idx.Name())
		w.P("		ps := []", predicate, "{}")
		for p := range idx.Props() {
			name := work.Name(p.Name())
			get := "k." + fs.Get(key, p.Name()) + "()"
			switch p_ := p.(type) {
			case graph.Field:
				eq := x(work.EntName(p_).Ent() + "EQ")
				switch p_.Type() {
				case ormpb.Type_TYPE_UUID:
					// Refused in Pick's own words, and not skipped: Pick has
					// refused it already, and a predicate left out here would
					// match more than the reference names the day it does not.
					w.P("		if v, err := ", work.PkgEntUuid.Ident("FromBytes"), "(", get, "); err != nil {")
					w.P("			return nil, ", work.PkgGrpcStatus.Ident("Errorf"), "(", work.PkgGrpcCodes.Ident("InvalidArgument"), ", \"", work.Name(idx.Name()), ".", name, ": %s\", ", "err)")
					w.P("		} else {")
					w.P("			ps = append(ps, ", eq, "(v))")
					w.P("		}")
				case ormpb.Type_TYPE_TIME:
					w.P("		ps = append(ps, ", eq, "(", get, ".AsTime()))")
				default:
					w.P("		ps = append(ps, ", eq, "(", work.ToEnt(p_, get), "))")
				}
			case graph.Edge:
				name_target := work.Name(p_.Target().Name())
				w.P("		if p, err := ", name_target, "PickWithin(ctx, scope, ", get, "); err != nil {")
				w.P("			return nil, err")
				w.P("		} else {")
				w.P("			ps = append(ps, ", x("Has"+name.Go()+"With"), "(p))")
				w.P("		}")
			default:
				panic("unknown type of graph prop")
			}
		}
		w.P("		p = ", x("And"), "(ps...)")
	}
	if through {
		w.P("	}")
	}
	w.P("	return ", name_x, "Narrow(ctx, scope, p)")
	w.P("}")
	w.P("")
}
