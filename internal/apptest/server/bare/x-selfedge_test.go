package bare_test

import (
	"database/sql"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/lesomnus/z"
	"github.com/protobuf-orm/ent/dialect"
	entsql "github.com/protobuf-orm/ent/dialect/sql"
	"github.com/protobuf-orm/ent/dialect/sql/schema"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/ent"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/ent/migrate"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/apptest/server/bare"
	"github.com/protobuf-orm/protoc-gen-orm-ent/runtime/entuuid"
)

// A Part names other parts by edges to its own kind with no inverse. Each is
// many-to-one, as the same edge to another entity is: it was ent's one-to-one
// between two rows of one table, whose column is unique and which wrote the
// row it named as well.

// addPart adds a Part numbered `number` with what `set` gives it, and takes it
// away when the test ends: the database may outlive the run.
func addPart(t *testing.T, s bare.Server, db *ent.Client, number string, set func(b *pb.PartAddRequest_builder)) *pb.Part {
	t.Helper()
	req := pb.PartAddRequest_builder{Number: unique(number)}
	if set != nil {
		set(&req)
	}
	v, err := s.Part().Add(t.Context(), req.Build())
	require.NoError(t, err)

	// Each row's edges are cleared and the rows deleted newest first, so no
	// RESTRICT stands in the way: `replaces` cannot be cleared, and names a
	// row added before it.
	id, err := entuuid.FromBytes(v.GetId())
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx := t.Context()
		_ = db.Part.UpdateOneId(id).ClearFollows().ClearWithin().Exec(ctx)
		_ = db.Part.DeleteOneId(id).Exec(ctx)
	})
	return v
}

func getPart(t *testing.T, s bare.Server, v *pb.Part) (*pb.Part, error) {
	return s.Part().Get(t.Context(), v.Pick().WithSelect(func(s *pb.PartSelect) { s.SetAll(true) }))
}

// uniqueColumns answers the columns of `table` that are unique on their own,
// as the database itself says: each unique index of one column.
func uniqueColumns(t *testing.T, db *ent.Client, table string) []string {
	t.Helper()

	var q string
	switch db.Dialect() {
	case dialect.SQLite:
		q = `SELECT ii.name
			FROM pragma_index_list(?) il
			JOIN pragma_index_info(il.name) ii
			WHERE il."unique" = 1
			  AND (SELECT count(*) FROM pragma_index_info(il.name)) = 1`
	case dialect.Postgres:
		q = `SELECT a.attname
			FROM pg_index i
			JOIN pg_class c ON c.oid = i.indrelid
			JOIN pg_namespace n ON n.oid = c.relnamespace
			JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = i.indkey[0]
			WHERE c.relname = $1 AND n.nspname = current_schema()
			  AND i.indisunique AND i.indnatts = 1`
	default:
		t.Fatalf("no query for %s", db.Dialect())
	}

	rows, err := db.Driver().(interface {
		DB() *sql.DB
	}).DB().QueryContext(t.Context(), q, table)
	require.NoError(t, err)
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var column string
		require.NoError(t, rows.Scan(&column))
		out = append(out, column)
	}
	require.NoError(t, rows.Err())
	slices.Sort(out)
	return out
}

// What the schema makes: no key column of a self edge is unique, and each
// foreign key says what its edge said.
func TestSelfEdgeColumns(t *testing.T) {
	stores(t, func(t *testing.T, db *ent.Client) {
		x := require.New(t)
		x.Equal([]string{"id"}, uniqueColumns(t, db, "part"))
		x.Equal(map[string]string{
			"follows_id":  "SET NULL",
			"replaces_id": "SET NULL",
			"within_id":   "RESTRICT",
		}, foreignKeys(t, db, "part"))
	})
}

// Two parts replace the same part. The second Add was refused: the column was
// unique.
func TestSelfEdgeManyNameOne(t *testing.T) {
	stores(t, func(t *testing.T, db *ent.Client) {
		x := require.New(t)
		s, err := bare.NewServer(db)
		x.NoError(err)

		old := addPart(t, s, db, "MOTOR-0042", nil)
		a := addPart(t, s, db, "MOTOR-0057", func(b *pb.PartAddRequest_builder) { b.Replaces = old.Ref() })
		b := addPart(t, s, db, "MOTOR-0058", func(b *pb.PartAddRequest_builder) { b.Replaces = old.Ref() })

		for _, v := range []*pb.Part{a, b} {
			got, err := getPart(t, s, v)
			x.NoError(err)
			x.Equal(old.GetId(), got.GetReplaces().GetId())
		}
	})
}

