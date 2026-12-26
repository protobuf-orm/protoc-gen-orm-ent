package app

import (
	"errors"
	"fmt"
	"go/build"
	"io"
	"strings"

	"github.com/protobuf-orm/protobuf-orm/graph"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/work"
)

// builderFiles is what the names of the files ent writes an entity's builders
// to end with, after the entity's name in lower case: `user_create.go`.
var builderFiles = []string{"_create", "_update", "_delete", "_query"}

// refuseEntNames refuses an entity whose name, for the underscore in it, ent's
// own output does not compile with: alone, or beside one of `seen`.
//
//   - ent writes the entity to a file named after it in lower case, and Go
//     reads the end of a file's name: `user_test.go` is no part of the package,
//     and `build_windows.go` is a part of it on Windows alone.
//   - The builders of `User_Group` and of `UserGroup` are both
//     `UserGroupCreate` (work.EntBuilder).
//   - `User_Create` is written to `user_create.go`, which is where the create
//     builder of `User` is, and ent keeps one of the two without a word.
//
// None of it is met but through an underscore. `UserCreate` beside `User`
// does not compile either, but as a type declared twice, and Go names it.
func refuseEntNames(seen []graph.Entity, e graph.Entity) error {
	errs := []error{}
	file := strings.ToLower(e.Name())
	if strings.HasSuffix(file, "_test") {
		errs = append(errs, fmt.Errorf(
			"%s: ent writes the entity to %s.go, which Go builds for a test alone; name the entity otherwise",
			e.FullName(), file))
	} else if !builtEverywhere(file + ".go") {
		errs = append(errs, fmt.Errorf(
			"%s: ent writes the entity to %s.go, which Go builds for the platform it ends with alone; name the entity otherwise",
			e.FullName(), file))
	}

	builder := work.EntBuilder(e, "Create")
	for _, v := range seen {
		// Two of one name are not told apart by an underscore.
		if v.Name() == e.Name() {
			continue
		}
		if work.EntBuilder(v, "Create") == builder {
			errs = append(errs, fmt.Errorf(
				"%s: ent leaves the underscores out of what it calls an entity's builders, and those of %s and of this one are both %s; name one of the two otherwise",
				e.FullName(), v.FullName(), builder))
		}
		other := strings.ToLower(v.Name())
		for _, end := range builderFiles {
			var whole, part graph.Entity
			switch {
			case file == other+end:
				whole, part = e, v
			case other == file+end:
				whole, part = v, e
			default:
				continue
			}
			errs = append(errs, fmt.Errorf(
				"%s: ent writes %s and a builder of %s to one file, %s.go; name one of the two otherwise",
				e.FullName(), whole.FullName(), part.FullName(), strings.ToLower(whole.Name())))
		}
	}
	return errors.Join(errs...)
}

// sharedTable refuses an entity whose table is that of one of `seen`, naming
// both, or answers nil. A table is called after its entity in lower case, so
// `UserID` and `UserId` have one, and so do messages of one name in two proto
// packages. ent refuses the first by the table's name alone, and the second
// was Go's to say, of the ent schema: `User redeclared in this block`.
func sharedTable(seen []graph.Entity, e graph.Entity) error {
	for _, v := range seen {
		if work.TableOf(v) == work.TableOf(e) {
			return fmt.Errorf(
				"%s: the rows of %s and of this one are both in the table %q, which is an entity's name in lower case; name one of the two otherwise",
				e.FullName(), v.FullName(), work.TableOf(e))
		}
	}
	return nil
}

// builtEverywhere reports whether Go builds a file called `name` whatever the
// platform. It is asked of go/build, for a platform that is none, rather than
// of a list of platforms here, which would go stale. Refused on every machine
// alike, though the code would build on the one platform the name ends with:
// a schema is not generated for one.
func builtEverywhere(name string) bool {
	none := build.Context{
		GOOS:     "none",
		GOARCH:   "none",
		Compiler: "gc",
		OpenFile: func(string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("package p\n")), nil
		},
	}
	ok, err := none.MatchFile("", name)
	return ok || err != nil
}
