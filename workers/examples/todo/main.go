// A todo list on D1: plain net/http and database/sql, built with
// marmot build -target workers. The D1 binding is DB.
//
// Every response has a Server-Timing header: d1 is the time spent waiting
// for D1, go the rest of the handler. When the Worker variable MARMOT_DEBUG
// is set, /debug/gc reports the collector's counters.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/marmot/workers"
	_ "github.com/Gaurav-Gosain/marmot/workers/d1"
)

var (
	// requests counts the requests this isolate served, for /debug/gc.
	requests atomic.Int64

	db     *sql.DB
	schema sync.Once
	errSch error
)

func main() {
	var err error
	if db, err = sql.Open("d1", "DB"); err != nil {
		panic(err)
	}
	http.HandleFunc("GET /{$}", timed(list))
	http.HandleFunc("POST /add", timed(add))
	http.HandleFunc("POST /toggle", timed(toggle))
	http.HandleFunc("GET /debug/gc", gcStats)
	workers.Serve(nil)
}

// timing collects the time a request waits for D1.
type timing struct{ d1 time.Duration }

type timingKey struct{}

// wait runs f, one D1 call, and adds its time to the request's d1 total.
func wait(ctx context.Context, f func() error) error {
	t0 := time.Now()
	err := f()
	if t, ok := ctx.Value(timingKey{}).(*timing); ok {
		t.d1 += time.Since(t0)
	}
	return err
}

func timed(h func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := &timing{}
		ctx := context.WithValue(r.Context(), timingKey{}, t)
		r = r.WithContext(ctx)
		t0 := time.Now()
		err := wait(ctx, func() error {
			schema.Do(func() {
				_, errSch = db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS todos (id INTEGER PRIMARY KEY, title TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0)")
			})
			return errSch
		})
		requests.Add(1)
		bw := &bufWriter{ResponseWriter: w, b: make([]byte, 0, 4096)}
		if err == nil {
			err = h(bw, r)
		}
		total := time.Since(t0)
		w.Header().Set("Server-Timing", fmt.Sprintf("d1;dur=%.3f, go;dur=%.3f", ms(t.d1), ms(total-t.d1)))
		if err != nil {
			http.Error(w, "the database failed", http.StatusInternalServerError)
			log.Print("todo: ", err)
			return
		}
		if bw.status != 0 {
			w.WriteHeader(bw.status)
		}
		w.Write(bw.b)
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// bufWriter holds the body in one byte buffer until the handler ends, so
// Server-Timing can go in the header.
type bufWriter struct {
	http.ResponseWriter
	b      []byte
	status int
}

func (w *bufWriter) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	return len(p), nil
}
func (w *bufWriter) WriteHeader(s int) { w.status = s }

type todo struct {
	id    int64
	title string
	done  bool
}

func list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var todos []todo
	err := wait(ctx, func() error {
		rows, err := db.QueryContext(ctx, "SELECT id, title, done FROM todos ORDER BY id DESC LIMIT 100")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t todo
			if err := rows.Scan(&t.id, &t.title, &t.done); err != nil {
				return err
			}
			todos = append(todos, t)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	bw := w.(*bufWriter)
	b := append(bw.b, `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Todo</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:36rem;margin:2rem auto;padding:0 1rem}li{list-style:none;margin:.25rem 0}form{display:inline}.done span{text-decoration:line-through;color:#777}button{font:inherit}</style>
<h1>Todo</h1><form method="post" action="/add"><input name="title" required maxlength="200" autofocus aria-label="New todo"> <button>Add</button></form><ul>`...)
	for _, t := range todos {
		b = append(b, "<li"...)
		mark := "Done"
		if t.done {
			b = append(b, " class=done"...)
			mark = "Undo"
		}
		b = append(b, `><form method="post" action="/toggle"><input type="hidden" name="id" value="`...)
		b = strconv.AppendInt(b, t.id, 10)
		b = append(b, `"><button>`...)
		b = append(b, mark...)
		b = append(b, "</button></form> <span>"...)
		b = appendEscaped(b, t.title)
		b = append(b, "</span></li>"...)
	}
	bw.b = append(b, "</ul></html>\n"...)
	return nil
}

// appendEscaped appends s to b with the five HTML special characters
// escaped, as html.EscapeString does.
func appendEscaped(b []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '<':
			b = append(b, "&lt;"...)
		case '>':
			b = append(b, "&gt;"...)
		case '&':
			b = append(b, "&amp;"...)
		case '\'':
			b = append(b, "&#39;"...)
		case '"':
			b = append(b, "&#34;"...)
		default:
			b = append(b, c)
		}
	}
	return b
}

func add(w http.ResponseWriter, r *http.Request) error {
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" || len(title) > 200 {
		http.Error(w, "a title has 1 to 200 characters", http.StatusBadRequest)
		return nil
	}
	ctx := r.Context()
	if err := wait(ctx, func() error {
		_, err := db.ExecContext(ctx, "INSERT INTO todos (title) VALUES (?)", title)
		return err
	}); err != nil {
		return err
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
	return nil
}

func toggle(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "no todo id", http.StatusBadRequest)
		return nil
	}
	ctx := r.Context()
	if err := wait(ctx, func() error {
		_, err := db.ExecContext(ctx, "UPDATE todos SET done = 1 - done WHERE id = ?", id)
		return err
	}); err != nil {
		return err
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
	return nil
}

func gcStats(w http.ResponseWriter, r *http.Request) {
	if workers.Env("MARMOT_DEBUG") == "" {
		http.NotFound(w, r)
		return
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	n := requests.Load()
	fmt.Fprintf(w, "{\"requests\":%d,\"mallocs\":%d,\"total_alloc\":%d,\"num_gc\":%d,\"pause_total_ns\":%d,\"heap_inuse\":%d,\"heap_sys\":%d,\"sys\":%d}\n", n, m.Mallocs, m.TotalAlloc, m.NumGC, m.PauseTotalNs, m.HeapInuse, m.HeapSys, m.Sys)
}
