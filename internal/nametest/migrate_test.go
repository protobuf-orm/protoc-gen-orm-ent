package nametest_test

import (
	"fmt"
	"net/url"
	"os"
	"testing"

	_ "github.com/lib/pq"
	"github.com/protobuf-orm/ent/dialect"
	"github.com/protobuf-orm/ent/dialect/sql"
	"github.com/stretchr/testify/require"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest/ent"
	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest/ent/migrate"
)

// Postgres is the environment variable naming a database to migrate as well as
// a SQLite one, the variable internal/apptest reads. The tables go to a schema
// of their own in it, dropped after, since apptest has a `user` too.
const Postgres = "APPTEST_POSTGRES"

// The tables of User and User_Group are migrated beside each other, twice: what
// their indexes are stored as, `user_group_alias` and `user_group_slug`, begins
// with the one's table and with the other's, and is one name for each.
//
// And two stored as one name are not migrated, by either database, which is
// why the plugin refuses them. It refuses them, so there is no schema of such
// a pair to generate, and User's index is called User_Group's here instead.
func TestTwoTablesDoNotShareAnIndexName(t *testing.T) {
	const taken = "user_group_slug"

	names := []string{}
	for _, table := range migrate.Tables {
		for _, i := range table.Indexes {
			names = append(names, i.Name)
		}
	}
	require.Contains(t, names, taken)
	require.Contains(t, names, "user_group_alias")

	for name, open := range map[string]func(t *testing.T) *sql.Driver{
		"sqlite":   openSqlite,
		"postgres": openPostgres,
	} {
		t.Run(name, func(t *testing.T) {
			t.Run("a name each", func(t *testing.T) {
				x := require.New(t)
				db := ent.NewClient(ent.Driver(open(t)))
				x.NoError(db.Schema.Create(t.Context()))
				x.NoError(db.Schema.Create(t.Context()))
			})
			t.Run("one name", func(t *testing.T) {
				x := require.New(t)
				db := ent.NewClient(ent.Driver(open(t)))

				i := migrate.UserTable.Indexes[0]
				was := i.Name
				i.Name = taken
				defer func() { i.Name = was }()

				x.ErrorContains(db.Schema.Create(t.Context()), "already exists")
			})
		})
	}
}

func openSqlite(t *testing.T) *sql.Driver {
	drv, err := sql.Open(dialect.SQLite, "file:"+url.PathEscape(t.Name())+"?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)
	drv.DB().SetMaxOpenConns(1)
	t.Cleanup(func() { drv.Close() })

	return drv
}

func openPostgres(t *testing.T) *sql.Driver {
	dsn := os.Getenv(Postgres)
	if dsn == "" {
		t.Skipf("%s is not set; see the const for what it wants", Postgres)
	}
	x := require.New(t)

	// Named after the process, so that two runs on one database do not meet.
	schema := fmt.Sprintf("nametest_%d", os.Getpid())
	admin, err := sql.Open(dialect.Postgres, dsn)
	x.NoError(err)
	t.Cleanup(func() { admin.Close() })
	_, err = admin.DB().ExecContext(t.Context(), "CREATE SCHEMA "+schema)
	x.NoError(err)
	t.Cleanup(func() {
		// Not the test's context, which is done by now.
		if _, err := admin.DB().Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})

	u, err := url.Parse(dsn)
	x.NoError(err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	drv, err := sql.Open(dialect.Postgres, u.String())
	x.NoError(err)
	t.Cleanup(func() { drv.Close() })

	return drv
}
