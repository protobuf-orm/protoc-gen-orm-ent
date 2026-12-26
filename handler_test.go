package main

import (
	"go/token"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/protobuf-orm/protobuf-orm/ormpb"
	entapp "github.com/protobuf-orm/protoc-gen-orm-ent/apps/ent/app"
	storeapp "github.com/protobuf-orm/protoc-gen-orm-ent/apps/store/app"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	d "google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/timestamppb"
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
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(request(t, rpc))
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

	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(schemaRequest(files))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// schemaRequest is the request [schema] makes a plugin of.
func schemaRequest(files map[string][]string) *pluginpb.CodeGeneratorRequest {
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

	return req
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
			if !token.IsExported(m.Name) {
				// protobuf-orm refuses it first: protoc-gen-go names the
				// message otherwise.
				want = "parse entity at t/x.proto: t." + m.Name + ": an entity is written into Go by its name, and protoc-gen-go names this message \"" +
					strings.ToUpper(m.Name[:1]) + m.Name[1:] + "\": name the entity so"
			}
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

// contracts is t/x_svc.proto: the service of t.Note and the messages a server
// of an entity with add, get and erase asks about -- but for the field
// `build` of its AddRequest when `noBuild`, and for its EraseResponse when
// `noErase`: the contract as a run before the schema changed wrote it.
func contracts(noBuild, noErase bool) *d.FileDescriptorProto {
	str := d.FieldDescriptorProto_TYPE_STRING.Enum()
	msg := func(name, typ string, n int32) *d.FieldDescriptorProto {
		return &d.FieldDescriptorProto{Name: proto.String(name), Number: proto.Int32(n), Type: d.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(typ)}
	}
	add := &d.DescriptorProto{Name: proto.String("NoteAddRequest"), Field: []*d.FieldDescriptorProto{{Name: proto.String("id"), Number: proto.Int32(1), Type: str}}}
	if !noBuild {
		add.Field = append(add.Field, &d.FieldDescriptorProto{Name: proto.String("build"), Number: proto.Int32(2), Type: str})
	}
	f := &d.FileDescriptorProto{
		Name:       proto.String("t/x_svc.proto"),
		Package:    proto.String("t"),
		Syntax:     proto.String("proto3"),
		Dependency: []string{"t/x.proto"},
		Options:    &d.FileOptions{GoPackage: proto.String("example.com/t")},
		Service:    []*d.ServiceDescriptorProto{{Name: proto.String("NoteService")}},
		MessageType: []*d.DescriptorProto{
			add,
			{
				Name:      proto.String("NoteRef"),
				Field:     []*d.FieldDescriptorProto{{Name: proto.String("id"), Number: proto.Int32(1), Type: str, OneofIndex: proto.Int32(0)}},
				OneofDecl: []*d.OneofDescriptorProto{{Name: proto.String("key")}},
			},
			{Name: proto.String("NoteSelect"), Field: []*d.FieldDescriptorProto{{Name: proto.String("all"), Number: proto.Int32(1), Type: d.FieldDescriptorProto_TYPE_BOOL.Enum()}}},
			{Name: proto.String("NoteGetRequest"), Field: []*d.FieldDescriptorProto{msg("ref", ".t.NoteRef", 1), msg("select", ".t.NoteSelect", 2)}},
		},
	}
	if !noErase {
		f.MessageType = append(f.MessageType, &d.DescriptorProto{
			Name:  proto.String("NoteEraseResponse"),
			Field: []*d.FieldDescriptorProto{{Name: proto.String("erased"), Number: proto.Int32(1), Type: d.FieldDescriptorProto_TYPE_BOOL.Enum()}},
		})
	}
	return f
}

// generate runs the plugin over t/x.proto, declaring Note with a field
// `build`, and the contracts `svc` if there are any, and answers with the
// server written for it.
func generate(t *testing.T, svc *d.FileDescriptorProto) (string, error) {
	t.Helper()

	req := schemaRequest(map[string][]string{"x.proto": {"Note"}})
	note := req.ProtoFile[0].MessageType[0]
	note.Field = append(note.Field, &d.FieldDescriptorProto{
		Name: proto.String("build"), Number: proto.Int32(2), Type: d.FieldDescriptorProto_TYPE_STRING.Enum(),
	})
	if svc != nil {
		req.FileToGenerate = append(req.FileToGenerate, svc.GetName())
		req.ProtoFile = append(req.ProtoFile, svc)
	}
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := handler().Run(p); err != nil {
		return "", err
	}

	for _, f := range p.Response().GetFile() {
		if f.GetName() == "example.com/t/server/bare/x.g.go" {
			return f.GetContent(), nil
		}
	}
	t.Fatal("no server was written for Note")
	return "", nil
}

// The contracts are written by one run and compiled by the next, so the
// first run after a schema changed reads them as they were, or not at all.
// What it cannot find there is written with the name derived from the proto
// name, as it always was, and nothing fails: failing there stopped the run
// that would have rewritten the contract, and every run after it. The next
// run, which reads the new contract, writes the name protoc-gen-go gave.
func TestWhatTheContractsDoNotHaveYetIsDerived(t *testing.T) {
	for _, c := range []struct {
		name string
		svc  *d.FileDescriptorProto
		want []string
	}{
		{"no contracts", nil, []string{"req.GetBuild()", "res.SetErased(", "req.GetSelect()"}},
		{"no field", contracts(true, false), []string{"req.GetBuild()", "res.SetErased("}},
		{"no message", contracts(false, true), []string{"req.GetBuild_()", "res.SetErased("}},
		{"all of it", contracts(false, false), []string{"req.GetBuild_()", "res.SetErased("}},
	} {
		t.Run(c.name, func(t *testing.T) {
			src, err := generate(t, c.svc)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range c.want {
				if !strings.Contains(src, want) {
					t.Errorf("the server does not say %s", want)
				}
			}
		})
	}
}

// edges is t/edges.proto: Parent, whose `children` is the list side of
// Child's `parent`, and Group, whose `members` is a list of its own kind with
// no inverse.
func edges() *pluginpb.CodeGeneratorRequest {
	entity := func() *d.MessageOptions {
		v := &d.MessageOptions{}
		proto.SetExtension(v, ormpb.E_Message, ormpb.MessageOptions_builder{
			Rpc: ormpb.RpcOptions_builder{Add: &ormpb.RpcAdd{}, Get: &ormpb.RpcGet{}}.Build(),
		}.Build())
		return v
	}
	key := func() *d.FieldDescriptorProto {
		v := &d.FieldOptions{}
		proto.SetExtension(v, ormpb.E_Field, ormpb.FieldOptions_builder{Key: proto.Bool(true)}.Build())
		return &d.FieldDescriptorProto{Name: proto.String("id"), Number: proto.Int32(1), Type: d.FieldDescriptorProto_TYPE_STRING.Enum(), Options: v}
	}
	edge := func(name string, n int32, typ string, list bool, from *ormpb.Ref) *d.FieldDescriptorProto {
		v := &d.FieldOptions{}
		proto.SetExtension(v, ormpb.E_Edge, ormpb.EdgeOptions_builder{From: from, Nullable: proto.Bool(!list)}.Build())
		label := d.FieldDescriptorProto_LABEL_OPTIONAL
		if list {
			label = d.FieldDescriptorProto_LABEL_REPEATED
		}
		return &d.FieldDescriptorProto{
			Name: proto.String(name), Number: proto.Int32(n), Label: label.Enum(),
			Type: d.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(typ), Options: v,
		}
	}

	f := &d.FileDescriptorProto{
		Name:    proto.String("t/edges.proto"),
		Package: proto.String("t"),
		Syntax:  proto.String("proto3"),
		Options: &d.FileOptions{GoPackage: proto.String("example.com/t")},
		MessageType: []*d.DescriptorProto{
			{Name: proto.String("Parent"), Options: entity(), Field: []*d.FieldDescriptorProto{
				key(),
				edge("children", 2, ".t.Child", true, ormpb.Ref_builder{Name: "parent", Number: 2}.Build()),
			}},
			{Name: proto.String("Child"), Options: entity(), Field: []*d.FieldDescriptorProto{
				key(),
				edge("parent", 2, ".t.Parent", false, nil),
			}},
			{Name: proto.String("Group"), Options: entity(), Field: []*d.FieldDescriptorProto{
				key(),
				edge("members", 2, ".t.Group", true, nil),
			}},
		},
	}
	return &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{f.GetName()},
		ProtoFile:      []*d.FileDescriptorProto{f},
	}
}

// A list edge is refused, every one by name, before anything is written, and
// the refusal says how the list is read instead: by the other entity's List,
// filtered by its edge.
func TestAListEdgeIsRefused(t *testing.T) {
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(edges())
	if err != nil {
		t.Fatal(err)
	}

	err = handler().Run(p)
	want := "t.Parent.children is a list edge, which protoc-gen-orm-ent does not write: declare the single side alone, and read the list by the other entity's List filtered by its edge\n" +
		"t.Group.members is a list edge, which protoc-gen-orm-ent does not write: declare the single side alone, and read the list by the other entity's List filtered by its edge"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %q", err, want)
	}
	if n := len(p.Response().GetFile()); n != 0 {
		t.Errorf("%d files were written", n)
	}
}

