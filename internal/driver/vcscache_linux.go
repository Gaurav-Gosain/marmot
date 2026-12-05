//go:build linux

package driver

import (
	"fmt"
	"io/fs"
	"syscall"
)

// statExtra is the change time and inode of a file, which git status compares too: an edit
// that keeps the size and the modification time (touch -m after a write) changes them.
func statExtra(st fs.FileInfo) string {
	s, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf(" %d.%d %d", s.Ctim.Sec, s.Ctim.Nsec, s.Ino)
}
