package main

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/protobuf-orm/protobuf-orm/ormpb"
	storeapp "github.com/protobuf-orm/protoc-gen-orm-ent/apps/store/app"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	d "google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func handler() *Handler {
	return &Handler{
		Schema: SchemaOpts{Namer: "schema/{{ .Name }}.go"},
		Ent:    EntOpts{Namer: "ent/{{ .Name }}.g.go"},
		Server: ServerOpts{Namer: "server/bare/{{ .Name }}.g.go"},
		Store:  StoreOpts{Name: "server/bare/store.g.go"},
	}
}

// request is one file with one entity, Counter, whose verbs are `rpc`.
func request(t *testing.T, rpc *ormpb.RpcOptions) *pluginpb.CodeGeneratorRequest {
	t.Helper()
	msg := &d.MessageOptions{}
	proto.SetExtension(msg, ormpb.E_Message, ormpb.MessageOptions_builder{Rpc: rpc}.Build())
	key := &d.FieldOptions{}
	proto.SetExtension(key, ormpb.E_Field, ormpb.FieldOptions_builder{Key: proto.Bool(true)}.Build())

	f := &d.FileDescriptorProto{
		Name:    proto.String("t/counter.proto"),
		Package: proto.String("t"),
		Syntax:  proto.String("proto3"),
		Options: &d.FileOptions{GoPackage: proto.String("example.com/t")},
		MessageType: []*d.DescriptorProto{{
			Name:    proto.String("Counter"),
			Options: msg,
			Field: []*d.FieldDescriptorProto{
				{Name: proto.String("id"), Number: proto.Int32(1), Type: d.FieldDescriptorProto_TYPE_STRING.Enum(), Options: key},
				{Name: proto.String("count"), Number: proto.Int32(2), Type: d.FieldDescriptorProto_TYPE_INT64.Enum()},
			},
		}},
	}
	return &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{f.GetName()},
		ProtoFile:      []*d.FileDescriptorProto{f},
	}
}

func run(t *testing.T, rpc *ormpb.RpcOptions) error {
	t.Helper()
	p, err := protogen.Options{}.New(request(t, rpc))
	if err != nil {
		t.Fatal(err)
	}
	return handler().Run(p)
}

// A Patch or an Apply reads the row it wrote back through the entity's Get,
// so an entity with either and no Get is refused, by name, rather than given
// a server whose write answers Unimplemented.
func TestAWriteWithoutGetIsRefused(t *testing.T) {
	for _, c := range []struct {
		name string
		rpc  *ormpb.RpcOptions
		want string
	}{
		{
			"patch",
			ormpb.RpcOptions_builder{Add: &ormpb.RpcAdd{}, Patch: &ormpb.RpcPatch{}}.Build(),
			"t.Counter has Patch and no Get, and protoc-gen-orm-ent needs a Get for it: a Patch reads the row it wrote back through Get",
		},
		{
			"apply",
			ormpb.RpcOptions_builder{Apply: &ormpb.RpcApply{}, Erase: &ormpb.RpcErase{}}.Build(),
			"t.Counter has Apply and no Get, and protoc-gen-orm-ent needs a Get for it: an Apply reads the row it wrote back through Get",
		},
		{
			"both",
			ormpb.RpcOptions_builder{Patch: &ormpb.RpcPatch{}, Apply: &ormpb.RpcApply{}}.Build(),
			"t.Counter has Patch and Apply and no Get, and protoc-gen-orm-ent needs a Get for them: a Patch or an Apply reads the row it wrote back through Get",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := run(t, c.rpc)
			if err == nil {
				t.Fatal("generated a server for a write with no Get")
			}
			if got := err.Error(); !strings.HasSuffix(got, c.want) {
				t.Errorf("got  %q\nwant it to end %q", got, c.want)
			}
		})
	}
}

// Add and Erase read nothing back through Get, and are not refused.
func TestAddAndEraseWithoutGetAreNot(t *testing.T) {
	if err := run(t, ormpb.RpcOptions_builder{Add: &ormpb.RpcAdd{}, Erase: &ormpb.RpcErase{}}.Build()); err != nil {
		t.Fatal(err)
	}
}