// keyed is t/keys.proto: Lot, unique by `id`, by an index `by_serial` the
// reference names a row by, by an index `by_ordinal` that is hidden and by
// one `by_product` that is disabled; and Holder, whose `lot` is a unique edge
// when `uniqueEdge`.
func keyed(uniqueEdge bool) *pluginpb.CodeGeneratorRequest {
	entity := func(indexes ...*ormpb.Index) *d.MessageOptions {
		v := &d.MessageOptions{}
		proto.SetExtension(v, ormpb.E_Message, ormpb.MessageOptions_builder{
			Rpc:     ormpb.RpcOptions_builder{Add: &ormpb.RpcAdd{}, Get: &ormpb.RpcGet{}, Erase: &ormpb.RpcErase{}}.Build(),
			Indexes: indexes,
		}.Build())
		return v
	}
	key := func() *d.FieldDescriptorProto {
		v := &d.FieldOptions{}
		proto.SetExtension(v, ormpb.E_Field, ormpb.FieldOptions_builder{Key: proto.Bool(true)}.Build())
		return &d.FieldDescriptorProto{Name: proto.String("id"), Number: proto.Int32(1), Type: d.FieldDescriptorProto_TYPE_STRING.Enum(), Options: v}
	}
	str := func(name string, n int32) *d.FieldDescriptorProto {
		return &d.FieldDescriptorProto{Name: proto.String(name), Number: proto.Int32(n), Type: d.FieldDescriptorProto_TYPE_STRING.Enum()}
	}
	index := func(name string, ref string, n int32, hidden, disabled bool) *ormpb.Index {
		return ormpb.Index_builder{
			Name:     proto.String(name),
			Refs:     []*ormpb.Ref{ormpb.Ref_builder{Name: ref, Number: n}.Build()},
			Unique:   proto.Bool(true),
			Hidden:   proto.Bool(hidden),
			Disabled: proto.Bool(disabled),
		}.Build()
	}
	edge := &d.FieldOptions{}
	proto.SetExtension(edge, ormpb.E_Edge, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true), Unique: proto.Bool(uniqueEdge)}.Build())

	f := &d.FileDescriptorProto{
		Name:    proto.String("t/keys.proto"),
		Package: proto.String("t"),
		Syntax:  proto.String("proto3"),
		Options: &d.FileOptions{GoPackage: proto.String("example.com/t")},
		MessageType: []*d.DescriptorProto{
			{Name: proto.String("Lot"), Options: entity(
				index("by_serial", "serial", 2, false, false),
				index("by_ordinal", "ordinal", 3, true, false),
				index("by_product", "product", 4, false, true),
			), Field: []*d.FieldDescriptorProto{key(), str("serial", 2), str("ordinal", 3), str("product", 4)}},
			{Name: proto.String("Holder"), Options: entity(), Field: []*d.FieldDescriptorProto{
				key(),
				{
					Name: proto.String("lot"), Number: proto.Int32(2),
					Type: d.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".t.Lot"), Options: edge,
				},
			}},
		},
	}
	return &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{f.GetName()},
		ProtoFile:      []*d.FileDescriptorProto{f},
	}
}

