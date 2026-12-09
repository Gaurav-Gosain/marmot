package ssacheck

import (
	"testing"

	"golang.org/x/tools/go/ssa"
)

const roSrc = `package p

var gb []byte

func reader(b []byte) int {
	n := 0
	for _, c := range b {
		n += int(c)
	}
	return n
}

func writer(b []byte)            { b[0] = 1 }
func keeper(b []byte)            { gb = b }
func appender(b []byte) []byte   { return append(b, 'x') }
func viaSlice(b []byte) byte     { c := b[1:]; return c[0] }
func viaWriter(b []byte)         { writer(b) }
func rec(b []byte, n int) int {
	if n == 0 {
		return len(b)
	}
	return rec(b, n-1)
}

func useLocal(s string) int           { b := []byte(s); return len(b) + int(b[0]) }
func useReader(s string) int          { return reader([]byte(s)) }
func useWriter(s string)              { writer([]byte(s)) }
func useKeeper(s string)              { keeper([]byte(s)) }
func useAppender(s string) []byte     { return appender([]byte(s)) }
func useViaSlice(s string) byte       { return viaSlice([]byte(s)) }
func useViaWriter(s string)           { viaWriter([]byte(s)) }
func useRec(s string) int             { return rec([]byte(s), 3) }
func useStore(s string)               { gb = []byte(s) }
func useCopy(s string, d []byte) int  { return copy(d, []byte(s)) }
func useWrite(s string) byte          { b := []byte(s); b[0] = 1; return b[0] }
`

// The compiler's rule disabled: every []byte(s) conversion is said to alias its string.
func TestReadOnlyBytes(t *testing.T) {
	pkg := buildSSA(t, roSrc)
	for _, c := range []struct {
		fn      string
		on, off bool // rejected with MARMOT_ROCONV on, off
	}{
		{"useLocal", false, false}, {"useReader", false, true}, {"useWriter", true, true},
		{"useKeeper", true, true}, {"useAppender", true, true}, {"useViaSlice", false, true},
		{"useViaWriter", true, true}, {"useRec", true, true}, {"useStore", true, true},
		{"useCopy", false, true}, {"useWrite", true, true},
	} {
		fn := pkg.Func(c.fn)
		var convs []*ssa.Convert
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if x, ok := in.(*ssa.Convert); ok && bytesConv(x) && isString(x.X.Type()) {
					convs = append(convs, x)
				}
			}
		}
		if len(convs) != 1 {
			t.Fatalf("%s: %d conversions, want 1", c.fn, len(convs))
		}
		for _, ro := range []bool{true, false} {
			env := &Env{Summaries: true, XPkg: true, Ext: true, Devirt1: true, CtorSlot: true, ROConv: ro,
				BodyLinks: func(*ssa.Function) bool { return true }}
			_, bad := ReadOnlyBytes(fn, convs, env)
			want := c.off
			if ro {
				want = c.on
			}
			if got := len(bad) > 0; got != want {
				t.Errorf("%s (ROConv=%v): rejected=%v, want %v: %v", c.fn, ro, got, want, bad)
			}
		}
	}
}
