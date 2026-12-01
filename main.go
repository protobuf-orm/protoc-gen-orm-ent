package main

import (
	"flag"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/types/gofeaturespb"
)

func main() {
	h := Handler{}

	var flags flag.FlagSet
	flags.StringVar(&h.Schema.Namer, "schema.namer", "schema/{{ .Name }}.go", "golang text template for output filename of Ent schema")
	flags.StringVar(&h.Ent.Namer, "ent.namer", "ent/{{ .Name }}.g.go", "golang text template for output filename of utility code for Ent generated code")
	flags.StringVar(&h.Server.Namer, "server.namer", "server/bare/{{ .Name }}.g.go", "golang text template for output filename of service server implementation")
	flags.StringVar(&h.Store.Name, "store.name", "server/bare/store.g.go", "output filename for store server implementation")

	opts := protogen.Options{
		ParamFunc:       flags.Set,
		DefaultAPILevel: defaultAPILevel,
	}
	opts.Run(h.Run)
}

// defaultAPILevel is the API the messages are taken to be generated with.
//
// The accessors of a message are asked of protogen (see work.Fields), and
// what it answers depends on that API -- which is protoc-gen-go's option, and
// not something this plugin is told. Opaque unless told otherwise, as
// protoc-gen-go is told in buf.gen.yaml and as this generator has always
// assumed: it writes setters and builders, which the open API does not have.
// `default_api_level` and `apilevelM<file>`, given to this plugin as they are
// to protoc-gen-go, say otherwise, and so does a file's own
// `features.(pb.go).api_level`.
const defaultAPILevel = gofeaturespb.GoFeatures_API_OPAQUE