// generated is what the plugin wrote at `name`, among the files of `p`.
func generated(t *testing.T, p *protogen.Plugin, name string) string {
	t.Helper()
	for _, f := range p.Response().GetFile() {
		if f.GetName() == name {
			return f.GetContent()
		}
	}
	t.Fatalf("nothing was written at %s", name)
	return ""
}

// The reference has a member for the key, each unique field and each unique
// index that is not hidden, and the Pick a case for each of those and no
// other: a hidden index has no member, and its case named a constant that is
// not there. It is still a unique index of the table. A disabled index is no
// index: nothing is written for it, in the schema or anywhere else.
func TestAHiddenIndexIsNoMemberAndADisabledOneIsNoIndex(t *testing.T) {
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(keyed(false))
	if err != nil {
		t.Fatal(err)
	}
	if err := handler().Run(p); err != nil {
		t.Fatal(err)
	}

	server := generated(t, p, "example.com/t/server/bare/keys.g.go")
	for _, want := range []string{"case t.LotRef_Id_case:", "case t.LotRef_BySerial_case:"} {
		if !strings.Contains(server, want) {
			t.Errorf("the server does not say %s", want)
		}
	}
	for _, not := range []string{"ByOrdinal", "by_ordinal", "ByProduct", "by_product"} {
		if strings.Contains(server, not) {
			t.Errorf("the server says %s", not)
		}
	}

	schema := generated(t, p, "example.com/t/schema/keys.go")
	for _, want := range []string{
		"index.Fields(\"serial\").\n\t\t\tStorageKey(\"lot_by_serial\").\n\t\t\tUnique()",
		"index.Fields(\"ordinal\").\n\t\t\tStorageKey(\"lot_by_ordinal\").\n\t\t\tUnique()",
	} {
		if !strings.Contains(schema, want) {
			t.Errorf("the schema does not say\n%s\n\n%s", want, schema)
		}
	}
	for _, not := range []string{"index.Fields(\"product\")", "lot_by_product"} {
		if strings.Contains(schema, not) {
			t.Errorf("the schema says %s", not)
		}
	}
}

