package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
)

func xIndexes(w *work.FileWork) {
	index := work.PkgIndex

	w.P("func (", w.Ident.GoName, ")", "Indexes() []", work.PkgEnt.Ident("Index"), " {")
	w.P("	return []", work.PkgEnt.Ident("Index"), "{")
	for v := range w.Entity.Indexes() {
		props := slices.Collect(v.Props())
		if len(props) == 0 {
			continue
		}

		// Every part by its column, in the order the index declares them. An
		// index is read from its first column, so the order is what it is
		// for -- and ent's `Fields(...).Edges(...)` puts the edges' columns
		// after every field whatever order they were declared in, so that
		// an index declared `(tenant, created)` was `(created, tenant_id)`.
		// An edge's column is its key's field, the one [xEdgeFields] wrote.
		// Each is said by ent's name for its field, which is `id` for the
		// key whatever its column is called (work.EntName).
		columns := []string{}
		for _, name := range indexFields(v) {
			columns = append(columns, fmt.Sprintf("%q", name))
		}
		w.Pf("		%s(%s)", index.Ident("Fields"), strings.Join(columns, ", "))

		// Under the name it declares, and not the one ent makes up out of its
		// columns. That name is the index: a migration finds the index by it,
		// so one whose columns change is the same index changed -- rebuilt
		// where it stands -- where a name made of the columns is a new index
		// beside the old one, which a migration never drops, and which goes on
		// being written on every insert and read by nothing.
		//
		// Two of one name, and a declared name too long, are refused before
		// anything is written: see refuseIndexKeys.
		if v.Name() != "" {
			w.P(".")
			w.Pf("			StorageKey(%q)", work.IndexKey(w.Entity, v.Name()))
		}
		if v.IsUnique() {
			w.P(".")
			w.Pf("			Unique()")
		}
		if v.IsImmutable() {
			w.P(".")
			w.Pf("			Immutable()")
		}
		if v.ExcludesErased() {
			// A partial index: the rows that carry an erasure stamp are not in
			// it, so they hold nothing unique and the name they had can be used
			// again. Without this a soft erasure would free a row from every
			// read and go on occupying its alias forever, which is "gone" in
			// no sense anybody means.
			//
			// The predicate is written the way the engine stores it, because
			// atlas diffs the two and a mismatch is a migration it plans again
			// on every run. `<column> IS NULL` is already in normal form in
			// both PostgreSQL and SQLite; nothing more complicated is possible
			// here, since an erased field is a nullable time and the question
			// is always the same one.
			//
			// MySQL has no partial indexes at all and ent writes the annotation
			// out for the dialects that do, so a MySQL deployment would get a
			// plain unique index and the wrong behaviour with nothing said.
			// The generated store refuses that dialect; see the store app.
			del := w.Entity.GetErasedField()
			w.P(".")
			w.Pf("			Annotations(%s(%q))",
				w.QualifiedGoIdent(work.PkgEntSql.Ident("IndexWhere")),
				del.Name()+" IS NULL")
		}
		w.P(",")
	}

	// And the fields that said `unique` on themselves, for an entity that
	// erases softly. They are here rather than on the field because only an
	// index can be partial; see promotedUniques.
	if del := w.Entity.GetErasedField(); del != nil {
		for _, f := range promotedUniques(w.Entity) {
			w.Pf("		%s(%q)", index.Ident("Fields"), work.EntName(f))
			w.P(".")
			w.Pf("			Unique()")
			w.P(".")
			w.Pf("			Annotations(%s(%q))",
				w.QualifiedGoIdent(work.PkgEntSql.Ident("IndexWhere")),
				del.Name()+" IS NULL")
			w.P(",")
		}
	}

	w.P("	}")
	w.P("}")
	w.P("")
}

// indexColumns is the columns of the index `v`, in the order it declares
// them: a field's own, and an edge's key's, `<edge>_id`.
func indexColumns(v graph.Index) []string {
	return indexNames(v, func(f graph.Field) string { return f.Name() })
}

