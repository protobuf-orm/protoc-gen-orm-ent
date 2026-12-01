package app

import (
	"context"
	"strings"
	"testing"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	d "google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func entityOpts() *d.MessageOptions {
	o := &d.MessageOptions{}
	proto.SetExtension(o, ormpb.E_Message, &ormpb.MessageOptions{})
	return o
}

func keyField() *d.FieldDescriptorProto {
	o := &d.FieldOptions{}
	proto.SetExtension(o, ormpb.E_Field, ormpb.FieldOptions_builder{Key: proto.Bool(true)}.Build())
	return &d.FieldDescriptorProto{Name: proto.String("id"), Number: proto.Int32(1), Type: d.FieldDescriptorProto_TYPE_INT32.Enum(), Options: o}
}

func edgeField(name string, number int32, target string, list bool, opts *ormpb.EdgeOptions) *d.FieldDescriptorProto {
	o := &d.FieldOptions{}
	proto.SetExtension(o, ormpb.E_Edge, opts)
	f := &d.FieldDescriptorProto{
		Name: proto.String(name), Number: proto.Int32(number),
		Type: d.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".t." + target),
		Options: o,
	}
	if list {
		f.Label = d.FieldDescriptorProto_LABEL_REPEATED.Enum()
	}
	return f
}

func from(name string, number int32) *ormpb.Ref {
	return ormpb.Ref_builder{Name: name, Number: number}.Build()
}

// onDeleteOf puts an edge's on_delete on the ent edge that is written `To`,
// which is where ent reads it, whichever of the pair protobuf-orm says it on.
// The shapes whose key holder is written `From` cannot be generated end to end
// here (a list edge does not reach ent's package, and a one-to-one's Ref does
// not reach a Pick), so this is where they are held.
func TestOnDeleteOf(t *testing.T) {
	f := &d.FileDescriptorProto{
		Name:    proto.String("t.proto"),
		Package: proto.String("t"),
		Syntax:  proto.String("proto3"),
		MessageType: []*d.DescriptorProto{
			// Each edge with no inverse says it itself.
			{Name: proto.String("Target"), Options: entityOpts(), Field: []*d.FieldDescriptorProto{keyField()}},
			{Name: proto.String("Row"), Options: entityOpts(), Field: []*d.FieldDescriptorProto{
				keyField(),
				edgeField("unsaid", 2, "Target", false, ormpb.EdgeOptions_builder{}.Build()),
				edgeField("restrict", 3, "Target", false, ormpb.EdgeOptions_builder{OnDelete: ormpb.OnDelete_ON_DELETE_RESTRICT.Enum()}.Build()),
				edgeField("cascade", 4, "Target", false, ormpb.EdgeOptions_builder{OnDelete: ormpb.OnDelete_ON_DELETE_CASCADE.Enum()}.Build()),
				edgeField("set_null", 5, "Target", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true), OnDelete: ormpb.OnDelete_ON_DELETE_SET_NULL.Enum()}.Build()),
			}},
			// A many-to-one whose single side is written from its list: it
			// holds the key, and ent reads the action from the list.
			{Name: proto.String("Group"), Options: entityOpts(), Field: []*d.FieldDescriptorProto{
				keyField(),
				edgeField("members", 2, "Member", true, ormpb.EdgeOptions_builder{}.Build()),
			}},
			{Name: proto.String("Member"), Options: entityOpts(), Field: []*d.FieldDescriptorProto{
				keyField(),
				edgeField("group", 2, "Group", false, ormpb.EdgeOptions_builder{From: from("members", 2), Nullable: proto.Bool(true), OnDelete: ormpb.OnDelete_ON_DELETE_CASCADE.Enum()}.Build()),
			}},
			// A many-to-one whose list is written from its single side: the
			// single side holds the key and is the one written `To`.
			{Name: proto.String("Tree"), Options: entityOpts(), Field: []*d.FieldDescriptorProto{
				keyField(),
				edgeField("parent", 2, "Tree", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true), OnDelete: ormpb.OnDelete_ON_DELETE_RESTRICT.Enum()}.Build()),
				edgeField("children", 3, "Tree", true, ormpb.EdgeOptions_builder{From: from("parent", 2)}.Build()),
			}},
			// A one-to-one: the side written from the other holds the key.
			{Name: proto.String("Node"), Options: entityOpts(), Field: []*d.FieldDescriptorProto{
				keyField(),
				edgeField("next", 2, "Node", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true)}.Build()),
				edgeField("prev", 3, "Node", false, ormpb.EdgeOptions_builder{From: from("next", 2), Nullable: proto.Bool(true), OnDelete: ormpb.OnDelete_ON_DELETE_SET_NULL.Enum()}.Build()),
			}},
		},
	}
	fd, err := protodesc.NewFile(f, protoregistry.GlobalFiles)
	if err != nil {
		t.Fatal(err)
	}
	g := graph.NewGraph()
	if err := graph.Parse(context.Background(), g, fd); err != nil {
		t.Fatal(err)
	}

	edge := func(entity, name string) graph.Edge {
		e, ok := g.Entities[protoreflect.FullName("t."+entity)]
		if !ok {
			t.Fatalf("no entity %s", entity)
		}
		for v := range e.Edges() {
			if v.Name() == name {
				return v
			}
		}
		t.Fatalf("no edge %s.%s", entity, name)
		return nil
	}
	for _, c := range []struct {
		entity, edge string
		want         string
	}{
		{"Row", "unsaid", ""},
		{"Row", "restrict", "Restrict"},
		{"Row", "cascade", "Cascade"},
		{"Row", "set_null", "SetNull"},
		{"Group", "members", "Cascade"},
		{"Member", "group", ""},
		{"Tree", "parent", "Restrict"},
		{"Tree", "children", ""},
		{"Node", "next", "SetNull"},
		{"Node", "prev", ""},
	} {
		if got := onDeleteOf(edge(c.entity, c.edge)); got != c.want {
			t.Errorf("%s.%s: %q, want %q", c.entity, c.edge, got, c.want)
		}
	}
}

