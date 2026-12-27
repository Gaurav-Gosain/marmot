//go:build !linux && !darwin

package diag

import "os"

func linkReason(os.FileInfo) string { return "Cannot check the number of hard links." }

// Keep metadata on platforms where we cannot inspect ownership and ACLs.
func keepInode(path, temp string) (bool, error) { return true, nil }

func metadataChanged(old, next os.FileInfo) bool { return !old.ModTime().Equal(next.ModTime()) }
