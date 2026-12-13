package app

import (
	"strconv"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
)

// xErase emits Erase, which is a delete by whatever the reference selects on.
//
// Erasing what is not there succeeds. A caller that asked for a row to be gone
// and is told it is gone has got what it asked for, and answering NotFound
// would make the retry of a delete that already worked look like a failure.
//
// That is also what costs the recorder a query it would not otherwise need.
// The delete says how many rows it removed, but by then the row is gone and
// there is nothing left to name it by -- and the reference may have been an
// alias, which is not the key a trail is read back with. So when there is a
// recorder the row is looked up first, and the answer settles both questions
// at once: no row means nothing was erased, and nothing is recorded.
//
// That lookup also *replaces* the delete when it finds nothing, which is worth
// saying out loud: a client-level delete hook that used to fire for an erase of
// a row that was not there stops firing once a recorder is configured. The RPC
// answers the same either way; what changed is that no statement is issued.
func (w *fileWork) xErase() {
	name := w.Ident.GoName

	w.P("func (s ", name, "ServiceServer) Erase(",
		/* */ "ctx ", work.IdentContext, ", ",
		/* */ "req *", w.Src.GoImportPath.Ident(name+"Ref"),
		") (*", w.Src.GoImportPath.Ident(name+"EraseResponse"), ", error) {")
	w.P(" if s.admission!=nil {ctx=request(ctx,req)}")
	// Out of scope is out of reach, and erasing what is out of reach succeeds
	// without erasing anything -- which is the same answer this gives for a
	// row that was never there, and for the same reason. A row named through
	// one out of scope is out of reach too ([fileWork.xPickWithin]).
	w.P("	p, err := ", name, "PickWithin(ctx, s.Scope, req)")
	w.P("	if err != nil {")
	w.P("		return nil, err")
	w.P("	}")
	w.P("")

	// The delete and what a recorder writes about it are one write; see xJoin.
	// An erase that keeps the row and moves its version is one always: the
	// version it steps past is read locked, and the lock is the transaction's
	// ([fileWork.xStamp]).
	del, ver := w.Entity.GetErasedField(), w.Entity.GetVersionField()
	if del != nil && ver != nil {
		w.xJoin("true")
	} else {
		w.xJoin("s.Rec != nil || s.admission != nil")
	}

	// `any`, and not the key's own type spelled out. What a Change carries is
	// an `any` either way, and Add fills it from the row ent handed back --
	// so writing the type here is a second opinion about what that type is,
	// from the proto side rather than the ent side. They agree for every key
	// there is today and there is no reason for this to be the place that
	// finds out when they stop.
	w.P("	var k any")
	w.P("	var previous *", w.Ident)
	w.P("	if s.Rec != nil || s.admission != nil {")
	w.P("		images := s.images(", w.Src.GoImportPath.Ident(name+"Service_Erase_FullMethodName"), ")")
	w.P("		var v *", w.ent.Ident(name))
	w.P("		var err error")
	w.P("		if images.Previous {v,err=st.snapshot(ctx,p,true)} else {")
	w.P("			v,err=st.Db.", name, ".Query().Where(p).Select(", w.entOf(w.Entity, "FieldId"), ").Only(ctx)")
	w.P("		}")
	w.P("		if err != nil {")
	w.P("			if ", w.ent.Ident("IsNotFound"), "(err) {")
	// Gone already, or never there, or out of reach: one answer, and it is not
	// a failure -- a caller cancelling something that may already be cancelled
	// should not have to tell a race from a mistake. What it is **not** is
	// silent about which happened, which is what `erased` is for.
	w.P("				return &", w.Src.GoImportPath.Ident(name+"EraseResponse"), "{}, nil")
	w.P("			}")
	w.P("			return nil, err")
	w.P("		}")
	w.P("")
	// Narrowed **further**, to the row that was found -- so the statement that
	// runs is about the row that will be recorded and not about whatever the
	// reference would select a moment later.
	//
	// Conjoined and not assigned, which is the whole of the difference. This
	// read `p = IDEQ(v)`, which threw away the narrowing `Pick` and `narrow`
	// had just put on it -- so a second erase of an already-erased row still
	// matched, still moved the timestamp, and still recorded a Change saying it
	// had erased it. Two requests, two entries in the trail, one row: the trail
	// said a thing happened twice that happened once, and `n > 0` stopped being
	// the "did this call do it" signal the code below reads it as.
	//
	// It also threw away the **scope**. The row was in scope a moment earlier,
	// so that window is narrow, and a window is not a reason to leave a
	// predicate off.
	w.P("		k = v.Id")
	w.P("		if images.Previous {previous = s.image(v.Proto())}")
	w.P("		p = ", w.entOf(w.Entity, "And"), "(p, ", w.entOf(w.Entity, "IdEQ"), "(v.Id))")
	w.P("	}")
	w.P("")

	// Read before the first statement that writes, as a document's tests are:
	// a failure here leaves nothing to take back.
	if del != nil && ver != nil {
		w.P("	at, err := st.stamp(ctx, p)")
		w.P("	if err != nil {")
		w.P("		return nil, err")
		w.P("	}")
	}
	w.xWriting()
	if del == nil {
		w.P("	n, err := st.Db.", name, ".Delete().Where(p).Exec(ctx)")
		w.P("	if err != nil {")
		w.xEraseRefused()
		w.P("		return nil, err")
		w.P("	}")
	} else {
		// The row stays and says it is gone, which is the whole of soft
		// erasure at this end: every read is narrowed by the same column (see
		// <Entity>Narrow), so the row is out of reach of everything here while
		// still being there for whatever refers to it.
		//
		// The predicate carries that narrowing too, so erasing what is already
		// erased matches nothing, records nothing and succeeds -- which is what
		// erasing what was never there has always done.
		w.P("	u := st.Db.", name, ".Update().Where(p)")
		if ver == nil {
			w.P("	u.Set", work.EntName(del).Ent(), "(st.now())")
		} else {
			// An erase is a write, so the token moves with it. Nothing can
			// compare-and-swap against the row afterwards -- it is out of
			// reach -- but a row brought back by hand would otherwise come
			// back holding a version that was current before it left, and a
			// client that had read it then would find its test still passing.
			//
			// Past the version the row holds, as every write's is
			// ([fileWork.xStamp]), and the mark is the same time: the two are
			// stamped together, and an erase is when its version says.
			w.P("	u.Set", work.EntName(del).Ent(), "(at)")
			w.P("	u.Set", work.EntName(ver).Ent(), "(at)")
		}
		w.P("	n, err := u.Save(ctx)")
		w.P("	if err != nil {")
		w.P("		return nil, err")
		w.P("	}")
	}
	// Only what the statement actually removed. The row was there a moment ago
	// -- it was read to be named -- so this is the narrow window in which
	// somebody else erased it first, and a trail that claimed this request did
	// it would be wrong about who.
	w.P("	if n > 0 {")
	w.P("		if err := record(ctx, s.Rec, s.admission, st.Db, Change{")
	w.P(" Entity: ", strconv.Quote(string(w.Entity.FullName())), ",")
	w.P("			By: ", w.Src.GoImportPath.Ident(name+"Service_Erase_FullMethodName"), ",")
	w.P("			Key: k,")
	w.P("			Previous: previous,")
	w.P("		}); err != nil {")
	w.P("			return nil, err")
	w.P("		}")
	w.P("	}")
	w.P("	if err := tx.Commit(); err != nil {")
	w.P("		return nil, err")
	w.P("	}")
	// What the statement did, and it is the same `n` the trail is written from.
	// Anything that has to be done once -- a nonce, a second-factor attempt, a
	// magic link -- is spent by erasing it, and this is the only place that can
	// say whether **this** call is the one that spent it.
	w.P("	res := &", w.Src.GoImportPath.Ident(name+"EraseResponse"), "{}")
	w.P("	res.", w.Root.Fields.Set(w.contract("EraseResponse"), "erased"), "(n > 0)")
	w.P("")
	w.P("	return res, nil")
	w.P("}")
	w.P("")
}

