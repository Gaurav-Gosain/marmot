//go:build amd64 || arm64

// marmot overlay: GCM runs on the C core's counter mode and GHASH (AES-NI and
// PCLMULQDQ on x86-64, ARMv8 AES and PMULL on arm64), as gc's gcm_asm.go runs
// assembly. marmot builds every std package with the purego tag, which would
// select gcm_noasm.go and so gc's generic AES (lookup tables, not constant
// time). The MERGE file hides gcm_asm.go and gcm_noasm.go. Without the
// instructions the generic code runs, as in gc.

package gcm

import (
	"crypto/internal/fips140/aes"
	"crypto/internal/fips140/subtle"
	"crypto/internal/fips140deps/byteorder"
	"crypto/internal/fips140deps/cpu"
	"crypto/internal/impl"
	"unsafe"
)

//go:linkname rt_aes_hw rt_aes_hw
func rt_aes_hw() int32

//go:linkname rt_aes_ctr32 rt_aes_ctr32
//go:noescape
func rt_aes_ctr32(nr int32, rk, ctr, dst, src unsafe.Pointer, n int)

//go:linkname rt_ghash rt_ghash
//go:noescape
func rt_ghash(h, y, p unsafe.Pointer, n int)

var supportsAESGCM = rt_aes_hw() == 3

func init() {
	if cpu.AMD64 {
		impl.Register("gcm", "AES-NI", &supportsAESGCM)
	}
	if cpu.ARM64 {
		impl.Register("gcm", "Armv8.0", &supportsAESGCM)
	}
}

// checkGenericIsExpected is called by the variable-time implementation to make
// sure it is not used when hardware support is available.
func checkGenericIsExpected() {
	if supportsAESGCM {
		panic("gcm: internal error: using generic implementation despite hardware support")
	}
}

// h is the hash key, the encryption of the zero block.
type gcmPlatformData struct {
	h [gcmBlockSize]byte
}

func initGCM(g *GCM) {
	if !supportsAESGCM {
		return
	}
	aes.EncryptBlockInternal(&g.cipher, g.h[:], g.h[:])
}

// ghashUpdate hashes p into y, the last partial block padded with zeros.
func ghashUpdate(h, y *[gcmBlockSize]byte, p []byte) {
	if n := len(p) &^ (gcmBlockSize - 1); n > 0 {
		rt_ghash(unsafe.Pointer(h), unsafe.Pointer(y), unsafe.Pointer(&p[0]), n)
	}
	if r := len(p) % gcmBlockSize; r > 0 {
		var b [gcmBlockSize]byte
		copy(b[:], p[len(p)-r:])
		rt_ghash(unsafe.Pointer(h), unsafe.Pointer(y), unsafe.Pointer(&b[0]), gcmBlockSize)
	}
}

func ghashLengths(h, y *[gcmBlockSize]byte, adLen, ctLen int) {
	var b [gcmBlockSize]byte
	byteorder.BEPutUint64(b[:8], uint64(adLen)*8)
	byteorder.BEPutUint64(b[8:], uint64(ctLen)*8)
	rt_ghash(unsafe.Pointer(h), unsafe.Pointer(y), unsafe.Pointer(&b[0]), gcmBlockSize)
}

// start derives the counter (NIST SP 800-38D, section 7.1), the tag mask
// (the encryption of the first counter) and steps the counter past it.
func start(g *GCM, nonce []byte, counter, tagMask *[gcmBlockSize]byte) {
	if len(nonce) == gcmStandardNonceSize {
		copy(counter[:], nonce)
		counter[gcmBlockSize-1] = 1
	} else {
		ghashUpdate(&g.h, counter, nonce)
		ghashLengths(&g.h, counter, 0, len(nonce))
	}
	aes.EncryptBlockInternal(&g.cipher, tagMask[:], counter[:])
	gcmInc32(counter)
}

// tag computes GHASH(data, ciphertext) masked with tagMask.
func tag(g *GCM, out *[gcmTagSize]byte, tagMask *[gcmBlockSize]byte, ciphertext, data []byte) {
	var y [gcmBlockSize]byte
	ghashUpdate(&g.h, &y, data)
	ghashUpdate(&g.h, &y, ciphertext)
	ghashLengths(&g.h, &y, len(data), len(ciphertext))
	subtle.XORBytes(out[:], y[:], tagMask[:])
}

func seal(out []byte, g *GCM, nonce, plaintext, data []byte) {
	nr, rk, ok := aes.KeyScheduleHW(&g.cipher)
	if !supportsAESGCM || !ok {
		sealGeneric(out, g, nonce, plaintext, data)
		return
	}
	var counter, tagMask [gcmBlockSize]byte
	start(g, nonce, &counter, &tagMask)
	if len(plaintext) > 0 {
		rt_aes_ctr32(nr, rk, unsafe.Pointer(&counter), unsafe.Pointer(&out[0]), unsafe.Pointer(&plaintext[0]), len(plaintext))
	}
	var t [gcmTagSize]byte
	tag(g, &t, &tagMask, out[:len(plaintext)], data)
	copy(out[len(plaintext):], t[:])
}

func open(out []byte, g *GCM, nonce, ciphertext, data []byte) error {
	nr, rk, ok := aes.KeyScheduleHW(&g.cipher)
	if !supportsAESGCM || !ok {
		return openGeneric(out, g, nonce, ciphertext, data)
	}
	want := ciphertext[len(ciphertext)-g.tagSize:]
	ciphertext = ciphertext[:len(ciphertext)-g.tagSize]
	var counter, tagMask [gcmBlockSize]byte
	start(g, nonce, &counter, &tagMask)
	var t [gcmTagSize]byte
	tag(g, &t, &tagMask, ciphertext, data)
	if subtle.ConstantTimeCompare(t[:g.tagSize], want) != 1 {
		return errOpen
	}
	if len(ciphertext) > 0 {
		rt_aes_ctr32(nr, rk, unsafe.Pointer(&counter), unsafe.Pointer(&out[0]), unsafe.Pointer(&ciphertext[0]), len(ciphertext))
	}
	return nil
}