// indexFields is [indexColumns] as ent's schema names them, which `Fields`
// takes: the key is `id` there whatever its column is called (work.EntName).
func indexFields(v graph.Index) []string {
	return indexNames(v, func(f graph.Field) string { return string(work.EntName(f)) })
}

func indexNames(v graph.Index, field func(graph.Field) string) []string {
	names := []string{}
	for p := range v.Props() {
		switch p := p.(type) {
		case graph.Field:
			names = append(names, field(p))
		case graph.Edge:
			// A list edge has no column, and is refused before this is
			// asked; see the handler.
			names = append(names, work.EdgeField(p.Name()))
		}
	}
	return names
}

// indexKeys is what every index of the entities asked about so far is stored
// as, and which index that is.
type indexKeys map[string]storedIndex

type storedIndex struct {
	of graph.Entity
	// What to call it: `index "slug"`, `the unique field slug`.
	what string
}

// refuseIndexKeys refuses, every one by name, an index of `e` stored under the
// name of another index of `e` or of an entity in `keys`, and a declared name
// longer than PostgreSQL keeps. The indexes of `e` are added to `keys`.
//
// What every index of the entity is stored as is asked so that two called
// the same are refused here rather than by the database, which refuses the
// second when a migration makes it. That is the ones a name is declared for,
// and the ones ent names after their columns -- an index that declares none,
// and the unique fields promoted to partial indexes (promotedUniques) --
// since a declared `slug` and a unique field `slug` would both be
// `<table>_slug`.
//
// And it is asked over every entity at once, since a database keeps index names
// in one place for every table. The table a name begins with does not keep two
// entities apart by itself: `User_Group` with an index `slug` and `User` with an
// index `group_slug` are both `user_group_slug`. ent does not look across tables
// for it either, so the first migration was where it was found. Another
// separator would tell them apart, and would rename every index there is.
//
// The entities are one database's: a run writes one store, over one client.
func refuseIndexKeys(keys indexKeys, e graph.Entity) error {
	errs := []error{}

	for _, f := range promotedUniques(e) {
		if err := keys.add(work.IndexKey(e, f.Name()), storedIndex{e, "the unique field " + f.Name()}); err != nil {
			errs = append(errs, err)
		}
	}
	for v := range e.Indexes() {
		names := indexColumns(v)
		if len(names) == 0 {
			continue
		}

		name, what := v.Name(), fmt.Sprintf("index %q", v.Name())
		if name == "" {
			// Nothing declared, so ent's name, which is what it always was.
			name, what = strings.Join(names, "_"), "an index of no name"
		}
		key := work.IndexKey(e, name)
		if err := keys.add(key, storedIndex{e, what}); err != nil {
			errs = append(errs, err)
			continue
		}
		if v.Name() != "" && len(key) > work.MaxIndexKey {
			errs = append(errs, fmt.Errorf(
				"%s: %s is stored as %q, which is %d bytes, and PostgreSQL keeps the first %d of a name, so two that begin alike would be one; give the index a shorter name",
				e.FullName(), what, key, len(key), work.MaxIndexKey))
		}
	}

	return errors.Join(errs...)
}

// add records that `v` is stored as `key`, or answers what is already.
func (keys indexKeys) add(key string, v storedIndex) error {
	was, ok := keys[key]
	if !ok {
		keys[key] = v
		return nil
	}
	if was.of == v.of {
		return fmt.Errorf(
			"%s: %s and %s are both stored as %q, and a database holds one index of a name; name the index otherwise",
			v.of.FullName(), was.what, v.what, key)
	}
	return fmt.Errorf(
		"%s: %s of %s and %s of this one are both stored as %q, and a database holds one index of a name, whatever its table; name one of the two otherwise",
		v.of.FullName(), was.what, was.of.FullName(), v.what, key)
}
