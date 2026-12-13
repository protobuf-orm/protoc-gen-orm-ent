package bare_test

import (
	"context"
	"errors"
	"testing"

	"github.com/lesomnus/protobuf-patch/patch"
	"github.com/lesomnus/z"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	pb "github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/ent/predicate"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/ent/tenant"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/server/bare"
	"github.com/protobuf-orm/protoc-gen-orm-ent/runtime/entuuid"
)

// A name is resolved within the server's scope -- the row, and every row the
// name goes through -- by a write and by a Get and an Erase alike. These tests hide a Tenant and say nothing
// of Users and Seats, so a User or a Seat whose name goes through the hidden
// Tenant is in scope itself and only its name's step is not.

// tenantScope hides one Tenant, or fails, and says nothing of anything else.
type tenantScope struct {
	bare.Unscoped

	hidden *[]byte
	fail   error
}

func (s tenantScope) TenantScope(context.Context) (predicate.Tenant, error) {
	if s.fail != nil {
		return nil, s.fail
	}
	if s.hidden == nil || *s.hidden == nil {
		return nil, nil
	}
	id, err := entuuid.FromBytes(*s.hidden)
	if err != nil {
		return nil, err
	}
	return tenant.IdNEQ(id), nil
}

// through is what a test of a write by name through a hidden Tenant has:
// a client behind the scope, a server that sees everything, and the rows.
type through struct {
	c      *Client
	all    pb.Server
	seen   *pb.Tenant
	hidden *pb.Tenant
	// A User in each, both called `x`.
	inSeen, inHidden *pb.User
	// A Seat whose deputy is the User in the hidden Tenant.
	seat *pb.Seat
}

// W is T for a test of a write by name through a hidden Tenant.
func W(run func(ctx context.Context, x *require.Assertions, w *through)) func(t *testing.T) {
	return func(t *testing.T) {
		var hidden []byte
		s := NewServerWith(t, bare.WithScope(tenantScope{hidden: &hidden}))
		defer s.Close()
		c := NewClient(t, s)
		defer c.Close()
		all, err := bare.NewServer(s.Db)
		require.NoError(t, err)

		ctx, x := t.Context(), require.New(t)
		w := &through{c: c, all: all}
		w.seen, err = all.Tenant().Add(ctx, pb.TenantAddRequest_builder{}.Build())
		x.NoError(err)
		w.hidden, err = all.Tenant().Add(ctx, pb.TenantAddRequest_builder{}.Build())
		x.NoError(err)
		w.inSeen, err = all.User().Add(ctx, pb.UserAddRequest_builder{Tenant: w.seen.Ref(), Alias: z.Ptr("x")}.Build())
		x.NoError(err)
		w.inHidden, err = all.User().Add(ctx, pb.UserAddRequest_builder{Tenant: w.hidden.Ref(), Alias: z.Ptr("x")}.Build())
		x.NoError(err)
		w.seat, err = all.Seat().Add(ctx, pb.SeatAddRequest_builder{
			Holder: w.inHidden.Ref(), Org: w.hidden.Ref(), Deputy: w.inHidden.Ref(),
		}.Build())
		x.NoError(err)
		hidden = w.hidden.GetId()

		run(ctx, x, w)
	}
}

func userBy(t *pb.Tenant, alias string) *pb.UserRef {
	ref := &pb.UserRef{}
	ref.SetAlias(pb.UserRefByAlias_builder{Alias: z.Ptr(alias), Tenant: t.Ref()}.Build())
	return ref
}

func seatBy(deputy *pb.UserRef) *pb.SeatRef {
	ref := &pb.SeatRef{}
	ref.SetDeputy(pb.SeatRefByDeputy_builder{Deputy: deputy}.Build())
	return ref
}

// answer is the whole of what a caller is told of a failed call.
func answer(x *require.Assertions, err error) []byte {
	x.Error(err)
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(status.Convert(err).Proto())
	x.NoError(err)
	return b
}

