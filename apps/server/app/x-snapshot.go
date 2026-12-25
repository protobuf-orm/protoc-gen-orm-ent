package app

import (
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
)

// xSnapshots is independent of Get: a write-only resource still has recorders.
func (w *fileWork) xSnapshots() {
	name_x := w.Entity.Name()
	// Lock the row before reading the preimage so concurrent writers cannot
	// make the recorded Previous differ from the row this mutation replaced.
	w.P("func (s ", name_x, "ServiceServer) snapshot(ctx ", work.IdentContext,
		", p ", w.entPkg().Ident(name_x), ", lock bool) (*", w.ent.Ident(name_x), ", error) {")
	w.P("	q := s.Db.", name_x, ".Query().Where(p)")
	for edge := range w.Entity.Edges() {
		// A list edge only: the key of any other is in the row, and
		// `Proto()` answers with it -- see [fileWork.xSelectInit].
		if !edge.IsList() {
			continue
		}
		target := edge.Target()
		w.P("q.With", work.Name(edge.Name()).Ent(), "(func(q *", w.ent.Ident(work.EntBuilder(target, "Query")), "){q.Select(", w.entOf(target, "FieldId"), ")})")
	}
	w.P("	q.Modify(func(q *", work.PkgEntSQLBuilder.Ident("Selector"), ") {")
	w.P("		if lock && s.Db.Dialect() != ", work.PkgEntDialect.Ident("SQLite"), " { q.ForUpdate() }")
	w.P("	})")
	w.P("	return q.Only(ctx)")
	w.P("}")

	w.P("func (s ", name_x, "ServiceServer) image(v *", w.Ident, ") *", w.Ident, " {")
	w.P("if v == nil { return nil }")
	w.P("out := ", work.PkgProto.Ident("Clone"), "(v).(*", w.Ident, ")")
	if w.Entity.HasEdges() {
		w.P("m := out.ProtoReflect()")
		for edge := range w.Entity.Edges() {
			w.P("{ f := m.Descriptor().Fields().ByNumber(", edge.Number(), "); if m.Has(f) {")
			w.P("trim := func(r ", work.PkgProtoReflect.Ident("Message"), ") {r.Range(func(f ", work.PkgProtoReflect.Ident("FieldDescriptor"), ", _ ", work.PkgProtoReflect.Ident("Value"), ") bool {if f.Number()!=", edge.Target().Key().Number(), " {r.Clear(f)};return true})}")
			if edge.IsList() {
				w.P("vs:=m.Get(f).List();for i:=0;i<vs.Len();i++ {trim(vs.Get(i).Message())}")
			} else {
				w.P("trim(m.Get(f).Message())")
			}
			w.P("}}")
		}
	}
	w.P("return out")
	w.P("}")

}

// stamps is whether a write of this entity moves a version over one the row
// holds: a Patch or an Apply, or an Erase that keeps the row. An Add stamps a
// row that held none.
func (w *fileWork) stamps() bool {
	if w.Entity.GetVersionField() == nil {
		return false
	}
	rpcs := w.Entity.Rpcs()
	return rpcs.HasPatch() || rpcs.HasApply() || (rpcs.HasErase() && w.Entity.GetErasedField() != nil)
}

// xStamp emits `stamp`, the version a write of the row `p` selects stamps:
// [stampAfter] of the clock and the version the row holds, read under a lock
// the write's transaction keeps until it ends.
//
// # Why it is read, and read locked
//
// The version used to be the clock alone, read in the process before the
// statement was sent. Two writes of one row are executed in the order their
// statements take the row, which is not the order they read the clock in: the
// one that read first can be executed last and stamp the earlier time over the
// later one. A replica whose clock is behind does the same with no race at
// all. Either way the row holds a version earlier than one it held before, and
// whatever orders states of a row by their versions -- a cache keeping the
// newer of two answers, an index dropping an older document -- takes the
// later state for the stale one.
//
// So the version the write steps past is read with the row locked: `FOR NO
// KEY UPDATE` on PostgreSQL, which waits for a writer ahead and answers with
// what it committed; on SQLite a transaction that reads and then writes either
// holds the database's lock across both or is refused the write, so what it
// read is what the row holds when it writes. The lock is the transaction's,
// so the write that follows in it is the next one the row sees.
//
// # Why NO KEY UPDATE and not FOR UPDATE
//
// It is the lock the UPDATE that follows takes anyway, taken a statement
// earlier. It conflicts with itself, with `FOR UPDATE` and with every UPDATE
// or DELETE of the row, so two writers of a row still go one at a time. It
// does not conflict with `FOR KEY SHARE`, which is what PostgreSQL takes on a
// row while another transaction inserts or updates a row whose foreign key
// names it. `FOR UPDATE` does: it made the write wait for every open
// transaction that had just written a row referring to this one, where the
// UPDATE alone would not have, and two of those each holding the reference
// and each writing the row were a deadlock (40P01) the plain UPDATE never was.
// A write that does change a column a foreign key could name -- one under a
// unique index that is not partial; the key itself is never written -- is
// given `FOR UPDATE` by PostgreSQL for that UPDATE, as it would be with no
// read before it, and waits for those transactions as the UPDATE alone did.
//
// A dialect neither of these takes `FOR UPDATE`: the store refuses one today
// (`entpatch.Supports`), and NO KEY UPDATE is PostgreSQL's alone.
//
// Not in the statement: SQLite keeps a time as text, and the later of two
// times, one a column and one a step past it, is arithmetic it does not do at
// the microsecond. One read, by the predicate the write runs with, so a row
// the write would not match is not locked or read.
//
// The clock is asked after the lock is taken, so that the time is read as
// close to the write as it can be; whatever it answers, the step past the
// version read under the lock is the floor.
//
// No row is the clock: the write that follows matches nothing either, and
// says so in its own words.
func (w *fileWork) xStamp() {
	name_x := w.Entity.Name()
	ver := w.Entity.GetVersionField()
	t := w.QualifiedGoIdent(work.PkgTime.Ident("Time"))
	w.P("func (s ", name_x, "ServiceServer) stamp(ctx ", work.IdentContext,
		", p ", w.entPkg().Ident(name_x), ") (", t, ", error) {")
	w.P("	q := s.Db.", name_x, ".Query().Where(p).Select(", w.entOf(w.Entity, "Field"+work.EntName(ver).Ent()), ")")
	w.P("	q.Modify(func(q *", work.PkgEntSQLBuilder.Ident("Selector"), ") {")
	w.P("		switch s.Db.Dialect() {")
	w.P("		case ", work.PkgEntDialect.Ident("SQLite"), ":")
	w.P("		case ", work.PkgEntDialect.Ident("Postgres"), ": q.For(", work.PkgEntSQLBuilder.Ident("LockNoKeyUpdate"), ")")
	w.P("		default: q.ForUpdate()")
	w.P("		}")
	w.P("	})")
	w.P("	v, err := q.Only(ctx)")
	w.P("	if err != nil {")
	w.P("		if ", w.ent.Ident("IsNotFound"), "(err) {")
	w.P("			return s.now(), nil")
	w.P("		}")
	w.P("		return ", t, "{}, err")
	w.P("	}")
	w.P("	return stampAfter(s.now(), v.", work.EntName(ver).Ent(), "), nil")
	w.P("}")
	w.P("")
}
