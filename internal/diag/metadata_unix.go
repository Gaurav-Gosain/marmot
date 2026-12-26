//go:build linux || darwin

package diag

import (
	"os"
	"syscall"
)

// A rename must not split a set of hard links or change ownership.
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
	if a.Nlink > 1 || a.Uid != b.Uid || a.Gid != b.Gid || !copyAttributes(path, temp) {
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