// schemaOf is the ent schema the app writes for one file, package `t`, of the
// messages given, or the error it refuses them with.
func schemaOf(t *testing.T, msgs ...*d.DescriptorProto) (string, error) {
	t.Helper()
	f := &d.FileDescriptorProto{
		Name:        proto.String("t/t.proto"),
		Package:     proto.String("t"),
		Syntax:      proto.String("proto3"),
		Options:     &d.FileOptions{GoPackage: proto.String("example.com/t")},
		MessageType: msgs,
	}
	p, err := protogen.Options{}.New(&pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{f.GetName()},
		ProtoFile:      []*d.FileDescriptorProto{f},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.NewGraph()
	for _, f := range p.Files {
		if err := graph.Parse(context.Background(), g, f.Desc); err != nil {
			t.Fatal(err)
		}
	}

	a, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), p, g); err != nil {
		return "", err
	}
	res := p.Response()
	if res.GetError() != "" {
		t.Fatal(res.GetError())
	}
	for _, v := range res.GetFile() {
		if strings.HasSuffix(v.GetName(), ".go") {
			return v.GetContent(), nil
		}
	}
	t.Fatal("no schema written")
	return "", nil
}

// edgesOf is the body of the Edges method the schema `src` gives `entity`.
func edgesOf(t *testing.T, src string, entity string) string {
	t.Helper()
	head := "func (" + entity + ") Edges() []ent.Edge {\n\treturn []ent.Edge{\n"
	i := strings.Index(src, head)
	if i < 0 {
		t.Fatalf("no Edges for %s in\n%s", entity, src)
	}
	body := src[i+len(head):]
	return body[:strings.Index(body, "\t}\n}")]
}

func entity(name string, fields ...*d.FieldDescriptorProto) *d.DescriptorProto {
	return &d.DescriptorProto{Name: proto.String(name), Options: entityOpts(), Field: append([]*d.FieldDescriptorProto{keyField()}, fields...)}
}

