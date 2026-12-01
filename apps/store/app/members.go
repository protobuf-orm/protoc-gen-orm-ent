package app

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"sync"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/types/pluginpb"
)

// Member is a field or a method of the generated Store or Server that is not
// one of the methods named after an entity.
type Member struct {
	Name string
	Of   string // "Store" or "Server"
	Kind string // "field" or "method"
}

// Members are what the generated Store and Server declare for themselves.
//
// The generated Server has a method named after each entity, `Server.Note()`,
// and embeds Store, so an entity named after one of these is a method beside
// a field or a second method of the same name, and the package does not
// compile. Both are the generated code's public surface -- an app calls
// `Server.<Entity>()` and reads `Store.Db` -- and neither is renamed for it:
// such an entity is refused instead ([Refuse]).
//
// They are read from what this app writes rather than listed by hand: the
// store is written for no entity at all, and its declarations are taken
// from the Go it came out as. A member added to the store is refused the
// day it is added, without a list somewhere having to be told.
func Members() []Member {
	membersOnce.Do(func() { members = readMembers() })
	return members
}

var (
	membersOnce sync.Once
	members     []Member
)

func readMembers() []Member {
	p, err := protogen.Options{}.New(&pluginpb.CodeGeneratorRequest{})
	if err != nil {
		panic(fmt.Errorf("members of the store: %w", err))
	}
	gf := p.NewGeneratedFile("members/store.g.go", "example.com/members")
	gf.P("package members")
	gf.P()
	w := &Work{
		File:    work.NewFile(gf),
		Package: "example.com/members",
		Ent:     "example.com/members/ent",
	}
	w.xServer()
	w.Close()

	src, err := gf.Content()
	if err != nil {
		panic(fmt.Errorf("members of the store: %w", err))
	}
	f, err := parser.ParseFile(token.NewFileSet(), "store.g.go", src, 0)
	if err != nil {
		panic(fmt.Errorf("members of the store: %w", err))
	}

	vs := []Member{}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.GenDecl:
			for _, s := range d.Specs {
				t, ok := s.(*ast.TypeSpec)
				if !ok || (t.Name.Name != "Store" && t.Name.Name != "Server") {
					continue
				}
				st, ok := t.Type.(*ast.StructType)
				if !ok {
					continue
				}
				for _, field := range st.Fields.List {
					if len(field.Names) == 0 {
						// Embedded: the field is named after its type.
						if id, ok := field.Type.(*ast.Ident); ok {
							vs = append(vs, Member{id.Name, t.Name.Name, "field"})
						}
						continue
					}
					for _, n := range field.Names {
						vs = append(vs, Member{n.Name, t.Name.Name, "field"})
					}
				}
			}
		case *ast.FuncDecl:
			if d.Recv == nil || len(d.Recv.List) != 1 {
				continue
			}
			recv := d.Recv.List[0].Type
			if star, ok := recv.(*ast.StarExpr); ok {
				recv = star.X
			}
			if id, ok := recv.(*ast.Ident); ok && (id.Name == "Store" || id.Name == "Server") {
				vs = append(vs, Member{d.Name.Name, id.Name, "method"})
			}
		}
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i].Name < vs[j].Name })

	return vs
}

// Refuse answers why an entity of the files this plugin generates cannot be
// called what it is, for every such entity, or nil: its name is a member of
// the generated Store or Server ([Members]).
func Refuse(p *protogen.Plugin, g *graph.Graph) error {
	by := map[string]Member{}
	for _, m := range Members() {
		by[m.Name] = m
	}

	errs := []error{}
	for _, f := range p.Files {
		for _, msg := range f.Messages {
			e, ok := g.Entities[msg.Desc.FullName()]
			if !ok {
				continue
			}
			m, ok := by[e.Name()]
			if !ok {
				continue
			}
			errs = append(errs, fmt.Errorf(
				"%s: the generated Server has a method named after each entity, and %s is already a %s of the generated %s; name the entity otherwise",
				e.FullName(), m.Name, m.Kind, m.Of))
		}
	}

	return errors.Join(errs...)
}
