# protoc-gen-orm-ent

A `protoc`/`buf` plugin that generates a **working
[ent](https://entgo.io)-backed gRPC server** from
[protobuf-orm](https://github.com/protobuf-orm/protobuf-orm) entities.

Where [protoc-gen-orm-service](../protoc-gen-orm-service) emits the service
contract and [protoc-gen-orm-go](../protoc-gen-orm-go) emits the Go glue, this
plugin emits the **implementation**: the ent schema for your tables, the
proto↔ent conversion code, and gRPC service servers that run CRUD against an
ent client.

## What it generates

The handler runs four sub-generators in order:

| App        | Output                              | Contents                                                                 |
| ---------- | ----------------------------------- | ------------------------------------------------------------------------ |
| **Schema** | `schema/<name>.go`                  | ent schema types — `Fields()`, `Edges()`, `Indexes()`, `Annotations()`.  |
| **Ent**    | `ent/<name>.go`, `ent/orm.g.go`     | proto ↔ ent conversion helpers for each entity, and what the ent client will not say about itself. |
| **Server** | `server/.../<name>.g.go`            | `<Entity>ServiceServer{ Db *ent.Client }` implementing the verbs the entity names (Add/AddMany/Get/Patch/Apply/Erase), and the add rule. |
| **Store**  | `store.g.go`                        | server/client registration wiring (like protoc-gen-orm-go's store).      |

The generated ent schema (`schema/*.go`) is then consumed by ent's own code
generator (`ent generate`) to produce the runtime ent package the servers use.

### What is written into the ent package

`ent/orm.g.go` is the one output that is about the package rather than about an
entity, and it is there because it has nowhere else to be: ent keeps the driver
on an unexported field, so only a file inside that package can read it.

| | |
| --- | --- |
| `Client.Dialect()`   | the SQL this client speaks — the servers write raw SQL for `Apply` and have to know which. |
| `Client.Driver()`    | what the client runs through, which is what a shared transaction is begun on. |
| `Client.WithDriver()`| the same client on another driver, hooks and interceptors intact. |
| `Client.InTx()`      | whether the client is already bound to a transaction of ent's own. |

Without these a caller would have to repeat, to every server it builds, what it
already said when it opened the connection — and a caller that repeats itself
can disagree with itself.

### The runtime module

The generated servers import
[`protoc-gen-orm-ent/runtime`](./runtime), a module of its own so that the
plugin does not depend on ent and a consumer of the plugin does not build it:

| | |
| --- | --- |
| `runtime/entpatch` | renders a compiled patch document as ent statements. |
| `runtime/enttx`    | lets a transaction stand in for a driver, so a whole server stack shares one. |
| `runtime/entpage`  | the half of a list that is not about the domain: a keyset cursor, and a size a request cannot blow past. |

`entpage` is the one of those a generated server does not import. Nothing
generates a list — what a list filters by is the app's, and there is no general
answer to it — but the paging is the same for every entity and is the half
people get wrong: offsets that skip a row when something is inserted ahead of
the page, an order with ties and no tiebreaker, a limit a request can set to a
million. So the filtering is written out and the paging is borrowed.

It is one module rather than one per package because a generated server imports
all of it: split up, a consumer would carry a pin per package and would have to
keep those pins agreeing with each other and with the plugin that wrote the
imports.

> `runtime/entpatch` was `protoc-gen-orm-ent/entpatch`. The path appears only in
> generated code, so moving costs one regeneration — which upgrading the plugin
> asks for anyway.

Example of the generated ent schema for a `User` entity:

```go
func (User) Fields() []ent.Field {
  return []ent.Field{
    field.UUID("id", uuid.UUID{}).Unique().Immutable(),
    field.String("alias").Optional(),
    field.String("name").Optional(),
    field.JSON("labels", map[string]string{}).Optional(),
    ...
  }
}
```

## Two hooks, and why they are here rather than in front

An app usually has something to say about writes and something to say about
reads: keep an audit trail, invalidate a cache, publish an event; show a caller
only their own rows, hide what was soft-deleted. Both look like work for a layer
stacked in front of these servers, and both are worse there.

**A write cannot be watched from in front.** `Add`, `Get`, `Patch`, `Apply` and
`Erase` are five RPCs and four code paths: `Patch` turns its request into a
patch document and joins `Apply`'s path *inside* this server, below anything
that can be stacked on top. That path is not the `Apply` RPC: an entity that
names `patch` and not `apply` has a `Patch` and no `Apply`, and one that names
`apply` and not `patch` the other way round, and a recorder is told the RPC
that wrote. A layer in front sees two shapes, has to convert one
of them itself, once per entity and once more for every entity added afterwards
— and still cannot tell a document that wrote something from one that only
asserted.

**A read can be narrowed from in front, and that is the problem.** It means
overriding `Get`, `Patch`, `Apply` and `Erase`, once per entity, forever. It is
the same override written out again and again, and the copies drift: a rule
fixed in one of them stays wrong in the next.

**And a key is made up out of nothing**, which is the third place with the
same shape: something has to decide, the decision is the same for every entity,
and an app that wants a say has nowhere to have it.

So all three are hooks on the generated server.

| | | |
| --- | --- | --- |
| `Recorder` | told about every write | inside the transaction that makes it, before it is committed |
| `Scope`    | asked before every read | and its predicate goes into the query |
| `Minter`   | asked for the key of every `Add` | for an entity keyed by a uuid, and only for those |

```go
// A Scope with something to say about one entity and nothing about the others.
// Embedding Unscoped is what keeps that from being a method per entity -- and
// what keeps an entity added to the schema later from being a compile error.
type wall struct{ bare.Unscoped }

func (wall) HolderScope(ctx context.Context) (predicate.Holder, error) { ... }

s, err := bare.NewServer(db,
    bare.WithRecorder(trail),        // given twice it adds, rather than replacing
    bare.WithScope(wall{}),
    bare.WithMinter(mint),
)
```

`Minter` is one method rather than one per entity, and the difference says
which is which. A predicate is typed per entity and no single signature can
carry them all; a key is the same type for every entity keyed by a uuid, and
the only thing that varies is which entity is being asked about -- so that
arrives as its full name, `"app.Holder"`.

```go
bare.MinterFunc(func(ctx context.Context, entity string, given uuid.UUID, ok bool) (uuid.UUID, error) {
    if ok {
        return given, nil   // ...or refuse it; an error here is the caller's answer
    }
    return mintFor(entity), nil
})
```

It is asked *after* the bytes a request carried were read, so it never sees
something that is not already a key -- "that is not sixteen bytes" is refused
where it always was. A nil `Minter` keeps what a request named and makes up a
v4 for a request that named nothing, which is what these servers did before
there was anywhere to say otherwise.

No hook teaches this generator what it is for. It emits them and calls them;
whether the predicate is about tenancy, ownership or a soft delete, whether the
recorder writes a trail or drops a cache, and what makes a key worth having, is
the app's to say.

Three things follow from where they are:

- **A write and what is recorded about it are one write.** `Add` and `Erase`
  open a transaction they would not otherwise need, and only while a recorder is
  configured. `Erase` also reads the row before deleting it, since a request may
  have named it by an alias and an alias is not what a trail is read back with.
  A write inside a transaction somebody else began joins it rather than opening
  one, and cannot take back what it wrote -- there are no savepoints, and that
  transaction is not its to end. So it says when it begins writing
  (`ent.Joined.Writing`), and when it fails after that, the transaction it
  joined is refused its commit (`ent.ErrPartial`), on a transaction begun with
  `dialect.BeginTx`: nothing of a write that answered with an error holds.
- **Narrowing is not refusing.** A row out of scope is a row the query does not
  match, so a `Get` of it is `NotFound` and an `Apply` of it says no row was
  matched. That is usually the right answer: that something exists is itself
  something a caller who may not see it should not be told.
- **A select reads an edge through the scope of what it reaches.** The row a
  `Get` names is narrowed, and so is the row at the other end of every edge its
  `select` asks for, by that entity's own `<Entity>Narrow` and as the same
  caller. An edge whose target is out of scope is answered as an edge nobody
  asked for -- the reference, which is a column of the row the caller may read,
  and nothing of the row it names. It used to be loaded whole: a caller a wall
  kept from a row read it by naming any row that points at it. So
  `<Entity>Select(ctx, scope, q, m)` takes the context and the scope and
  answers with an error, and there is no form of it without them: a read that
  has no scope passes `nil`, and says so where it is written.
- **A name is resolved within the scope.** A reference by name is a path: a
  unique index over an edge names a row through the row at the other end,
  which may itself be named by a name. `Get`, `Erase`, `Patch` and `Apply`
  match a reference with `<Entity>PickWithin(ctx, scope, ref)`, which narrows
  the row and every row the name goes through, each by its own
  `<Entity>Narrow`. A name through a row out of scope is a name of no row:
  `NotFound`, or an `Erase` that erased nothing, in the words and at the point
  a name nobody has is answered, before anything reads the row. A reference by
  key names no row it goes through, and is narrowed with the rest of the call.
  The rows an edge of a request points at are resolved as before, with no
  scope: what a write may point at is not a predicate of the row it writes
  (below). `<Entity>Pick` is the predicate alone, with no scope, for a read
  written by hand that narrows by its own.
- **None of this applies to `Add`.** It builds a row rather than finding one. Whether
  a caller may create something, or point an edge at something they cannot see,
  is not a predicate, and it belongs in front.

A `Change` carries two names, and they answer different questions. `Method` is
what the caller asked for — the RPC gRPC dispatched, which is the whole
request's and not this leg of it, so an RPC written by hand that ends in an
`Apply` is on the trail under its own name. `By` is the RPC of *this* server
that made the write, which says which entity and which kind of write without a
field for either. A trail takes `Method`; anything that acts on the row — a
cache to drop, an event to publish — takes `By`.

The server a recorder is handed carries neither hook: it does not record, so a
trail cannot audit itself into a loop, and it is not narrowed, so it can read
what it has just been told about.

A recorder that fails takes the write down, and the write answers `Internal`,
`record the write by <By>`, whatever code the recorder said: a conflict on the
trail's row is not the caller's conflict. The words are those and no more:
nothing of the recorder's error crosses to the caller, since a recorder's error
is its store's and says what the store holds and where. Only a call whose own
context has ended, with the recorder returning that context's error, is
answered its code instead, `Canceled` or `DeadlineExceeded`, in the same words.
In the same process the answer unwraps to what the recorder returned, so an app
that tries again a transaction the database aborted reads the driver's error
with `errors.As` whichever statement was aborted, the entity's or the
recorder's, and the layer that logs a failed call logs the cause from there.

`<Entity>Narrow` is where the scope is asked, and it is a function of the
package rather than only a method, because the read most likely to forget is the
one nothing generates. A `List` is not CRUD, so it is written by hand, and what
it has at hand is a client and a scope — given only a method it reaches for the
hook directly and misses whatever narrowing means *besides* the hook.

## AddMany, and a rule for the RPCs that add

An entity whose schema says `add: {many: {}}` has `AddMany` beside its `Add`
(protoc-gen-orm-service writes it into the contract). The server writes every
item as an `Add` of it would be -- the one `create` builds both -- with one
INSERT for every few hundred rows, in one transaction: all of them or none.

- The rows come back in the order of the items, and a recorder is told about
  each of them, `By` the AddMany, as an `Add` of each would have told it -- as
  soon as the statement that wrote it holds, and before the next is sent, so no
  row is in the transaction with nothing recorded of it. An image a recorder
  asks for is read by the INSERT itself where the dialect has `RETURNING`
  (ent's `sql/returning`, in a `CreateBulk`).
- In a transaction it joined, "none" is that transaction's commit being
  refused when the call fails partway, as any write's is.
- An item that cannot be a row -- a key that is not sixteen bytes, a reference
  by alias that names nothing -- is refused before anything is written, naming
  the item: `ItemError` puts `items[i]: ` before the message, and an
  `InvalidArgument`'s `google.rpc.BadRequest` fields under `items[i]`. A refusal
  by the database is the whole statement's and does not say which row.
- `max` (1000 when unset) bounds the items one call carries; more are refused.

A layer in front that has something to say about the rows an `Add` writes
says it once, as a rule, and has `AddMany` asked the same:

```go
func (s gate) User() api.UserServiceServer {
	return bare.UserWithAddRule(s.Next().User(), func(ctx context.Context, req *api.UserAddRequest) (*api.UserAddRequest, error) {
		// nil, or a copy it changed, is what is written.
		return req, s.mayAddTo(ctx, req.GetTenant())
	})
}
```

The rule is asked about an `Add`, and about every item of an `AddMany` in
order; the call is refused for the first item it refuses, naming the item. What
reaches the server behind is one call either way, so an `AddMany` stays one
`AddMany` and one statement below. Written as an `Add` a layer overrides
instead, the same rule is silently not asked about an `AddMany` the day the
entity asks for one.

## Soft deletion

An entity that declares an
[erased field](https://github.com/protobuf-orm/protobuf-orm#erased-fields-soft-deletion)
is not deleted. `Erase` stamps the column instead, and everything else follows
from one line in `<Entity>Narrow`:

```proto
google.protobuf.Timestamp date_erased = 13 [(orm.field) = {erased: {}}];
```

```go
// A row that was erased is not a row a read answers with.
ps = append(ps, note.DateErasedIsNil())
```

That predicate is unconditional and deliberately not something the scope was
asked for. A scope says what *this caller* may see; this says what there is to
see at all, and an app that could leave it out would be an app that could leave
it out by accident.

| | |
| --- | --- |
| `Get`, `Patch`, `Apply` | `NotFound`, because the row is not matched — no second rule |
| `Erase` of an erased row | succeeds and stamps nothing, which is what erasing what is not there has always done |
| `Add` | has no field for it: a row is added alive |
| a unique index | covers only the rows still there, so an erased row gives up its name |

Two of those are worth a second look.

**The version moves with an erase**, if the entity has one. Nothing can
compare-and-swap against the row afterwards — it is out of reach — but a row
brought back by hand would otherwise return holding a version that was current
before it left, and a client that had read it then would find its test still
passing across a gap it never saw.

**MySQL is refused.** A unique index that covers only the live rows is a partial
index; MySQL has none, and `entsql.IndexWhere` is simply not written out for it,
so the schema would come up with a plain unique index and an alias freed by an
erasure would stay taken with nothing anywhere to say so. `NewServer` refuses
that dialect for a schema in which anything erases softly, beside the refusal
that is already there for the dialects `Apply` writes no SQL for.

**Both spellings of `unique` free their value.** A field marked `unique` is
ordinarily a constraint over every row of the table, which would hold the value
of an erased row for ever while a declared index of the same entity gave it up.
One of the two behaving differently is worse than either, so for a soft-erasing
entity the field one is promoted: `.Unique()` comes off the field and a partial
index goes on beside the declared ones. Nothing above notices -- which props are
keys, and so what shape their `Ref` has, is `graph`'s to say and it reads the
field's own `unique`. Only the SQL moves.

**There is no way to read an erased row through these servers**, and no option
to ask for one. An app that needs to restore something, or to look at what was
erased, writes that by hand against the client — which is what it does for every
other RPC nothing generates.

## What a delete does to the rows that name it

An edge may say what becomes of its row when the row it names is deleted
(`orm.edge.on_delete`), and it is written into the foreign key of the table:

```proto
Shelf kept = 2 [(orm.edge) = {nullable: true, on_delete: ON_DELETE_RESTRICT}];
```

```go
edge.To("kept", Shelf.Type).Unique().Field("kept_id").
	Annotations(entsql.OnDelete(entsql.Restrict)),
```

| `on_delete` | the foreign key | what `Erase` of the named row does |
| --- | --- | --- |
| unset | as before: `SET NULL` for a nullable edge, `NO ACTION` for a required one | the same as one of the two below |
| `ON_DELETE_RESTRICT` | `RESTRICT` | refused: `FailedPrecondition`, `<Entity> is still named by another row and cannot be erased`, and both rows stay as they were |
| `ON_DELETE_CASCADE` | `CASCADE` | the naming row is deleted with it |
| `ON_DELETE_SET_NULL` | `SET NULL` | the naming row stays, and the edge is cleared |

A required edge that says nothing refuses the same way and gets the same
answer. The answer says neither which row nor which table still names the
erased one: a caller allowed to erase a row may not be allowed to know what
refers to it. The store's own words are dropped, as they are for the other
constraints (see `x-constraint.go`).

ent reads the action from the edge written `To`. protobuf-orm says it on the
edge that holds the key. Those are one edge unless the key holder is written
with `from`, and then the annotation goes on the edge it is written from.

A row that erases softly is not deleted, so none of this happens to it: the
rows that name it are left as they are.

The database enforces the action. SQLite does so only with foreign keys on
(`_fk=1`, as the tests open it); without them every action is ignored and a
delete always succeeds. PostgreSQL checks `RESTRICT` at once and `NO ACTION` at
the end of the statement, which only differs for a constraint that is deferred,
and nothing here defers one.

## Field mapping

`apps/schema/app/x-fields.go` maps each prop's ORM `Type` to an ent field
builder:

| ORM type                               | ent builder           |
| -------------------------------------- | --------------------- |
| `BOOL`                                 | `field.Bool`          |
| `INT32`/`SINT32`/`SFIXED32`, `ENUM`    | `field.Int32`         |
| `UINT32`/`FIXED32`                     | `field.Uint32`        |
| `INT64`/`SINT64`/`SFIXED64`            | `field.Int64`         |
| `UINT64`/`FIXED64`                     | `field.Uint64`        |
| `FLOAT` / `DOUBLE`                     | `field.Float32` / `field.Float` |
| `STRING` / `BYTES`                     | `field.String` / `field.Bytes`  |
| `UUID` / `TIME`                        | `field.UUID` / `field.Time`     |
| `JSON`, `map<>`, repeated              | `field.JSON`          |

An enum is an `int32` to ent and its own Go type to the proto (`Grade`,
`Unit_Kind`), so a value is converted wherever it crosses: a reference by an
enum, a unique field or a member of an index, an `Add`, and a key that is an
enum, which ent holds and `<Entity>GetKey` answers as an `int32`.

On a repeated field, `type` says what the elements are and does not change how
they are kept. A list is a JSON array of the proto's own element type, whatever
its type says. `repeated bytes` with `TYPE_UUID` is `field.Json("…", [][]byte{})`,
which is the same line it has without the option. So saying the option on an
existing field changes nothing that is stored and nothing a server reads. A
`repeated google.protobuf.Timestamp` (`TYPE_TIME`) is a list of messages and is
kept as protobuf JSON, as any other message list is.

A time a server writes to a `TIME` column is cut to the microsecond, on every
database: the stamps (`date_created`, the version, an erase's mark, whatever the
`Clock` says), a time an `Add` is handed, and a time a patch document assigns.
That is what PostgreSQL's `timestamptz` keeps, so an `Add`, which answers the
row it built, answers what a read gives, and SQLite stores what PostgreSQL
would. A version therefore moves in steps of a microsecond.

**A version never goes back.** A `Patch`, an `Apply` and an `Erase` that keeps
the row stamp the later of the `Clock` and a microsecond past the version the
row holds, read under a lock the write's transaction keeps until it commits
(`FOR NO KEY UPDATE` on PostgreSQL; on SQLite a transaction that read cannot
write over a commit it did not see). That is the lock the write's `UPDATE`
takes anyway: two writers of a row go one at a time, and a transaction that
has written a row whose foreign key names this one does not hold the write
up, as `FOR UPDATE` would (two such transactions each writing the row would
be a deadlock). A write that changes a column a foreign key could name, one
under a unique index that is not partial, is given `FOR UPDATE` by PostgreSQL
for its `UPDATE`, as it is with no read before it. A replica whose clock is behind, two writes in
one microsecond, and a write that read its time before another that was
executed first all leave a version later than the one before it, and never
one the row held. That costs a write of a versioned row one read of the
version, and makes an `Erase` of a versioned entity one transaction. An
`Erase` stamps its mark with the same time as the version. What is compared is
not cut -- a version a `Patch` tests, a reference by a time -- so a row stored
before, which on SQLite may hold nanoseconds, is still matched by what a read
gives of it. A reference by a time therefore names what is stored: look a row
up by the time an `Add` answered, not by one handed in with digits below the
microsecond, which on SQLite matches nothing (and on PostgreSQL matches only
where the driver cuts the parameter as it cut the value). A list of times is
JSON and keeps what it is handed.

Constraints map to ent modifiers: key → `.Unique().Immutable()`, `unique` →
`.Unique()`, nullable (non-key, non-JSON) → `.Nillable()`, `immutable` →
`.Immutable()`, optional (non-key) → `.Optional()`.

### Defaults

`(orm.field).default` is either a value or something made, and
`internal/work/default.go` is the one place that says which:

| Field type                  | `default` may say                                    | Server `Add` | Column            |
| --------------------------- | ---------------------------------------------------- | ------------ | ----------------- |
| string                      | anything, as written                                 | the value    | `.Default(value)` |
| bool                        | `true`, `false`, or empty for false                  | the value    | `.Default(value)` |
| integer, float              | a decimal number, or empty for 0                     | the value    | `.Default(value)` |
| enum                        | the name of a value, its number, or empty for 0      | the value    | `.Default(value)` |
| bytes                       | empty                                                | `[]byte{}`   | none              |
| uuid key, time, message     | empty                                                | minted, now, nil | none          |
| repeated, of any of these   | empty                                                | the empty list | none            |

A value is the column's as well as the server's so that a row which predates
the column holds it. A default makes a field optional and optional is nullable
in ent, so without it a column added to a table with rows left them NULL -- the
zero value read back into Go, and nothing like it in SQL. Bytes are server-only
because ent writes a `[]byte` default into the DDL as `[]`.

A repeated field defaults to the empty list and to nothing else, whatever its
elements are: `default` is not the default of an element, and `default: "a"` on
a `repeated string` is refused. An `Add` that leaves the list out stores `[]`
where one of a list without a default stores NULL; both read back as an empty
list. A list of messages kept as JSON is stored as JSON `null` instead. The
column is given no default, so a row that predates it holds NULL.

Anything else is refused at generation rather than read as the zero value: a
default that is not honoured is a value somebody chose and nothing kept.

### Indexes

`(orm.message).indexes` are written as `index.Fields(...)` with every ref by its
column, in the order the refs are declared. An edge is its key's column,
`<edge>_id` (the field `Edges()` binds it to), so `refs: [tenant, date_created]`
is the index `(tenant_id, date_created)`.

The order is the point of most indexes: one is read from its first column, so
`(tenant_id, date_created)` reads a tenant's rows in time order and
`(date_created, tenant_id)` reads every tenant's to find them. Ent's
`index.Fields(...).Edges(...)`, which this wrote before, puts the edges' columns
after every field whatever order they were declared in. An edge to many has no
column and is refused.

An index is stored under the name it declares, after its table's:
`{name: "page"}` on `Robot` is the index `robot_page`. The name is what a
migration finds an index by, so an index whose columns change is the same index
changed -- PostgreSQL drops and makes it again under that name, SQLite rebuilds
the table -- where a name made of the columns, which ent gives an index it is
not told one for, is a new index beside the old one, and a migration drops no
index. An index that declares no name keeps ent's, `<table>_<column>_<column>`,
and so does a unique field an entity that erases softly promotes to a partial
index. Two indexes stored as one name are refused, and so is a declared name
longer than PostgreSQL keeps (63 bytes, with the table's). The two may be of two
entities, since a database keeps the index names of every table in one place:
`slug` on `User_Group` and `group_slug` on `User` are both `user_group_slug`.

A unique index names a row in the entity's reference, `<Entity>Ref`, and
`<Entity>Pick` reads it -- unless it is `hidden`: then it is a unique index of
the table like another, and the reference has no member for it, so nothing is
written to name a row by it. A `disabled` index is no index, written nowhere.
A unique edge is refused, naming it: neither this generator nor the two it runs
beside writes an edge as a way to name a row.

A database made before this holds every declared index under ent's name. The
first migration makes each again under its own and leaves the old one, so
rename them first -- `ALTER INDEX IF EXISTS <table>_<columns> RENAME TO
<table>_<name>` on PostgreSQL costs no rebuild -- or drop the old names after.

## What it needs of a schema

**A Patch or an Apply needs a Get.** The write reads the row it wrote back
through the entity's own `Get`, so the answer is the row a `Get` gives and is
narrowed the same way. An entity that asks for `patch` or `apply` and not `get`
is refused, naming it:

```
apptest.Counter has Patch and no Get, and protoc-gen-orm-ent needs a Get for it: a Patch reads the row it wrote back through Get
```

This is this generator's limit, not a rule of protobuf-orm's. `Add`, `AddMany`
and `Erase` read nothing back through `Get` and need none.

**An edge is single.** A list edge -- a repeated message field that is an edge
-- is refused, every one by name, before anything is written:

```
apptest.Group.members is a list edge, which protoc-gen-orm-ent does not write: declare the single side alone, and read the list by the other entity's List filtered by its edge
```

The single side holds the key, and the list is that side read the other way:
the other entity's `List`, which an app writes by hand, filtered by its edge
to this one.

**An entity's name meets no lower-case name the generated code uses.** ent puts
an entity's predicates and columns in a package named after it in lower case,
and every generated file imports that package as `ent<Entity>`
(`entRecord "…/ent/record"`), so an entity called `Record`, `Request` or `Doc`
is neither a second declaration of a helper nor shadowed by a local.

**An entity's name may have an underscore**, where Go keeps it: `User_Group`,
and not `User_group`, which protobuf-orm refuses since Go names it `UserGroup`.
ent's type is `User_Group`, its package `user_group`, and its builders
`UserGroupCreate` and the like. ent also names a file after the entity, so a
name is refused that ent's output would not compile with: one that ends as a
file Go does not build everywhere (`User_Test`, `Build_Windows`), and one of two
that meet, in a builder's name (`User_Group` and `UserGroup`) or in a builder's
file (`User` and `User_Create`):

```
app.UserGroup: ent leaves the underscores out of what it calls an entity's builders, and those of app.User_Group and of this one are both UserGroupCreate; name one of the two otherwise
```

**No two entities share a table, and no two edges a foreign key's name.** A table
is called after its entity in lower case, so `UserID` and `UserId` are refused,
and so are messages of one name in two proto packages. A foreign key is called
`<table>_<table it refers to>_<edge>`, which two edges can meet in when a name
has an underscore, and are then refused too:

```
app.UserId: the rows of app.UserID and of this one are both in the table "userid", which is an entity's name in lower case; name one of the two otherwise
```

An entity named after a field or a method of the generated `Store` or
`Server` -- `Db`, `Rec`, `Scope`, `Mint`, `Now`, `Store`, `WithDriver` -- is
refused, naming the member (an unexported one, `now`, is refused by
protobuf-orm first, since Go names the message `Now`): `Server` has a method
named after each entity, and both are what an app calls. So is a proto file
whose server would be written to the store's own file (`store.proto`, as
`server/bare/store.g.go`).

**A prop is not named as an edge's key.** A single edge keeps its key in a
field of its own, `<edge>_id`, so a field or an edge called that is refused,
with every other reason the schema cannot be written, at once and before
anything is written -- two indexes stored as one name, a default the field's
type does not read, a field typed as a message or encoded as a group, an edge
with a default:

```
apptest.Seat.tenant_id: protoc-gen-orm-ent keeps the key of the edge tenant in a field tenant_id, and this field is called that; name the field otherwise
```

**The key may be called anything, and nothing else `id`.** ent calls the key
of every entity `id`, so the key is written to ent as `id` whatever the schema
calls it, and its column keeps the schema's name: `bytes ident = 1 [(orm.field)
= {type: TYPE_UUID, key: true}]` is `field.Uuid("id").StorageKey("ident")`, its
predicates are `IdEQ`, and its reference, getter and answer say `ident`. A
field or an edge called `id` beside a key called otherwise is refused, with
the others:

```
apptest.Badge.id: ent calls the key of every entity id, and the key of this one, ident, is written as that; name the field otherwise, or name the key id
```

**A field meets no method this generator writes on the entity.** ent writes
each field onto the entity's type, `proto` as `Proto`, and this generator writes
`Proto()` there. Such a field is refused, every one by name, before anything is
written:

```
apptest.Note.proto: ent writes the field as Proto on the type of the entity, and Proto is already a method protoc-gen-orm-ent writes on it; name the field otherwise
```

ent has names of its own it refuses: `Value`, `Query`, `Client`, …, and the
seventeen whose package, type or file is one it generates beside the schema's
-- `Tx`, `Ent`, `Predicate`, `Dialect`, `Migrate`, `Runtime`, … -- which pass
this plugin and are refused by `ent generate`, one at a time:

```
entc/gen: create type Dialect: schema lowercase name conflicts with the method Dialect of the generated Client, which the Client's field for the schema meets: "dialect"
```

Those are ent's. Every other name is safe from ent's own code, which imports a
schema's package by an alias, `ent<pkg>`, so that an entity called after one
of its locals -- `Ctx`, `Err`, `Ok`, `M`, `I`, `T`, `Name` -- builds.

## Usage

This plugin is the last stage of a multi-plugin `buf.gen.yaml` (it relies on the
proto, gRPC, service, and Go-helper outputs existing):

```yaml
version: v2
plugins:
  - local: [go, tool, google.golang.org/protobuf/cmd/protoc-gen-go]      # messages
  - local: [go, tool, google.golang.org/grpc/cmd/protoc-gen-go-grpc]     # gRPC stubs
  - local: [go, run, github.com/protobuf-orm/protoc-gen-orm-service]     # service .proto
    out: ./proto
  - local: [go, run, github.com/protobuf-orm/protoc-gen-orm-go]          # Go helpers
  - local: [go, run, "."]                                                # this plugin
    opt:
      - ent.namer=ent/{{ .Name }}.go
```

The servers call the accessors protoc-gen-go wrote for each field, asked of
protogen rather than spelled from the field's name: a field named `build` is
`GetBuild_` and `Build_` in a builder. What protogen answers depends on the API
the messages were generated with, which is protoc-gen-go's option; this plugin
takes it to be the opaque API, and is told otherwise the way protoc-gen-go is,
by `default_api_level` (or `apilevelM<file>`) among its own options.

The service contracts are written by one `buf generate` and compiled by the
next, so the first run after a schema changes reads them as they were: a field,
a verb or an entity just added is not in them yet. What is not there is written
with the name its CamelCase gives, as before names were asked, and the second
run, which reads the new contracts, writes protoc-gen-go's. Run it twice.

After `buf generate`, run `ent generate` over the produced `schema/` package to
materialize the ent runtime. It needs two features:

- `sql/modifier`: `Apply` writes a patch document as one statement, through
  column expressions ent has no builder for.
- `sql/returning`: an `Add` whose recorder asks for the row's image has the
  INSERT read the row back, which is one statement where the dialect has
  `RETURNING`.

```sh
ent generate ./schema --target ./ent --feature sql/modifier,sql/returning
```

Options:

| Option          | Default                          | Meaning |
| --------------- | -------------------------------- | ------- |
| `schema.namer`  | `schema/{{ .Name }}.go`          | where a proto file's ent schema is written. |
| `ent.namer`     | `ent/{{ .Name }}.g.go`           | where its proto↔ent conversion helpers are written; its directory is also the ent package the servers import. |
| `server.namer`  | `server/bare/{{ .Name }}.g.go`   | where its service servers are written. |
| `store.name`    | `server/bare/store.g.go`         | where the store is written: one file, read from the Go package of the first proto file with an entity, and in the servers' package. |
| `module`        |                                  | protogen's: the module prefix stripped from every path written, as protoc-gen-go is given it. |
| `default_api_level` | `API_OPAQUE`                 | the API protoc-gen-go generated the messages with (`API_OPEN`, `API_HYBRID`, `API_OPAQUE`), which decides what their accessors are called; give it as protoc-gen-go is given it. `apilevelM<file>=<level>` says it of one file. |

A namer is a Go template whose `.Name` is the proto file's name without its
directory or suffix, and a path in it is read from the directory of the proto
file's Go package: `../internal/ent/{{ .Name }}.g.go` climbs out of it.

## Structure

```
main.go / handler.go    flag parsing; parses files into a graph.Graph; runs the 4 apps
apps/schema/app/        ent schema (x-fields.go, x-edges.go, x-annotations.go, type.go)
apps/ent/app/           proto ↔ ent conversion (x-proto.go), client accessors (x-client.go)
apps/server/app/        gRPC servers backed by ent (x-add/get/patch/apply/erase/select/pick.go)
apps/store/app/         registration wiring
internal/work/          file/name/import bookkeeping (Name.Go(), Name.Ent())
internal/ent/           PascalCase helper (vendored from ent)
internal/strs/          protobuf name-casing helpers (vendored from protobuf-go)
runtime/                SEPARATE MODULE — what the generated servers import (see below)
internal/apptest/       SEPARATE MODULE — integration fixtures + tests (see below)
internal/nametest/      SEPARATE MODULE — entities named after the generated code's own identifiers; nothing generated is committed
```

### Three modules: the plugin, its runtime, and its integration tests

The plugin itself depends only on `protobuf-orm`, `google.golang.org/protobuf`,
and `go-openapi/inflect` — so a consumer that just runs the generator pulls a
tiny dependency set (the plugin binary compiles ~4 modules).

`runtime/` is its **own Go module** for the same reason from the other side: it
needs ent because it renders ent statements and wraps ent drivers, and a
consumer imports it from the generated servers rather than from the generator.
Keeping it apart is what lets the plugin stay free of ent.

The heavy test-only dependencies — `ariga.io/atlas`, `mattn/go-sqlite3` (cgo),
`google.golang.org/grpc`, `testify`, … — are used only by the generated
integration suite. To keep them out of consumers' builds, `internal/apptest/` is
a **third module** (`…/internal/apptest`); those deps live in its `go.mod`, not
the plugin's. It `replace`s the runtime with the working tree, so a change to
either the generator or the runtime is exercised by the same `go test`.

Because they are nested modules, `go build ./...` / `go test ./...` from the
repo root operate on the **plugin only**. Work on the other two from inside
their directories.

## Development

A (git-ignored) `go.work` ties the plugin module, `runtime`, the
`internal/apptest` module, and the sibling `protobuf-orm` / `protoc-gen-orm-go`
/ `protoc-gen-orm-service` checkouts together so local changes flow through.

```sh
# the plugin
go build ./...               # plugin packages only (the other two are separate modules)
go vet ./...

# what the generated servers import
cd runtime && go test ./...

# regenerate + exercise the integration suite
buf generate                 # full plugin pipeline over proto/ (writes into internal/apptest)
cd internal/apptest
go generate ./...            # run `ent generate` for the schema
go test ./...                # server integration tests against sqlite
```

> `internal/apptest` only compiles once the codegen pipeline (buf generate + ent
> generate) has produced the proto and ent runtime; a `go mod tidy` there is
> meaningful only after that.

## Refusing writes before commit

`WithAdmission` asks a policy about each changed row, after constraints and
scope have held and before the recorder or commit. `Change` carries the entity
name, original request, outer method, generated operation, patch, and previous
and resulting images. The previous image is locked until the transaction ends
(on SQLite the database serializes writes). An Add has no previous image; an
Erase has no resulting image. AddMany asks once per row in request order, and
one refusal undoes the entire batch.

```go
type rules struct{}

func (rules) Admit(ctx context.Context, c bare.Change) error {
    if old, ok := c.Previous.(*app.Job); ok && old.GetApproved() {
        return status.Error(codes.PermissionDenied, "approved jobs are immutable")
    }
    return nil
}

server, err := bare.NewServer(db,
    bare.WithAdmission(rules{}, "app.Job"),
    bare.WithRecorder(trail),
)
```

Use full protobuf entity names. Omitting names protects every generated entity;
unknown names and a nil policy fail configuration. Install the option once on
the shared ent client, before it serves requests. Individual service constructors
panic on invalid options; `NewServer` returns the error. The hook survives
`WithDriver`. It leaves calls without an admission option as they were.

A refusal retains its error code and also refuses the transaction, even if an
app ignores the RPC's error and tries to commit. Direct ent mutations on that
client are guarded too: without a kept transaction they fail before SQL; inside
one they prevent commit unless the generated server accounts for them. Start a
shared transaction with `dialect.BeginTx` and rebind the server with `WithDriver`
or `enttx.Rebind`. An ordinary `ent.Tx` has no completion ledger and is refused
when admission is enabled. Protected writes also cannot begin from a completion
hook after the admission ledger has been checked. This uses `dialect.Keep.Refuse` from ent's
2026-10-21 revision or later; regenerate after updating the generator.

`Origin(ctx, method, request)` captures a custom outer RPC before it calls several
inner writes. Without an Origin, each generated write captures its own request;
gRPC still supplies the outer method name. Capture the outer request at the
transport or application boundary when policy needs it. Each policy call owns
copies of its messages, so mutating them changes neither the write nor its
recorder. These are **raw** messages: an adapter that sends them to another policy
engine must redact secrets and bound its execution time. The interface accepts
refusal only and supplies no writer. Policy should make a decision without side
effects, since its transaction may still roll back.

`TrustAdmission(ctx)` explicitly bypasses the guard for deployment-owned writes,
such as bootstrap or a recorder's internal tables; ordinary recording still
runs. Never derive it from client metadata. The guard protects the installed
client and its clones; a newly constructed client and raw SQL are outside it.
