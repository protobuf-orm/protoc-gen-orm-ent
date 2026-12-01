package nametest_test

import (
	"context"
	"testing"

	"github.com/lesomnus/protobuf-patch/patch"
	"github.com/stretchr/testify/require"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest/server/bare"
)

// An Artifact's `build` is `GetBuild_`, `SetBuild_` and `Build_` to
// protoc-gen-go, and its `label` and `get_label` are accessors that meet each
// other's names. What is written for it calls what protoc-gen-go wrote, and
// these say so by running it.

func addArtifact(ctx context.Context, x *require.Assertions, s bare.Server) (*nametest.Artifact, *nametest.Request) {
	req, err := s.Request().Add(ctx, nametest.RequestAddRequest_builder{
		Name: ptr("asked"),
	}.Build())
	x.NoError(err)

	v, err := s.Artifact().Add(ctx, nametest.ArtifactAddRequest_builder{
		Build_:   "b1",
		Label:    ptr("the label"),
		GetLabel: ptr("the label's getter"),
		Request:  req.Ref(),
	}.Build())
	x.NoError(err)

	return v, req
}

func byBuild(build string) *nametest.ArtifactRef {
	return nametest.ArtifactRef_builder{
		Build_: nametest.ArtifactRefByBuild_builder{Build_: ptr(build)}.Build(),
	}.Build()
}

func getArtifact(ctx context.Context, x *require.Assertions, s bare.Server, ref *nametest.ArtifactRef) *nametest.Artifact {
	v, err := s.Artifact().Get(ctx, nametest.ArtifactGetRequest_builder{
		Ref:    ref,
		Select: nametest.ArtifactSelect_builder{All: ptr(true)}.Build(),
	}.Build())
	x.NoError(err)

	return v
}

func TestAnArtifactIsAddedWithEveryFieldAndReadBack(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	v, req := addArtifact(ctx, x, s)
	x.Equal("b1", v.GetBuild_())
	x.Equal("the label", v.GetLabel())
	x.Equal("the label's getter", v.GetGetLabel())

	got := getArtifact(ctx, x, s, v.Ref())
	x.Equal(v.GetId(), got.GetId())
	x.Equal("b1", got.GetBuild_())
	x.Equal("the label", got.GetLabel())
	x.Equal("the label's getter", got.GetGetLabel())
	x.Equal(req.GetId(), got.GetRequest().GetId())
}

func TestAnArtifactIsFoundByItsBuild(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	v, _ := addArtifact(ctx, x, s)

	got := getArtifact(ctx, x, s, byBuild("b1"))
	x.Equal(v.GetId(), got.GetId())

	_, err := s.Artifact().Get(ctx, nametest.ArtifactGetRequest_builder{Ref: byBuild("b2")}.Build())
	x.Error(err)
}

func TestAPatchChangesBuildAndGetLabel(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	v, _ := addArtifact(ctx, x, s)

	got, err := s.Artifact().Patch(ctx, nametest.ArtifactPatchRequest_builder{
		Ref:      byBuild("b1"),
		Build_:   ptr("b2"),
		GetLabel: ptr("patched"),
	}.Build())
	x.NoError(err)
	x.Equal("b2", got.GetBuild_())
	x.Equal("patched", got.GetGetLabel())
	x.Equal("the label", got.GetLabel())

	got = getArtifact(ctx, x, s, byBuild("b2"))
	x.Equal(v.GetId(), got.GetId())
	x.Equal("patched", got.GetGetLabel())
}

func TestAnApplyChangesBuildAndGetLabel(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	v, _ := addArtifact(ctx, x, s)

	doc, err := patch.New("nametest.Artifact",
		patch.Target(patch.Name("build")).Assign(patch.Str("b3")),
		patch.Target(patch.Name("get_label")).Assign(patch.Str("applied")),
	)
	x.NoError(err)

	got, err := s.Artifact().Apply(ctx, nametest.ArtifactApplyRequest_builder{
		Ref:   v.Ref(),
		Patch: doc,
	}.Build())
	x.NoError(err)
	x.Equal("b3", got.GetBuild_())
	x.Equal("applied", got.GetGetLabel())

	got = getArtifact(ctx, x, s, byBuild("b3"))
	x.Equal(v.GetId(), got.GetId())
	x.Equal("applied", got.GetGetLabel())
	x.Equal("the label", got.GetLabel())
}

func TestASelectNamesBuildAndGetLabel(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s := newServer(t)

	v, _ := addArtifact(ctx, x, s)

	got, err := s.Artifact().Get(ctx, nametest.ArtifactGetRequest_builder{
		Ref: v.Ref(),
		Select: nametest.ArtifactSelect_builder{
			Build_:   ptr(true),
			GetLabel: ptr(true),
		}.Build(),
	}.Build())
	x.NoError(err)
	x.Equal("b1", got.GetBuild_())
	x.Equal("the label's getter", got.GetGetLabel())
	x.Empty(got.GetLabel())
}
