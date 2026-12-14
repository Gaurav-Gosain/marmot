// An SSH echo server on Workers: ssh connects through a WebSocket at /ssh
// (run.sh). Each session echoes what the client sends until the client
// closes its side.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/marmot/workers"
	"golang.org/x/crypto/ssh"
)

func main() {
	l, err := workers.Listen("/ssh")
	if err != nil {
		panic(err)
	}
	go serveSSH(l)
	ll, err := workers.Listen("/later")
	if err != nil {
		panic(err)
	}
	go serveLater(ll)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ssh over a WebSocket at /ssh")
	})
	// /deep?n=N recurses N levels, each with a 1 KiB array in its frame.
	// A level takes about 2.7 KiB or more of wasm stack in dev and in
	// -release, so 32 levels need more than 64 KiB and fit in 256 KiB.
	// mock.mjs checks the default stack size with it, and a stack overflow.
	// /wait?k=K waits until /release?k=K&how=HOW closes gate K: at once
	// (now), from a timer after the release request has ended (later), or
	// after a KV write that the release request started and did not wait
	// for (kv). The waiting request is released inside another request's
	// event, which workerd does not let answer it.
	http.HandleFunc("/wait", func(w http.ResponseWriter, r *http.Request) {
		<-gate(r.FormValue("k"))
		fmt.Fprintln(w, "released", r.FormValue("k"))
	})
	http.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		c := gate(r.FormValue("k"))
		switch how := r.FormValue("how"); how {
		case "later":
			time.AfterFunc(300*time.Millisecond, func() { close(c) })
		case "kv":
			go func() {
				if err := workers.KV("KV").Put(context.Background(), "release", []byte("x"), 0); err != nil {
					fmt.Println("release: kv:", err)
				}
				close(c)
			}()
		default:
			close(c)
		}
		fmt.Fprintln(w, "release", r.FormValue("k"))
	})
	// /hang?k=K waits until its client goes away (its context ends), at
	// most 20 s; /state?k=K tells which came first. edge.sh checks it on
	// workers.dev.
	http.HandleFunc("/hang", func(w http.ResponseWriter, r *http.Request) {
		k := r.FormValue("k")
		setState(k, "waiting")
		select {
		case <-r.Context().Done():
			setState(k, "cancelled")
		case <-time.After(20 * time.Second):
			setState(k, "timed out")
		}
	})
	// /later?k=K&ms=N answers at once and runs a time.AfterFunc of N ms
	// (default 1000) after the response: /state?k=K then tells how late it
	// ran.
	http.HandleFunc("/later", func(w http.ResponseWriter, r *http.Request) {
		k := r.FormValue("k")
		d := time.Second
		if ms, err := strconv.Atoi(r.FormValue("ms")); err == nil && ms > 0 {
			d = time.Duration(ms) * time.Millisecond
		}
		set := time.Now()
		setState(k, "set")
		time.AfterFunc(d, func() {
			late := time.Since(set) - d
			if late < 500*time.Millisecond {
				setState(k, "on time")
			} else {
				setState(k, "late "+late.Round(100*time.Millisecond).String())
			}
		})
	})
	// /sum?k=K reads the request body as a stream into SHA-256 and answers
	// with its length, its hash, the ContentLength Go saw and the
	// runtime's Sys and HeapInuse after the read. /state?k=K shows
	// "reading" while it reads, then "done" or the read's error.
	http.HandleFunc("/sum", func(w http.ResponseWriter, r *http.Request) {
		// Not FormValue: for a form content type it reads the body.
		k := r.URL.Query().Get("k")
		setState(k, "reading")
		h := sha256.New()
		n, err := io.Copy(h, r.Body)
		if err != nil {
			if r.Context().Err() != nil {
				setState(k, "cancelled")
			} else {
				setState(k, "error: "+err.Error())
			}
			return
		}
		setState(k, "done")
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		fmt.Fprintf(w, "bytes %d sha256 %x len %d sys %d heap %d\n", n, h.Sum(nil), r.ContentLength, ms.Sys, ms.HeapInuse)
	})
	http.HandleFunc("/state", func(w http.ResponseWriter, r *http.Request) {
		gateMu.Lock()
		defer gateMu.Unlock()
		fmt.Fprintln(w, states[r.FormValue("k")])
	})
	http.HandleFunc("/deep", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.FormValue("n"))
		fmt.Fprintln(w, "deep", n, deep(n))
	})
	// Cron triggers (run.sh: wrangler dev --test-scheduled). "1 1 1 1 1"
	// fails with an error and "2 2 2 2 2" panics. Any other cron writes
	// its scheduled time to KV, sleeps 1 s, reads it back and sets state
	// "cron" to "ran CRON kv same" (or "kv differs"). With the var
	// CRON_KV=off (edge.sh, no KV binding) it only sleeps: "ran CRON".
	workers.OnSchedule(func(ctx context.Context, e workers.ScheduledEvent) error {
		switch e.Cron {
		case "1 1 1 1 1":
			return errors.New("cron says no")
		case "2 2 2 2 2":
			panic("cron panics")
		}
		if workers.Env("CRON_KV") == "off" {
			time.Sleep(time.Second)
			setState("cron", "ran "+e.Cron)
			return nil
		}
		t := strconv.FormatInt(e.Time.UnixMilli(), 10)
		kv := workers.KV("KV")
		if err := kv.Put(ctx, "cron", []byte(t), 0); err != nil {
			setState("cron", "error: "+err.Error())
			return err
		}
		time.Sleep(time.Second)
		v, err := kv.Get(ctx, "cron")
		if err != nil {
			setState("cron", "error: "+err.Error())
			return err
		}
		same := "same"
		if string(v) != t {
			same = "differs"
		}
		setState("cron", "ran "+e.Cron+" kv "+same)
		return nil
	})
	workers.Serve(nil)
}

