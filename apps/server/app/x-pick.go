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
}
