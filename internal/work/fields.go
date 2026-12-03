package work

import (
	"fmt"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/strs"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Fields is what protoc-gen-go called the fields of every message among the
// plugin's files: the entities, and the requests, references, selects and
// answers protoc-gen-orm-service wrote for them.
//
// # Why it is asked and not derived
//
// An accessor was written as `Get`, `Set`, `Has` or `Clear` and the field's
// name in CamelCase, and a field of a `_builder` literal as the CamelCase
// alone. protoc-gen-go does not always say that. With the opaque API a field
// named `build` is `GetBuild_` and `SetBuild_`, and `Build_` in the builder,
// since `Build` is the builder's own method; with the hybrid API a field whose
// accessor would be another field's name has an underscore inside it
// (`Get_Label`). The code generated then called methods that do not exist, and
// nothing said that the name of the field was why.
//
// So the names are protogen's, which is what protoc-gen-go asks too, and this
// is the one place that knows them. [Name.Go] is left for what is not a name
// protoc-gen-go wrote.
//
// # What is not there yet
//
// The contracts protoc-gen-orm-service writes are compiled by the run after
// the one that writes them. So the first run after a schema changes reads the
// contract as it was: a unique field, a verb or an index just added has no
// field or message in it yet, and a new entity has no contract at all. Failing
// there stopped every plugin of the run, protoc-gen-orm-service with them, so
// the contract was never rewritten and every later run failed the same way:
// the schema could never change.
//
// So a message that is not among the input, or a field missing from one that
// is, is answered with the name derived from the proto name, `Get` and its
// CamelCase, which is what was written before names were asked of protogen.
// That run writes what it always wrote, and the next, which reads the new
// contract, writes the name protogen gives. Only a field missing from an
// entity's own message is refused ([Fields.Entity]): the graph is read from
// that message, so it cannot happen but by this generator's mistake.
type Fields struct {
	ms map[protoreflect.FullName]*protogen.Message

	// The entities' own messages, of which a missing field is refused.
	es map[protoreflect.FullName]bool
}

// NewFields reads every message of `files`, nested ones included.
func NewFields(files []*protogen.File) *Fields {
	fs := &Fields{
		ms: map[protoreflect.FullName]*protogen.Message{},
		es: map[protoreflect.FullName]bool{},
	}

	var walk func([]*protogen.Message)
	walk = func(ms []*protogen.Message) {
		for _, m := range ms {
			fs.ms[m.Desc.FullName()] = m
			walk(m.Messages)
		}
	}
	for _, f := range files {
		walk(f.Messages)
	}

	return fs
}

// Entity says that `msg` is an entity's own message: a field this generator
// asks of it and that it has not got is refused, not derived.
func (fs *Fields) Entity(msg protoreflect.FullName) {
	fs.es[msg] = true
}

// Field is the field of `msg` whose proto name is `name`, or nil when `msg`
// is not among the input or has no such field yet: see "What is not there
// yet". Of an entity's own message, it is refused.
func (fs *Fields) Field(msg protoreflect.FullName, name string) *protogen.Field {
	m, ok := fs.ms[msg]
	if ok {
		for _, f := range m.Fields {
			if string(f.Desc.Name()) == name {
				return f
			}
		}
	}
	if fs.es[msg] {
		panic(refused("protoc-gen-orm-ent asked for field %q of %s, which has none of that name", name, msg))
	}

	return nil
}

// Get, Set, Has and Clear are the accessors protoc-gen-go wrote for the field
// `name` of `msg`.
func (fs *Fields) Get(msg protoreflect.FullName, name string) string {
	return fs.method(msg, name, "Get")
}
func (fs *Fields) Set(msg protoreflect.FullName, name string) string {
	return fs.method(msg, name, "Set")
}
func (fs *Fields) Has(msg protoreflect.FullName, name string) string {
	return fs.method(msg, name, "Has")
}
func (fs *Fields) Clear(msg protoreflect.FullName, name string) string {
	return fs.method(msg, name, "Clear")
}

func (fs *Fields) method(msg protoreflect.FullName, name string, method string) string {
	f := fs.Field(msg, name)
	if f == nil {
		return method + strs.GoCamelCase(name)
	}

	v, _ := f.MethodName(method)
	if v == "" {
		// The open API writes getters and nothing else.
		panic(refused("field %q of %s has no %s accessor: protoc-gen-orm-ent needs a message generated with the opaque or the hybrid API", name, msg, method))
	}

	return v
}

// Builder is the name of the field `name` of `msg` in its `_builder`.
func (fs *Fields) Builder(msg protoreflect.FullName, name string) string {
	f := fs.Field(msg, name)
	if f == nil {
		return strs.GoCamelCase(name)
	}

	return f.BuilderFieldName()
}

// Case is the constant protoc-gen-go wrote for the field `name` of `msg`, a
// member of a oneof, as what its Which answers when that field is set.
func (fs *Fields) Case(msg protoreflect.FullName, name string) string {
	f := fs.Field(msg, name)
	if f == nil || f.Oneof == nil {
		return goName(msg) + "_" + strs.GoCamelCase(name) + "_case"
	}

	return f.Parent.GoIdent.GoName + "_" + f.GoName + "_case"
}

// Which is what protoc-gen-go called the Which accessor of the oneof `name`
// of `msg`, and the constant it answers when none of its fields is set.
func (fs *Fields) Which(msg protoreflect.FullName, name string) (string, string) {
	if m, ok := fs.ms[msg]; ok {
		for _, o := range m.Oneofs {
			if string(o.Desc.Name()) != name {
				continue
			}
			which := o.MethodName("Which")
			if which == "" {
				panic(refused("oneof %q of %s has no Which accessor: protoc-gen-orm-ent needs a message generated with the opaque or the hybrid API", name, msg))
			}
			return which, m.GoIdent.GoName + "_" + o.GoName + "_not_set_case"
		}
	}

	return "Which" + strs.GoCamelCase(name), goName(msg) + "_" + strs.GoCamelCase(name) + "_not_set_case"
}

// MessageOf is the message the field `name` of `msg` holds, or, when that
// field is not there yet, `<msg>By<Name>`: what protoc-gen-orm-service calls
// the message a reference names a row by an index with, whose fields are then
// derived too.
func (fs *Fields) MessageOf(msg protoreflect.FullName, name string) protoreflect.FullName {
	if f := fs.Field(msg, name); f != nil && f.Message != nil {
		return f.Message.Desc.FullName()
	}

	return msg.Parent().Append(protoreflect.Name(string(msg.Name()) + "By" + strs.GoCamelCase(name)))
}

// goName is the Go name protoc-gen-go gives a message declared at the top of
// its file, which every contract message is.
func goName(msg protoreflect.FullName) string {
	return strs.GoCamelCase(string(msg.Name()))
}

// Refusal is what generation fails with when a message, a field or an
// accessor it asks about is not there. It is raised as a panic from where
// the name is written and returned as the plugin's error by the handler.
type Refusal struct{ error }

func refused(format string, vs ...any) Refusal {
	return Refusal{fmt.Errorf(format, vs...)}
}

// Refused is a [Refusal] of what an app finds it cannot write where it writes
// it, to be raised as a panic and returned by the handler as the plugin's
// error. What can be asked before anything is written is better refused
// there, every one at once.
func Refused(format string, vs ...any) Refusal {
	return refused(format, vs...)
}