// Naming a part writes nothing of it, and the one write a recorder is told of
// is the row that names it.
func TestSelfEdgeWritesOneRow(t *testing.T) {
	for _, edge := range []struct {
		name string
		set  func(b *pb.PartAddRequest_builder, ref *pb.PartRef)
		has  func(v *pb.Part) bool
	}{
		{"follows", func(b *pb.PartAddRequest_builder, ref *pb.PartRef) { b.Follows = ref }, (*pb.Part).HasFollows},
		{"replaces", func(b *pb.PartAddRequest_builder, ref *pb.PartRef) { b.Replaces = ref }, (*pb.Part).HasReplaces},
		{"within", func(b *pb.PartAddRequest_builder, ref *pb.PartRef) { b.Within = ref }, (*pb.Part).HasWithin},
	} {
		t.Run(edge.name, func(t *testing.T) {
			stores(t, func(t *testing.T, db *ent.Client) {
				x := require.New(t)
				rec := &recorder{}
				s, err := bare.NewServer(db, bare.WithRecorder(rec))
				x.NoError(err)

				b := addPart(t, s, db, "B", nil)
				n := rec.Len()
				a := addPart(t, s, db, "A", func(v *pb.PartAddRequest_builder) { edge.set(v, b.Ref()) })

				x.Equal(n+1, rec.Len(), "one write")
				aid, err := entuuid.FromBytes(a.GetId())
				x.NoError(err)
				x.Equal(aid, rec.Changes[n].Key, "and it is A's")

				got, err := getPart(t, s, b)
				x.NoError(err)
				x.False(got.HasFollows())
				x.False(got.HasReplaces())
				x.False(got.HasWithin())

				got, err = getPart(t, s, a)
				x.NoError(err)
				x.True(edge.has(got))
			})
		})
	}
}

// Erasing the part named does what the edge says: SET NULL for the two that say
// nothing, and RESTRICT refuses as any RESTRICT does.
func TestSelfEdgeErase(t *testing.T) {
	t.Run("set null", func(t *testing.T) {
		for _, edge := range []struct {
			name string
			set  func(b *pb.PartAddRequest_builder, ref *pb.PartRef)
		}{
			{"follows", func(b *pb.PartAddRequest_builder, ref *pb.PartRef) { b.Follows = ref }},
			{"replaces", func(b *pb.PartAddRequest_builder, ref *pb.PartRef) { b.Replaces = ref }},
		} {
			t.Run(edge.name, func(t *testing.T) {
				stores(t, func(t *testing.T, db *ent.Client) {
					x := require.New(t)
					ctx := t.Context()
					s, err := bare.NewServer(db)
					x.NoError(err)

					b := addPart(t, s, db, "B", nil)
					a := addPart(t, s, db, "A", func(v *pb.PartAddRequest_builder) { edge.set(v, b.Ref()) })

					res, err := s.Part().Erase(ctx, b.Ref())
					x.NoError(err)
					x.True(res.GetErased())

					got, err := getPart(t, s, a)
					x.NoError(err, "the part that named it stays")
					x.False(got.HasFollows())
					x.False(got.HasReplaces())
				})
			})
		}
	})

	t.Run("restrict", func(t *testing.T) {
		stores(t, func(t *testing.T, db *ent.Client) {
			x := require.New(t)
			ctx := t.Context()
			s, err := bare.NewServer(db)
			x.NoError(err)

			b := addPart(t, s, db, "B", nil)
			a := addPart(t, s, db, "A", func(v *pb.PartAddRequest_builder) { v.Within = b.Ref() })

			_, err = s.Part().Erase(ctx, b.Ref())
			st, _ := status.FromError(err)
			x.Equal(codes.FailedPrecondition, st.Code(), st.Message())
			x.Equal("Part is still named by another row and cannot be erased", st.Message())

			_, err = getPart(t, s, b)
			x.NoError(err, "the part named is still there")
			got, err := getPart(t, s, a)
			x.NoError(err)
			x.Equal(b.GetId(), got.GetWithin().GetId(), "and is still named")
		})
	})
}

