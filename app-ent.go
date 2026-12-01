package main

import (
	"context"
	"fmt"
	"text/template"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protoc-gen-orm-ent/apps/ent/app"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
	"google.golang.org/protobuf/compiler/protogen"
)

type EntOpts struct {
	Namer string

	fields *work.Fields
}

func (h *EntOpts) Run(ctx context.Context, p *protogen.Plugin, g *graph.Graph) error {
	opts := []app.Option{}
	if h.Namer != "" {
		v, err := template.New("namer").Parse(h.Namer)
		if err != nil {
			return fmt.Errorf("opt.namer-ent: %w", err)
		}
		opts = append(opts, app.WithNamer(v))
	}
	app, err := app.New(h.fields, opts...)
	if err != nil {
		return fmt.Errorf("initialize ent app: %w", err)
	}
	if err := app.Run(ctx, p, g); err != nil {
		return fmt.Errorf("run ent app: %w", err)
	}

	return nil
}
