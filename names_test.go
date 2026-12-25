package main

import (
	"testing"
)

// An underscore in an entity's name is ent's to read, in the name of a file
// and of a builder. A name ent's output would not compile with is refused,
// alone or beside another, naming both; and one it compiles with is not.
func TestAnEntityWhoseUnderscoreEntCannotHaveIsRefused(t *testing.T) {
	for _, c := range []struct {
		name     string
		entities []string
		want     string
	}{
		{"a test file", []string{"User_Test"}, "t.User_Test: ent writes the entity to user_test.go, which Go builds for a test alone; name the entity otherwise"},
		{"a system's file", []string{"Build_Windows"}, "t.Build_Windows: ent writes the entity to build_windows.go, which Go builds for the platform it ends with alone; name the entity otherwise"},
		{"an architecture's file", []string{"Build_Arm64"}, "t.Build_Arm64: ent writes the entity to build_arm64.go, which Go builds for the platform it ends with alone; name the entity otherwise"},
		{"one name of two builders", []string{"User_Group", "UserGroup"}, "t.UserGroup: ent leaves the underscores out of what it calls an entity's builders, and those of t.User_Group and of this one are both UserGroupCreate; name one of the two otherwise"},
		{"a builder's file", []string{"User", "User_Create"}, "t.User_Create: ent writes t.User_Create and a builder of t.User to one file, user_create.go; name one of the two otherwise"},
		{"a builder's file, declared first", []string{"User_Query", "User"}, "t.User: ent writes t.User_Query and a builder of t.User to one file, user_query.go; name one of the two otherwise"},
		{"none", []string{"User", "User_Group", "User_Mutation", "A__B", "X_1", "Role_", "Test", "Windows", "Create"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := schema(t, map[string][]string{"x.proto": c.entities})
			err := handler().Run(p)
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || err.Error() != c.want {
				t.Errorf("got  %v\nwant %q", err, c.want)
			}
			if n := len(p.Response().GetFile()); n != 0 {
				t.Errorf("%d files were written", n)
			}
		})
	}
}
