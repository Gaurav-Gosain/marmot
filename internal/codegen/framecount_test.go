package codegen

import "testing"

// The wasm32 frame count matches what the frames take: every slot rounded
// up to 16 bytes, as LLVM places stack objects there. conform -target
// wasip1 checks the linked frames themselves (tests/wasm/frames); before
// this count, eq_matrix took 7344 bytes from 6957 bytes of objects.
func TestFrameCountWasm(t *testing.T) {
	for size, want := range map[int64]int64{1: 16, 16: 16, 17: 32, 257: 272, 512: 512} {
		if got := frameSlot(size); got != want {
			t.Errorf("frameSlot(%d) = %d, want %d", size, got, want)
		}
	}
}