// A unique edge among an entity's keys is refused, by name, before anything
// is written, in the words protoc-gen-orm-go uses. It was a panic of the
// server app's, `not implemented: pick unique edge`, after the schema and the
// ent helpers had been written.
func TestAUniqueEdgeIsRefused(t *testing.T) {
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(keyed(true))
	if err != nil {
		t.Fatal(err)
	}

	err = handler().Run(p)
	want := "t.Holder.lot: the edge is unique, and this generator does not write an edge as a way to name a row"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %q", err, want)
	}
	if n := len(p.Response().GetFile()); n != 0 {
		t.Errorf("%d files were written", n)
	}
}

// A field ent writes onto the entity's type under the name of a method this
// generator writes there is refused, saying which; every one of them at once,
// and nothing is written.
func TestAFieldNamedAfterAMethodOfTheEntityIsRefused(t *testing.T) {
	ms := entapp.Members()
	if !slices.ContainsFunc(ms, func(m entapp.Member) bool { return m.Name == "Proto" }) {
		t.Errorf("Proto is not among the methods written on the entity: %v", ms)
	}
	for _, m := range ms {
		// Refuse knows how a field meets a method of the entity's type, and
		// not one of a builder's.
		if m.Of != "Probe" {
			t.Errorf("%s is written on %s, which Refuse does not know how a field meets", m.Name, m.Of)
		}
	}

	req := schemaRequest(map[string][]string{"x.proto": {"Note", "Shelf", "Tag"}})
	str := d.FieldDescriptorProto_TYPE_STRING.Enum()
	note, shelf, tag := req.ProtoFile[0].MessageType[0], req.ProtoFile[0].MessageType[1], req.ProtoFile[0].MessageType[2]
	note.Field = append(note.Field, &d.FieldDescriptorProto{Name: proto.String("proto"), Number: proto.Int32(2), Type: str})
	shelf.Field = append(shelf.Field, &d.FieldDescriptorProto{Name: proto.String("Proto"), Number: proto.Int32(2), Type: str})
	tag.Field = append(tag.Field, &d.FieldDescriptorProto{Name: proto.String("protos"), Number: proto.Int32(2), Type: str})
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(req)
	if err != nil {
		t.Fatal(err)
	}

	err = handler().Run(p)
	want := "t.Note.proto: ent writes the field as Proto on the type of the entity, and Proto is already a method protoc-gen-orm-ent writes on it; name the field otherwise\n" +
		"t.Shelf.Proto: ent writes the field as Proto on the type of the entity, and Proto is already a method protoc-gen-orm-ent writes on it; name the field otherwise"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %q", err, want)
	}
	if n := len(p.Response().GetFile()); n != 0 {
		t.Errorf("%d files were written", n)
	}
}

