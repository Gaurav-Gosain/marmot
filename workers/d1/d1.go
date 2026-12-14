// Package d1 is a database/sql driver for Cloudflare D1, for programs
// built with marmot build -target workers. The data source name is the
// name of the Worker's D1 binding:
//
//	import _ "github.com/Gaurav-Gosain/marmot/workers/d1"
//
//	db, err := sql.Open("d1", "DB")
//
// D1 has no interactive transactions: BeginTx returns workers.ErrNoTx. Use
// workers.D1(name).Batch to run statements as one atomic unit. Outside a
// Worker every call returns workers.ErrNotWorker.
package d1

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"

	"github.com/Gaurav-Gosain/marmot/workers"
	"github.com/Gaurav-Gosain/marmot/workers/internal/rowscan"
)

func init() { sql.Register("d1", Driver{}) }

// Driver is the d1 driver.
type Driver struct{}

// Open returns a connection to the D1 binding name.
func (Driver) Open(name string) (driver.Conn, error) { return &conn{workers.D1(name)}, nil }

type conn struct{ db workers.D1Database }

func (c *conn) Prepare(query string) (driver.Stmt, error) { return &stmt{c, query}, nil }
func (c *conn) Close() error                              { return nil }
func (c *conn) Begin() (driver.Tx, error)                 { return nil, workers.ErrNoTx }

func (c *conn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return nil, workers.ErrNoTx
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	r, err := c.db.Exec(ctx, query, values(args)...)
	if err != nil {
		return nil, err
	}
	return result{r}, nil
}

func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	r, err := c.db.Query(ctx, query, values(args)...)
	if err != nil {
		return nil, err
	}
	return &rows{r}, nil
}

func values(args []driver.NamedValue) []any {
	vs := make([]any, len(args))
	for i, a := range args {
		vs[i] = a.Value
	}
	return vs
}

type stmt struct {
	c     *conn
	query string
}

func (s *stmt) Close() error  { return nil }
func (s *stmt) NumInput() int { return -1 }

func (s *stmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.c.ExecContext(context.Background(), s.query, named(args))
}

func (s *stmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.c.QueryContext(context.Background(), s.query, named(args))
}

func (s *stmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	return s.c.ExecContext(ctx, s.query, args)
}

func (s *stmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.c.QueryContext(ctx, s.query, args)
}

func named(args []driver.Value) []driver.NamedValue {
	n := make([]driver.NamedValue, len(args))
	for i, a := range args {
		n[i] = driver.NamedValue{Ordinal: i + 1, Value: a}
	}
	return n
}

type result struct{ r workers.Result }

func (r result) LastInsertId() (int64, error) { return r.r.LastInsertID, nil }
func (r result) RowsAffected() (int64, error) { return r.r.RowsAffected, nil }

type rows struct{ r *workers.Rows }

func (r *rows) Columns() []string { return r.r.Columns() }
func (r *rows) Close() error      { return r.r.Close() }

// NextRow and ScanColumn make rows a driver.RowsColumnScanner: database/sql
// then scans each column straight into its destination. The common cases
// copy the value with no allocation. The others go through
// sql.ConvertAssign, as the values of Next do.
func (r *rows) NextRow() error {
	if !r.r.Next() {
		if err := r.r.Err(); err != nil {
			return err
		}
		return io.EOF
	}
	return nil
}

func (r *rows) ScanColumn(ctx driver.ScanContext, i int, dest any) error {
	if rowscan.Column(r.r, i, dest) {
		return nil
	}
	return sql.ConvertAssign(ctx, dest, r.r.Value(i))
}

func (r *rows) Next(dest []driver.Value) error {
	if !r.r.Next() {
		if err := r.r.Err(); err != nil {
			return err
		}
		return io.EOF
	}
	for i := range dest {
		dest[i] = r.r.Value(i)
	}
	return nil
}

var (
	_ driver.ExecerContext     = (*conn)(nil)
	_ driver.QueryerContext    = (*conn)(nil)
	_ driver.ConnBeginTx       = (*conn)(nil)
	_ driver.StmtExecContext   = (*stmt)(nil)
	_ driver.StmtQueryContext  = (*stmt)(nil)
	_ driver.RowsColumnScanner = (*rows)(nil)
)