// A single edge to an entity's own kind with no inverse is many-to-one, as the
// same edge to another entity is. ent has no one-sided form of that between
// two rows of one table (a unique `To` to its own type is its one-to-one), so
// it is written as ent's two-sided form, the list side named after the edge.
// Every other edge is written as it was.
func TestEdgesWritten(t *testing.T) {
	t.Run("a single edge to its own kind with no inverse", func(t *testing.T) {
		src, err := schemaOf(t, entity("Part",
			edgeField("follows", 2, "Part", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true)}.Build()),
			edgeField("replaces", 3, "Part", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true), Immutable: proto.Bool(true)}.Build()),
			edgeField("within", 4, "Part", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true), OnDelete: ormpb.OnDelete_ON_DELETE_RESTRICT.Enum()}.Build()),
			edgeField("origin", 5, "Part", false, ormpb.EdgeOptions_builder{}.Build()),
		))
		if err != nil {
			t.Fatal(err)
		}
		want := "" +
			"\t\tedge.To(\"follows_inverse\", Part.Type).\n" +
			"\t\t\tStorageKey(edge.Symbol(\"part_part_follows\")),\n" +
			"\t\tedge.From(\"follows\", Part.Type).Ref(\"follows_inverse\").\n" +
			"\t\t\tUnique().\n" +
			"\t\t\tField(\"follows_id\"),\n" +
			"\t\tedge.To(\"replaces_inverse\", Part.Type).\n" +
			"\t\t\tStorageKey(edge.Symbol(\"part_part_replaces\")),\n" +
			"\t\tedge.From(\"replaces\", Part.Type).Ref(\"replaces_inverse\").\n" +
			"\t\t\tUnique().\n" +
			"\t\t\tField(\"replaces_id\").\n" +
			"\t\t\tImmutable(),\n" +
			"\t\tedge.To(\"within_inverse\", Part.Type).\n" +
			"\t\t\tStorageKey(edge.Symbol(\"part_part_within\")).\n" +
			"\t\t\tAnnotations(entsql.OnDelete(entsql.Restrict)),\n" +
			"\t\tedge.From(\"within\", Part.Type).Ref(\"within_inverse\").\n" +
			"\t\t\tUnique().\n" +
			"\t\t\tField(\"within_id\"),\n" +
			"\t\tedge.To(\"origin_inverse\", Part.Type).\n" +
			"\t\t\tStorageKey(edge.Symbol(\"part_part_origin\")),\n" +
			"\t\tedge.From(\"origin\", Part.Type).Ref(\"origin_inverse\").\n" +
			"\t\t\tUnique().\n" +
			"\t\t\tField(\"origin_id\").\n" +
			"\t\t\tRequired(),\n"
		if got := edgesOf(t, src, "Part"); got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("the same edge to another entity", func(t *testing.T) {
		src, err := schemaOf(t,
			entity("Target"),
			entity("Part",
				edgeField("follows", 2, "Target", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true)}.Build()),
				edgeField("replaces", 3, "Target", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true), Immutable: proto.Bool(true)}.Build()),
				edgeField("within", 4, "Target", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true), OnDelete: ormpb.OnDelete_ON_DELETE_RESTRICT.Enum()}.Build()),
			),
		)
		if err != nil {
			t.Fatal(err)
		}
		want := "" +
			"\t\tedge.To(\"follows\", Target.Type).\n" +
			"\t\t\tUnique().\n" +
			"\t\t\tField(\"follows_id\"),\n" +
			"\t\tedge.To(\"replaces\", Target.Type).\n" +
			"\t\t\tUnique().\n" +
			"\t\t\tField(\"replaces_id\").\n" +
			"\t\t\tImmutable(),\n" +
			"\t\tedge.To(\"within\", Target.Type).\n" +
			"\t\t\tUnique().\n" +
			"\t\t\tField(\"within_id\").\n" +
			"\t\t\tAnnotations(entsql.OnDelete(entsql.Restrict)),\n"
		if got := edgesOf(t, src, "Part"); got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	})

	// A one-to-one the schema declares, both sides on one entity: it is what
	// ent's unique pair says, and is written as before.
	t.Run("a single edge to its own kind with a single inverse", func(t *testing.T) {
		src, err := schemaOf(t, entity("Node",
			edgeField("next", 2, "Node", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true)}.Build()),
			edgeField("prev", 3, "Node", false, ormpb.EdgeOptions_builder{From: from("next", 2), Nullable: proto.Bool(true)}.Build()),
		))
		if err != nil {
			t.Fatal(err)
		}
		want := "" +
			"\t\tedge.To(\"next\", Node.Type).\n" +
			"\t\t\tUnique().\n" +
			"\t\t\tField(\"next_id\"),\n" +
			"\t\tedge.From(\"prev\", Node.Type).Ref(\"next\").\n" +
			"\t\t\tUnique().\n" +
			"\t\t\tField(\"prev_id\"),\n"
		if got := edgesOf(t, src, "Node"); got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	})
}

// The list side's name is the edge's with `_inverse`, and an entity that has
// something of that name already is refused, by name, rather than given a
// schema ent rejects or one whose names mean two things.
func TestEdgeInverseNameTaken(t *testing.T) {
	for _, c := range []struct {
		name  string
		taken *d.FieldDescriptorProto
		want  string
	}{
		{
			"a field",
			&d.FieldDescriptorProto{Name: proto.String("follows_inverse"), Number: proto.Int32(9), Type: d.FieldDescriptorProto_TYPE_STRING.Enum()},
			"t.Part.follows is an edge to its own kind with no inverse, which protoc-gen-orm-ent writes with a list side named follows_inverse, and t.Part has a field of that name",
		},
		{
			"an edge",
			edgeField("follows_inverse", 9, "Part", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true)}.Build()),
			"t.Part.follows is an edge to its own kind with no inverse, which protoc-gen-orm-ent writes with a list side named follows_inverse, and t.Part has an edge of that name",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := schemaOf(t, entity("Part",
				edgeField("follows", 2, "Part", false, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true)}.Build()),
				c.taken,
			))
			if err == nil {
				t.Fatal("generated a schema whose list side has a name already taken")
			}
			if got := err.Error(); !strings.Contains(got, c.want) {
				t.Errorf("got  %q\nwant it to say %q", got, c.want)
			}
		})
	}
}
