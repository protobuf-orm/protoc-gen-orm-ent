// Package nametest is a fixture of entities named after the identifiers the
// code generated for an entity uses, in lower case: the ones the store
// declares at package level, the parameters, locals and import names the
// per-entity servers use most, and the five #17 was opened with.
//
// An entity's ent package is named after the entity in lower case, and it was
// imported under that name -- so each of these was an app that did not
// compile: a second declaration of a name the package declares, or a local
// that shadows the package in a function that uses it. Each is imported as
// `ent<Entity>` now, and this fixture is generated and built to say so.
//
// And the names ent's own code used for locals, `Ctx`, `Err`, `Ok`, `M`, `I`,
// `T` and `Name`, which ent's output did not compile with until the fork
// imported a schema's package by an alias too.
//
// And Artifact, whose fields protoc-gen-go does not call what their names in
// CamelCase would: `build` (`GetBuild_`, `Build_` in a builder), and `label`
// beside `get_label`. And Release, unique by an index over a string, a bool
// and an integer. And Lot, with a unique index the reference names a row by,
// a hidden one it has no member for, and a disabled one, which is no index.
// And Spindle, found by an enum declared at the top of its file and by one
// declared inside it, each unique and each in a unique index, pointing at a
// Gauge, which is keyed by an enum. And Dial and Notch, keyed by an integer
// and by an enum the schema names otherwise than `id`. And User_Group and
// Group_Seat_2, whose underscores ent keeps in every name but its builders'.
//
// Nothing generated here is committed, so that it adds nothing to the diff of
// a change to the generator; CI generates it, builds it and tests it.
package nametest

//go:generate go tool ent generate --target ./ent --feature sql/modifier,sql/returning ./schema
