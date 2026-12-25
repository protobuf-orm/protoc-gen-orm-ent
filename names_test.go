package main

import (
	"strings"
	"testing"

	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	d "google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

// An underscore in an entity's name is ent's to read, in the name of a file
// and of a builder. A name ent's output would not compile with is refused,
// alone or beside another, naming both; and one it compiles with is not.
func TestAnEntityWhoseUnderscoreEntCannotHaveIsRefused(t *testing.T) {
	for _, c := range []struct {
		name     string
		entities []string
		want     string
	}{
		{"a test file", []string{"User_Test"}, "t.User_Test: ent writes the entity to user_test.go, which Go builds for a test alone; name the entity otherwise"},
		{"a system's file", []string{"Build_Windows"}, "t.Build_Windows: ent writes the entity to build_windows.go, which Go builds for the platform it ends with alone; name the entity otherwise"},
		{"an architecture's file", []string{"Build_Arm64"}, "t.Build_Arm64: ent writes the entity to build_arm64.go, which Go builds for the platform it ends with alone; name the entity otherwise"},
		{"one name of two builders", []string{"User_Group", "UserGroup"}, "t.UserGroup: ent leaves the underscores out of what it calls an entity's builders, and those of t.User_Group and of this one are both UserGroupCreate; name one of the two otherwise"},
		{"a builder's file", []string{"User", "User_Create"}, "t.User_Create: ent writes t.User_Create and a builder of t.User to one file, user_create.go; name one of the two otherwise"},
		{"a builder's file, declared first", []string{"User_Query", "User"}, "t.User: ent writes t.User_Query and a builder of t.User to one file, user_query.go; name one of the two otherwise"},
		{"none", []string{"User", "User_Group", "User_Mutation", "A__B", "X_1", "Role_", "Test", "Windows", "Create"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := schema(t, map[string][]string{"x.proto": c.entities})
			err := handler().Run(p)
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || err.Error() != c.want {
				t.Errorf("got  %v\nwant %q", err, c.want)
			}
			if n := len(p.Response().GetFile()); n != 0 {
				t.Errorf("%d files were written", n)
			}
		})
	}
}

// indexed gives the `i`th entity of the file of `req` a string field `slug` and
// an index on it called `name`, or of no name.
func indexed(req *pluginpb.CodeGeneratorRequest, i int, name string) {
	m := req.ProtoFile[0].MessageType[i]
	m.Field = append(m.Field, &d.FieldDescriptorProto{
		Name: proto.String("slug"), Number: proto.Int32(2), Type: d.FieldDescriptorProto_TYPE_STRING.Enum(),
	})
	index := ormpb.Index_builder{Refs: []*ormpb.Ref{ormpb.Ref_builder{Name: "slug", Number: 2}.Build()}}
	if name != "" {
		index.Name = proto.String(name)
	}
	v := proto.GetExtension(m.Options, ormpb.E_Message).(*ormpb.MessageOptions)
	v.SetIndexes([]*ormpb.Index{index.Build()})
	proto.SetExtension(m.Options, ormpb.E_Message, v)
}

// Two indexes of two entities stored as one name are refused, naming both,
// whichever is declared first and whether the name was declared or is the one
// ent makes of the columns. Neither this plugin nor ent said anything, and the
// first migration failed: `relation "user_group_slug" already exists`.
func TestTwoIndexesOfTwoEntitiesStoredAsOneNameAreRefused(t *testing.T) {
	for _, c := range []struct {
		name     string
		entities [2]string
		indexes  [2]string
		want     string
	}{
		{
			"both declared", [2]string{"User_Group", "User"}, [2]string{"slug", "group_slug"},
			"t.User: index \"slug\" of t.User_Group and index \"group_slug\" of this one are both stored as \"user_group_slug\", and a database holds one index of a name, whatever its table; name one of the two otherwise",
		},
		{
			"the other first, and one of no name", [2]string{"User", "User_Group"}, [2]string{"group_slug", ""},
			"t.User_Group: index \"group_slug\" of t.User and an index of no name of this one are both stored as \"user_group_slug\", and a database holds one index of a name, whatever its table; name one of the two otherwise",
		},
		{"one name on two tables", [2]string{"User_Group", "User"}, [2]string{"slug", "slug"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			req := schemaRequest(map[string][]string{"x.proto": c.entities[:]})
			for i, name := range c.indexes {
				indexed(req, i, name)
			}
			p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(req)
			if err != nil {
				t.Fatal(err)
			}

			err = handler().Run(p)
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || err.Error() != c.want {
				t.Errorf("got  %v\nwant %q", err, c.want)
			}
			if n := len(p.Response().GetFile()); n != 0 {
				t.Errorf("%d files were written", n)
			}
		})
	}
}

// Two entities whose rows would be in one table are refused, naming both: two
// names that differ in case alone, and one name in two proto packages. Their
// indexes and foreign keys, named after the table, would share names as well
// and are not said beside it.
func TestTwoEntitiesOfOneTableAreRefused(t *testing.T) {
	refused := func(t *testing.T, req *pluginpb.CodeGeneratorRequest, want string) {
		t.Helper()
		p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := handler().Run(p); err == nil || err.Error() != want {
			t.Errorf("got  %v\nwant %q", err, want)
		}
		if n := len(p.Response().GetFile()); n != 0 {
			t.Errorf("%d files were written", n)
		}
	}

	t.Run("names that differ in case", func(t *testing.T) {
		req := schemaRequest(map[string][]string{"x.proto": {"UserID", "UserId"}})
		indexed(req, 0, "slug")
		indexed(req, 1, "slug")
		refused(t, req, "t.UserId: the rows of t.UserID and of this one are both in the table \"userid\", which is an entity's name in lower case; name one of the two otherwise")
	})
	t.Run("one name in two packages", func(t *testing.T) {
		req := schemaRequest(map[string][]string{"a.proto": {"User"}, "b.proto": {"User"}})
		req.ProtoFile[1].Package = proto.String("u")
		req.ProtoFile[1].Options.GoPackage = proto.String("example.com/u")
		refused(t, req, "u.User: the rows of t.User and of this one are both in the table \"user\", which is an entity's name in lower case; name one of the two otherwise")
	})
}

// Two edges whose foreign keys ent would call the same are refused, naming
// both: an edge to its own kind, whose key this plugin names, and one ent names.
func TestTwoForeignKeysOfOneNameAreRefused(t *testing.T) {
	for _, c := range []struct {
		edge string
		want string
	}{
		{"x_y", "t.User_User.y: the foreign keys of t.User.x_y and of this edge are both called \"user_user_x_y\", after their tables and the edge; name one of the two edges otherwise"},
		{"x_z", ""},
	} {
		t.Run(c.edge, func(t *testing.T) {
			req := schemaRequest(map[string][]string{"x.proto": {"User", "User_User", "X"}})
			for i, v := range []struct{ name, target string }{{c.edge, "User"}, {"y", "X"}} {
				edge := &d.FieldOptions{}
				proto.SetExtension(edge, ormpb.E_Edge, ormpb.EdgeOptions_builder{Nullable: proto.Bool(true)}.Build())
				m := req.ProtoFile[0].MessageType[i]
				m.Field = append(m.Field, &d.FieldDescriptorProto{
					Name: proto.String(v.name), Number: proto.Int32(2),
					Type: d.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".t." + v.target), Options: edge,
				})
			}
			p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(req)
			if err != nil {
				t.Fatal(err)
			}

			err = handler().Run(p)
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || err.Error() != c.want {
				t.Errorf("got  %v\nwant %q", err, c.want)
			}
		})
	}
}

// A field of a type this generator does not list is refused, naming the field
// and the type: a value protobuf-orm gives its enum later, which is a number
// here. It was written as a builder of no name, `field.("level")`.
func TestAFieldOfATypeNotListedIsRefused(t *testing.T) {
	req := schemaRequest(map[string][]string{"x.proto": {"Dial"}})
	typed := &d.FieldOptions{}
	proto.SetExtension(typed, ormpb.E_Field, ormpb.FieldOptions_builder{Type: ormpb.Type(99).Enum()}.Build())
	m := req.ProtoFile[0].MessageType[0]
	m.Field = append(m.Field, &d.FieldDescriptorProto{
		Name: proto.String("level"), Number: proto.Int32(2), Type: d.FieldDescriptorProto_TYPE_INT32.Enum(), Options: typed,
	})
	p, err := protogen.Options{DefaultAPILevel: defaultAPILevel}.New(req)
	if err != nil {
		t.Fatal(err)
	}

	err = handler().Run(p)
	want := "t.Dial.level: type 99 is none protoc-gen-orm-ent writes a column of; say another, or leave `type` out for the one the field has"
	if err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("got  %v\nwant %q", err, want)
	}
}
