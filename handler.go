package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/protobuf-orm/protobuf-orm/graph"
	entapp "github.com/protobuf-orm/protoc-gen-orm-ent/apps/ent/app"
	schemaapp "github.com/protobuf-orm/protoc-gen-orm-ent/apps/schema/app"
	storeapp "github.com/protobuf-orm/protoc-gen-orm-ent/apps/store/app"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

type Handler struct {
	Schema SchemaOpts
	Ent    EntOpts
	Server ServerOpts
	Store  StoreOpts
}

func (h *Handler) Run(p *protogen.Plugin) (err error) {
	// What work.Fields cannot find is raised where the name is written, and
	// answered here as the plugin's error rather than as a crash.
	defer func() {
		if v := recover(); v != nil {
			r, ok := v.(work.Refusal)
			if !ok {
				panic(v)
			}
			err = r
		}
	}()

	p.SupportedEditionsMinimum = descriptorpb.Edition_EDITION_PROTO2
	p.SupportedEditionsMaximum = descriptorpb.Edition_EDITION_MAX
	p.SupportedFeatures = uint64(0 |
		pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL |
		pluginpb.CodeGeneratorResponse_FEATURE_SUPPORTS_EDITIONS,
	)

	ctx := context.Background()
	// TODO: set logger

	if v, err := template.New("namer").Parse(h.Ent.Namer); err != nil {
		return fmt.Errorf("opt.ent.namer: %w", err)
	} else {
		b := strings.Builder{}
		if err := v.Execute(&b, struct{ Name string }{Name: "_"}); err != nil {
			return fmt.Errorf("opt.ent.namer: %w", err)
		}

		path := b.String() // path/to/package/_.g.go
		pkg_user_ent := protogen.GoImportPath(filepath.Dir(path))
		h.Server.ent = pkg_user_ent
		h.Store.ent = pkg_user_ent
	}

	// What protoc-gen-go called each field, asked once of every file the
	// plugin was handed: see work.Fields.
	fields := work.NewFields(p.Files)
	h.Ent.fields = fields
	h.Server.fields = fields

	g := graph.NewGraph()
	for _, f := range p.Files {
		if !f.Generate {
			continue
		}

		if err := graph.Parse(ctx, g, f.Desc); err != nil {
			return fmt.Errorf("parse entity at %s: %w", *f.Proto.Name, err)
		}
	}

	// An entity's own message is read whole into the graph, so a field of
	// it that work.Fields cannot find is this generator's mistake.
	for name := range g.Entities {
		fields.Entity(name)
	}

	if err := h.refuse(p, g); err != nil {
		return err
	}

	// Each app's error is the plugin's. They were dropped, so a server app
	// that refused an entity, or failed on one, answered with a package that
	// was missing it and said nothing.
	if err := h.Schema.Run(ctx, p, g); err != nil {
		return err
	}
	if err := h.Ent.Run(ctx, p, g); err != nil {
		return err
	}
	if err := h.Server.Run(ctx, p, g); err != nil {
		return err
	}
	if err := h.Store.Run(ctx, p, g); err != nil {
		return err
	}

	return nil
}

// refuse answers, before anything is written, every reason the files this
// plugin is handed cannot be generated as they are, or nil.
//
//   - What the ent schema cannot be written with: a prop named as an edge's
//     key, two indexes of one stored name, a default its type does not read,
//     and the rest schemaapp.Refuse says. They were panics, with a stack.
//   - An entity named after a field or a method of the generated Store or
//     Server: see storeapp.Members.
//   - A field, or an edge's key, that ent writes onto the entity's type under
//     the name of a method this generator writes there, `proto` beside
//     `Proto()`: see entapp.Members.
//   - A list edge, for good: the list side of a relation is read by the
//     other entity's List, filtered by its edge to this one, and this
//     generator writes the single side only. It was written as code that
//     does not compile and said nothing of why -- the conversion to a
//     message wrote it as the single edge it is not, and a list on both
//     sides failed in ent's own generation.
//   - A unique edge among an entity's keys: see work.RefKeys. Neither this
//     generator nor the two it runs beside writes an edge as a way to name a
//     row; it was a panic of the server app's, after the schema and the ent
//     helpers had been written.
//   - A proto file whose server would be written where the store is: buf
//     keeps one of two files of one name and drops the other without a word,
//     so the package came out missing either the store or those servers.
//     The store's file keeps its name, since an app that regenerated would
//     keep the old one beside the new.
func (h *Handler) refuse(p *protogen.Plugin, g *graph.Graph) error {
	errs := []error{schemaapp.Refuse(p, g), storeapp.Refuse(p, g), entapp.Refuse(p, g)}

	for _, f := range p.Files {
		for _, m := range f.Messages {
			e, ok := g.Entities[m.Desc.FullName()]
			if !ok {
				continue
			}
			for ed := range e.Edges() {
				if ed.IsList() {
					errs = append(errs, fmt.Errorf(
						"%s.%s is a list edge, which protoc-gen-orm-ent does not write: declare the single side alone, and read the list by the other entity's List filtered by its edge",
						e.FullName(), ed.Name()))
				}
			}
			if _, err := work.RefKeys(e); err != nil {
				errs = append(errs, err)
			}
		}
	}

	namer, err := template.New("namer").Parse(h.Server.Namer)
	if err != nil {
		return fmt.Errorf("opt.server.namer: %w", err)
	}
	store := ""
	for _, f := range p.Files {
		has := false
		for _, m := range f.Messages {
			if _, ok := g.Entities[m.Desc.FullName()]; ok {
				has = true
				break
			}
		}
		if !has {
			continue
		}

		dir, name := work.Split(f.GeneratedFilenamePrefix)
		if store == "" {
			// The store is written beside the first file with an entity in it.
			store = string(work.At(protogen.GoImportPath(dir), h.Store.Name))
		}

		b := strings.Builder{}
		if err := namer.Execute(&b, struct{ Name string }{Name: name}); err != nil {
			return fmt.Errorf("name %s: %w", f.GeneratedFilenamePrefix, err)
		}
		if path := string(work.At(protogen.GoImportPath(dir), b.String())); path == store {
			errs = append(errs, fmt.Errorf(
				"%s: its server would be written to %s, which is the generated store's own file; name the file otherwise",
				f.Desc.Path(), path))
		}
	}

	return errors.Join(errs...)
}
