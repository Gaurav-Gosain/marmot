package pkgdoc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Serve builds the site into opt.Out, serves it on addr and rebuilds it
// when a Go file of a documented package changes. Open pages reload after
// each rebuild. It returns when ctx ends or the server fails.
func Serve(ctx context.Context, addr string, cfg LoadConfig, opt Options, log io.Writer) error {
	s := &server{cfg: cfg, opt: opt, log: log, subs: map[chan struct{}]bool{}}
	if err := s.build(); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(log, "marmot doc: serving http://%s/\n", hostPort(ln.Addr()))
	srv := &http.Server{Handler: s}
	go s.watch(ctx)
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	if err := srv.Serve(ln); err != http.ErrServerClosed {
		return err
	}
	return nil
}

func hostPort(a net.Addr) string {
	host, port, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	if host == "::" || host == "0.0.0.0" || host == "" {
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}

type server struct {
	cfg  LoadConfig
	opt  Options
	log  io.Writer
	mu   sync.Mutex
	dirs []string // package directories to watch
	subs map[chan struct{}]bool
}

func (s *server) build() error {
	start := time.Now()
	pkgs, err := Load(s.cfg)
	if err != nil {
		return err
	}
	if err := Generate(pkgs, s.opt); err != nil {
		return err
	}
	var dirs []string
	for _, p := range pkgs {
		if p.Dir != "" {
			dirs = append(dirs, p.Dir)
		}
	}
	s.mu.Lock()
	s.dirs = dirs
	for c := range s.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
	fmt.Fprintf(s.log, "marmot doc: built %d packages in %v\n", len(pkgs), time.Since(start).Round(time.Millisecond))
	return nil
}

// watch polls the package directories and rebuilds after a change.
func (s *server) watch(ctx context.Context) {
	last := s.stamp()
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := s.stamp()
		if now == last {
			continue
		}
		last = now
		if err := s.build(); err != nil {
			fmt.Fprintf(s.log, "marmot doc: %v\n", err)
		}
		last = s.stamp()
	}
}

// stamp sums the names, sizes and modification times of the Go files of
// the watched directories.
func (s *server) stamp() string {
	s.mu.Lock()
	dirs := s.dirs
	s.mu.Unlock()
	var b strings.Builder
	for _, d := range dirs {
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !strings.HasSuffix(e.Name(), ".go") {
				continue
			}
			if fi, err := e.Info(); err == nil {
				fmt.Fprintf(&b, "%s/%s %d %d\n", d, e.Name(), fi.Size(), fi.ModTime().UnixNano())
			}
		}
	}
	return b.String()
}

const liveScript = `<script>new EventSource("/_marmot_doc/events").onmessage=function(){location.reload()}</script>`

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/_marmot_doc/events" {
		s.events(w, r)
		return
	}
	name := filepath.Join(s.opt.Out, filepath.FromSlash(filepath.Clean("/"+r.URL.Path)))
	if fi, err := os.Stat(name); err == nil && fi.IsDir() {
		name = filepath.Join(name, "index.html")
	}
	if !strings.HasSuffix(name, ".html") {
		http.ServeFile(w, r, name)
		return
	}
	b, err := os.ReadFile(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b = bytes.Replace(b, []byte("</body>"), []byte(liveScript+"</body>"), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

// events sends a message to the page after each rebuild.
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	c := make(chan struct{}, 1)
	s.mu.Lock()
	s.subs[c] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, c)
		s.mu.Unlock()
	}()
	fmt.Fprint(w, ": connected\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-c:
			fmt.Fprint(w, "data: reload\n\n")
			fl.Flush()
		}
	}
}
