package ssacheck

import (
	"testing"

	"golang.org/x/tools/go/ssa"
)

const bufSrc = `package p

var gs string
var gb []byte

func local(b []byte) int { s := string(b); return len(s) }

func kept(b []byte) { gs = string(b) }

func keptBytes(s string) { gb = []byte(s) }

func written(s string) byte { b := []byte(s); b[0] = 1; return b[0] }

func made(n int) int { b := make([]int, n); b[0] = 1; return len(b) }

func madeKept(n int) { gb = make([]byte, n) }

func minKept(b []byte) { gs = min(string(b), "z") }

func maxLocal(b []byte) int { return len(max(string(b), "z")) }

func loopPhi(xs []string) int {
	var last []byte
	n := 0
	for _, s := range xs {
		b := []byte(s)
		if last != nil {
			n += len(last)
		}
		last = b
	}
	return n
}
`

// The compiler's rule disabled: every string and byte conversion and every make is put in a
// frame buffer.
func TestFrameBuffers(t *testing.T) {
	pkg := buildSSA(t, bufSrc)
	env := &Env{Summaries: true, XPkg: true, Ext: true, Devirt1: true, CtorSlot: true,
		BodyLinks: func(*ssa.Function) bool { return true }}
	for _, c := range []struct {
		fn     string
		reject bool
	}{
		{"local", false}, {"kept", true}, {"keptBytes", true}, {"written", false},
		{"made", false}, {"madeKept", true}, {"loopPhi", true},
		{"minKept", true}, {"maxLocal", false},
	} {
		fn := pkg.Func(c.fn)
		var vals []ssa.Value
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				switch x := in.(type) {
				case *ssa.Convert:
					if bytesConv(x) {
						vals = append(vals, x)
					}
				case *ssa.MakeSlice:
					vals = append(vals, x)
				}
			}
		}
		if len(vals) == 0 {
			t.Fatalf("%s: no buffer", c.fn)
		}
		_, bad := FrameBuffers(fn, vals, env)
		if got := len(bad) > 0; got != c.reject {
			t.Errorf("%s: rejected=%v, want %v: %v", c.fn, got, c.reject, bad)
		}
	}
}
