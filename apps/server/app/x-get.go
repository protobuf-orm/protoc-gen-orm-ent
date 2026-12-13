package app

import (
	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
)

func (w *fileWork) xGet() {
	name_x := w.Entity.Name()
	w.P("func (s ", name_x, "ServiceServer) Get(",
		/* */ "ctx ", work.IdentContext, ", ",
		/* */ "req *", w.Src.GoImportPath.Ident(name_x+"GetRequest"),
		") (*", w.Ident, ", error) {")
	fs := w.Root.Fields
	req := w.contract("GetRequest")
	// A row out of scope is one this query does not match, so it is reported
	// below as NotFound rather than as a refusal -- which is the answer to
	// give: that a row exists is itself something a caller who may not read it
	// should not be told. And so is a row named through one out of scope: the
	// name is matched within the scope at every step ([fileWork.xPickWithin]),
	// as a write's is.
	w.P("	p, err := ", name_x, "PickWithin(ctx, s.Scope, req.", fs.Get(req, "ref"), "())")
	w.P("	if err != nil {")
	w.P("		return nil, err")
	w.P("	}")
	w.P("")
	w.P("	q := s.Db.", name_x, ".Query().Where(p)")
	// Each edge a select names is read through its target's own Narrow, with
	// this server's scope: see [fileWork.xSelect].
	w.P("	if err := ", name_x, "SelectInit(ctx, s.Scope, q, req.", fs.Get(req, "select"), "()); err != nil {")
	w.P("		return nil, err")
	w.P("	}")
	w.P("")
	w.P("	v, err := q.Only(ctx)")
	w.P("	if err != nil {")
	w.P("		if ", w.ent.Ident("IsNotFound"), "(err) {")
	w.P("			return nil, ", work.PkgGrpcStatus.Ident("Error"), "(", work.PkgGrpcCodes.Ident("NotFound"), ", \"", name_x, " not found\")")
	w.P("		}")
	w.P("		return nil, err")
	w.P("	}")
	w.P("	return v.Proto(), nil")
	w.P("}")
	w.P("")

}

func (w *fileWork) xGetKey() {
	k := w.Entity.Key()
	// As ent holds it: the key is what this hands to ent next, and a Change
	// carries the key ent handed back.
	t := work.EntGoType(k, w.QualifiedGoIdent)

	name := w.Entity.Name()
	w.P("func ", name, "GetKey(",
		/* */ "ctx ", work.IdentContext, ", ",
		/* */ "db *", w.ent.Ident("Client"), ", ",
		/* */ "ref *", w.Src.GoImportPath.Ident(name+"Ref"),
		") (", t, ", error) {")
	w.P("	var z ", t)

	name_k := work.Name(k.Name())
	fs := w.Root.Fields
	ref := w.contract("Ref")
	w.P("	if ref.", fs.Has(ref, k.Name()), "() {")
	switch k.Type() {
	case ormpb.Type_TYPE_UUID:
		w.P("		if v, err := ", work.PkgEntUuid.Ident("FromBytes"), "(ref.", fs.Get(ref, k.Name()), "()); err != nil {")
		w.P("			return z, ", work.PkgGrpcStatus.Ident("Errorf"), "(", work.PkgGrpcCodes.Ident("InvalidArgument"), ", \"", name_k, ": %s\", ", "err)")
		w.P("		} else {")
		w.P("			return v, nil")
		w.P("		}")
	default:
		w.P("		return ", work.ToEnt(k, "ref."+fs.Get(ref, k.Name())+"()"), ", nil")
	}
	w.P("	}")
	w.P("")

	w.P("	p, err := ", name, "Pick(ref)")
	w.P("	if err != nil {")
	w.P("		return z, err")
	w.P("	}")
	w.P("")

	w.P("	v, err := db.", name, ".Query().Where(p).OnlyId(ctx)")
	w.P("	if err != nil {")
	w.P("		if ", w.ent.Ident("IsNotFound"), "(err) {")
	w.P("			return z, ", work.PkgGrpcStatus.Ident("Error"), "(", work.PkgGrpcCodes.Ident("NotFound"), ", \"", name, " not found\")")
	w.P("		}")
	w.P("		return z, err")
	w.P("	}")
	w.P("")
	w.P("	return v, nil")
	w.P("}")
	w.P("")
}

// xKey emits `key`, the key of the row a write of this server's is about:
// the reference's own key as it is, and a name resolved within this server's
// scope ([fileWork.xPickWithin]). A name of no row in scope is NotFound in
// the words [fileWork.xGetKey] says it in, so a name through a row out of
// scope and a name nobody has are one answer.
//
// The scope is not asked of a key: a key names no row it goes through, and
// the write narrows the row it names with everything else it runs.
func (w *fileWork) xKey() {
	k := w.Entity.Key()
	t := work.EntGoType(k, w.QualifiedGoIdent)
	name := w.Entity.Name()
	fs := w.Root.Fields
	ref := w.contract("Ref")

	w.P("func (s ", name, "ServiceServer) key(",
		/* */ "ctx ", work.IdentContext, ", ",
		/* */ "db *", w.ent.Ident("Client"), ", ",
		/* */ "ref *", w.Src.GoImportPath.Ident(name+"Ref"),
		") (", t, ", error) {")
	w.P("	if ref.", fs.Has(ref, k.Name()), "() {")
	w.P("		return ", name, "GetKey(ctx, db, ref)")
	w.P("	}")
	w.P("	var z ", t)
	w.P("	p, err := ", name, "PickWithin(ctx, s.Scope, ref)")
	w.P("	if err != nil {")
	w.P("		return z, err")
	w.P("	}")
	w.P("	v, err := db.", name, ".Query().Where(p).OnlyId(ctx)")
	w.P("	if err != nil {")
	w.P("		if ", w.ent.Ident("IsNotFound"), "(err) {")
	w.P("			return z, ", work.PkgGrpcStatus.Ident("Error"), "(", work.PkgGrpcCodes.Ident("NotFound"), ", \"", name, " not found\")")
	w.P("		}")
	w.P("		return z, err")
	w.P("	}")
	w.P("	return v, nil")
	w.P("}")
	w.P("")
}