// A Get that selects through a self edge reads the part named, as a Get reads
// an edge to another entity.
func TestSelfEdgeSelect(t *testing.T) {
	stores(t, func(t *testing.T, db *ent.Client) {
		x := require.New(t)
		ctx := t.Context()
		s, err := bare.NewServer(db)
		x.NoError(err)

		b := addPart(t, s, db, "B", nil)
		a := addPart(t, s, db, "A", func(v *pb.PartAddRequest_builder) { v.Follows = b.Ref() })

		got, err := s.Part().Get(ctx, a.Pick())
		x.NoError(err)
		x.Equal(b.GetId(), got.GetFollows().GetId())
		x.Empty(got.GetFollows().GetNumber(), "a Get that selects nothing answers the key")

		got, err = s.Part().Get(ctx, a.Pick().WithSelect(func(s *pb.PartSelect) {
			s.SetFollows(pb.PartSelect_builder{Number: z.Ptr(true)}.Build())
		}))
		x.NoError(err)
		x.Equal(b.GetId(), got.GetFollows().GetId())
		x.Equal(b.GetNumber(), got.GetFollows().GetNumber())
	})
}

// A Patch repoints a mutable self edge and writes nothing of either part it
// named. The immutable one is not in a Patch at all, as no immutable edge is.
func TestSelfEdgePatch(t *testing.T) {
	stores(t, func(t *testing.T, db *ent.Client) {
		x := require.New(t)
		ctx := t.Context()
		s, err := bare.NewServer(db)
		x.NoError(err)

		b := addPart(t, s, db, "B", nil)
		c := addPart(t, s, db, "C", nil)
		a := addPart(t, s, db, "A", func(v *pb.PartAddRequest_builder) { v.Follows = b.Ref() })

		_, err = s.Part().Patch(ctx, pb.PartPatchRequest_builder{Ref: a.Ref(), Follows: c.Ref()}.Build())
		x.NoError(err)

		got, err := getPart(t, s, a)
		x.NoError(err)
		x.Equal(c.GetId(), got.GetFollows().GetId())
		for _, v := range []*pb.Part{b, c} {
			got, err := getPart(t, s, v)
			x.NoError(err)
			x.False(got.HasFollows())
		}

		_, err = s.Part().Patch(ctx, pb.PartPatchRequest_builder{Ref: a.Ref(), FollowsNull: z.Ptr(true)}.Build())
		x.NoError(err)
		got, err = getPart(t, s, a)
		x.NoError(err)
		x.False(got.HasFollows())
	})

	fields := (&pb.PartPatchRequest{}).ProtoReflect().Descriptor().Fields()
	require.NotNil(t, fields.ByName("follows"))
	require.NotNil(t, fields.ByName("within"))
	require.Nil(t, fields.ByName("replaces"), "an immutable edge is not patched")
}

