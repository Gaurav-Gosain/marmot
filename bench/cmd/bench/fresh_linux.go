//go:build linux

package main

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

const freshSupported = true

// freshCopy copies bin to a new file, writes the copy to disk and drops its pages from the page
// cache. The first run of the copy then reads the program from the disk, as the first run after
// an install does. The shared libraries stay in the page cache. freshCopy fails when the page
// cache keeps pages of the copy, for example on a tmpfs, which keeps every page.
func freshCopy(bin string, n int) (string, error) {
	dst := fmt.Sprintf("%s.fresh%d", bin, n)
	data, err := os.ReadFile(bin)
	if err != nil {
		return "", err
	}
	os.Remove(dst)
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync() // dirty pages cannot be dropped
	}
	if err == nil {
		err = unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return "", err
	}
	if n, err := residentPages(dst); err != nil || n > 0 {
		os.Remove(dst)
		if err == nil {
			err = fmt.Errorf("the page cache keeps %d pages of the copy after the drop", n)
		}
		return "", err
	}
	return dst, nil
}

// residentPages is the number of pages of the file at path in the page cache. It maps the file
// and asks mincore, which does not read the pages in.
func residentPages(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() == 0 {
		return 0, err
	}
	m, err := unix.Mmap(int(f.Fd()), 0, int(fi.Size()), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return 0, err
	}
	defer unix.Munmap(m)
	ps := os.Getpagesize()
	vec := make([]byte, (len(m)+ps-1)/ps)
	if _, _, errno := unix.Syscall(unix.SYS_MINCORE, uintptr(unsafe.Pointer(&m[0])), uintptr(len(m)), uintptr(unsafe.Pointer(&vec[0]))); errno != 0 {
		return 0, errno
	}
	n := 0
	for _, v := range vec {
		n += int(v & 1)
	}
	return n, nil
}
