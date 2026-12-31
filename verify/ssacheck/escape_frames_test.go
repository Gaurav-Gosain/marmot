package ssacheck

import (
	"go/types"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const framesSrc = `package p

import "unsafe"

var gs string
var ga any
var gl []int

func sumLocal(m map[string]int, a, b string) int { return m[a+"/"+b] }

func sumKept(a, b string) { gs = a + b }

func sumReturned(a, b string) string { return a + b }

func sumBoxed(a, b string) { ga = a + b }

func sumPrev(xs []string, m map[string]int) int {
	prev, n := "", 0
	for _, x := range xs {
		n += m[prev]
		prev = x + "!"
	}
	return n
}

func hide(p unsafe.Pointer) unsafe.Pointer { return p }

func hash(p unsafe.Pointer) int

func keyRead(key any) int {
	n := hash(hide(unsafe.Pointer(&key)))
	if key == nil {
		return n
	}
	return n + 1
}

func keyKept(key any) int {
	n := hash(hide(unsafe.Pointer(&key)))
	ga = key
	return n
}

func keyBare(key any) int { return hash(unsafe.Pointer(&key)) }

func boxRead(s string) int { return keyRead(s) }

func boxKept(s string) int { return keyKept(s) }

func boxBare(s string) int { return keyBare(s) }

type node struct {
	k, a, b int
	kids    []int
}

func kids(n *node) []int {
	switch n.k {
	case 0:
		return n.kids
	case 1:
		return []int{n.a}
	}
	return []int{n.a, n.b}
}

func pair(n *node) []int {
	p := []int{n.a, n.b}
	gl = p
	return p
}

func each(n *node) []int {
	for {
		p := []int{n.a, n.b}
		if n.k > 0 {
			return p
		}
	}
}

func kidsRead(n *node) int {
	t := 0
	for _, v := range kids(n) {
		t += v
	}
	return t
}

func kidsKept(n *node) { gl = kids(n) }

func kidsReturned(n *node) []int { return kids(n) }

func kidsPrev(ns []*node) int {
	var prev []int
	t := 0
	for _, n := range ns {
		t += len(prev) + prev[0]
		prev = kids(n)
	}
	return t
}

func pairRead(n *node) int { return pair(n)[0] }

func eachRead(n *node) int { return each(n)[0] }
`

func framesEnv() *Env {
	return &Env{Summaries: true, XPkg: true, Ext: true, CtorSlot: true, CtorSlotPtr: true, StackBox: true, LocalStore: true,
		Sizes:        types.SizesFor("gc", "amd64"),
		BodyLinks:    func(*ssa.Function) bool { return true },
		NoEscapeFunc: func(fn *ssa.Function) bool { return fn.Name() == "hide" }}
}

// The compiler's rules disabled: every string sum gets a frame buffer.
func TestFrameSums(t *testing.T) {
	pkg := buildSSA(t, framesSrc)
	for name, reject := range map[string]bool{"sumLocal": false, "sumKept": true, "sumReturned": true, "sumBoxed": true, "sumPrev": true} {
		fn := pkg.Func(name)
		var sums []ssa.Value
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if x, ok := in.(*ssa.BinOp); ok && isString(x.Type()) {
					sums = append(sums, x)
				}
			}
		}
		if len(sums) == 0 {
			t.Fatalf("%s: no string sum", name)
		}
		if _, bad := FrameBuffers(fn, sums, framesEnv()); len(bad) > 0 != reject {
			t.Errorf("%s: rejected=%v, want %v: %v", name, len(bad) > 0, reject, bad)
		}
	}
}

// Every box and every call of a function that returns a slice is put in the frame. A box
// whose key only goes to the hidden address stays; without the hiding call, or when the key
// is stored as well, it must be rejected. So must a slice that the constructor keeps, makes
// in a loop, or that the caller keeps.
func TestFrameBoxesAndSlices(t *testing.T) {
	pkg := buildSSA(t, framesSrc)
	for name, reject := range map[string]bool{
		"boxRead": false, "boxKept": true, "boxBare": true,
		"kidsRead": false, "kidsKept": true, "kidsReturned": true, "kidsPrev": true, "pairRead": true, "eachRead": true,
	} {
		fn := pkg.Func(name)
		stack := map[ssa.Value]bool{}
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				switch x := in.(type) {
				case *ssa.MakeInterface:
					stack[x] = true
				case *ssa.Call:
					if g := x.Call.StaticCallee(); g != nil && g.Signature.Results().Len() == 1 {
						if name[:3] != "box" {
							stack[x] = true
						}
					}
				}
			}
		}
		if len(stack) == 0 {
			t.Fatalf("%s: no decision", name)
		}
		if _, bad := Escape(fn, stack, framesEnv()); len(bad) > 0 != reject {
			t.Errorf("%s: rejected=%v, want %v: %v", name, len(bad) > 0, reject, bad)
		}
	}
	env := framesEnv()
	env.LocalStore = false
	box := pkg.Func("boxRead")
	stack := map[ssa.Value]bool{}
	for _, in := range box.Blocks[0].Instrs {
		if x, ok := in.(*ssa.MakeInterface); ok {
			stack[x] = true
		}
	}
	if _, bad := Escape(box, stack, env); len(bad) == 0 {
		t.Error("a hidden key was accepted without MARMOT_ESC_LOCALSTORE")
	}
}