// schema is one proto file of package t for each of `files`, each declaring
// the entities named beside it, an id and add, get and erase apiece.
func schema(t *testing.T, files map[string][]string) *protogen.Plugin {
	t.Helper()

	req := &pluginpb.CodeGeneratorRequest{}
	for _, file := range slices.Sorted(maps.Keys(files)) {
		f := &d.FileDescriptorProto{
			Name:    proto.String("t/" + file),
			Package: proto.String("t"),
			Syntax:  proto.String("proto3"),
			Options: &d.FileOptions{GoPackage: proto.String("example.com/t")},
		}
		for _, name := range files[file] {
			msg := &d.MessageOptions{}
			proto.SetExtension(msg, ormpb.E_Message, ormpb.MessageOptions_builder{
				Rpc: ormpb.RpcOptions_builder{Add: &ormpb.RpcAdd{}, Get: &ormpb.RpcGet{}, Erase: &ormpb.RpcErase{}}.Build(),
			}.Build())
			key := &d.FieldOptions{}
			proto.SetExtension(key, ormpb.E_Field, ormpb.FieldOptions_builder{Key: proto.Bool(true)}.Build())
			f.MessageType = append(f.MessageType, &d.DescriptorProto{
				Name:    proto.String(name),
				Options: msg,
				Field: []*d.FieldDescriptorProto{
					{Name: proto.String("id"), Number: proto.Int32(1), Type: d.FieldDescriptorProto_TYPE_STRING.Enum(), Options: key},
				},
			})
		}
		req.FileToGenerate = append(req.FileToGenerate, f.GetName())
		req.ProtoFile = append(req.ProtoFile, f)
	}

	p, err := protogen.Options{}.New(req)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// An entity named after a field or a method of the generated Store or Server
// is refused, saying which; and every one of them is named at once.
func TestAnEntityNamedAfterAMemberOfTheStoreIsRefused(t *testing.T) {
	ms := storeapp.Members()
	for _, want := range []string{"Db", "Rec", "Scope", "Mint", "Now", "Store", "WithDriver"} {
		if !slices.ContainsFunc(ms, func(m storeapp.Member) bool { return m.Name == want }) {
			t.Errorf("%s is not among the members of the generated store: %v", want, ms)
		}
	}

	for _, m := range ms {
		t.Run(m.Name, func(t *testing.T) {
			err := handler().Run(schema(t, map[string][]string{"x.proto": {m.Name}}))
			want := "t." + m.Name + ": the generated Server has a method named after each entity, and " +
				m.Name + " is already a " + m.Kind + " of the generated " + m.Of + "; name the entity otherwise"
			if err == nil || err.Error() != want {
				t.Errorf("got  %v\nwant %q", err, want)
			}
		})
	}

	err := handler().Run(schema(t, map[string][]string{"x.proto": {"Scope", "Note", "Mint"}}))
	if err == nil {
		t.Fatal("generated a store for Scope and Mint")
	}
	for _, want := range []string{
		"t.Scope: the generated Server has a method named after each entity, and Scope is already a field of the generated Store; name the entity otherwise",
		"t.Mint: the generated Server has a method named after each entity, and Mint is already a field of the generated Store; name the entity otherwise",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("got  %q\nwant it to say %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "t.Note") {
		t.Errorf("Note was refused: %q", err)
	}
}

// A proto file whose server would be the store's own file is refused, naming
// it; buf would keep one of the two and drop the other.
func TestAFileWhoseServerIsTheStoresIsRefused(t *testing.T) {
	err := handler().Run(schema(t, map[string][]string{"note.proto": {"Note"}, "store.proto": {"Shelf"}}))
	want := "t/store.proto: its server would be written to example.com/t/server/bare/store.g.go, which is the generated store's own file; name the file otherwise"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %q", err, want)
	}

	if err := handler().Run(schema(t, map[string][]string{"note.proto": {"Note"}, "stores.proto": {"Shelf"}})); err != nil {
		t.Fatal(err)
	}
}
