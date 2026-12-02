package nametest_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/protobuf-orm/protoc-gen-orm-ent/internal/nametest"
)

// A Lot is found by `serial`, the unique index its reference names a row by.
// `placement` is hidden: the reference has no member for it and nothing is
// written for one, but it is a unique index of the table, which refuses a
// second row of one product and ordinal. `ordinal` is disabled, and is no
// index: two lots of one ordinal are two rows.
func TestALotIsFoundByItsVisibleIndexOnly(t *testing.T) {
	x := require.New(t)
	ctx := t.Context()
	s, driver := newServerOn(t)

	a, err := s.Lot().Add(ctx, nametest.LotAddRequest_builder{Serial: "a-1", Product: "loft", Ordinal: 1}.Build())
	x.NoError(err)
	_, err = s.Lot().Add(ctx, nametest.LotAddRequest_builder{Serial: "a-2", Product: "loft", Ordinal: 2}.Build())
	x.NoError(err)

	got, err := s.Lot().Get(ctx, nametest.LotGetBySerial("a-1"))
	x.NoError(err)
	x.Equal(a.GetId(), got.GetId())
	x.Equal("loft", got.GetProduct())
	x.True(nametest.LotBySerial("a-1").Picks(a))

	_, err = s.Lot().Get(ctx, nametest.LotGetBySerial("a-3"))
	x.Equal(codes.NotFound, status.Code(err))

	// Nothing names a row by the hidden index: the reference has a member for
	// the key and for `serial`, and no message of the hidden one's.
	ref := (&nametest.LotRef{}).ProtoReflect().Descriptor()
	members := []protoreflect.Name{}
	for i := range ref.Fields().Len() {
		members = append(members, ref.Fields().Get(i).Name())
	}
	x.Equal([]protoreflect.Name{"id", "serial"}, members)
	x.Nil(ref.ParentFile().Messages().ByName("LotRefByPlacement"))

	// The hidden index is a unique index all the same, and the disabled one
	// is not there.
	_, err = s.Lot().Add(ctx, nametest.LotAddRequest_builder{Serial: "b-1", Product: "loft", Ordinal: 1}.Build())
	x.Equal(codes.AlreadyExists, status.Code(err), "%v", err)
	_, err = s.Lot().Add(ctx, nametest.LotAddRequest_builder{Serial: "b-1", Product: "levyan", Ordinal: 1}.Build())
	x.NoError(err, "a second lot of ordinal 1")

	rows, err := driver.DB().QueryContext(ctx, `SELECT name, "unique" FROM pragma_index_list('lot') WHERE origin = 'c' ORDER BY name`)
	x.NoError(err)
	defer rows.Close()
	indexes := map[string]bool{}
	for rows.Next() {
		var name string
		var unique bool
		x.NoError(rows.Scan(&name, &unique))
		indexes[name] = unique
	}
	x.NoError(rows.Err())
	x.Equal(map[string]bool{"lot_serial": true, "lot_placement": true}, indexes)
}
