package bare_test

import (
	"context"
	"testing"

	"github.com/lesomnus/z"
	entsql "github.com/protobuf-orm/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"uuid"

	pb "github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/ent"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/server/bare"
)

// A key is named as the schema names it: Badge's is `bytes ident`, a UUID, and
// Locker's `string code`. ent calls the key of every entity `id`, and this
// generator wrote it by the schema's name, so ent added an integer key of its
// own beside it and a server did not build:
//
//	cannot use k (variable of array type uuid.UUID) as int value in argument to IdEQ
//
// The column keeps the schema's name; ent's `id` is the key; the proto's
// `ident` is what a reference, a getter and an answer say. On SQLite, and on
// PostgreSQL when [Postgres] names one.
func TestAKeyNamedOtherwise(t *testing.T) {
	stores(t, func(t *testing.T, db *ent.Client) {
		s, err := bare.NewServer(db)
		require.NoError(t, err)
		keyNamedOtherwise(t, db, s)
	})
}

func keyNamedOtherwise(t *testing.T, db *ent.Client, s pb.Server) {
	drv := db.Driver().(*entsql.Driver)
	x := require.New(t)
	ctx := t.Context()

	// Every key is made here, so that a database that outlives the run holds
	// nothing a second run meets.
	ident := uuid.New()
	other := uuid.New()
	code := "locker-" + uuid.New().String()
	code2 := "locker-" + uuid.New().String()
	t.Cleanup(func() {
		ctx := context.Background()
		drv.DB().ExecContext(ctx, `DELETE FROM holder WHERE locker_id = $1 OR locker_id = $2`, code, code2)
		drv.DB().ExecContext(ctx, `DELETE FROM badge WHERE label = $1 OR label = $2`, ident.String(), other.String())
		drv.DB().ExecContext(ctx, `DELETE FROM locker WHERE code = $1 OR code = $2`, code, code2)
	})

	t.Run("the column is the schema's name, and there is no other key", func(t *testing.T) {
		x := require.New(t)
		for _, q := range []string{`SELECT ident, label FROM badge`, `SELECT code, label FROM locker`} {
			rows, err := drv.DB().QueryContext(ctx, q)
			x.NoError(err, q)
			rows.Close()
		}
		for _, q := range []string{`SELECT id FROM badge`, `SELECT id FROM locker`} {
			rows, err := drv.DB().QueryContext(ctx, q)
			if err == nil {
				rows.Close()
			}
			x.Error(err, "%s: ent kept a key of its own", q)
		}
	})

	var badge, badge2 *pb.Badge
	var locker, locker2 *pb.Locker
	t.Run("Add", func(t *testing.T) {
		x := require.New(t)

		v, err := s.Badge().Add(ctx, pb.BadgeAddRequest_builder{
			Ident: ident[:],
			Label: ident.String(),
		}.Build())
		x.NoError(err)
		x.Equal(ident[:], v.GetIdent())
		badge = v

		// And one the server makes up.
		v, err = s.Badge().Add(ctx, pb.BadgeAddRequest_builder{
			Label: other.String(),
		}.Build())
		x.NoError(err)
		x.Len(v.GetIdent(), 16)
		x.NotEqual(make([]byte, 16), v.GetIdent())
		badge2 = v

		w, err := s.Locker().Add(ctx, pb.LockerAddRequest_builder{Code: code, Label: "first"}.Build())
		x.NoError(err)
		x.Equal(code, w.GetCode())
		locker = w

		w, err = s.Locker().Add(ctx, pb.LockerAddRequest_builder{Code: code2, Label: "second"}.Build())
		x.NoError(err)
		locker2 = w

		_, err = s.Locker().Add(ctx, pb.LockerAddRequest_builder{Code: code, Label: "again"}.Build())
		x.Equal(codes.AlreadyExists, status.Code(err))
	})
	x.NotNil(badge2)
	x.NotNil(locker2)

	t.Run("Get", func(t *testing.T) {
		x := require.New(t)

		v, err := s.Badge().Get(ctx, pb.BadgeGetRequest_builder{Ref: pb.BadgeByIdent(ident[:])}.Build())
		x.NoError(err)
		x.Equal(ident[:], v.GetIdent())
		x.Equal(ident.String(), v.GetLabel())

		// By the unique index the key is in.
		v, err = s.Badge().Get(ctx, pb.BadgeGetRequest_builder{Ref: pb.BadgeByLabelled(ident.String(), ident[:])}.Build())
		x.NoError(err)
		x.Equal(ident[:], v.GetIdent())
		_, err = s.Badge().Get(ctx, pb.BadgeGetRequest_builder{Ref: pb.BadgeByLabelled(other.String(), ident[:])}.Build())
		x.Equal(codes.NotFound, status.Code(err))

		w, err := s.Locker().Get(ctx, pb.LockerGetRequest_builder{Ref: pb.LockerByCode(code)}.Build())
		x.NoError(err)
		x.Equal("first", w.GetLabel())

		_, err = s.Locker().Get(ctx, pb.LockerGetRequest_builder{Ref: pb.LockerByCode("no-" + code)}.Build())
		x.Equal(codes.NotFound, status.Code(err))
	})

	var holder *pb.Holder
	t.Run("an edge names each by its key", func(t *testing.T) {
		x := require.New(t)

		v, err := s.Holder().Add(ctx, pb.HolderAddRequest_builder{
			Badge:  pb.BadgeByIdent(ident[:]),
			Locker: pb.LockerByCode(code),
		}.Build())
		x.NoError(err)
		x.Equal(ident[:], v.GetBadge().GetIdent())
		x.Equal(code, v.GetLocker().GetCode())
		holder = v

		// Unloaded, the reference; loaded, the row.
		v, err = s.Holder().Get(ctx, pb.HolderGetRequest_builder{Ref: holder.Ref()}.Build())
		x.NoError(err)
		x.Equal(ident[:], v.GetBadge().GetIdent())
		x.Empty(v.GetBadge().GetLabel())
		x.Equal(code, v.GetLocker().GetCode())

		v, err = s.Holder().Get(ctx, pb.HolderGetRequest_builder{
			Ref: holder.Ref(),
			Select: pb.HolderSelect_builder{
				Badge:  pb.BadgeSelect_builder{All: z.Ptr(true)}.Build(),
				Locker: pb.LockerSelect_builder{All: z.Ptr(true)}.Build(),
			}.Build(),
		}.Build())
		x.NoError(err)
		x.Equal(ident.String(), v.GetBadge().GetLabel())
		x.Equal("first", v.GetLocker().GetLabel())

		// A key that names no row.
		missing := uuid.New()
		_, err = s.Holder().Add(ctx, pb.HolderAddRequest_builder{Badge: pb.BadgeByIdent(missing[:])}.Build())
		x.Equal(codes.NotFound, status.Code(err))
	})
	x.NotNil(holder)

	t.Run("Patch", func(t *testing.T) {
		x := require.New(t)

		v, err := s.Badge().Patch(ctx, pb.BadgePatchRequest_builder{
			Ref:   pb.BadgeByIdent(ident[:]),
			Label: z.Ptr(ident.String()),
		}.Build())
		x.NoError(err)
		x.Equal(ident[:], v.GetIdent())

		w, err := s.Locker().Patch(ctx, pb.LockerPatchRequest_builder{
			Ref:   pb.LockerByCode(code),
			Label: z.Ptr("patched"),
		}.Build())
		x.NoError(err)
		x.Equal(code, w.GetCode())
		x.Equal("patched", w.GetLabel())

		// Repointing each edge, to the other row of each.
		h, err := s.Holder().Patch(ctx, pb.HolderPatchRequest_builder{
			Ref:    holder.Ref(),
			Badge:  badge2.Ref(),
			Locker: locker2.Ref(),
		}.Build())
		x.NoError(err)
		x.Equal(badge2.GetIdent(), h.GetBadge().GetIdent())
		x.Equal(code2, h.GetLocker().GetCode())

		h, err = s.Holder().Get(ctx, pb.HolderGetRequest_builder{Ref: holder.Ref()}.Build())
		x.NoError(err)
		x.Equal(badge2.GetIdent(), h.GetBadge().GetIdent())
		x.Equal(code2, h.GetLocker().GetCode())

		// And back, by the other name of a Badge.
		h, err = s.Holder().Patch(ctx, pb.HolderPatchRequest_builder{
			Ref:    holder.Ref(),
			Badge:  pb.BadgeByLabelled(ident.String(), ident[:]),
			Locker: pb.LockerByCode(code),
		}.Build())
		x.NoError(err)
		x.Equal(ident[:], h.GetBadge().GetIdent())
		x.Equal(code, h.GetLocker().GetCode())
	})

	t.Run("Erase", func(t *testing.T) {
		x := require.New(t)

		// A nullable edge is cleared when its row goes.
		r, err := s.Badge().Erase(ctx, badge.Ref())
		x.NoError(err)
		x.True(r.GetErased())
		_, err = s.Badge().Get(ctx, pb.BadgeGetRequest_builder{Ref: pb.BadgeByIdent(ident[:])}.Build())
		x.Equal(codes.NotFound, status.Code(err))

		r2, err := s.Locker().Erase(ctx, locker.Ref())
		x.NoError(err)
		x.True(r2.GetErased())
		r2, err = s.Locker().Erase(ctx, pb.LockerByCode(code))
		x.NoError(err)
		x.False(r2.GetErased())

		h, err := s.Holder().Get(ctx, pb.HolderGetRequest_builder{Ref: holder.Ref()}.Build())
		x.NoError(err)
		x.False(h.HasBadge())
		x.False(h.HasLocker())

		r3, err := s.Holder().Erase(ctx, holder.Ref())
		x.NoError(err)
		x.True(r3.GetErased())

		r, err = s.Badge().Erase(ctx, badge2.Ref())
		x.NoError(err)
		x.True(r.GetErased())
		r2, err = s.Locker().Erase(ctx, locker2.Ref())
		x.NoError(err)
		x.True(r2.GetErased())
	})
}
