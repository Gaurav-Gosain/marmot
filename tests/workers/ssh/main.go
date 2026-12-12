// An SSH echo server on Workers: ssh connects through a WebSocket at /ssh
// (run.sh). Each session echoes what the client sends until the client
// closes its side.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
	"unsafe"

	"github.com/Gaurav-Gosain/marmot/workers"
	"golang.org/x/crypto/ssh"
)

func main() {
	l, err := workers.Listen("/ssh")
	if err != nil {
		panic(err)
	}
	go serveSSH(l)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ssh over a WebSocket at /ssh")
	})
	// /deep?kb=N recurses until it has used N KiB of goroutine stack,
	// measured, so the same N holds in every build mode. It reports the
	// depth it reached. mock.mjs checks the default stack size with it,
	// and a stack overflow.
	http.HandleFunc("/deep", func(w http.ResponseWriter, r *http.Request) {
		kb, _ := strconv.Atoi(r.FormValue("kb"))
		depth := 0
		deep(0, uintptr(kb)<<10, &depth)
		fmt.Fprintln(w, "deep", kb, "depth", depth)
	})
	workers.Serve(nil)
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

// deep recurses until the stack below top has grown by want bytes. Each
// level keeps a 1 KiB array in its frame across the call below it (it
// reads the array at an index that call returns). top is 0 at the first
// level. *depth counts the levels.
//
//go:noinline
func deep(top, want uintptr, depth *int) byte {
	var buf [1024]byte
	for i := range buf {
		buf[i] = byte(i * i)
	}
	*depth++
	here := uintptr(unsafe.Pointer(&buf[0]))
	if top == 0 {
		top = here
	}
	if top-here >= want {
		return buf[7]
	}
	return buf[deep(top, want, depth)]
}
