// A Worker that checks the D1 binding DB, through workers.D1 and through
// database/sql: tests/wasm/workers/harness.mjs runs it against a mock D1 on
// node:sqlite. GET /check prints one line per check.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime/metrics"
	"time"

	"github.com/Gaurav-Gosain/marmot/workers"
	_ "github.com/Gaurav-Gosain/marmot/workers/d1"
)

func main() {
	http.HandleFunc("/check", check)
	workers.Serve(nil)
}

func check(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	db := workers.D1("DB")
	say := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }
	fail := func(what string, err error) { say("%s: %v", what, err) }

	// The GOGC Worker var reaches the runtime; other vars do not reach
	// the environment.
	gogc := []metrics.Sample{{Name: "/gc/gogc:percent"}}
	metrics.Read(gogc)
	say("gogc: %d, OTHER set: %v", gogc[0].Value.Uint64(), os.Getenv("OTHER") != "")

	_, err := db.Exec(ctx, "CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, n INTEGER, f REAL, b BLOB, at TEXT)")
	say("create: %v", err)
	at := time.Date(2026, 12, 11, 10, 30, 0, 0, time.UTC)
	res, err := db.Exec(ctx, "INSERT INTO t (name, n, f, b, at) VALUES (?, ?, ?, ?, ?)", "héllo", 42, 2.5, []byte{0, 1, 255}, at)
	say("insert: %+v %v", res, err)
	res, err = db.Exec(ctx, "INSERT INTO t (name, n, f, b) VALUES (?, ?, ?, ?)", nil, int64(1)<<53-1, nil, nil)
	say("insert nulls: %+v %v", res, err)
	_, err = db.Exec(ctx, "INSERT INTO t (n) VALUES (?)", int64(1)<<53)
	say("insert 2^53: %v", err)

	rows, err := db.Query(ctx, "SELECT id, name, n, f, b, at FROM t ORDER BY id")
	if err != nil {
		fail("query", err)
		return
	}
	say("columns: %v", rows.Columns())
	for rows.Next() {
		var id, n int64
		var name, b, f, at any
		if err := rows.Scan(&id, &name, &n, &f, &b, &at); err != nil {
			fail("scan", err)
			continue
		}
		say("row: %d %#v %d %#v %#v %#v", id, name, n, f, b, at)
	}
	var tm time.Time
	var fl float64
	var bs []byte
	err = db.QueryRow(ctx, "SELECT at, f, b FROM t WHERE id = ?", 1).Scan(&tm, &fl, &bs)
	say("typed: %v %v %v %v", tm.Equal(at), fl, bs, err)
	var s string
	err = db.QueryRow(ctx, "SELECT name FROM t WHERE id = ?", 99).Scan(&s)
	say("no row: %v", errors.Is(err, workers.ErrNoRows))
	err = db.QueryRow(ctx, "SELECT name FROM t WHERE id = ?", 2).Scan(&s)
	say("null into string: %v", err)

	// A value D1 holds beyond 2^53 (it can come from SQL itself) lost
	// precision: an integer Scan fails, a float Scan works.
	var big int64
	err = db.QueryRow(ctx, "SELECT 9007199254740993").Scan(&big)
	say("big into int64: %v", err)
	err = db.QueryRow(ctx, "SELECT 9007199254740993").Scan(&fl)
	say("big into float64: %v %v", fl, err)

	_, err = db.Query(ctx, "SELECT nope FROM t")
	say("bad sql fails: %v", err != nil)

	// Batch: atomic. The second batch fails at its last statement, so its
	// first insert is rolled back.
	rs, err := db.Batch(ctx, []workers.Stmt{
		{SQL: "INSERT INTO t (name) VALUES (?)", Args: []any{"a"}},
		{SQL: "UPDATE t SET n = n + 1 WHERE n IS NOT NULL"},
	})
	say("batch: %+v %v", rs, err)
	_, err = db.Batch(ctx, []workers.Stmt{
		{SQL: "INSERT INTO t (name) VALUES (?)", Args: []any{"rolled back"}},
		{SQL: "INSERT INTO nope VALUES (1)"},
	})
	var count int
	db.QueryRow(ctx, "SELECT count(*) FROM t WHERE name = 'rolled back'").Scan(&count)
	say("failed batch: %v, rows kept %d", err != nil, count)

	// database/sql.
	sdb, err := sql.Open("d1", "DB")
	if err != nil {
		fail("sql.Open", err)
		return
	}
	defer sdb.Close()
	sr, err := sdb.ExecContext(ctx, "INSERT INTO t (name, n) VALUES (?, ?)", "sql", 7)
	if err != nil {
		fail("sql exec", err)
	} else {
		id, _ := sr.LastInsertId()
		ra, _ := sr.RowsAffected()
		say("sql exec: id %d rows %d", id, ra)
	}
	var ns sql.NullString
	var nf sql.NullFloat64
	err = sdb.QueryRowContext(ctx, "SELECT name, f FROM t WHERE id = ?", 2).Scan(&ns, &nf)
	say("sql nulls: %+v %+v %v", ns, nf, err)
	// The batch above made row 2's n 2^53, beyond what D1 holds exactly:
	// database/sql gets a float64, which does not scan into an int64.
	var n64 int64
	err = sdb.QueryRowContext(ctx, "SELECT n FROM t WHERE id = ?", 2).Scan(&n64)
	say("sql big into int64 fails: %v", err != nil)
	srows, err := sdb.QueryContext(ctx, "SELECT name FROM t WHERE name IS NOT NULL ORDER BY id")
	if err != nil {
		fail("sql query", err)
	} else {
		var names []string
		for srows.Next() {
			var s string
			srows.Scan(&s)
			names = append(names, s)
		}
		say("sql names: %q %v", names, srows.Err())
		srows.Close()
	}
	st, err := sdb.PrepareContext(ctx, "SELECT n FROM t WHERE name = ?")
	if err == nil {
		var n int
		err = st.QueryRowContext(ctx, "sql").Scan(&n)
		st.Close()
		say("sql prepared: %d %v", n, err)
	}
	_, err = sdb.BeginTx(ctx, nil)
	say("sql tx: %v", err)
	err = sdb.QueryRowContext(ctx, "SELECT 1 WHERE 0").Scan(&count)
	say("sql no rows: %v", errors.Is(err, sql.ErrNoRows))

	// The binding must exist.
	_, err = workers.D1("MISSING").Exec(ctx, "SELECT 1")
	say("missing binding: %v", err)

	// A cancelled context ends the wait.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	_, err = db.Exec(cctx, "SELECT 1")
	say("cancelled: %v", errors.Is(err, context.Canceled))
	io.WriteString(w, "done\n")
}
