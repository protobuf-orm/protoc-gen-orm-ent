package work

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"google.golang.org/protobuf/compiler/protogen"
)

// EntAliasPrefix is what the name an entity's own ent package is imported as
// begins with: `ent` and the entity's name, `entRecord "…/ent/record"`.
//
// # Why an alias
//
// ent puts each entity's predicates and column names in a package of its own,
// named after the entity in lower case. protogen imports a package under that
// name, and tells imports apart from each other only -- not from what the file
// declares. So an entity called after any all-lower-case identifier the
// generated code uses did not compile: one declared at package level in
// `server/bare` (`record`, `join`, `written`, ...) is a second declaration of
// the name, and a parameter or a local (`req`, `ctx`, `q`, ...) shadows the
// package in a function that also uses it. Renaming those one at a time was
// a list that went stale.
//
// An alias that begins with `ent` and an upper-case letter is a name nothing
// else here is: no identifier this generator writes begins so, and protogen
// names an import in lower case.
const EntAliasPrefix = "ent"

// File is a Go file this generator writes, which is written here first and
// handed to its [protogen.GeneratedFile] when it is finished ([File.Close]).
//
// protogen names an import after its path and has no way to be told another
// name, so the per-entity packages of ent are not imported through it: what
// is written is kept here, the alias of each such package is handed out by
// [File.EntPackage], and Close writes one import declaration of the aliases
// that were used and then what was written. protogen puts its own import
// declaration before that one, and two are as good as one to Go.
//
// So everything written to a file goes through here -- P, Pf, and anything
// that writes to it as an [io.Writer] -- and nothing reaches the
// GeneratedFile around it but what was written to it before it was handed
// here: the comment that says it is generated, and the package clause.
//
// It is one per file and not one per entity, since a file holds every entity
// its proto file declares, and the imports have to come before all of them.
type File struct {
	out  *protogen.GeneratedFile
	body bytes.Buffer

	// Alias -> import path, of every per-entity ent package used.
	ents map[string]protogen.GoImportPath
}

func NewFile(out *protogen.GeneratedFile) *File {
	return &File{
		out:  out,
		ents: map[string]protogen.GoImportPath{},
	}
}

// EntPackage is the name the package `ent` generated for `e` is imported as in
// this file, under `root`, the package of ent's client. It records that the
// package is used, so ask for it only to write it.
func (f *File) EntPackage(root protogen.GoImportPath, e graph.Entity) string {
	name := e.Name()
	alias := EntAliasPrefix + name
	path := At(root, strings.ToLower(name))
	if p, ok := f.ents[alias]; ok && p != path {
		panic(fmt.Errorf("%s: imported as %s from both %s and %s", e.FullName(), alias, p, path))
	}
	f.ents[alias] = path

	return alias
}

// QualifiedGoIdent is [protogen.GeneratedFile.QualifiedGoIdent]: the name to
// write `v` with, and its package imported.
func (f *File) QualifiedGoIdent(v protogen.GoIdent) string {
	return f.out.QualifiedGoIdent(v)
}

// P is [protogen.GeneratedFile.P]: each value written, a GoIdent as
// [File.QualifiedGoIdent] gives it, and a newline.
func (f *File) P(vs ...any) {
	for _, v := range vs {
		switch v := v.(type) {
		case protogen.GoIdent:
			fmt.Fprint(&f.body, f.QualifiedGoIdent(v))
		default:
			fmt.Fprint(&f.body, v)
		}
	}
	fmt.Fprintln(&f.body)
}

// Pf is fmt.Fprintf, a GoIdent among `vs` written as [File.QualifiedGoIdent]
// gives it.
func (f *File) Pf(format string, vs ...any) {
	ws := make([]any, len(vs))
	for i, v := range vs {
		switch v := v.(type) {
		case protogen.GoIdent:
			ws[i] = f.QualifiedGoIdent(v)
		default:
			ws[i] = v
		}
	}

	fmt.Fprintf(&f.body, format, ws...)
}

// Write implements [io.Writer].
func (f *File) Write(p []byte) (int, error) {
	return f.body.Write(p)
}

// Close hands what was written to the GeneratedFile: the import declaration
// of the per-entity packages that were used, if any were, and then the rest.
// Nothing is written to it after.
func (f *File) Close() {
	if len(f.ents) > 0 {
		aliases := make([]string, 0, len(f.ents))
		for alias := range f.ents {
			aliases = append(aliases, alias)
		}
		slices.SortFunc(aliases, func(a, b string) int {
			return strings.Compare(string(f.ents[a]), string(f.ents[b]))
		})

		f.out.P("import (")
		for _, alias := range aliases {
			f.out.P("\t", alias, " ", strconv.Quote(string(f.ents[alias])))
		}
		f.out.P(")")
		f.out.P()
	}

	f.out.Write(f.body.Bytes())
	f.body.Reset()
	f.ents = nil
}
