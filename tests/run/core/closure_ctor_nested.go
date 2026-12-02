// Extract builds a closure that wraps a transport in another closure, which captures Extract's parameters.
// Called directly, and from inside a closure that returns before the wrapped transport runs (gh
// pkg/cmd/factory TestSSOURL: the constructor's closure was built in the dead frame of that closure, so the
// inner closure read a dead name and dest).
package main

import (
	"fmt"
	"strings"
)

type Tripper interface{ Trip(s string) (map[string]string, error) }

type funcTripper struct {
	trip func(string) (map[string]string, error)
}

func (f funcTripper) Trip(s string) (map[string]string, error) { return f.trip(s) }

func Extract(name string, dest *string) func(Tripper) Tripper {
	return func(tr Tripper) Tripper {
		return &funcTripper{trip: func(s string) (map[string]string, error) {
			res, err := tr.Trip(s)
			if err == nil {
				if v := res[strings.ToLower(name)]; v != "" {
					*dest = v
				}
			}
			return res, err
		}}
	}
}

type Base struct{}

func (Base) Trip(s string) (map[string]string, error) { return map[string]string{"x-sso": s}, nil }

var global string

var sink [4096]byte

//go:noinline
func clobber(n int) int {
	var a [2048]byte
	for i := range a {
		a[i] = byte(i * n)
	}
	copy(sink[:], a[:])
	return int(a[7])
}

func direct() string {
	var local string
	t := Extract("X-SSO", &local)(Base{})
	t.Trip("direct")
	return local
}

func viaClosure(agent string) func() (Tripper, error) {
	return func() (Tripper, error) {
		var t Tripper = Base{}
		t = Extract("X-SSO", &global)(t)
		_ = agent
		return t, nil
	}
}

func main() {
	fmt.Println("direct:", direct())
	t, _ := viaClosure("")()
	clobber(3)
	t.Trip("closure")
	fmt.Println("closure:", global)
	var local string
	mk := func() func() Tripper {
		return func() Tripper { return Extract("X-SSO", &local)(Base{}) }
	}
	f := mk()()
	clobber(5)
	f.Trip("nested")
	fmt.Println("nested:", local)
}