// clashes is t/clash.proto: Seat, whose field `tenant_id` is the field its
// edge `tenant` keeps its key in; Page, which erases softly, whose unique
// field `slug` is promoted to an index stored as `page_slug`, beside the
// index it declares as `slug`; and Dial, whose `level` says a default an
// integer does not read. When `timeKey`, Tenant is keyed by a time, and Seat
// may be patched, which repoints `tenant` by Tenant's key.
func clashes(timeKey bool) *pluginpb.CodeGeneratorRequest {
	ts := protodesc.ToFileDescriptorProto(timestamppb.File_google_protobuf_timestamp_proto)
	entity := func(patch bool, indexes ...*ormpb.Index) *d.MessageOptions {
		rpc := ormpb.RpcOptions_builder{Add: &ormpb.RpcAdd{}, Get: &ormpb.RpcGet{}}
		if patch {
			rpc.Patch = &ormpb.RpcPatch{}
		}
		v := &d.MessageOptions{}
		proto.SetExtension(v, ormpb.E_Message, ormpb.MessageOptions_builder{Rpc: rpc.Build(), Indexes: indexes}.Build())
		return v
	}
	field := func(name string, n int32, typ d.FieldDescriptorProto_Type, opts *ormpb.FieldOptions) *d.FieldDescriptorProto {
		f := &d.FieldDescriptorProto{Name: proto.String(name), Number: proto.Int32(n), Type: typ.Enum()}
		if opts != nil {
			f.Options = &d.FieldOptions{}
			proto.SetExtension(f.Options, ormpb.E_Field, opts)
		}
		return f
	}
	str := d.FieldDescriptorProto_TYPE_STRING
	key := func() *d.FieldDescriptorProto {
		return field("id", 1, str, ormpb.FieldOptions_builder{Key: proto.Bool(true)}.Build())
	}

	tenantKey := key()
	if timeKey {
		tenantKey.Type = d.FieldDescriptorProto_TYPE_MESSAGE.Enum()
		tenantKey.TypeName = proto.String(".google.protobuf.Timestamp")
	}
	edge := &d.FieldOptions{}
	proto.SetExtension(edge, ormpb.E_Edge, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true)}.Build())
	erased := field("date_erased", 3, d.FieldDescriptorProto_TYPE_MESSAGE, ormpb.FieldOptions_builder{Erased: &ormpb.ErasedOptions{}}.Build())
	erased.TypeName = proto.String(".google.protobuf.Timestamp")

	msgs := []*d.DescriptorProto{
		{Name: proto.String("Tenant"), Options: entity(false), Field: []*d.FieldDescriptorProto{tenantKey}},
		{Name: proto.String("Seat"), Options: entity(timeKey), Field: []*d.FieldDescriptorProto{
			key(),
			{Name: proto.String("tenant"), Number: proto.Int32(2), Type: d.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".t.Tenant"), Options: edge},
		}},
	}
	if !timeKey {
		msgs[1].Field = append(msgs[1].Field, field("tenant_id", 3, str, nil))
		msgs = append(msgs,
			&d.DescriptorProto{Name: proto.String("Page"), Options: entity(false, ormpb.Index_builder{
				Name: proto.String("slug"),
				Refs: []*ormpb.Ref{ormpb.Ref_builder{Name: "title", Number: 4}.Build()},
			}.Build()), Field: []*d.FieldDescriptorProto{
				key(),
				field("slug", 2, str, ormpb.FieldOptions_builder{Unique: proto.Bool(true)}.Build()),
				erased,
				field("title", 4, str, nil),
			}},
			&d.DescriptorProto{Name: proto.String("Dial"), Options: entity(false), Field: []*d.FieldDescriptorProto{
				key(),
				field("level", 2, d.FieldDescriptorProto_TYPE_INT32, ormpb.FieldOptions_builder{Default: proto.String("high")}.Build()),
			}},
		)
	}

	f := &d.FileDescriptorProto{
		Name:        proto.String("t/clash.proto"),
		Package:     proto.String("t"),
		Syntax:      proto.String("proto3"),
		Dependency:  []string{ts.GetName()},
		Options:     &d.FileOptions{GoPackage: proto.String("example.com/t")},
		MessageType: msgs,
	}
	return &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{f.GetName()},
		ProtoFile:      []*d.FileDescriptorProto{ts, f},
	}
}