// names answers the names of `table`'s foreign keys, and every name the
// database keeps for the table's constraints and indexes, as it says them.
func names(t *testing.T, db *ent.Client, table string) (fks []string, all []string) {
	t.Helper()
	ctx := t.Context()
	sdb := db.Driver().(interface {
		DB() *sql.DB
	}).DB()

	read := func(q string) []string {
		rows, err := sdb.QueryContext(ctx, q, table)
		require.NoError(t, err)
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var v string
			require.NoError(t, rows.Scan(&v))
			out = append(out, v)
		}
		require.NoError(t, rows.Err())
		return out
	}

	switch db.Dialect() {
	case dialect.SQLite:
		// SQLite keeps a constraint's name only in the statement that made the
		// table.
		all = read(`SELECT name FROM sqlite_master WHERE tbl_name = ?`)
		stmt := read(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`)
		require.Len(t, stmt, 1)
		for _, m := range regexp.MustCompile("CONSTRAINT `([^`]+)` FOREIGN KEY").FindAllStringSubmatch(stmt[0], -1) {
			fks = append(fks, m[1])
		}
		all = append(all, fks...)
	case dialect.Postgres:
		fks = read(`SELECT conname FROM pg_constraint
			WHERE conrelid = (SELECT oid FROM pg_class WHERE relname = $1 AND relnamespace = current_schema()::regnamespace)
			  AND contype = 'f'`)
		all = append(read(`SELECT conname FROM pg_constraint
			WHERE conrelid = (SELECT oid FROM pg_class WHERE relname = $1 AND relnamespace = current_schema()::regnamespace)`),
			read(`SELECT indexname FROM pg_indexes WHERE tablename = $1 AND schemaname = current_schema()`)...)
	default:
		t.Fatalf("no query for %s", db.Dialect())
	}
	slices.Sort(fks)
	return fks, all
}

// A self edge's foreign key is named after the edge the schema declares, as the
// key of an edge toward any other entity is, and nothing the database shows
// carries the name of the list side ent is given.
func TestSelfEdgeKeyNames(t *testing.T) {
	stores(t, func(t *testing.T, db *ent.Client) {
		x := require.New(t)
		fks, all := names(t, db, "part")
		x.Equal([]string{"part_part_follows", "part_part_replaces", "part_part_within"}, fks)
		for _, v := range all {
			x.NotContains(v, "_inverse")
		}
	})
}

// A database made by the schema this generator wrote before, where each key
// column of a self edge was unique, is the shape the schema now describes as
// far as schema.Check can tell: the keys have the names they had. The unique
// index that is left is not drift to Check, which reads only what would have to
// be added, and stays until it is dropped.
func TestSelfEdgeOldDatabase(t *testing.T) {
	old := func() *schema.Table {
		// The table's own fields, read through the pointer; a copy of the
		// whole struct would copy the lock it holds as well.
		p := migrate.PartTable
		v := schema.Table{
			Name:       p.Name,
			Schema:     p.Schema,
			Columns:    make([]*schema.Column, len(p.Columns)),
			Annotation: p.Annotation,
			Comment:    p.Comment,
			Pos:        p.Pos,
		}
		byName := map[string]*schema.Column{}
		for i, c := range p.Columns {
			cc := *c
			if strings.HasSuffix(c.Name, "_id") {
				cc.Unique = true
			}
			v.Columns[i] = &cc
			byName[c.Name] = &cc
		}
		v.PrimaryKey = []*schema.Column{byName["id"]}
		for _, fk := range p.ForeignKeys {
			v.ForeignKeys = append(v.ForeignKeys, &schema.ForeignKey{
				Symbol:     fk.Symbol,
				Columns:    []*schema.Column{byName[fk.Columns[0].Name]},
				RefTable:   &v,
				RefColumns: []*schema.Column{byName["id"]},
				OnUpdate:   fk.OnUpdate,
				OnDelete:   fk.OnDelete,
			})
		}
		return &v
	}

	check := func(t *testing.T, d string, drv *entsql.Driver) {
		x := require.New(t)
		ctx := t.Context()

		m, err := schema.NewMigrate(drv)
		x.NoError(err)
		x.NoError(m.Create(ctx, old()))
		db := ent.NewClient(ent.Driver(drv))
		x.Equal([]string{"follows_id", "id", "replaces_id", "within_id"}, uniqueColumns(t, db, "part"), "the old schema's")

		x.NoError(schema.Check(ctx, drv.DB(), d, []*schema.Table{migrate.PartTable}))
		x.Equal([]string{"follows_id", "id", "replaces_id", "within_id"}, uniqueColumns(t, db, "part"), "Check writes nothing")
	}

	t.Run("sqlite", func(t *testing.T) {
		drv, err := entsql.Open(dialect.SQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_fk=1")
		require.NoError(t, err)
		drv.DB().SetMaxOpenConns(1)
		t.Cleanup(func() { drv.Close() })
		check(t, dialect.SQLite, drv)
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv(Postgres)
		if dsn == "" {
			t.Skipf("%s is not set; see the const for what it wants", Postgres)
		}
		// A schema of its own, since the database the other tests share has
		// this table already, in the shape the schema now describes.
		admin, err := sql.Open("postgres", dsn)
		require.NoError(t, err)
		t.Cleanup(func() { admin.Close() })
		ns := strings.ReplaceAll(unique("oldpart"), "-", "_")
		_, err = admin.ExecContext(t.Context(), `CREATE SCHEMA `+ns)
		require.NoError(t, err)
		t.Cleanup(func() { _, _ = admin.Exec(`DROP SCHEMA ` + ns + ` CASCADE`) })

		u, err := url.Parse(dsn)
		require.NoError(t, err)
		q := u.Query()
		q.Set("search_path", ns)
		u.RawQuery = q.Encode()
		drv, err := entsql.Open(dialect.Postgres, u.String())
		require.NoError(t, err)
		t.Cleanup(func() { drv.Close() })
		check(t, dialect.Postgres, drv)
	})
}
