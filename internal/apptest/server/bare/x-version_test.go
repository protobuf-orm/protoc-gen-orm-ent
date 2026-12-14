package bare_test

import (
	"context"
	"database/sql/driver"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/lesomnus/protobuf-patch/patch"
	"github.com/lesomnus/z"
	"github.com/protobuf-orm/ent/dialect"
	entsql "github.com/protobuf-orm/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/ent"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/ent/book"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/server/bare"
	"github.com/protobuf-orm/protoc-gen-orm-ent/runtime/enttx"
)

// A row's version never goes back. A write stamps the later of its clock and a
// microsecond past the version the row holds, read under the write's own lock
// -- so a clock behind, a clock that has not moved, and a write that read its
// time before another that was executed first all leave a version later than
// the one before it.

// writes are the three writes of a Note that move a version the row holds:
// a Patch, an Apply and an Erase, each checking nothing of the version.
var writes = []struct {
	name  string
	write func(ctx context.Context, s pb.Server, v *pb.Note) error
}{
	{"a Patch", func(ctx context.Context, s pb.Server, v *pb.Note) error {
		_, err := s.Note().Patch(ctx, pb.NotePatchRequest_builder{
			Ref: v.Ref(), Body: z.Ptr(v.GetAlias() + " patched"), DateUpdatedForce: z.Ptr(true),
		}.Build())
		return err
	}},
	{"an Apply", func(ctx context.Context, s pb.Server, v *pb.Note) error {
		doc, err := patch.New("apptest.Note", patch.Target(patch.Name("body")).Assign(patch.Str(v.GetAlias()+" applied")))
		if err != nil {
			return err
		}
		_, err = s.Note().Apply(ctx, pb.NoteApplyRequest_builder{Ref: v.Ref(), Patch: doc}.Build())
		return err
	}},
	{"an Erase", func(ctx context.Context, s pb.Server, v *pb.Note) error {
		_, err := s.Note().Erase(ctx, v.Ref())
		return err
	}},
}

func TestAVersionNeverGoesBack(t *testing.T) {
	for _, w := range writes {
		// A replica whose clock is behind the one that stamped the row.
		t.Run(w.name+" from a clock behind steps past the version", func(t *testing.T) {
			now := at
			C(func() time.Time { return now }, func(ctx context.Context, x *require.Assertions, c *Client) {
				v := note_(ctx, x, c, "behind")
				now = at.Add(-time.Hour)

				x.NoError(w.write(ctx, c.Server, v))

				row, err := c.Server.Db.Note.Get(ctx, mustId(x, v.GetId()))
				x.NoError(err)
				x.True(at.Add(time.Microsecond).Equal(row.DateUpdated), "the version is %s, and it was %s", row.DateUpdated, at)
			})(t)
		})

		// Two writes in one microsecond, which is what a clock that has not
		// moved says. The version is a token a checked write names: one that
		// stayed would let a write that read the row before the other pass.
		t.Run(w.name+" in the microsecond of the last steps past it", C(
			func() time.Time { return at },
			func(ctx context.Context, x *require.Assertions, c *Client) {
				v := note_(ctx, x, c, "still")

				x.NoError(w.write(ctx, c.Server, v))

				row, err := c.Server.Db.Note.Get(ctx, mustId(x, v.GetId()))
				x.NoError(err)
				x.True(at.Add(time.Microsecond).Equal(row.DateUpdated), "the version is %s", row.DateUpdated)
			}))
	}

	// A checked write from a clock behind: the version it names is the one
	// the row holds, so it is taken, and what it stamps is past that.
	t.Run("a checked Patch from a clock behind steps past the version it named", func(t *testing.T) {
		now := at
		C(func() time.Time { return now }, func(ctx context.Context, x *require.Assertions, c *Client) {
			v := note_(ctx, x, c, "checked")
			now = at.Add(-time.Hour)

			u, err := c.Note().Patch(ctx, pb.NotePatchRequest_builder{
				Ref: v.Ref(), Body: z.Ptr("checked"), DateUpdated: v.GetDateUpdated(),
			}.Build())
			x.NoError(err)
			x.True(u.GetDateUpdated().AsTime().After(v.GetDateUpdated().AsTime()), "the version is %s", u.GetDateUpdated().AsTime())

			_, err = c.Note().Patch(ctx, pb.NotePatchRequest_builder{
				Ref: v.Ref(), Body: z.Ptr("stale"), DateUpdated: v.GetDateUpdated(),
			}.Build())
			x.Error(err, "the version it named is not the row's any more")
		})(t)
	})

	// A version SQLite was handed with nanoseconds, before writes were cut to
	// the microsecond: the step is taken from it cut, and is still past it.
	t.Run("a version stored finer than the step is still passed", C(
		func() time.Time { return at },
		func(ctx context.Context, x *require.Assertions, c *Client) {
			v := note_(ctx, x, c, "fine")
			fine := at.Add(1500 * time.Nanosecond)
			x.NoError(c.Server.Db.Note.UpdateOneId(mustId(x, v.GetId())).SetDateUpdated(fine).Exec(ctx))

			_, err := c.Note().Patch(ctx, pb.NotePatchRequest_builder{
				Ref: v.Ref(), Body: z.Ptr("fine"), DateUpdatedForce: z.Ptr(true),
			}.Build())
			x.NoError(err)

			row, err := c.Server.Db.Note.Get(ctx, mustId(x, v.GetId()))
			x.NoError(err)
			x.True(row.DateUpdated.After(fine), "the version is %s, and it was %s", row.DateUpdated, fine)
		}))
}

