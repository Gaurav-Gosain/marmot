// AES block, CBC, CTR and GCM against known answers and gc's output: every
// key size, every tail length up to 300 bytes, standard and other nonce sizes,
// and a GCM open that must fail. With the marmot overlay in place, a build that
// reaches gc's generic (variable-time) AES on a CPU with AES instructions
// panics in checkGenericIsExpected.
package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

func unhex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func seq(n int, seed byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*13) + seed
	}
	return b
}

func main() {
	// FIPS-197 appendix C.
	pt := unhex("00112233445566778899aabbccddeeff")
	for _, k := range []string{
		"000102030405060708090a0b0c0d0e0f",
		"000102030405060708090a0b0c0d0e0f1011121314151617",
		"000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
	} {
		b, err := aes.NewCipher(unhex(k))
		if err != nil {
			panic(err)
		}
		ct := make([]byte, 16)
		b.Encrypt(ct, pt)
		back := make([]byte, 16)
		b.Decrypt(back, ct)
		fmt.Printf("aes-%d %x %v\n", len(k)*4, ct, bytes.Equal(back, pt))
	}

	for _, kl := range []int{16, 24, 32} {
		b, _ := aes.NewCipher(seq(kl, byte(kl)))
		ctr, cbc, gcm := sha256.New(), sha256.New(), sha256.New()
		for n := 0; n <= 300; n++ {
			src := seq(n, 7)
			dst := make([]byte, n)
			cipher.NewCTR(b, seq(16, byte(n))).XORKeyStream(dst, src)
			ctr.Write(dst)
			// A counter that wraps in its low 64 bits.
			iv := bytes.Repeat([]byte{0xff}, 16)
			iv[0] = byte(n)
			cipher.NewCTR(b, iv).XORKeyStream(dst, src)
			ctr.Write(dst)
			if n%16 == 0 {
				e := make([]byte, n)
				cipher.NewCBCEncrypter(b, seq(16, 3)).CryptBlocks(e, src)
				d := make([]byte, n)
				cipher.NewCBCDecrypter(b, seq(16, 3)).CryptBlocks(d, e)
				if !bytes.Equal(d, src) {
					panic("cbc round trip")
				}
				cbc.Write(e)
			}
		}
		for _, ns := range []int{12, 8, 16} {
			a, err := cipher.NewGCMWithNonceSize(b, ns)
			if err != nil {
				panic(err)
			}
			for n := 0; n <= 300; n += 7 {
				for _, al := range []int{0, 5, 16, 33} {
					nonce, msg, ad := seq(ns, byte(n)), seq(n, 9), seq(al, 1)
					sealed := a.Seal(nil, nonce, msg, ad)
					gcm.Write(sealed)
					opened, err := a.Open(nil, nonce, sealed, ad)
					if err != nil || !bytes.Equal(opened, msg) {
						panic(fmt.Sprintf("gcm open: n=%d ad=%d nonce=%d: %v", n, al, ns, err))
					}
					sealed[len(sealed)-1] ^= 1
					if _, err := a.Open(nil, nonce, sealed, ad); err == nil {
						panic("gcm open accepts a changed tag")
					}
				}
			}
		}
		fmt.Printf("key %d ctr %x\n", kl, ctr.Sum(nil))
		fmt.Printf("key %d cbc %x\n", kl, cbc.Sum(nil))
		fmt.Printf("key %d gcm %x\n", kl, gcm.Sum(nil))
	}

	// GCM test case 3 (McGrew and Viega).
	b, _ := aes.NewCipher(unhex("feffe9928665731c6d6a8f9467308308"))
	a, _ := cipher.NewGCM(b)
	out := a.Seal(nil, unhex("cafebabefacedbaddecaf888"), unhex("d9313225f88406e5a55909c5aff5269a86a7a9531534f7da2e4c303d8a318a721c3c0c95956809532fcf0e2449a6b525b16aedf5aa0de657ba637b391aafd255"), nil)
	fmt.Printf("gcm tc3 %x\n", out)
}
