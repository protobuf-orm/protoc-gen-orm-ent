// This is a module of its own for the reason internal/apptest is: it owns the
// ent dependency, which the generator's own module does not drag in.
//
// Nothing generated for it is committed. It is generated, built and tested in
// CI, and that is the whole of what it is for: see generate.go.
module github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest

go 1.27.0

require (
	github.com/lesomnus/protobuf-patch v0.0.0-20260803175157-e1b7a0c2804f
	github.com/lib/pq v1.12.3
	github.com/mattn/go-sqlite3 v1.14.32
	github.com/protobuf-orm/ent v0.0.0-20261202134933-244a34167346
	github.com/protobuf-orm/protobuf-orm v0.0.0-20261202191731-2dc3819c8430
	github.com/protobuf-orm/protoc-gen-orm-ent/runtime v0.0.0-20260902051406-e51c5bac76bc
	github.com/stretchr/testify v1.11.1
	google.golang.org/genproto/googleapis/rpc v0.0.0-20251111163417-95abcf5c77ba
	google.golang.org/grpc v1.77.0
	google.golang.org/protobuf v1.36.11
)

require (
	ariga.io/atlas v1.3.0 // indirect
	github.com/agext/levenshtein v1.2.3 // indirect
	github.com/apparentlymart/go-textseg/v15 v15.0.0 // indirect
	github.com/apparentlymart/go-textseg/v17 v17.0.1 // indirect
	github.com/bmatcuk/doublestar v1.3.4 // indirect
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/go-openapi/inflect v1.0.0 // indirect
	github.com/google/go-cmp v0.7.0 // indirect
	github.com/hashicorp/hcl/v2 v2.24.0 // indirect
	github.com/lesomnus/xli v0.0.0-20260717171524-bf8cac633057 // indirect
	github.com/mitchellh/go-wordwrap v1.0.1 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	github.com/rogpeppe/go-internal v1.16.0 // indirect
	github.com/zclconf/go-cty v1.19.0 // indirect
	github.com/zclconf/go-cty-yaml v1.2.0 // indirect
	golang.org/x/exp v0.0.0-20241217172543-b2144cdd0a67 // indirect
	golang.org/x/mod v0.41.0 // indirect
	golang.org/x/net v0.59.0 // indirect
	golang.org/x/sync v0.23.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/text v0.42.0 // indirect
	golang.org/x/tools v0.51.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

// The runtime module lives in this repository, and these tests are about what
// the generator emits against it. Pinned to a published version they would test
// the working tree's generated code against somebody else's runtime, and would
// have nothing to say until the runtime was published; this way a change to
// either is exercised by the same `go test`.
replace github.com/protobuf-orm/protoc-gen-orm-ent/runtime => ../../runtime

tool github.com/protobuf-orm/ent/cmd/ent
