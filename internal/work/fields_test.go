package work_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	d "google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/gofeaturespb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
)

// fields reads one message, t.Artifact, with the fields `names`, as the
// plugin would with the API `level`.
func fields(t *testing.T, level gofeaturespb.GoFeatures_APILevel, names ...string) *work.Fields {
	t.Helper()

	m := &d.DescriptorProto{Name: proto.String("Artifact")}
	for i, name := range names {
		m.Field = append(m.Field, &d.FieldDescriptorProto{
			Name:           proto.String(name),
			Number:         proto.Int32(int32(i + 1)),
			Label:          d.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:           d.FieldDescriptorProto_TYPE_STRING.Enum(),
			Proto3Optional: proto.Bool(true),
			OneofIndex:     proto.Int32(int32(i)),
		})
		m.OneofDecl = append(m.OneofDecl, &d.OneofDescriptorProto{Name: proto.String("_" + name)})
	}
	f := &d.FileDescriptorProto{
		Name:        proto.String("t/artifact.proto"),
		Package:     proto.String("t"),
		Syntax:      proto.String("proto3"),
		Options:     &d.FileOptions{GoPackage: proto.String("example.com/t")},
		MessageType: []*d.DescriptorProto{m},
	}
	p, err := protogen.Options{DefaultAPILevel: level}.New(&pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{f.GetName()},
		ProtoFile:      []*d.FileDescriptorProto{f},
	})
	require.NoError(t, err)

	return work.NewFields(p.Files)
}

// TestAnAccessorIsWhatProtocGenGoWrote: `build` is the builder's own method's
// name, so its accessors and its builder field have an underscore after it;
// and with the hybrid API, an accessor that would be another field's name has
// one inside.
func TestAnAccessorIsWhatProtocGenGoWrote(t *testing.T) {
	x := require.New(t)

	fs := fields(t, gofeaturespb.GoFeatures_API_OPAQUE, "build", "label", "get_label")
	x.Equal("GetBuild_", fs.Get("t.Artifact", "build"))
	x.Equal("SetBuild_", fs.Set("t.Artifact", "build"))
	x.Equal("HasBuild_", fs.Has("t.Artifact", "build"))
	x.Equal("ClearBuild_", fs.Clear("t.Artifact", "build"))
	x.Equal("Build_", fs.Builder("t.Artifact", "build"))
	x.Equal("GetLabel", fs.Get("t.Artifact", "label"))
	x.Equal("GetGetLabel", fs.Get("t.Artifact", "get_label"))
	x.Equal("GetLabel", fs.Builder("t.Artifact", "get_label"))

	fs = fields(t, gofeaturespb.GoFeatures_API_HYBRID, "label", "get_label")
	x.Equal("Get_Label", fs.Get("t.Artifact", "label"))
	x.Equal("Set_Label", fs.Set("t.Artifact", "label"))
	x.Equal("GetGetLabel", fs.Get("t.Artifact", "get_label"))
}

// TestWhatIsNotThereYetIsDerived: a message that is not among the input, or a
// field missing from one that is, is the contract as the run before wrote it,
// and its names are derived from the proto names as they always were. A
// field missing from an entity's own message is refused, naming both; and so
// is an accessor the API does not write.
func TestWhatIsNotThereYetIsDerived(t *testing.T) {
	x := require.New(t)

	fs := fields(t, gofeaturespb.GoFeatures_API_OPAQUE, "build")
	x.Equal("GetBuild", fs.Get("t.ArtifactRef", "build"))
	x.Equal("SetBuild", fs.Set("t.ArtifactRef", "build"))
	x.Equal("HasGetLabel", fs.Has("t.Artifact", "get_label"))
	x.Equal("Build", fs.Builder("t.ArtifactRef", "build"))
	x.Equal("ArtifactRef_Build_case", fs.Case("t.ArtifactRef", "build"))
	which, unset := fs.Which("t.ArtifactRef", "key")
	x.Equal("WhichKey", which)
	x.Equal("ArtifactRef_Key_not_set_case", unset)
	x.Equal("t.ArtifactRefByBuild", string(fs.MessageOf("t.ArtifactRef", "build")))

	fs.Entity("t.Artifact")
	x.Equal("GetBuild_", fs.Get("t.Artifact", "build"))
	x.PanicsWithError(`protoc-gen-orm-ent asked for field "lable" of t.Artifact, which has none of that name`,
		func() { fs.Get("t.Artifact", "lable") })

	fs = fields(t, gofeaturespb.GoFeatures_API_OPEN, "label")
	x.PanicsWithError(fmt.Sprintf(`field %q of t.Artifact has no Set accessor: protoc-gen-orm-ent needs a message generated with the opaque or the hybrid API`, "label"),
		func() { fs.Set("t.Artifact", "label") })
}
