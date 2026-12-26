package diag

import (
	"bytes"
	"os/exec"

	"golang.org/x/sys/unix"
)

// Listxattr omits the native ACL. The system ls -e prints an additional
// line for each ACL entry. Keep the inode if either check is inconclusive.
func copyAttributes(path, temp string) bool {
	for _, p := range []string{path, temp} {
		if n, err := unix.Listxattr(p, nil); err != nil || n != 0 {
			return false
		}
		out, err := exec.Command("/bin/ls", "-lde", p).Output()
		if err != nil || bytes.Count(out, []byte{'\n'}) != 1 {
			return false
		}
	}
	return true
}
