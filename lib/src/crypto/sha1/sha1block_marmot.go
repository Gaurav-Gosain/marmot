// marmot overlay: the SHA-1 block function runs on the C core's
// rt_sha1_block (ARMv8 SHA1 instructions on arm64, AVX2 on x86-64,
// portable C otherwise) instead of assembly or the pure Go version.

package sha1

import "unsafe"

//go:linkname rt_sha1_block rt_sha1_block
//go:noescape
func rt_sha1_block(h *uint32, p unsafe.Pointer, n int)

func block(dig *digest, p []byte) {
	if len(p) >= chunk {
		rt_sha1_block(&dig.h[0], unsafe.Pointer(unsafe.SliceData(p)), len(p))
	}
}