// What the ent schema cannot be written with is refused, every one at once,
// naming the field or the index, what it meets and what to do, and nothing
// is written. Each was a panic with a stack, and the first one found was the
// only one said.
func TestWhatTheSchemaCannotBeIsRefusedNotPanicked(t *testing.T) {
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(clashes(false))
	if err != nil {
		t.Fatal(err)
	}

	err = handler().Run(p)
	want := "t.Seat.tenant_id: protoc-gen-orm-ent keeps the key of the edge tenant in a field tenant_id, and this field is called that; name the field otherwise\n" +
		"t.Page: the unique field slug and index \"slug\" are both stored as \"page_slug\", and a database holds one index of a name; name the index otherwise\n" +
		"t.Dial.level: default \"high\": not an integer of 32 bits; say a default the field's type reads, or none"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %q", err, want)
	}
	if n := len(p.Response().GetFile()); n != 0 {
		t.Errorf("%d files were written", n)
	}
}

// A Patch that would repoint an edge to an entity keyed by a time is refused,
// naming the edge, the key and what to do. It was a panic, `not implemented:
// key of kind message`.
func TestAPatchByAKeyNoValueIsWrittenOfIsRefused(t *testing.T) {
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(clashes(true))
	if err != nil {
		t.Fatal(err)
	}

	err = handler().Run(p)
	want := "t.Seat.tenant: a Patch repoints an edge by its target's key, and the key of t.Tenant, id, is TYPE_TIME, which protoc-gen-orm-ent writes no value of for it; key t.Tenant by a string, bytes, a UUID, an integer or an enum, or leave patch out"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %q", err, want)
	}
}