// TestAVersionNeverGoesBackUnderARace is the race the clock alone lost. A
// write asks its clock and is held there; a second write of the row, with a
// clock an hour later, goes on. When the stamp was the clock alone, read
// before the statement and with no lock, the second committed first and the
// first was executed last, stamping the earlier time: the row ended with a
// version earlier than one it had been answered with.
//
// Now the first asks its clock after it has read, locked, the version it
// steps past. The second waits on that lock, so it is held until the first
// lets it go -- here half a second, after which the test lets the first go on
// -- and then steps past what the first stamped. The row's last version is
// the latest of all, whichever order the two were executed in. A write that
// read the version without the lock would be the race again: the second
// commits while the first is held, and the first steps past a version that
// is no longer the row's.
//
// PostgreSQL only. On SQLite a transaction that has read cannot write over a
// commit it did not see -- it holds the database's lock or it is refused the
// write -- so the race is not one SQLite lets two writers run; the tests above
// hold what is left of it there, a clock behind.
func TestAVersionNeverGoesBackUnderARace(t *testing.T) {
	dsn := os.Getenv(Postgres)
	if dsn == "" {
		t.Skipf("%s is not set; see the const for what it wants", Postgres)
	}

	ctx := context.TODO()
	drv, err := entsql.Open(dialect.Postgres, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { drv.Close() })
	db := ent.NewClient(ent.Driver(drv))
	require.NoError(t, db.Schema.Create(ctx))

	for i, w := range writes {
		t.Run(w.name, func(t *testing.T) {
			x := require.New(t)

			base := time.Now().UTC().Truncate(time.Microsecond)
			first, err := bare.NewServer(db, bare.WithClock(func() time.Time { return base }))
			x.NoError(err)
			v, err := first.Note().Add(ctx, pb.NoteAddRequest_builder{
				Alias: z.Ptr(fmt.Sprintf("race-%d-%d", i, base.UnixNano())),
				Body:  z.Ptr(fmt.Sprintf("race body %d %d", i, base.UnixNano())),
			}.Build())
			x.NoError(err)
			t.Cleanup(func() { db.Note.DeleteOneId(mustId(x, v.GetId())).Exec(ctx) })

			asked, done := make(chan struct{}), make(chan struct{})
			var once sync.Once
			early, err := bare.NewServer(db, bare.WithClock(func() time.Time {
				once.Do(func() {
					close(asked)
					<-done
				})
				return base.Add(time.Minute)
			}))
			x.NoError(err)
			late, err := bare.NewServer(db, bare.WithClock(func() time.Time { return base.Add(time.Hour) }))
			x.NoError(err)

			errs := make(chan error, 1)
			go func() { errs <- w.write(ctx, early, v) }()
			<-asked

			// A Patch, whatever the first write is: it answers the version it
			// stamped. After an Erase it finds no row, which is its answer
			// when the Erase went first.
			type answer struct {
				v   *pb.Note
				err error
			}
			answers := make(chan answer, 1)
			go func() {
				u, err := late.Note().Patch(ctx, pb.NotePatchRequest_builder{
					Ref: v.Ref(), Body: z.Ptr("late"), DateUpdatedForce: z.Ptr(true),
				}.Build())
				answers <- answer{u, err}
			}()

			var a answer
			select {
			case a = <-answers:
				close(done)
				x.NoError(<-errs)
			case <-time.After(500 * time.Millisecond):
				close(done)
				x.NoError(<-errs)
				a = <-answers
			}

			row, err := db.Note.Get(ctx, mustId(x, v.GetId()))
			x.NoError(err)
			x.True(row.DateUpdated.After(base), "the version is %s, and the Add's %s", row.DateUpdated, base)
			if a.err != nil {
				x.Equal(2, i, "only after an Erase is there no row to patch: %v", a.err)
				x.Equal(codes.NotFound, status.Code(a.err))
				return
			}
			was := a.v.GetDateUpdated().AsTime()
			x.False(row.DateUpdated.Before(was), "the version is %s, and a write was answered %s", row.DateUpdated, was)
		})
	}
}

