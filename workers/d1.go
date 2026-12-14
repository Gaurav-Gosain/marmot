package workers

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"time"
	"unsafe"

	"github.com/Gaurav-Gosain/marmot/workers/internal/rowscan"
)

// A D1Database is a D1 binding: Cloudflare's SQLite database.
//
// D1 has no interactive transactions. Batch runs statements as one atomic
// unit instead. Integers come back from D1 as JavaScript numbers, so an
// integer above 2^53 has lost precision: Scan into an integer fails for
// such a value instead of giving a wrong one. Rows come back whole, so page
// large queries.
type D1Database struct{ binding string }

// D1 returns the D1 database bound to the Worker as binding.
func D1(binding string) D1Database { return D1Database{binding} }

// Result is what a statement that changes rows reports.
type Result struct {
	RowsAffected int64
	LastInsertID int64
}

// Stmt is one statement of a Batch.
type Stmt struct {
	SQL  string
	Args []any
}

// ErrNoRows is the error of Row.Scan when the query returned no row.
var ErrNoRows = errors.New("workers: no rows in result set")

// ErrNoTx is the error for a transaction: D1 has none. Use Batch.
var ErrNoTx = errors.New("workers: D1 has no interactive transactions: use D1(name).Batch")

// The modes of d1_query.
const (
	d1Rows = 0 // the rows, with the column names first
	d1Exec = 1 // the changes and the last row id
)

// Exec runs a statement that returns no rows.
func (db D1Database) Exec(ctx context.Context, sql string, args ...any) (Result, error) {
	b, err := db.call(ctx, d1Exec, sql, args)
	if err != nil {
		return Result{}, err
	}
	r, _, err := decodeResult(b)
	return r, err
}

// Query runs a statement that returns rows.
func (db D1Database) Query(ctx context.Context, sql string, args ...any) (*Rows, error) {
	b, err := db.call(ctx, d1Rows, sql, args)
	if err != nil {
		return nil, err
	}
	return decodeRows(b)
}

// QueryRow runs a statement that returns at most one row. Its error, if
// any, comes from the Row's Scan.
func (db D1Database) QueryRow(ctx context.Context, sql string, args ...any) *Row {
	rows, err := db.Query(ctx, sql, args...)
	return &Row{rows, err}
}

// Batch runs stmts as one atomic unit: when one fails, D1 rolls back all of
// them. It returns one Result per statement.
func (db D1Database) Batch(ctx context.Context, stmts []Stmt) ([]Result, error) {
	if !inWorker {
		return nil, ErrNotWorker
	}
	rec := binary.LittleEndian.AppendUint32(nil, uint32(len(stmts)))
	for i, s := range stmts {
		var err error
		if rec, err = appendStmt(rec, s.SQL, s.Args); err != nil {
			return nil, errors.New("workers: statement " + strconv.Itoa(i) + ": " + err.Error())
		}
	}
	b, err := await(ctx, d1Batch(db.binding, bytesPtr(rec), int32(len(rec))))
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(stmts))
	for len(b) > 0 {
		var r Result
		if r, b, err = decodeResult(b); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (db D1Database) call(ctx context.Context, mode int32, sql string, args []any) ([]byte, error) {
	if !inWorker {
		return nil, ErrNotWorker
	}
	rec, err := appendStmt(nil, sql, args)
	if err != nil {
		return nil, err
	}
	return await(ctx, d1Query(db.binding, bytesPtr(rec), int32(len(rec)), mode))
}

// ---- the D1 records ----
//
// A statement is its SQL (a string as in the request records), the number
// of arguments (u32) and the arguments. A value is a tag byte and its data:
// null; int (int64); float (float64 bits); text and blob (u32 length and
// bytes); and bigint, a float64 that holds an integer beyond 2^53, which
// has lost precision. Rows are the column count and names, the row count,
// and the values row by row. A result is changes and the last row id, two
// int64s.

const (
	tagNull   = 0
	tagInt    = 1
	tagFloat  = 2
	tagText   = 3
	tagBlob   = 4
	tagBigint = 5
)

// maxSafe is the largest integer a JavaScript number holds exactly.
const maxSafe = 1<<53 - 1

func appendStmt(b []byte, sql string, args []any) ([]byte, error) {
	b = appendString(b, sql)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(args)))
	for i, a := range args {
		var err error
		if b, err = appendValue(b, a); err != nil {
			return nil, errors.New("argument " + strconv.Itoa(i+1) + ": " + err.Error())
		}
	}
	return b, nil
}

func appendInt(b []byte, v int64) ([]byte, error) {
	if v > maxSafe || v < -maxSafe {
		return nil, errors.New("integer " + strconv.FormatInt(v, 10) + " is beyond 2^53, which D1 cannot hold exactly")
	}
	return binary.LittleEndian.AppendUint64(append(b, tagInt), uint64(v)), nil
}

