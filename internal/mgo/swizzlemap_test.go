package mgo

import "testing"

// TestSwizzleNameMapsToType checks where a swizzle name inside a lowered
// span maps: the output has no such name. A swizzle that lowers to a
// composite literal maps to the literal's type name, so a hover there
// shows the swizzle's type. One that lowers to an index maps to its base.
func TestSwizzleNameMapsToType(t *testing.T) {
	for _, c := range []struct {
		src, out, at, want string
	}{
		{"v := xyz.xyz\n", "v := vec.Vec3{xyz[0], xyz[1], xyz[2]}\n", "yz\n", "Vec3"},
		{"v := xyz.xyz\n", "v := vec.Vec3{xyz[0], xyz[1], xyz[2]}\n", "xyz.", "xyz[0]"},
		{"v := a.rgb + rgb\n", "v := vec.Vec3{a[0] + rgb[0], a[1] + rgb[1], a[2] + rgb[2]}\n", "rgb +", "Vec3"},
		{"v := a.xyz + a.zyx\n", "v := vec.Vec3{a[0] + a[2], a[1] + a[1], a[2] + a[0]}\n", "zyx", "a[2]"},
		{"v := a[0] + a.x\n", "v := a[0] + a.x\n", "x\n", "x\n"},
		{"v := a.xyz\n", "v := vec.Vec3{a[0], a[1], a[2]}\n", "yz", "Vec3"},
		{"v := a.xy\n", "v := [2]float32{a[0], a[1]}\n", "xy", "float32"},
		{"v := a.x\n", "v := a[0]\n", "x\n", "a[0]"},
		{"v := a.xyz + b.xyz\n", "v := vec.Vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]}\n", "xyz +", "Vec3"},
		{"v := a.xyz + b.xyz\n", "v := vec.Vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]}\n", "xyz\n", "b[0]"},
	} {
		src, out := []byte(c.src), []byte(c.out)
		sm := SourceMap{Spans: []Span{{O0: 5, O1: len(src) - 1, G0: 5, G1: len(out) - 1}}}
		off := indexOf(t, c.src, c.at)
		got := sm.ToGoText(src, out, off)
		if want := indexOf(t, c.out, c.want); got != want {
			t.Errorf("%q: %q maps to %d (%q), want %d (%q)", c.src, c.at, got, c.out[got:], want, c.want)
		}
	}
}

func indexOf(t *testing.T, s, sub string) int {
	t.Helper()
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	t.Fatalf("no %q in %q", sub, s)
	return 0
}
