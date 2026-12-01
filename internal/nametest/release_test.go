package nametest_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest"
)

// A Release is unique by (product, development, ordinal), and a reference by
// that index finds the row whose `development` is false as well as the one
// whose is true -- a bool in an index is a field like another, false
// included.
func TestAReleaseIsFoundByAnIndexWithABool(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	stable, err := s.Release().Add(ctx, nametest.ReleaseAddRequest_builder{
		Product: "loft", Development: false, Ordinal: 7,
	}.Build())
	x.NoError(err)
	dev, err := s.Release().Add(ctx, nametest.ReleaseAddRequest_builder{
		Product: "loft", Development: true, Ordinal: 7,
	}.Build())
	x.NoError(err)
	x.NotEqual(stable.GetId(), dev.GetId())

	by := func(development bool) *nametest.ReleaseRef {
		return nametest.ReleaseRef_builder{
			Version: nametest.ReleaseRefByVersion_builder{
				Product:     ptr("loft"),
				Development: ptr(development),
				Ordinal:     ptr(int32(7)),
			}.Build(),
		}.Build()
	}

	got, err := s.Release().Get(ctx, nametest.ReleaseGetRequest_builder{Ref: by(false)}.Build())
	x.NoError(err)
	x.Equal(stable.GetId(), got.GetId())
	x.False(got.GetDevelopment())

	got, err = s.Release().Get(ctx, nametest.ReleaseGetRequest_builder{Ref: by(true)}.Build())
	x.NoError(err)
	x.Equal(dev.GetId(), got.GetId())
	x.True(got.GetDevelopment())

	// And the helpers protoc-gen-orm-go writes for the index say the same.
	got, err = s.Release().Get(ctx, nametest.ReleaseGetByVersion("loft", false, 7))
	x.NoError(err)
	x.Equal(stable.GetId(), got.GetId())
	x.True(nametest.ReleaseByVersion("loft", true, 7).Picks(dev))
	x.False(nametest.ReleaseByVersion("loft", true, 7).Picks(stable))
}