func appendValue(b []byte, a any) ([]byte, error) {
	switch v := a.(type) {
	case nil:
		return append(b, tagNull), nil
	case int:
		return appendInt(b, int64(v))
	case int8:
		return appendInt(b, int64(v))
	case int16:
		return appendInt(b, int64(v))
	case int32:
		return appendInt(b, int64(v))
	case int64:
		return appendInt(b, v)
	case uint8:
		return appendInt(b, int64(v))
	case uint16:
		return appendInt(b, int64(v))
	case uint32:
		return appendInt(b, int64(v))
	case uint:
		if uint64(v) > maxSafe {
			return nil, errors.New("integer beyond 2^53")
		}
		return appendInt(b, int64(v))
	case uint64:
		if v > maxSafe {
			return nil, errors.New("integer beyond 2^53")
		}
		return appendInt(b, int64(v))
	case bool:
		if v {
			return appendInt(b, 1)
		}
		return appendInt(b, 0)
	case float32:
		return binary.LittleEndian.AppendUint64(append(b, tagFloat), math.Float64bits(float64(v))), nil
	case float64:
		return binary.LittleEndian.AppendUint64(append(b, tagFloat), math.Float64bits(v)), nil
	case string:
		return appendString(append(b, tagText), v), nil
	case []byte:
		if v == nil {
			return append(b, tagNull), nil
		}
		b = binary.LittleEndian.AppendUint32(append(b, tagBlob), uint32(len(v)))
		return append(b, v...), nil
	case time.Time:
		return appendString(append(b, tagText), v.UTC().Format(time.RFC3339Nano)), nil
	}
	return nil, errors.New("unsupported type: use nil, an integer, a float, a string, []byte, bool or time.Time")
}

// A value is one column of a row.
type value struct {
	tag byte
	n   uint64 // int64 or float64 bits
	s   string // text or blob: a substring of the whole record
}

// decodeValue decodes the value at the start of b. rec is the whole
// record as a string, and b is a suffix of it.
func decodeValue(rec string, b []byte) (value, []byte, error) {
	if len(b) < 1 {
		return value{}, nil, errRecord
	}
	v := value{tag: b[0]}
	b = b[1:]
	switch v.tag {
	case tagNull:
	case tagInt, tagFloat, tagBigint:
		if len(b) < 8 {
			return value{}, nil, errRecord
		}
		v.n = binary.LittleEndian.Uint64(b)
		b = b[8:]
	case tagText, tagBlob:
		if len(b) < 4 || uint32(len(b)-4) < binary.LittleEndian.Uint32(b) {
			return value{}, nil, errRecord
		}
		n := binary.LittleEndian.Uint32(b)
		at := len(rec) - len(b) + 4
		v.s = rec[at : at+int(n)]
		b = b[4+n:]
	default:
		return value{}, nil, errRecord
	}
	return v, b, nil
}

func decodeResult(b []byte) (Result, []byte, error) {
	if len(b) < 16 {
		return Result{}, nil, errRecord
	}
	return Result{int64(binary.LittleEndian.Uint64(b)), int64(binary.LittleEndian.Uint64(b[8:]))}, b[16:], nil
}

// decodeRows decodes a rows record. It owns b: b comes fresh from the
// host and nothing writes to it, so the text values are substrings of b
// itself, with no copy per value. A string scanned from the rows keeps the
// whole record alive.
func decodeRows(b []byte) (*Rows, error) {
	if len(b) < 4 {
		return nil, errRecord
	}
	rec := unsafe.String(unsafe.SliceData(b), len(b))
	nc := int(binary.LittleEndian.Uint32(b))
	b = b[4:]
	r := &Rows{cols: make([]string, nc), i: -1}
	var err error
	for i := range r.cols {
		if r.cols[i], b, err = readString(b); err != nil {
			return nil, err
		}
	}
	if len(b) < 4 {
		return nil, errRecord
	}
	nr := int(binary.LittleEndian.Uint32(b))
	b = b[4:]
	r.vals = make([]value, 0, nr*nc)
	for range nr * nc {
		var v value
		if v, b, err = decodeValue(rec, b); err != nil {
			return nil, err
		}
		r.vals = append(r.vals, v)
	}
	return r, nil
}

// Rows is the result of a query. D1 returns all rows at once, so Next never
// waits.
type Rows struct {
	cols []string
	vals []value // row by row
	i    int     // the current row, -1 before the first Next
	err  error
}

// Columns returns the names of the columns.
func (r *Rows) Columns() []string { return r.cols }

// Next moves to the next row and reports whether there is one.
func (r *Rows) Next() bool {
	if r.err != nil || len(r.cols) == 0 || (r.i+1)*len(r.cols) >= len(r.vals) {
		return false
	}
	r.i++
	return true
}

// Err returns the error that stopped Next, if any.
func (r *Rows) Err() error { return r.err }

// Close releases the rows.
func (r *Rows) Close() error {
	r.vals = nil
	return nil
}

