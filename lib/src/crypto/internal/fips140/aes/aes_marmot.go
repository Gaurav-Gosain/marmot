//go:build amd64 || arm64

// marmot overlay: AES runs on the C core's AES-NI (x86-64) and ARMv8 AES
// (arm64) code, as gc's aes_asm.go runs assembly. marmot builds every std
// package with the purego tag, which would select aes_noasm.go: gc's generic
// AES, which uses lookup tables and is not constant time. The MERGE file hides
// aes_asm.go and aes_noasm.go. Without the instructions the generic code
// runs, as in gc, and checkGenericIsExpected panics if it runs with them.

package aes

import (
	"crypto/internal/fips140deps/cpu"
	"crypto/internal/impl"
	"unsafe"
)

//go:linkname rt_aes_hw rt_aes_hw
func rt_aes_hw() int32

//go:linkname rt_aes_expand rt_aes_expand
//go:noescape
func rt_aes_expand(key unsafe.Pointer, keylen int32, enc, dec unsafe.Pointer) int32

//go:linkname rt_aes_encrypt_blocks rt_aes_encrypt_blocks
//go:noescape
func rt_aes_encrypt_blocks(nr int32, rk, dst, src unsafe.Pointer, nblocks int)

//go:linkname rt_aes_decrypt_blocks rt_aes_decrypt_blocks
//go:noescape
func rt_aes_decrypt_blocks(nr int32, dk, dst, src unsafe.Pointer, nblocks int)

//go:linkname rt_aes_ctr128 rt_aes_ctr128
//go:noescape
func rt_aes_ctr128(nr int32, rk, dst, src unsafe.Pointer, nblocks int, ivlo, ivhi uint64)

var supportsAES = rt_aes_hw()&1 != 0

func init() {
	if cpu.AMD64 {
		impl.Register("aes", "AES-NI", &supportsAES)
	}
	if cpu.ARM64 {
		impl.Register("aes", "Armv8.0", &supportsAES)
	}
}

// checkGenericIsExpected is called by the variable-time implementation to make
// sure it is not used when hardware support is available.
func checkGenericIsExpected() {
	if supportsAES {
		panic("crypto/aes: internal error: using generic implementation despite hardware support")
	}
}

// hw records that the round keys are in the C core's byte order (expanded
// while supportsAES was set), so a later change of supportsAES (impl tests)
// cannot mix the two formats.
type block struct {
	blockExpanded
	hw bool
}

func newBlock(c *Block, key []byte) *Block {
	switch len(key) {
	case aes128KeySize:
		c.rounds = aes128Rounds
	case aes192KeySize:
		c.rounds = aes192Rounds
	case aes256KeySize:
		c.rounds = aes256Rounds
	}
	c.hw = supportsAES
	if c.hw {
		rt_aes_expand(unsafe.Pointer(&key[0]), int32(len(key)), unsafe.Pointer(&c.enc[0]), unsafe.Pointer(&c.dec[0]))
	} else {
		expandKeyGeneric(&c.blockExpanded, key)
	}
	return c
}

// EncryptionKeySchedule is used from the GCM implementation to access the
// precomputed AES key schedule, as in gc.
func EncryptionKeySchedule(c *Block) []uint32 {
	return c.enc[:c.roundKeysSize()]
}

// KeyScheduleHW returns the rounds and round keys of c for the C core, or
// ok false when c holds round keys for the generic code.
func KeyScheduleHW(c *Block) (rounds int32, enc unsafe.Pointer, ok bool) {
	return int32(c.rounds), unsafe.Pointer(&c.enc[0]), c.hw
}

func encryptBlock(c *Block, dst, src []byte) {
	if c.hw {
		rt_aes_encrypt_blocks(int32(c.rounds), unsafe.Pointer(&c.enc[0]), unsafe.Pointer(&dst[0]), unsafe.Pointer(&src[0]), 1)
	} else {
		encryptBlockGeneric(&c.blockExpanded, dst, src)
	}
}

func decryptBlock(c *Block, dst, src []byte) {
	if c.hw {
		rt_aes_decrypt_blocks(int32(c.rounds), unsafe.Pointer(&c.dec[0]), unsafe.Pointer(&dst[0]), unsafe.Pointer(&src[0]), 1)
	} else {
		decryptBlockGeneric(&c.blockExpanded, dst, src)
	}
}
