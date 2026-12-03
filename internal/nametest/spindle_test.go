package nametest_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest"
)

// A Spindle is found by an enum of each kind: `grade`, declared at the top of
// its file, and `slot`, declared inside Spindle, each unique; and by `place`,
// a unique index with one of each in it. ent holds an enum as an `int32`, and
// a Pick handed it the proto's type, which did not compile.
func TestASpindleIsFoundByItsEnums(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	a, err := s.Spindle().Add(ctx, nametest.SpindleAddRequest_builder{
		Grade: nametest.Grade_GRADE_A,
		Slot:  nametest.Spindle_KIND_LEFT,
		Rack:  "r1",
		Tier:  nametest.Grade_GRADE_B,
		Side:  nametest.Spindle_KIND_RIGHT,
	}.Build())
	x.NoError(err)
	b, err := s.Spindle().Add(ctx, nametest.SpindleAddRequest_builder{
		Grade: nametest.Grade_GRADE_B,
		Slot:  nametest.Spindle_KIND_RIGHT,
		Rack:  "r1",
		Tier:  nametest.Grade_GRADE_A,
		Side:  nametest.Spindle_KIND_RIGHT,
	}.Build())
	x.NoError(err)

	for name, c := range map[string]struct {
		req  *nametest.SpindleGetRequest
		want []byte
	}{
		"grade": {nametest.SpindleGetByGrade(nametest.Grade_GRADE_A), a.GetId()},
		"slot":  {nametest.SpindleGetBySlot(nametest.Spindle_KIND_RIGHT), b.GetId()},
		"place": {nametest.SpindleGetByPlace("r1", nametest.Grade_GRADE_B, nametest.Spindle_KIND_RIGHT), a.GetId()},
	} {
		got, err := s.Spindle().Get(ctx, c.req)
		x.NoError(err, name)
		x.Equal(c.want, got.GetId(), name)
	}

	got, err := s.Spindle().Get(ctx, nametest.SpindleGetByPlace("r1", nametest.Grade_GRADE_B, nametest.Spindle_KIND_LEFT))
	x.Equal(codes.NotFound, status.Code(err), "%v", got)

	// Each is a unique column: a third spindle of grade A is refused.
	_, err = s.Spindle().Add(ctx, nametest.SpindleAddRequest_builder{
		Grade: nametest.Grade_GRADE_A,
		Rack:  "r2",
	}.Build())
	x.Equal(codes.AlreadyExists, status.Code(err), "%v", err)

	// And a Patch names a row by an enum, and writes one.
	got, err = s.Spindle().Patch(ctx, nametest.SpindlePatchRequest_builder{
		Ref:  nametest.SpindleBySlot(nametest.Spindle_KIND_LEFT),
		Side: ptr(nametest.Spindle_KIND_LEFT),
	}.Build())
	x.NoError(err)
	x.Equal(a.GetId(), got.GetId())
	x.Equal(nametest.Spindle_KIND_LEFT, got.GetSide())
}

// A Gauge is keyed by an enum. A Spindle points at one, and the key crosses
// between the proto's type and ent's `int32` every way it is carried: named
// by a reference in an Add and a Patch, read back as the edge's reference
// when the Gauge was not loaded, and as the row a Patch of the Gauge itself
// answers with.
func TestAGaugeIsKeyedByAnEnum(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	_, err := s.Gauge().Add(ctx, nametest.GaugeAddRequest_builder{Id: nametest.Grade_GRADE_A, Name: "a"}.Build())
	x.NoError(err)
	_, err = s.Gauge().Add(ctx, nametest.GaugeAddRequest_builder{Id: nametest.Grade_GRADE_B, Name: "b"}.Build())
	x.NoError(err)

	g, err := s.Gauge().Get(ctx, nametest.GaugeGetById(nametest.Grade_GRADE_B))
	x.NoError(err)
	x.Equal("b", g.GetName())

	g, err = s.Gauge().Patch(ctx, nametest.GaugePatchRequest_builder{
		Ref:  nametest.GaugeById(nametest.Grade_GRADE_B),
		Name: ptr("bee"),
	}.Build())
	x.NoError(err)
	x.Equal(nametest.Grade_GRADE_B, g.GetId())
	x.Equal("bee", g.GetName())

	v, err := s.Spindle().Add(ctx, nametest.SpindleAddRequest_builder{
		Grade: nametest.Grade_GRADE_A,
		Gauge: nametest.GaugeById(nametest.Grade_GRADE_A),
	}.Build())
	x.NoError(err)
	x.Equal(nametest.Grade_GRADE_A, v.GetGauge().GetId())

	got, err := s.Spindle().Get(ctx, v.Pick())
	x.NoError(err)
	x.Equal(nametest.Grade_GRADE_A, got.GetGauge().GetId())

	got, err = s.Spindle().Patch(ctx, nametest.SpindlePatchRequest_builder{
		Ref:   v.Ref(),
		Gauge: nametest.GaugeById(nametest.Grade_GRADE_B),
	}.Build())
	x.NoError(err)
	x.Equal(nametest.Grade_GRADE_B, got.GetGauge().GetId())
}