// A prop named `id` beside a key named otherwise is refused, a field and an
// edge, every one at once, and nothing is written: ent calls the key `id`
// whatever the schema calls it, and the two would be one name to it. An
// entity keyed by `ident` with nothing else of the name is not.
func TestAnIdBesideAKeyNamedOtherwiseIsRefused(t *testing.T) {
	req := schemaRequest(map[string][]string{"x.proto": {"Badge", "Card", "Plain"}})
	str := d.FieldDescriptorProto_TYPE_STRING.Enum()
	badge, card, plain := req.ProtoFile[0].MessageType[0], req.ProtoFile[0].MessageType[1], req.ProtoFile[0].MessageType[2]
	badge.Field[0].Name = proto.String("ident")
	badge.Field = append(badge.Field, &d.FieldDescriptorProto{Name: proto.String("id"), Number: proto.Int32(2), Type: str})
	card.Field[0].Name = proto.String("code")
	edge := &d.FieldOptions{}
	proto.SetExtension(edge, ormpb.E_Edge, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true)}.Build())
	card.Field = append(card.Field, &d.FieldDescriptorProto{
		Name: proto.String("id"), Number: proto.Int32(2),
		Type: d.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".t.Plain"), Options: edge,
	})
	plain.Field[0].Name = proto.String("ident")
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(req)
	if err != nil {
		t.Fatal(err)
	}

	err = handler().Run(p)
	want := "t.Badge.id: ent calls the key of every entity id, and the key of this one, ident, is written as that; name the field otherwise, or name the key id\n" +
		"t.Card.id: ent calls the key of every entity id, and the key of this one, code, is written as that; name the edge otherwise, or name the key id"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %q", err, want)
	}
	if n := len(p.Response().GetFile()); n != 0 {
		t.Errorf("%d files were written", n)
	}
}

// defaults runs the plugin over t/x.proto, declaring Note with an int32 `level`
// or a list of them, whose options are `opts`.
func defaults(t *testing.T, list bool, opts *ormpb.FieldOptions) (*protogen.Plugin, error) {
	t.Helper()

	req := schemaRequest(map[string][]string{"x.proto": {"Note"}})
	level := &d.FieldDescriptorProto{
		Name: proto.String("level"), Number: proto.Int32(2),
		Type: d.FieldDescriptorProto_TYPE_INT32.Enum(), Options: &d.FieldOptions{},
	}
	if list {
		level.Label = d.FieldDescriptorProto_LABEL_REPEATED.Enum()
	}
	proto.SetExtension(level.Options, ormpb.E_Field, opts)
	note := req.ProtoFile[0].MessageType[0]
	note.Field = append(note.Field, level)

	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(req)
	if err != nil {
		t.Fatal(err)
	}
	return p, handler().Run(p)
}

// A list defaults to empty, and a default that says anything else is refused,
// by name, before anything is written -- a value its elements would read
// included, which was written as the default of the list and refused by ent's
// code generation, after the server had been written.
func TestADefaultOfAListThatIsNotEmptyIsRefused(t *testing.T) {
	p, err := defaults(t, true, ormpb.FieldOptions_builder{Default: proto.String("7")}.Build())
	want := "t.Note.level: default \"7\": a list defaults to empty and to nothing else; say a default the field's type reads, or none"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %q", err, want)
	}
	if n := len(p.Response().GetFile()); n != 0 {
		t.Errorf("%d files were written", n)
	}

	if _, err := defaults(t, true, ormpb.FieldOptions_builder{Default: proto.String("")}.Build()); err != nil {
		t.Errorf("the empty default was refused: %v", err)
	}
}

// A field that says TYPE_ENUM and is declared as something else has no names
// for a default to be read by, and is told that. It was told that no value of
// the enum is called that, of an enum there is not. A number needs no names,
// and is not refused.
func TestADefaultByNameOfAFieldThatIsNoEnumIsRefused(t *testing.T) {
	opts := func(v string) *ormpb.FieldOptions {
		return ormpb.FieldOptions_builder{Type: ormpb.Type_TYPE_ENUM.Enum(), Default: proto.String(v)}.Build()
	}

	p, err := defaults(t, false, opts("LEVEL_HARD"))
	want := "t.Note.level: default \"LEVEL_HARD\": the field says `type: TYPE_ENUM` and is not declared as an enum, so there are no names to read it by; say a default the field's type reads, or none"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %q", err, want)
	}
	if n := len(p.Response().GetFile()); n != 0 {
		t.Errorf("%d files were written", n)
	}

	for _, v := range []string{"", "3"} {
		if _, err := defaults(t, false, opts(v)); err != nil {
			t.Errorf("default %q was refused: %v", v, err)
		}
	}
}
