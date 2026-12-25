package nametest_test

import (
	"testing"

	"github.com/lesomnus/protobuf-patch/patch"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest"
)

// A User_Group has an underscore in its name, which ent keeps in the type and
// drops from the builders. Every verb is written for it: `ent.User_GroupCreate`
// and `ent.User_GroupQuery`, which are not there, were what they were written
// with, and the package did not compile.
func TestAUserGroupHasEveryVerb(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	root, err := s.User_Group().Add(ctx, nametest.User_GroupAddRequest_builder{Slug: "root"}.Build())
	x.NoError(err)

	many, err := s.User_Group().AddMany(ctx, nametest.User_GroupAddManyRequest_builder{Items: []*nametest.User_GroupAddRequest{
		nametest.User_GroupAddRequest_builder{Slug: "a", Parent: root.Ref()}.Build(),
		nametest.User_GroupAddRequest_builder{Slug: "b", Parent: nametest.User_GroupBySlug("root")}.Build(),
	}}.Build())
	x.NoError(err)
	x.Len(many.GetItems(), 2)

	// The parent is loaded through the query of its own kind.
	got, err := s.User_Group().Get(ctx, nametest.User_GroupGetBySlug("b").WithSelect(func(m *nametest.User_GroupSelect) {
		m.SetAll(true)
		m.SetParent(nametest.User_GroupSelect_builder{All: ptr(true)}.Build())
	}))
	x.NoError(err)
	x.Equal(many.GetItems()[1].GetId(), got.GetId())
	x.Equal("root", got.GetParent().GetSlug())

	got, err = s.User_Group().Patch(ctx, nametest.User_GroupPatchRequest_builder{
		Ref:         nametest.User_GroupBySlug("b"),
		Name:        ptr("bee"),
		DateUpdated: got.GetDateUpdated(),
	}.Build())
	x.NoError(err)
	x.Equal("bee", got.GetName())

	doc, err := patch.New("nametest.User_Group", patch.Target(patch.Name("name")).Assign(patch.Str("bea")))
	x.NoError(err)
	got, err = s.User_Group().Apply(ctx, nametest.User_GroupApplyRequest_builder{Ref: got.Ref(), Patch: doc}.Build())
	x.NoError(err)
	x.Equal("bea", got.GetName())

	_, err = s.User_Group().Erase(ctx, nametest.User_GroupBySlug("b"))
	x.NoError(err)
	_, err = s.User_Group().Get(ctx, nametest.User_GroupGetBySlug("b"))
	x.Equal(codes.NotFound, status.Code(err), "%v", err)
}

// A Group_Seat_2 is found by its place in a User_Group, itself found by its
// slug: a Pick of one goes through the other's package.
func TestAGroupSeatIsFoundThroughItsGroup(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	g, err := s.User_Group().Add(ctx, nametest.User_GroupAddRequest_builder{Slug: "crew"}.Build())
	x.NoError(err)
	v, err := s.Group_Seat_2().Add(ctx, nametest.Group_Seat_2AddRequest_builder{Group: g.Ref(), Ordinal: 7}.Build())
	x.NoError(err)

	place := nametest.Group_Seat_2ByPlace(nametest.User_GroupBySlug("crew"), 7)
	got, err := s.Group_Seat_2().Get(ctx, place.Pick())
	x.NoError(err)
	x.Equal(v.GetId(), got.GetId())
	x.Equal(g.GetId(), got.GetGroup().GetId())

	_, err = s.Group_Seat_2().Erase(ctx, place)
	x.NoError(err)
	_, err = s.Group_Seat_2().Get(ctx, place.Pick())
	x.Equal(codes.NotFound, status.Code(err), "%v", err)
}
