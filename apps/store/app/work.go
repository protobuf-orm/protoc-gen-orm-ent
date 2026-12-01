package app

import (
	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
	"google.golang.org/protobuf/compiler/protogen"
)

type Work struct {
	// What is written, kept until the file is finished; see [work.File].
	*work.File

	Entities []graph.Entity
	Package  protogen.GoImportPath
	Ent      protogen.GoImportPath
}