var (
	gateMu sync.Mutex
	gates  = map[string]chan struct{}{}
	states = map[string]string{}
)

// setState records the state of /hang?k=K or /later?k=K and prints it:
// edge.sh reads the line in wrangler tail.
func setState(k, s string) {
	gateMu.Lock()
	states[k] = s
	gateMu.Unlock()
	fmt.Println("state " + k + ": " + s)
}

// gate returns the channel named k.
func gate(k string) chan struct{} {
	gateMu.Lock()
	defer gateMu.Unlock()
	c := gates[k]
	if c == nil {
		c = make(chan struct{})
		gates[k] = c
	}
	return c
}

func config() *ssh.ServerConfig {
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	var signer ssh.Signer
	if pem := workers.Env("SSH_HOST_KEY"); pem != "" {
		s, err := ssh.ParsePrivateKey([]byte(pem))
		if err != nil {
			panic(err)
		}
		signer = s
	} else {
		// No key in the Worker's secrets: one per isolate. Random values
		// are only allowed in a request, so not in an initializer.
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		signer, _ = ssh.NewSignerFromKey(key)
	}
	cfg.AddHostKey(signer)
	return cfg
}

func serveSSH(l net.Listener) {
	var cfg *ssh.ServerConfig
	for {
		c, err := l.Accept()
		if err != nil {
			fmt.Println("accept:", err)
			return
		}
		if cfg == nil {
			cfg = config()
			go tick()
		}
		go handle(c, cfg)
	}
}

// serveLater serves the WebSockets of /later (run.sh, object mode). A
// message "set MS" starts a time.AfterFunc of MS ms, answers "set" and
// closes. The timer records "on time" or how late it ran under the key
// "object". A message "state" answers that record. With no event in the
// object after the "set", only the object's alarm can run the timer on
// time.
func serveLater(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			fmt.Println("accept:", err)
			return
		}
		go func() {
			defer c.Close()
			b := make([]byte, 64)
			n, err := c.Read(b)
			if err != nil {
				return
			}
			msg := string(b[:n])
			if msg == "state" {
				gateMu.Lock()
				s := states["object"]
				gateMu.Unlock()
				io.WriteString(c, s)
				return
			}
			ms, err := strconv.Atoi(strings.TrimPrefix(msg, "set "))
			if err != nil || ms <= 0 {
				io.WriteString(c, "bad message")
				return
			}
			d := time.Duration(ms) * time.Millisecond
			set := time.Now()
			setState("object", "set")
			time.AfterFunc(d, func() {
				late := time.Since(set) - d
				if late < 1500*time.Millisecond {
					setState("object", "on time")
				} else {
					setState("object", "late "+late.Round(100*time.Millisecond).String())
				}
			})
			io.WriteString(c, "set")
		}()
	}
}

// tick runs a timer whose period is not a whole number of milliseconds,
// as Bubble Tea's 60 fps renderer does. mock.mjs counts the timeouts that
// the host sets while the program idles: a host that calls Go before the
// timer is due calls it again and again.
func tick() {
	t := time.NewTicker(16700 * time.Microsecond)
	for range t.C {
	}
}

func handle(c net.Conn, cfg *ssh.ServerConfig) {
	t := time.Now()
	sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		fmt.Println("handshake:", err)
		return
	}
	fmt.Printf("ssh: %s logged in (%s, handshake %v wall)\n", sc.User(), sc.ClientVersion(), time.Since(t))
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			nc.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go func() {
			for r := range creqs {
				switch r.Type {
				case "pty-req", "shell", "exec", "window-change", "env":
					r.Reply(true, nil)
				default:
					r.Reply(false, nil)
				}
			}
		}()
		go func() {
			n, _ := io.Copy(ch, ch)
			fmt.Printf("ssh: session echoed %d bytes\n", n)
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			ch.Close()
		}()
	}
}

// deep recurses n levels. Each level reads its array at an index that the
// call below it returns, so the array stays in the frame across the call.
// (Its address is not taken: an address-taken array moves to the heap.)
//
//go:noinline
func deep(n int) byte {
	var buf [1024]byte
	for i := range buf {
		buf[i] = byte(n*31 + i*i)
	}
	if n <= 0 {
		return buf[7]
	}
	return buf[deep(n-1)]
}
