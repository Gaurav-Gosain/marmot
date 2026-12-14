package workers

import (
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"math"
	"reflect"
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

// scanColumn must assign exactly what database/sql assigns from the
// boxed value: it is the d1 driver's ScanColumn fast path.
func TestScanColumnMatchesConvertAssign(t *testing.T) {
	b := binary.LittleEndian.AppendUint32(nil, 1)
	b = appendString(b, "c")
	vals := [][]byte{
		{tagNull},
		binary.LittleEndian.AppendUint64([]byte{tagInt}, 0),
		binary.LittleEndian.AppendUint64([]byte{tagInt}, 1),
		binary.LittleEndian.AppendUint64([]byte{tagInt}, 7),
		binary.LittleEndian.AppendUint64([]byte{tagInt}, uint64(1<<64-5)), // -5
		binary.LittleEndian.AppendUint64([]byte{tagFloat}, math.Float64bits(2.5)),
		binary.LittleEndian.AppendUint64([]byte{tagFloat}, math.Float64bits(3)),
		binary.LittleEndian.AppendUint64([]byte{tagBigint}, math.Float64bits(1<<60)),
		appendString([]byte{tagText}, "12"),
		appendString([]byte{tagText}, "true"),
		appendString([]byte{tagText}, "x"),
		appendString([]byte{tagBlob}, "ab"),
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(len(vals)))
	for _, v := range vals {
		b = append(b, v...)
	}
	r, err := decodeRows(b)
	if err != nil {
		t.Fatal(err)
	}
	dests := []func() any{
		func() any { return new(int64) }, func() any { return new(int) },
		func() any { return new(bool) }, func() any { return new(float64) },
		func() any { return new(string) },
	}
	hits := 0
	for row := 0; r.Next(); row++ {
		for _, mk := range dests {
			fast, slow := mk(), mk()
			if !scanColumn(r, 0, fast) {
				continue
			}
			hits++
			if err := sql.ConvertAssign(driver.ScanContext{}, slow, r.Value(0)); err != nil {
				t.Errorf("row %d into %T: scanColumn assigned, ConvertAssign failed: %v", row, fast, err)
				continue
			}
			if f, s := reflect.ValueOf(fast).Elem().Interface(), reflect.ValueOf(slow).Elem().Interface(); f != s {
				t.Errorf("row %d into %T: scanColumn %v, ConvertAssign %v", row, fast, f, s)
			}
		}
	}
	if hits != 15 {
		t.Errorf("scanColumn took %d cases, want 15", hits)
	}
}

func TestScanColumnAllocs(t *testing.T) {
	r, err := decodeRows(rowsRecord(1))
	if err != nil {
		t.Fatal(err)
	}
	r.Next()
	var id int64
	var title string
	var done bool
	got := testing.AllocsPerRun(100, func() {
		if !scanColumn(r, 0, &id) || !scanColumn(r, 1, &title) || !scanColumn(r, 2, &done) {
			t.Fatal("scanColumn did not take a common case")
		}
	})
	if got != 0 {
		t.Errorf("scanColumn allocates %v times per row, want 0", got)
	}
}
