package diag

import (
	"bytes"
	"syscall"
)

// Linux exposes POSIX access ACLs as extended attributes. If the
// attributes cannot be enumerated or reproduced, keep the inode.
func copyAttributes(path, temp string) bool {
	n, err := syscall.Listxattr(path, nil)
	if err == syscall.ENOTSUP {
		return true
	}
	if err != nil {
		return false
	}
	if extra, err := syscall.Listxattr(temp, nil); err != nil || extra != 0 {
		return false
	}
	if n == 0 {
		return true
	}
	names := make([]byte, n)
	if got, err := syscall.Listxattr(path, names); err != nil || got != n {
		return false
	}
	for _, raw := range bytes.Split(names[:n-1], []byte{0}) {
		name := string(raw)
		size, err := syscall.Getxattr(path, name, nil)
		if err != nil {
			return false
		}
		value := make([]byte, size)
		if got, err := syscall.Getxattr(path, name, value); err != nil || got != size {
			return false
		}
		if syscall.Setxattr(temp, name, value, 0) != nil {
			return false
		}
	}
	return true
}
