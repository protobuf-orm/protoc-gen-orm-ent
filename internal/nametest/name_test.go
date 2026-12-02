package nametest_test

import (
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/protobuf-orm/ent/dialect/sql"
	"github.com/stretchr/testify/require"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest/ent"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest/server/bare"
)

func newServer(t *testing.T) bare.Server {
	t.Helper()
	s, _ := newServerOn(t)
	return s
}

// newServerOn is [newServer], and the driver of its database, for a test that
// reads the catalogue.
func newServerOn(t *testing.T) (bare.Server, *sql.Driver) {
	t.Helper()
	x := require.New(t)

	driver, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared&_fk=1")
	x.NoError(err)
	driver.DB().SetMaxOpenConns(1)
	t.Cleanup(func() { driver.Close() })

	db := ent.NewClient(ent.Driver(driver))
	x.NoError(db.Schema.Create(t.Context()))

	s, err := bare.NewServer(db)
	x.NoError(err)

	return s, driver
}

// That it builds is most of what this package says. This is the rest: a
// Record, which is a name the store declares, pointing at a Request, which is
// another, is written and read back through both of their packages.
func TestARecordPointsAtARequest(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	req, err := s.Request().Add(ctx, nametest.RequestAddRequest_builder{
		Name: ptr("asked"),
	}.Build())
	x.NoError(err)

	v, err := s.Record().Add(ctx, nametest.RecordAddRequest_builder{
		Name:    ptr("kept"),
		Request: req.Ref(),
	}.Build())
	x.NoError(err)

	got, err := s.Record().Get(ctx, v.Pick().WithSelect(func(m *nametest.RecordSelect) {
		m.SetAll(true)
		m.SetRequest(nametest.RequestSelect_builder{All: ptr(true)}.Build())
	}))
	x.NoError(err)
	x.Equal(v.GetId(), got.GetId())
	x.Equal("kept", got.GetName())
	x.Equal(req.GetId(), got.GetRequest().GetId())
	x.Equal("asked", got.GetRequest().GetName())
}

func ptr[T any](v T) *T { return &v }

// An Err, a local of ent's code, pointing at a Ctx, another, is written and
// read back through ent's packages of both: ent imported each under its own
// name, which the local shadowed.
func TestAnErrPointsAtACtx(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	c, err := s.Ctx().Add(ctx, nametest.CtxAddRequest_builder{Name: ptr("held")}.Build())
	x.NoError(err)

	v, err := s.Err().Add(ctx, nametest.ErrAddRequest_builder{
		Name: ptr("raised"),
		Ctx:  c.Ref(),
	}.Build())
	x.NoError(err)

	got, err := s.Err().Get(ctx, v.Pick().WithSelect(func(m *nametest.ErrSelect) {
		m.SetAll(true)
		m.SetCtx(nametest.CtxSelect_builder{All: ptr(true)}.Build())
	}))
	x.NoError(err)
	x.Equal("raised", got.GetName())
	x.Equal(c.GetId(), got.GetCtx().GetId())
	x.Equal("held", got.GetCtx().GetName())
}