// Scan copies the current row into dest, one pointer per column: *int64,
// *int, *float64, *string, *[]byte, *bool, *time.Time (from text in RFC
// 3339) or *any. NULL scans only into *any (as nil).
func (r *Rows) Scan(dest ...any) error {
	if r.i < 0 || r.vals == nil {
		return errors.New("workers: Scan without a row: call Next first")
	}
	if len(dest) != len(r.cols) {
		return errors.New("workers: Scan wants " + strconv.Itoa(len(r.cols)) + " destinations, not " + strconv.Itoa(len(dest)))
	}
	row := r.vals[r.i*len(r.cols):]
	for i, d := range dest {
		if err := scanValue(row[i], d); err != nil {
			return errors.New("workers: column " + r.cols[i] + ": " + err.Error())
		}
	}
	return nil
}

// Value returns column i of the current row as nil, int64, float64, string
// or []byte. An integer beyond 2^53 comes back as a float64.
func (r *Rows) Value(i int) any {
	if r.i < 0 || r.vals == nil || i < 0 || i >= len(r.cols) {
		return nil
	}
	return r.vals[r.i*len(r.cols)+i].any()
}

func init() { rowscan.Column = scanColumn }

// scanColumn is rowscan.Column: the cases where database/sql assigns the
// value unchanged.
func scanColumn(rows any, i int, dest any) bool {
	r := rows.(*Rows)
	if r.i < 0 || r.vals == nil || i < 0 || i >= len(r.cols) {
		return false
	}
	v := r.vals[r.i*len(r.cols)+i]
	switch d := dest.(type) {
	case *int64:
		if v.tag == tagInt {
			*d = int64(v.n)
			return true
		}
	case *int:
		if v.tag == tagInt {
			*d = int(int64(v.n))
			return true
		}
	case *bool:
		if v.tag == tagInt && v.n <= 1 {
			*d = v.n == 1
			return true
		}
	case *float64:
		if v.tag == tagFloat {
			*d = math.Float64frombits(v.n)
			return true
		}
	case *string:
		if v.tag == tagText {
			*d = v.s
			return true
		}
	}
	return false
}

func (v value) any() any {
	switch v.tag {
	case tagInt:
		return int64(v.n)
	case tagFloat, tagBigint:
		return math.Float64frombits(v.n)
	case tagText:
		return v.s
	case tagBlob:
		return []byte(v.s)
	}
	return nil
}

var errNull = errors.New("the value is NULL: scan into *any, or use a sql.Null type through database/sql")

func (v value) int() (int64, error) {
	switch v.tag {
	case tagInt:
		return int64(v.n), nil
	case tagBigint:
		return 0, errors.New("integer beyond 2^53 lost precision in D1: scan into *float64")
	case tagFloat:
		f := math.Float64frombits(v.n)
		if f != math.Trunc(f) || math.Abs(f) > maxSafe {
			return 0, errors.New("float " + strconv.FormatFloat(f, 'g', -1, 64) + " is not an integer")
		}
		return int64(f), nil
	case tagText:
		return strconv.ParseInt(v.s, 10, 64)
	case tagNull:
		return 0, errNull
	}
	return 0, errors.New("a blob is not an integer")
}

func scanValue(v value, d any) error {
	switch d := d.(type) {
	case *any:
		*d = v.any()
		return nil
	case *int64:
		n, err := v.int()
		*d = n
		return err
	case *int:
		n, err := v.int()
		*d = int(n)
		return err
	case *bool:
		n, err := v.int()
		*d = n != 0
		return err
	case *float64:
		switch v.tag {
		case tagInt:
			*d = float64(int64(v.n))
		case tagFloat, tagBigint:
			*d = math.Float64frombits(v.n)
		case tagText:
			f, err := strconv.ParseFloat(v.s, 64)
			*d = f
			return err
		case tagNull:
			return errNull
		default:
			return errors.New("a blob is not a float")
		}
		return nil
	case *string:
		switch v.tag {
		case tagText, tagBlob:
			*d = v.s
		case tagInt:
			*d = strconv.FormatInt(int64(v.n), 10)
		case tagFloat, tagBigint:
			*d = strconv.FormatFloat(math.Float64frombits(v.n), 'g', -1, 64)
		default:
			return errNull
		}
		return nil
	case *[]byte:
		switch v.tag {
		case tagText, tagBlob:
			*d = []byte(v.s)
		case tagNull:
			*d = nil
		default:
			return errors.New("a number is not bytes")
		}
		return nil
	case *time.Time:
		if v.tag != tagText {
			return errors.New("a time is stored as text in RFC 3339")
		}
		t, err := time.Parse(time.RFC3339Nano, v.s)
		*d = t
		return err
	}
	return errors.New("unsupported Scan destination")
}

// Row is the result of QueryRow.
type Row struct {
	rows *Rows
	err  error
}

// Scan copies the first row into dest, or returns ErrNoRows.
func (r *Row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if !r.rows.Next() {
		return ErrNoRows
	}
	return r.rows.Scan(dest...)
}

// Err returns the error of the query, if any.
func (r *Row) Err() error { return r.err }
