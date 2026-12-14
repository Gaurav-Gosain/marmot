package workers

import (
	"encoding/binary"
	"strconv"
	"testing"
)

// rowsRecord is a rows record as the host writes it: n rows of (id, title,
// done).
func rowsRecord(n int) []byte {
	b := binary.LittleEndian.AppendUint32(nil, 3)
	for _, c := range []string{"id", "title", "done"} {
		b = appendString(b, c)
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	for i := range n {
		b = binary.LittleEndian.AppendUint64(append(b, tagInt), uint64(1000+i))
		b = appendString(append(b, tagText), "todo "+strconv.Itoa(i))
		b = binary.LittleEndian.AppendUint64(append(b, tagInt), uint64(i%2))
	}
	return b
}

func TestRowsDecode(t *testing.T) {
	r, err := decodeRows(rowsRecord(3))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; r.Next(); i++ {
		var id int64
		var title string
		var done bool
		if err := r.Scan(&id, &title, &done); err != nil {
			t.Fatal(err)
		}
		if id != int64(1000+i) || title != "todo "+strconv.Itoa(i) || done != (i%2 == 1) {
			t.Errorf("row %d: got %d %q %v", i, id, title, done)
		}
		if v := r.Value(1); v != title {
			t.Errorf("row %d: Value(1) = %v, want %q", i, v, title)
		}
	}
}

// A query decodes into a fixed number of allocations, whatever its row
// count: text values share the record, so a scan into *string copies
// nothing.
func TestRowsAllocs(t *testing.T) {
	rec := rowsRecord(100)
	got := testing.AllocsPerRun(20, func() {
		b := append([]byte(nil), rec...) // the host's fresh buffer
		r, err := decodeRows(b)
		if err != nil {
			t.Fatal(err)
		}
		var id int64
		var title string
		var done bool
		for r.Next() {
			if err := r.Scan(&id, &title, &done); err != nil {
				t.Fatal(err)
			}
		}
	})
	// The buffer, Rows, the column slice and its 3 names, and the values.
	if got > 7 {
		t.Errorf("a 100-row query allocates %v times, want at most 7", got)
	}
}
