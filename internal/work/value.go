package work

import (
	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protobuf-orm/graph/gogen"
	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"google.golang.org/protobuf/compiler/protogen"
)

// An enum is held by the proto as its own Go type, `Grade` or `Spindle_Kind`,
// and by ent as the `int32` its column is (see the schema's fieldBuilder). A
// value crosses between the two by a conversion, one way each, and these are
// the only places it is written.
//
// A list of enums is kept as the proto holds it -- a JSON array of the enum's
// own type -- and crosses as it is.

// ToEnt is `v`, a value of the field `f` as the proto holds it, as ent takes
// it: an enum as `int32(v)`, anything else as it is. Everything this
// generator hands to ent from a request goes through here: a predicate of a
// Pick by a field or by an index, a `Set…` of an Add, a key a reference
// names.
//
// It was written at the Add alone, and a Pick by an enum handed ent the
// proto's type: `cannot use req.GetSlot() (value of int32 type
// Spindle_Kind) as int32 value in argument to SlotEQ`.
func ToEnt(f graph.Field, v string) string {
	if isEnum(f) {
		return "int32(" + v + ")"
	}
	return v
}

// FromEnt is `v`, a value of the field `f` as ent holds it, as the proto
// takes it: an enum as its own type, `Grade(v)`, anything else as it is.
// [ToEnt] the other way.
func FromEnt(f graph.Field, v string, qualify func(protogen.GoIdent) string) string {
	if isEnum(f) {
		return gogen.GoTypeOf(f, qualify) + "(" + v + ")"
	}
	return v
}

// EntGoType is the Go type ent holds a value of the field `f` as: an enum as
// `int32`, anything else as the proto's own Go type for it. What a key is
// carried as between ent's statements -- `<Entity>GetKey` answers with it --
// is ent's.
func EntGoType(f graph.Field, qualify func(protogen.GoIdent) string) string {
	if isEnum(f) {
		return "int32"
	}
	return gogen.GoTypeOf(f, qualify)
}

func isEnum(f graph.Field) bool {
	return f.Type() == ormpb.Type_TYPE_ENUM && !f.IsList()
}
