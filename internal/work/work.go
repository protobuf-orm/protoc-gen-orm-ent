package work

import (
	"github.com/protobuf-orm/protobuf-orm/graph"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type Work struct {
	// Full name of message (e.g. entity) -> Go import path
	Imports map[protoreflect.FullName]protogen.GoImportPath

	// What protoc-gen-go called each field; see [Fields]. Nil for an app
	// that writes no accessor of a generated message.
	Fields *Fields
}

func NewWork() *Work {
	return &Work{
		Imports: map[protoreflect.FullName]protogen.GoImportPath{},
	}
}

type FileWork struct {
	Root   *Work
	Entity graph.Entity
	Ident  protogen.GoIdent

	Src *protogen.File
	// What is written, kept until the file is finished; see [File]. Shared
	// by every entity the file holds.
	*File

	Deferred []func()
}

func NewFileWork(root *Work, src *protogen.File, entity graph.Entity, out *File) *FileWork {
	root.Imports[entity.FullName()] = src.GoImportPath

	fw := &FileWork{
		Root:   root,
		Entity: entity,
		Ident:  src.GoImportPath.Ident(string(entity.FullName().Name())),

		Src:  src,
		File: out,

		Deferred: []func(){},
	}

	return fw
}

// Ident is the Go type of an entity's message, wherever it was declared.
//
// Read from what every message registered rather than guessed from the file
// being written: an edge may point at an entity in another proto file, and
// therefore in another Go package.
func (w *Work) Ident(e graph.Entity) protogen.GoIdent {
	name := e.FullName()

	return w.Imports[name].Ident(string(name.Name()))
}
