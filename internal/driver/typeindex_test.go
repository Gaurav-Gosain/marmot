package driver

import (
	"debug/elf"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// The first two descriptors have the same full hash. The third has a
// different hash with the same home slot. The chain wraps past the end.
func TestTypeIndex(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || ldLLD() == "" {
		t.Skip("requires Linux amd64 with lld")
	}
	cc := llvmTool("clang")
	if _, err := os.Stat(cc); err != nil {
		t.Skip("requires clang")
	}
	dir := t.TempDir()
	src, ld, out := filepath.Join(dir, "main.c"), filepath.Join(dir, "index.ld"), filepath.Join(dir, "main")
	const program = `
struct type { char pad[52]; unsigned hash; } a = {{0},15}, b = {{0},15}, c = {{0},31};
void *links[] __attribute__((section("marmot_tlinks"))) = {&a, 0, &b, &a, &c};
extern const unsigned marmot_tindex_start[];
int main(void) { return marmot_tindex_start[0] != 16; }
`
	for name, data := range map[string]string{src: program, ld: typeIndexScript} {
		if err := os.WriteFile(name, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"-no-pie", "-pie"} {
		cmd := exec.Command(cc, "--ld-path="+ldLLD(), mode, "-fPIE", "-s", "-Wl,-T,"+ld, src, "-o", out)
		if msg, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, msg)
		}
		if err := writeTypeIndex(out); err != nil {
			t.Fatal(err)
		}
		e, err := elf.Open(out)
		if err != nil {
			t.Fatal(err)
		}
		section := e.Section("marmot_tindex")
		if section == nil || section.Flags&elf.SHF_WRITE != 0 {
			t.Fatal("missing read-only index")
		}
		got := make([]uint32, 17)
		err = binary.Read(section.Open(), binary.LittleEndian, got)
		e.Close()
		if err != nil {
			t.Fatal(err)
		}
		want := make([]uint32, 17)
		if mode == "-no-pie" {
			want[0], want[16], want[1], want[2] = 16, 1, 3, 5
			if err := exec.Command(out).Run(); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", mode, got, want)
		}
	}
}
