// marmot overlay: the MD5 block function runs on the C core's
// rt_md5_block (portable C with the steps unrolled) instead of assembly or
// the pure Go version. It reads unaligned input, so haveAsm lets Write pass
// the caller's slice directly, as with gc's assembly.

package md5

import "unsafe"

const haveAsm = true

//go:linkname rt_md5_block rt_md5_block
//go:noescape
func rt_md5_block(h *uint32, p unsafe.Pointer, n int)

func block(dig *digest, p []byte) {
	if len(p) >= BlockSize {
		rt_md5_block(&dig.s[0], unsafe.Pointer(unsafe.SliceData(p)), len(p))
	}
}