func TestAWriteByANameResolvesItWithinTheScope(t *testing.T) {
	patchUser := func(ctx context.Context, c *Client, ref *pb.UserRef) error {
		_, err := c.User().Patch(ctx, pb.UserPatchRequest_builder{Ref: ref, Name: z.Ptr("written"), DateUpdatedForce: z.Ptr(true)}.Build())
		return err
	}
	applyUser := func(ctx context.Context, c *Client, ref *pb.UserRef) error {
		doc, err := patch.New("apptest.User", patch.Target(patch.Name("name")).Assign(patch.Str("written")))
		if err != nil {
			return err
		}
		_, err = c.User().Apply(ctx, pb.UserApplyRequest_builder{Ref: ref, Patch: doc}.Build())
		return err
	}

	for name, write := range map[string]func(context.Context, *Client, *pb.UserRef) error{
		"a Patch": patchUser, "an Apply": applyUser,
	} {
		t.Run(name+" by a name through a row out of scope is a name of no row", W(func(ctx context.Context, x *require.Assertions, w *through) {
			nobody := answer(x, write(ctx, w.c, userBy(w.seen, "nobody")))

			err := write(ctx, w.c, userBy(w.hidden, "x"))
			x.Equal(codes.NotFound, status.Code(err))
			x.Equal(nobody, answer(x, err), "the same bytes as a name nobody has")

			u, err := w.all.User().Get(ctx, pb.UserGetRequest_builder{Ref: w.inHidden.Ref()}.Build())
			x.NoError(err)
			x.Empty(u.GetName(), "the row behind the step is not written")
		}))

		t.Run(name+" by a name in scope writes the row", W(func(ctx context.Context, x *require.Assertions, w *through) {
			x.NoError(write(ctx, w.c, userBy(w.seen, "x")))

			u, err := w.all.User().Get(ctx, pb.UserGetRequest_builder{Ref: w.inSeen.Ref()}.Build())
			x.NoError(err)
			x.Equal("written", u.GetName())
			u, err = w.all.User().Get(ctx, pb.UserGetRequest_builder{Ref: w.inHidden.Ref()}.Build())
			x.NoError(err)
			x.Empty(u.GetName(), "and only that row")
		}))

		// A key names no row it goes through: the row is the scope's to
		// narrow, and Users are not narrowed here.
		t.Run(name+" by a key asks nothing of a step", W(func(ctx context.Context, x *require.Assertions, w *through) {
			x.NoError(write(ctx, w.c, w.inHidden.Ref()))
		}))
	}

	// Two steps: a Seat named by its deputy, a User named through its Tenant.
	t.Run("a name of two steps through a row out of scope is a name of no row", W(func(ctx context.Context, x *require.Assertions, w *through) {
		clear := func(ref *pb.SeatRef) error {
			_, err := w.c.Seat().Patch(ctx, pb.SeatPatchRequest_builder{Ref: ref, DeputyNull: z.Ptr(true)}.Build())
			return err
		}
		nobody := answer(x, clear(seatBy(userBy(w.seen, "nobody"))))

		err := clear(seatBy(userBy(w.hidden, "x")))
		x.Equal(codes.NotFound, status.Code(err))
		x.Equal(nobody, answer(x, err), "the same bytes as a name nobody has")

		v, err := w.all.Seat().Get(ctx, pb.SeatGetRequest_builder{Ref: w.seat.Ref()}.Build())
		x.NoError(err)
		x.True(v.HasDeputy(), "the row is not written")

		// And by the step's key, which is the one step left to narrow.
		err = clear(seatBy(w.inHidden.Ref()))
		x.NoError(err, "a User by key is a step the scope says nothing of")
	}))

	// What is not a reference is refused as Pick refuses it, before the scope
	// is asked.
	t.Run("a step that names nothing is refused in the reference's words", W(func(ctx context.Context, x *require.Assertions, w *through) {
		err := patchUser(ctx, w.c, userBy(&pb.Tenant{}, "x"))
		x.Equal(codes.InvalidArgument, status.Code(err))
	}))

	// The row itself out of scope, behind a recorder that reads a write's
	// row before it is written: the name is resolved within the scope before
	// anything reads the row, so the answer is a name of no row's whoever
	// reads first.
	t.Run("a name of a row out of scope is a name of no row, whatever reads the row first", func(t *testing.T) {
		for name, write := range map[string]func(context.Context, *Client, *pb.UserRef) error{
			"a Patch": patchUser, "an Apply": applyUser,
		} {
			t.Run(name, func(t *testing.T) {
				x := require.New(t)
				s := NewServerWith(t,
					bare.WithScope(userScope{p: notHidden}),
					bare.WithRecorder(&recorder{Images: bare.SnapshotOptions{Previous: true}}),
				)
				defer s.Close()
				c := NewClient(t, s)
				defer c.Close()
				ctx := t.Context()
				_, v := sow(ctx, x, c)

				nobody := answer(x, write(ctx, c, userBy(v.GetTenant(), "nobody")))
				err := write(ctx, c, userBy(v.GetTenant(), hidden))
				x.Equal(codes.NotFound, status.Code(err))
				x.Equal(nobody, answer(x, err), "the same bytes as a name nobody has")
			})
		}
	})

	// One rule for a name on every verb that matches a row by its reference:
	// a Get and an Erase resolve it within the scope as a write does.
	t.Run("a Get and an Erase by a name through a row out of scope are of a name of no row", W(func(ctx context.Context, x *require.Assertions, w *through) {
		get := func(ref *pb.UserRef) error {
			_, err := w.c.User().Get(ctx, pb.UserGetRequest_builder{Ref: ref}.Build())
			return err
		}
		nobody := answer(x, get(userBy(w.seen, "nobody")))
		err := get(userBy(w.hidden, "x"))
		x.Equal(codes.NotFound, status.Code(err))
		x.Equal(nobody, answer(x, err), "the same bytes as a name nobody has")

		getSeat := func(ref *pb.SeatRef) error {
			_, err := w.c.Seat().Get(ctx, pb.SeatGetRequest_builder{Ref: ref}.Build())
			return err
		}
		nobody = answer(x, getSeat(seatBy(userBy(w.seen, "nobody"))))
		err = getSeat(seatBy(userBy(w.hidden, "x")))
		x.Equal(nobody, answer(x, err), "two steps, the same bytes as a name nobody has")

		res, err := w.c.Seat().Erase(ctx, seatBy(userBy(w.hidden, "x")))
		x.NoError(err)
		x.False(res.GetErased(), "erased nothing, as for a name nobody has")
		_, err = w.all.Seat().Get(ctx, pb.SeatGetRequest_builder{Ref: w.seat.Ref()}.Build())
		x.NoError(err, "the row is still there")
	}))

	// A value of the name's own beside a step that is not one of its type is
	// refused in Pick's words, by PickWithin itself as by Pick: it is never
	// left out of the predicate, which would match more than the name says.
	t.Run("a malformed value beside a step is refused, not left out", func(t *testing.T) {
		x := require.New(t)
		tn := pb.TenantRef_builder{Id: make([]byte, 16)}.Build()
		ref := &pb.PassRef{}
		ref.SetIssued(pb.PassRefByIssued_builder{Serial: []byte("no uuid"), Tenant: tn}.Build())

		_, want := bare.PassPick(ref)
		x.Equal(codes.InvalidArgument, status.Code(want))
		_, err := bare.PassPickWithin(t.Context(), tenantScope{}, ref)
		x.Equal(status.Convert(want).Proto().String(), status.Convert(err).Proto().String())
	})

	t.Run("a scope that fails is the write's answer for a name, and not asked for a key", func(t *testing.T) {
		x := require.New(t)
		failed := errors.New("the scope could not say")
		s := NewServerWith(t, bare.WithScope(tenantScope{fail: failed}))
		defer s.Close()
		ctx := t.Context()
		all, err := bare.NewServer(s.Db)
		x.NoError(err)
		tn, err := all.Tenant().Add(ctx, pb.TenantAddRequest_builder{}.Build())
		x.NoError(err)
		u, err := all.User().Add(ctx, pb.UserAddRequest_builder{Tenant: tn.Ref(), Alias: z.Ptr("x")}.Build())
		x.NoError(err)

		_, err = s.User().Patch(ctx, pb.UserPatchRequest_builder{Ref: userBy(tn, "x"), Name: z.Ptr("w"), DateUpdatedForce: z.Ptr(true)}.Build())
		x.ErrorIs(err, failed)
		_, err = s.User().Patch(ctx, pb.UserPatchRequest_builder{Ref: u.Ref(), Name: z.Ptr("w"), DateUpdatedForce: z.Ptr(true)}.Build())
		x.NoError(err)
	})
}