// Two transactions that each write a row referring to a versioned row, and
// then each write the versioned row, both commit, one after the other. Each
// holds `FOR KEY SHARE` on the row from its reference until it ends --
// PostgreSQL takes it for the foreign key -- and the lock the stamp is read
// under is the one the write's UPDATE takes anyway, `FOR NO KEY UPDATE`, which
// that does not conflict with: the first writes, the second waits for it to
// end and then writes.
//
// Under `FOR UPDATE` each waited for the other's reference, and PostgreSQL
// broke the pair with `deadlock detected` (40P01) every time. An app that books
// a thing -- a row referring to it -- and moves the thing's version in the
// same transaction, beside a second booking of the thing, is this.
//
// What they write is `alias`, which no foreign key can name: its unique index
// is partial. A write of a column one can name -- `body`, unique on every row
// -- is given `FOR UPDATE` by PostgreSQL for the UPDATE itself, read or no
// read before it, and two such transactions are PostgreSQL's own deadlock, the
// one the plain UPDATE always had; the stamp neither adds nor removes it.
//
// PostgreSQL only: SQLite has no row locks, and a second writer there waits
// for the database or is refused, whatever either referred to.
func TestTwoTransactionsReferringToAVersionedRowBothWriteIt(t *testing.T) {
	dsn := os.Getenv(Postgres)
	if dsn == "" {
		t.Skipf("%s is not set; see the const for what it wants", Postgres)
	}

	ctx := context.TODO()
	drv, err := entsql.Open(dialect.Postgres, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { drv.Close() })
	db := ent.NewClient(ent.Driver(drv))
	require.NoError(t, db.Schema.Create(ctx))

	s, err := bare.NewServer(db)
	require.NoError(t, err)

	writes := []struct {
		name  string
		write func(ctx context.Context, s pb.Server, v *pb.Note, alias string) error
	}{
		{"a Patch", func(ctx context.Context, s pb.Server, v *pb.Note, alias string) error {
			_, err := s.Note().Patch(ctx, pb.NotePatchRequest_builder{
				Ref: v.Ref(), Alias: z.Ptr(alias), DateUpdatedForce: z.Ptr(true),
			}.Build())
			return err
		}},
		{"an Apply", func(ctx context.Context, s pb.Server, v *pb.Note, alias string) error {
			doc, err := patch.New("apptest.Note", patch.Target(patch.Name("alias")).Assign(patch.Str(alias)))
			if err != nil {
				return err
			}
			_, err = s.Note().Apply(ctx, pb.NoteApplyRequest_builder{Ref: v.Ref(), Patch: doc}.Build())
			return err
		}},
		{"an Erase", func(ctx context.Context, s pb.Server, v *pb.Note, _ string) error {
			_, err := s.Note().Erase(ctx, v.Ref())
			return err
		}},
	}
	for i, w := range writes {
		t.Run(w.name, func(t *testing.T) {
			x := require.New(t)

			tag := fmt.Sprintf("refer-%d-%d", i, time.Now().UnixNano())
			v, err := s.Note().Add(ctx, pb.NoteAddRequest_builder{Alias: z.Ptr(tag), Body: z.Ptr(tag)}.Build())
			x.NoError(err)
			books := []string{tag + "-a", tag + "-b"}
			t.Cleanup(func() {
				for _, b := range books {
					db.Book.DeleteOneId(b).Exec(ctx)
				}
				db.Note.DeleteOneId(mustId(x, v.GetId())).Exec(ctx)
			})

			// Both refer to the row before either writes it.
			ins := make([]pb.Server, len(books))
			txs := make([]driver.Tx, len(books))
			for j, b := range books {
				txd, tx, err := dialect.BeginTx(ctx, drv)
				x.NoError(err)
				defer tx.Rollback()
				in, err := enttx.Rebind(pb.Server(s), txd)
				x.NoError(err)
				_, err = in.Book().Add(ctx, pb.BookAddRequest_builder{Id: b, Pinned: v.Ref()}.Build())
				x.NoError(err)
				ins[j], txs[j] = in, tx
			}

			errs := make(chan error, len(books))
			for j := range books {
				go func() {
					err := w.write(ctx, ins[j], v, books[j])
					if err == nil {
						err = txs[j].Commit()
					}
					errs <- err
				}()
			}
			for range books {
				select {
				case err := <-errs:
					x.NoError(err)
				case <-time.After(30 * time.Second):
					x.FailNow("a write never ended")
				}
			}

			n, err := db.Book.Query().Where(book.IdIn(books...)).Count(ctx)
			x.NoError(err)
			x.Equal(len(books), n, "both transactions committed")
		})
	}
}
