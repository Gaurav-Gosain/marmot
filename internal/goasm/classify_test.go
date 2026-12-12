package goasm

import "testing"

// One function per rule; the names say which verdict each gets.
var classifyCases = map[string]struct{ amd64, arm64 string }{
	"leafns": {
		"TEXT ·leafns(SB), NOSPLIT, $0-16\n\tMOVQ a+0(FP), AX\n\tADDQ ·glob(SB), AX\n\tMOVQ AX, ret+8(FP)\n\tRET\n",
		"TEXT ·leafns(SB), NOSPLIT, $0-16\n\tMOVD a+0(FP), R0\n\tMOVD ·glob(SB), R1\n\tADD R1, R0\n\tMOVD R0, ret+8(FP)\n\tRET\n",
	},
	"checked": { // the assembler adds a stack check: one g load, morestack
		"TEXT ·checked(SB), $256-8\n\tMOVQ $1, ret+0(FP)\n\tRET\n",
		"TEXT ·checked(SB), $256-8\n\tMOVD $1, R0\n\tMOVD R0, ret+0(FP)\n\tRET\n",
	},
	"huge": { // frame over the guard: falls back even with no calls
		"TEXT ·huge(SB), $100000-8\n\tMOVQ $1, ret+0(FP)\n\tRET\n",
		"TEXT ·huge(SB), $100000-8\n\tMOVD $1, R0\n\tMOVD R0, ret+0(FP)\n\tRET\n",
	},
	"callsgo": {
		"TEXT ·callsgo(SB), NOSPLIT, $0-0\n\tCALL runtime·memmove(SB)\n\tRET\n",
		"TEXT ·callsgo(SB), NOSPLIT, $0-0\n\tCALL runtime·memmove(SB)\n\tRET\n",
	},
	"extern": {
		"TEXT ·extern(SB), NOSPLIT, $0-8\n\tMOVQ other·v(SB), AX\n\tMOVQ AX, ret+0(FP)\n\tRET\n",
		"TEXT ·extern(SB), NOSPLIT, $0-8\n\tMOVD other·v(SB), R0\n\tMOVD R0, ret+0(FP)\n\tRET\n",
	},
	"noargs": { // no argument size on the TEXT line (cpuid): ArgsUnknown, the Go declaration decides
		"TEXT ·noargs(SB), 7, $0\n\tMOVQ $1, ret+0(FP)\n\tRET\n",
		"TEXT ·noargs(SB), 7, $0\n\tMOVD $1, R0\n\tMOVD R0, ret+0(FP)\n\tRET\n",
	},
}

var classifyWant = map[string]reason{
	"leafns": reasonOK, "checked": reasonOK, "huge": reasonFrame,
	"callsgo": reasonCallsGo, "extern": reasonExtern, "noargs": reasonOK,
}

func TestClassify(t *testing.T) {
	global := func(n string) bool { return n == "example.com/p.glob" }
	for _, arch := range []string{"amd64", "arm64"} {
		for name, c := range classifyCases {
			t.Run(arch+"/"+name, func(t *testing.T) {
				src := c.amd64
				if arch == "arm64" {
					src = c.arm64
				}
				o, err := readObject(assemble(t, arch, "#include \"textflag.h\"\n"+src))
				if err != nil {
					t.Fatal(err)
				}
				p, err := newPackage("example.com/p", []*Object{o})
				if err != nil {
					t.Fatal(err)
				}
				rows, first := p.classify(global)
				want := classifyWant[name]
				var got reason = 255
				for _, r := range rows {
					if r.sym >= 0 && o.name(r.sym) == "example.com/p."+name {
						got = r.why
					}
				}
				if got != want {
					t.Fatalf("%s: %v, want %v", name, got, want)
				}
				if (first < 0) != (want == reasonOK) {
					t.Errorf("first rejecting row %d for %v", first, want)
				}
			})
		}
	}
}

// TestClassifyTarget: a target without an importer falls back whole.
func TestClassifyTarget(t *testing.T) {
	o, err := readObject(assemble(t, "amd64", amd64Src))
	if err != nil {
		t.Fatal(err)
	}
	o.goos = "windows"
	p, err := newPackage("example.com/p", []*Object{o})
	if err != nil {
		t.Fatal(err)
	}
	if rows, first := p.classify(func(string) bool { return false }); first != 0 || rows[0].why != reasonArch {
		t.Errorf("windows/amd64: %v %d", rows, first)
	}
}