// xEraseRefused emits what Erase answers when the database refuses the delete
// because another row still names this one: an edge that says
// `ON_DELETE_RESTRICT`, or one that says nothing and is required, for which
// the fork's default is NO ACTION. It is written inside the `if err != nil {`
// after the delete and falls through to it for anything else.
//
// `FailedPrecondition`: the row is there and stays there, and erasing it can
// work once whatever names it is erased or pointed elsewhere, which is the
// caller's to do. It used to be the driver's own error, so `Unknown`, with a
// message that on PostgreSQL named both tables and the constraint.
//
// Without the driver's words, for the reasons [fileWork.xConstraintError]
// gives, and without saying which row or table names it: a caller allowed to
// erase this row may not be allowed to know what refers to it. The driver's
// error is dropped as those are.
func (w *fileWork) xEraseRefused() {
	name := w.Ident.GoName
	w.P("		if err, ok := err.(*", w.ent.Ident("ConstraintError"), "); ok && ",
		work.PkgEntSqlGraph.Ident("IsForeignKeyConstraintError"), "(err) {")
	w.P("			return nil, ", work.PkgGrpcStatus.Ident("Error"), "(", work.PkgGrpcCodes.Ident("FailedPrecondition"),
		", \"", name, " is still named by another row and cannot be erased\")")
	w.P("		}")
}
