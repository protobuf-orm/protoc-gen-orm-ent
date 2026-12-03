package nametest_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest"
)

// A Dial is keyed by an integer named `serial`, and a Notch by an enum named
// `grade`. ent calls each key `id`, and the columns keep the schema's names.
// A Dial names a Notch in an Add and a Patch, reads it back as the edge's
// reference, and loses it when the Notch is erased.
func TestAKeyOfEachTypeNamedOtherwise(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s, drv := newServerOn(t)

	for _, q := range []string{`SELECT serial, name, notch_id FROM dial`, `SELECT grade, name FROM notch`} {
		rows, err := drv.DB().QueryContext(ctx, q)
		x.NoError(err, q)
		rows.Close()
	}

	_, err := s.Notch().Add(ctx, nametest.NotchAddRequest_builder{Grade: nametest.Rank_RANK_A, Name: "a"}.Build())
	x.NoError(err)
	_, err = s.Notch().Add(ctx, nametest.NotchAddRequest_builder{Grade: nametest.Rank_RANK_B, Name: "b"}.Build())
	x.NoError(err)

	n, err := s.Notch().Patch(ctx, nametest.NotchPatchRequest_builder{
		Ref:  nametest.NotchByGrade(nametest.Rank_RANK_B),
		Name: ptr("bee"),
	}.Build())
	x.NoError(err)
	x.Equal(nametest.Rank_RANK_B, n.GetGrade())
	x.Equal("bee", n.GetName())

	d, err := s.Dial().Add(ctx, nametest.DialAddRequest_builder{
		Serial: 7,
		Name:   "seven",
		Notch:  nametest.NotchByGrade(nametest.Rank_RANK_A),
	}.Build())
	x.NoError(err)
	x.EqualValues(7, d.GetSerial())
	x.Equal(nametest.Rank_RANK_A, d.GetNotch().GetGrade())

	_, err = s.Dial().Add(ctx, nametest.DialAddRequest_builder{Serial: 7}.Build())
	x.Equal(codes.AlreadyExists, status.Code(err), "%v", err)

	got, err := s.Dial().Get(ctx, nametest.DialGetBySerial(7))
	x.NoError(err)
	x.Equal("seven", got.GetName())
	x.Equal(nametest.Rank_RANK_A, got.GetNotch().GetGrade())

	got, err = s.Dial().Patch(ctx, nametest.DialPatchRequest_builder{
		Ref:   nametest.DialBySerial(7),
		Notch: nametest.NotchByGrade(nametest.Rank_RANK_B),
	}.Build())
	x.NoError(err)
	x.Equal(nametest.Rank_RANK_B, got.GetNotch().GetGrade())

	r, err := s.Notch().Erase(ctx, nametest.NotchByGrade(nametest.Rank_RANK_B))
	x.NoError(err)
	x.True(r.GetErased())

	got, err = s.Dial().Get(ctx, nametest.DialGetBySerial(7))
	x.NoError(err)
	x.False(got.HasNotch())

	e, err := s.Dial().Erase(ctx, nametest.DialBySerial(7))
	x.NoError(err)
	x.True(e.GetErased())
	_, err = s.Dial().Get(ctx, nametest.DialGetBySerial(7))
	x.Equal(codes.NotFound, status.Code(err))
}
