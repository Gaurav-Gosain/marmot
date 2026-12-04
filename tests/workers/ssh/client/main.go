// client: an SSH client over standard input and output, for mock.mjs. It
// logs in with the key exchange in os.Args[2], opens a session, then sends
// os.Args[1] single bytes and checks the echo of each. On standard error it
// writes "mark NAME [MICROSECONDS]" at the start and the end of each phase.
package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
)

// stdio is a net.Conn over standard input and output.
type stdio struct{}

func (stdio) Read(p []byte) (int, error)       { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error)      { return os.Stdout.Write(p) }
func (stdio) Close() error                     { return os.Stdout.Close() }
func (stdio) LocalAddr() net.Addr              { return &net.UnixAddr{Name: "stdio"} }
func (stdio) RemoteAddr() net.Addr             { return &net.UnixAddr{Name: "stdio"} }
func (stdio) SetDeadline(time.Time) error      { return nil }
func (stdio) SetReadDeadline(time.Time) error  { return nil }
func (stdio) SetWriteDeadline(time.Time) error { return nil }

func mark(s string) { fmt.Fprintln(os.Stderr, "mark", s) }

func fail(what string, err error) {
	fmt.Fprintln(os.Stderr, what+":", err)
	os.Exit(1)
}

func main() {
	n, _ := strconv.Atoi(os.Args[1])
	cfg := &ssh.ClientConfig{User: "x", HostKeyCallback: ssh.InsecureIgnoreHostKey()}
	cfg.KeyExchanges = []string{os.Args[2]}
	mark("login-start")
	t := time.Now()
	c, chans, reqs, err := ssh.NewClientConn(stdio{}, "workers", cfg)
	if err != nil {
		fail("login", err)
	}
	cl := ssh.NewClient(c, chans, reqs)
	s, err := cl.NewSession()
	if err != nil {
		fail("session", err)
	}
	in, _ := s.StdinPipe()
	out, _ := s.StdoutPipe()
	if err := s.Shell(); err != nil {
		fail("shell", err)
	}
	mark("login-end " + strconv.FormatInt(time.Since(t).Microseconds(), 10))
	b := []byte{0}
	mark("keys-start")
	t = time.Now()
	for i := range n {
		want := byte('a' + i%26)
		b[0] = want
		if _, err := in.Write(b); err != nil {
			fail("send", err)
		}
		if _, err := io.ReadFull(out, b); err != nil {
			fail("echo", err)
		}
		if b[0] != want {
			fail("echo", fmt.Errorf("byte %d: got %q, want %q", i, b[0], want))
		}
	}
	mark("keys-end " + strconv.FormatInt(time.Since(t).Microseconds(), 10))
	in.Close()
	s.Close()
	cl.Close()
}
