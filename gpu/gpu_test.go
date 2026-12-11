package gpu

import (
	"strings"
	"testing"
)

func TestKernelLaunch(t *testing.T) {
	y := make([]float32, 1000)
	k := NewKernel2(func(th Thread, a float32, y []float32) {
		i := th.Global.X + th.Global.Y*th.Grid.X*th.GroupSize.X
		if i < uint32(len(y)) {
			y[i] += a * float32(i)
		}
	}, nil)
	<-k.Launch(Grid{X: 4, Y: 2}, Block{X: 128}, 2, y)
	for i, v := range y {
		if v != 2*float32(i) {
			t.Fatalf("y[%d] = %v, want %v", i, v, 2*float32(i))
		}
	}
}

// TestEmulator: the per-thread emulation gives the results of the CPU
// device, runs every thread once, keeps Barrier and shared variables per
// block, and passes a thread's panic to the launch.
func TestEmulator(t *testing.T) {
	const blocks, n = 70, 256 // 70*256 threads: two waves of emuThreads
	x := make([]int32, blocks*n)
	for i := range x {
		x[i] = int32(i % 7)
	}
	sum := func(dev *Device) []int32 {
		out := make([]int32, blocks)
		k := NewKernel2(func(th Thread, x, out []int32) {
			part := Shared[[n]int32](th, 0)
			l := th.Local.X
			part[l] = x[th.Global.X]
			th.Barrier()
			for s := uint32(n / 2); s > 0; s /= 2 {
				if l < s {
					part[l] += part[l+s]
				}
				th.Barrier()
			}
			if l == 0 {
				out[th.Group.X] = part[0]
			}
		}, &Info{Name: "sum", Shared: true})
		<-k.LaunchOn(dev, Grid{X: blocks}, Block{X: n}, x, out)
		return out
	}
	cpu, emu := sum(CPU()), sum(Emulator())
	for i := range cpu {
		if cpu[i] != emu[i] {
			t.Fatalf("block %d: cpu %d, emulator %d", i, cpu[i], emu[i])
		}
	}
	if Emulator().Name() != "cpu-threads" {
		t.Errorf("Emulator().Name() = %q", Emulator().Name())
	}
	seen := make([]uint32, 3*5*4*2)
	k := NewKernel1(func(th Thread, seen []uint32) {
		seen[th.Global.X+th.Global.Y*th.Grid.X*th.GroupSize.X] = 1 + th.Local.X
	}, nil)
	<-k.LaunchOn(Emulator(), Grid{X: 3, Y: 5}, Block{X: 4, Y: 2}, seen)
	for i, v := range seen {
		if v == 0 {
			t.Fatalf("thread %d did not run", i)
		}
	}
	defer func() {
		if r := recover(); r != "boom" {
			t.Fatalf("recovered %v, want boom", r)
		}
	}()
	<-NewKernel0(func(th Thread) {
		if th.Global.X == 77 {
			panic("boom")
		}
	}, nil).LaunchOn(Emulator(), Grid{X: 4}, Block{X: 64})
	t.Fatal("the launch did not panic")
}

func TestThreadPositions(t *testing.T) {
	const gx, gy, bx, by = 3, 2, 4, 2
	seen := make([]uint32, gx*gy*bx*by)
	k := NewKernel1(func(th Thread, seen []uint32) {
		w := gx * bx
		i := th.Global.X + th.Global.Y*uint32(w)
		if th.Global.X != th.Group.X*th.GroupSize.X+th.Local.X || th.Global.Y != th.Group.Y*th.GroupSize.Y+th.Local.Y {
			panic("Global is not Group*GroupSize+Local")
		}
		seen[i]++
	}, nil)
	<-k.Launch(Grid{X: gx, Y: gy}, Block{X: bx, Y: by}, seen)
	for i, n := range seen {
		if n != 1 {
			t.Fatalf("thread %d ran %d times", i, n)
		}
	}
}

// TestBarrier: each thread writes its slot, waits, then reads its
// neighbour's. Without the barrier the read can come first.
func TestBarrier(t *testing.T) {
	const n = 64
	out := make([]int32, 4*n)
	k := NewKernel1(func(th Thread, out []int32) {
		var tile *[n]int32
		tile = tiles[th.Group.X]
		tile[th.Local.X] = int32(th.Global.X) + 1
		th.Barrier()
		out[th.Global.X] = tile[(th.Local.X+1)%n]
	}, &Info{Name: "neighbour", Shared: true})
	<-k.Launch(Grid{X: 4}, Block{X: n}, out)
	for i, v := range out {
		g, l := i/n, i%n
		if want := int32(g*n+(l+1)%n) + 1; v != want {
			t.Fatalf("out[%d] = %d, want %d", i, v, want)
		}
	}
}

var tiles = func() (t [4]*[64]int32) {
	for i := range t {
		t[i] = new([64]int32)
	}
	return
}()

func TestPanicForwarded(t *testing.T) {
	for _, shared := range []bool{false, true} {
		k := NewKernel1(func(th Thread, y []float32) {
			if shared {
				th.Barrier()
			}
			y[th.Global.X] = 1
		}, &Info{Name: "oob", Shared: shared})
		func() {
			defer func() {
				r := recover()
				if r == nil || !strings.Contains(strings.ToLower(fmtAny(r)), "index out of range") {
					t.Errorf("shared=%v: recover() = %v, want an index panic", shared, r)
				}
			}()
			<-k.Launch(Grid{X: 2}, Block{X: 8}, make([]float32, 10))
		}()
	}
}

func fmtAny(v any) string {
	if e, ok := v.(error); ok {
		return e.Error()
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func TestReflectLaunch(t *testing.T) {
	y := make([]int32, 16)
	<-Launch(func(th Thread, a int32, y []int32) { y[th.Global.X] = a * int32(th.Global.X) }, Grid{X: 2}, Block{X: 8}, int32(3), y)
	for i, v := range y {
		if v != 3*int32(i) {
			t.Fatalf("y[%d] = %d", i, v)
		}
	}
}

func TestLimits(t *testing.T) {
	k := NewKernel0(func(Thread) {}, nil)
	for _, c := range []struct {
		g Grid
		b Block
	}{{Grid{X: MaxGroups + 1}, Block{}}, {Grid{}, Block{X: 512}}, {Grid{}, Block{X: 32, Y: 16}}, {Grid{}, Block{Z: 128}}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("grid %v block %v: no panic", c.g, c.b)
				}
			}()
			k.Launch(c.g, c.b)
		}()
	}
	<-k.Launch(Grid{X: MaxGroups}, Block{X: 16, Y: 16})
}

func TestMath(t *testing.T) {
	if Sqrt(16) != 4 || Abs(-2) != 2 || Floor(1.5) != 1 || Ceil(1.5) != 2 || Pow(2, 10) != 1024 {
		t.Fatal("math")
	}
}
