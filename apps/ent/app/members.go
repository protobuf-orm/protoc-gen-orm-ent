package app

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"sync"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protobuf-orm/ormpb"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/gofeaturespb"
	"google.golang.org/protobuf/types/pluginpb"
)

// Member is a method this app writes on a type ent generates for an entity.
type Member struct {
	Name string
	// What it is written on, as ent's type for an entity `Note` is called:
	// "Note" for the entity, "NoteCreate" for a builder of one.
	Of string
}

// Members are the methods this app writes on the type ent generates for an
// entity, `(*Note).Proto()`, and on its builders.
//
// ent writes each field of the entity as a field of that type, named as
// [work.Name.Ent] names it, and the foreign key of each single edge as one
// more ([work.EdgeFieldGo]). A field `proto` is the struct field `Proto`
// beside the method `Proto`, and the package does not compile. The method is
// what every server this generator writes answers with, so it is not renamed
// for it: such a field is refused instead ([Refuse]). ent's own members --
// `Edges`, `Update`, `String`, … -- are ent's to refuse, and are not here.
//
// They are read from what this app writes rather than listed by hand: the
// app is run for an entity of nothing but a key, and its methods are taken
// from the Go it came out as. A method added to the app is refused the day it
// is added, without a list somewhere having to be told. It writes none on a
// builder, whose methods are named after a field in other ways (`SetNote`,
// `ClearNote`); one written there is answered here as written on it, and the
// test of [Refuse] fails until it is taught how a field meets it.
func Members() []Member {
	membersOnce.Do(func() { members = readMembers() })
	return members
}

var (
	membersOnce sync.Once
	members     []Member
)

// probe is the entity the members are read from.
const probe = "Probe"

func readMembers() []Member {
	key := &descriptorpb.FieldOptions{}
	proto.SetExtension(key, ormpb.E_Field, ormpb.FieldOptions_builder{Key: proto.Bool(true)}.Build())
	msg := &descriptorpb.MessageOptions{}
	proto.SetExtension(msg, ormpb.E_Message, ormpb.MessageOptions_builder{}.Build())
	f := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("members/probe.proto"),
		Package: proto.String("members"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("example.com/members")},
		MessageType: []*descriptorpb.DescriptorProto{{
			Name:    proto.String(probe),
			Options: msg,
			Field: []*descriptorpb.FieldDescriptorProto{{
				Name:    proto.String("id"),
				Number:  proto.Int32(1),
				Type:    descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
				Options: key,
			}},
		}},
	}
	p, err := protogen.Options{DefaultAPILevel: gofeaturespb.GoFeatures_API_OPAQUE}.New(&pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{f.GetName()},
		ProtoFile:      []*descriptorpb.FileDescriptorProto{f},
	})
	if err != nil {
		panic(fmt.Errorf("members of the ent helpers: %w", err))
	}

	ctx := context.Background()
	g := graph.NewGraph()
	if err := graph.Parse(ctx, g, p.Files[0].Desc); err != nil {
		panic(fmt.Errorf("members of the ent helpers: %w", err))
	}
	fields := work.NewFields(p.Files)
	a, err := New(fields)
	if err != nil {
		panic(fmt.Errorf("members of the ent helpers: %w", err))
	}
	if err := a.Run(ctx, p, g); err != nil {
		panic(fmt.Errorf("members of the ent helpers: %w", err))
	}

	vs := []Member{}
	for _, out := range p.Response().GetFile() {
		f, err := parser.ParseFile(token.NewFileSet(), out.GetName(), out.GetContent(), 0)
		if err != nil {
			panic(fmt.Errorf("members of the ent helpers: %w", err))
		}
		for _, d := range f.Decls {
			d, ok := d.(*ast.FuncDecl)
			if !ok || d.Recv == nil || len(d.Recv.List) != 1 {
				continue
			}
			recv := d.Recv.List[0].Type
			if star, ok := recv.(*ast.StarExpr); ok {
				recv = star.X
			}
			if id, ok := recv.(*ast.Ident); ok {
				vs = append(vs, Member{d.Name.Name, id.Name})
			}
		}
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i].Name < vs[j].Name })

	return vs
}

// Refuse answers why a field or an edge of an entity of the files this plugin
// generates cannot be called what it is, for every such one, or nil: ent
// writes it onto the entity's type under a name that is a method this app
// writes there ([Members]).
func Refuse(p *protogen.Plugin, g *graph.Graph) error {
	by := map[string]Member{}
	for _, m := range Members() {
		if m.Of == probe {
			by[m.Name] = m
		}
	}

	errs := []error{}
	for _, f := range p.Files {
		for _, msg := range f.Messages {
			e, ok := g.Entities[msg.Desc.FullName()]
			if !ok {
				continue
			}
			for prop := range e.Props() {
				// What ent calls it on the entity's type, and what it is.
				name, what := "", ""
				switch prop := prop.(type) {
				case graph.Field:
					name, what = work.Name(prop.Name()).Ent(), "field"
				case graph.Edge:
					// Its key, which the entity holds as a field of its own.
					if prop.IsList() {
						continue
					}
					name, what = work.EdgeFieldGo(prop.Name()), "edge"
				default:
					continue
				}
				if _, ok := by[name]; ok {
					errs = append(errs, fmt.Errorf(
						"%s.%s: ent writes the %s as %s on the type of the entity, and %s is already a method protoc-gen-orm-ent writes on it; name the %s otherwise",
						e.FullName(), prop.Name(), what, name, name, what))
				}
			}
		}
	}

	return errors.Join(errs...)
}
