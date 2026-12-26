package work

import (
	"strings"

	"github.com/protobuf-orm/ent/entc/gen"
	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/strs"
)

type Name string

func (v Name) Go() string {
	return strs.GoCamelCase(string(v))
}

func (v Name) Ent() string {
	return gen.Pascal(string(v))
}

// EdgeFieldSuffix is what the field holding an edge's key is called: the
// edge's name and this.
//
// The field exists because ent keeps that column either way and, unbound,
// keeps it in an unexported struct member -- so the value is in memory,
// already paid for, and unreadable from anywhere that would use it.
const EdgeFieldSuffix = "_id"

// EdgeField is that field's name for one edge, and EdgeFieldGo is what ent
// calls it in Go.
func EdgeField(edge string) string   { return edge + EdgeFieldSuffix }
func EdgeFieldGo(edge string) string { return Name(EdgeField(edge)).Ent() }

// EntBuilder is what ent calls a type it builds for the entity `e`, `Create`
// or `Query`: ent's name for it and `kind`, `UserGroupCreate` for a
// `User_Group`.
//
// ent drops the underscore from those. It keeps it in everything else this
// generator writes: the entity's type, its predicate, its field of the client
// and what a mutation answers as its type are `User_Group`, and its package is
// `user_group`, each the name it has in the schema, which is the entity's own.
// So those are written from the entity's name and a builder is written from
// this. Written from the entity's name too, `ent.User_GroupCreate`, it was
// undefined in the generated server.
func EntBuilder(e graph.Entity, kind string) string { return Name(e.Name()).Ent() + kind }

// TableOf is the table an entity's rows are in: its name, lower case.
func TableOf(e graph.Entity) string { return strings.ToLower(e.Name()) }

// IndexKey is what an index the schema names is stored as: the entity's table
// and the index's name, `robot_page`.
//
// The table because a database keeps index names in one place for every table
// -- a PostgreSQL schema, a SQLite database -- so `page` alone would be one
// index for every entity that has one. With it, two entities may still meet in
// one key, `user_group_slug` of `User_Group` and of `User`, and are refused.
func IndexKey(e graph.Entity, index string) string { return TableOf(e) + "_" + index }

// MaxIndexKey is the longest [IndexKey] an index the schema names may have: the
// 63 bytes PostgreSQL keeps of a name.
//
// It is so that the name stays the one that was declared, and not so that two
// stay apart. ent's migration never hands a database a longer name: it writes
// the beginning of it and a digest of the whole (Atlas.symbol, in the fork), so
// PostgreSQL has nothing to drop, and two long names that begin alike are two
// indexes. But an index is declared a name to be found by it -- by whoever reads
// the catalogue, or renames it by hand -- and it would be stored under one that
// is written nowhere. So an index that declares none is not asked: its name is
// ent's to make up, and to shorten.
const MaxIndexKey = 63

// EntKey is what ent calls the key of every entity, whatever the schema calls
// it: its field is `id` in an ent schema, `Id` on the entity's type, and its
// predicates are `IdEQ` and the like. The column keeps the schema's name.
const EntKey = "id"

// EntName is what ent calls the field `f`: [EntKey] for its entity's key, and
// its own name for any other. Every identifier this generator hands to ent for
// a field is made from it -- the field in the schema, `Set…`, `…EQ`, `Field…`
// and the member `Proto()` reads -- and every one it hands to the proto, a
// getter, a setter, a member of a reference, from the field's own name.
//
// The key was written by its own name, `ident`, and ent added a key of its
// own beside it, an integer called `id`: an entity keyed by anything but `id`
// did not build, `cannot use k (variable of array type uuid.UUID) as int value
// in argument to IdEQ`.
func EntName(f graph.Field) Name {
	if f == f.Entity().Key() {
		return EntKey
	}
	return Name(f.Name())
}
