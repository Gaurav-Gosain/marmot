//go:build linux || darwin

package diag

import (
	"os"
	"syscall"
)

func linkReason(st os.FileInfo) string {
	if st.Sys().(*syscall.Stat_t).Nlink > 1 {
		return "The file has several hard links."
	}
	return ""
}

// A rename must not change ownership.
func keepInode(path, temp string) (bool, error) {
	old, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	next, err := os.Lstat(temp)
	if err != nil {
		return false, err
	}
	a, b := old.Sys().(*syscall.Stat_t), next.Sys().(*syscall.Stat_t)
	if a.Uid != b.Uid || a.Gid != b.Gid || !copyAttributes(path, temp) {
		return true, nil
	}
	// Leave in-place backups private. Only expose staged files to the
	// original group after confirming the owner, group and ACL match.
	return false, os.Chmod(temp, old.Mode())
}

func metadataChanged(old, next os.FileInfo) bool {
	a, b := old.Sys().(*syscall.Stat_t), next.Sys().(*syscall.Stat_t)
	return a.Nlink != b.Nlink || a.Uid != b.Uid || a.Gid != b.Gid || !changeTime(old).Equal(changeTime(next))
}
