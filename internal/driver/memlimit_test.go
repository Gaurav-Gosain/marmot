package driver

import (
	"io/fs"
	"math"
	"strings"
	"testing"
)

// TestMemoryLimit checks where the build's soft memory limit comes from: the
// smallest cgroup limit at or above the process's cgroup, less a reserve per
// backend job, and none when the environment or the process set one.
func TestMemoryLimit(t *testing.T) {
	files := map[string]string{
		"/proc/self/cgroup": "0::/marmot.slice/job.service\n",
		"/sys/fs/cgroup/marmot.slice/job.service/memory.max":  "max\n",
		"/sys/fs/cgroup/marmot.slice/job.service/memory.high": "12884901888\n",
		"/sys/fs/cgroup/marmot.slice/memory.max":              "8589934592\n",
		"/sys/fs/cgroup/marmot.slice/memory.high":             "max\n",
	}
	read := func(f string) ([]byte, error) {
		if s, ok := files[f]; ok {
			return []byte(s), nil
		}
		return nil, fs.ErrNotExist
	}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	none := env(nil)

	limit, note := memoryLimit(none, read, 4, math.MaxInt64)
	if want := int64(8<<30 - 4*backendJobReserve); limit != want {
		t.Errorf("cgroup: limit %d, want %d (%s)", limit, want, note)
	}
	if !strings.Contains(note, "/sys/fs/cgroup/marmot.slice/memory.max") {
		t.Errorf("cgroup: the note does not name the parent's memory.max: %s", note)
	}
	// Many jobs never take the limit below half the cap.
	if limit, _ := memoryLimit(none, read, 1000, math.MaxInt64); limit != 4<<30 {
		t.Errorf("1000 jobs: limit %d, want half the cap %d", limit, int64(4<<30))
	}
	for _, c := range []struct {
		name    string
		getenv  func(string) string
		current int64
	}{
		{"GOMEMLIMIT", env(map[string]string{"GOMEMLIMIT": "1GiB"}), math.MaxInt64},
		{"GOGC", env(map[string]string{"GOGC": "50"}), math.MaxInt64},
		{"limit set by the process", none, 256 << 20},
	} {
		if limit, note := memoryLimit(c.getenv, read, 4, c.current); limit != 0 {
			t.Errorf("%s: limit %d, want none (%s)", c.name, limit, note)
		}
	}
}
