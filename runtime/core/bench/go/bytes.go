// Go counterpart of ../bytes.c. Run: go run bytes.go
package main

import (
	"bytes"
	"encoding/hex"
	"hash/crc32"
	"strconv"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha256"
	"crypto/sha512"
	"fmt"
	"hash/maphash"
	"time"
	"unicode/utf8"
)

var sink int

func bench(name string, nbytes int, reps int, f func() int) {
	t0 := time.Now()
	for r := 0; r < reps; r++ {
		sink += f()
	}
	s := time.Since(t0).Seconds()
	fmt.Printf("%-34s %8.2f GB/s  %8.1f ns/op\n", name, float64(nbytes)*float64(reps)/s/1e9, s*1e9/float64(reps))
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func main() {
	n := 1 << 20
	buf := make([]byte, n)
	for i := range buf {
		buf[i] = byte('a' + i%23)
	}
	ub := make([]byte, n)
	for i := 0; i+2 <= n; i += 2 {
		if i%14 != 0 {
			copy(ub[i:], "ab")
		} else {
			copy(ub[i:], "\xc3\xa9")
		}
	}
	seed := maphash.MakeSeed()
	cpy := append([]byte(nil), buf...)
	bench("Count 1MiB", n, 2000, func() int { return bytes.Count(buf, []byte{'q'}) })
	bench("IndexByte 1MiB (absent)", n, 2000, func() int { return bytes.IndexByte(buf, 'Z') })
	bench("Index 1MiB 8-byte sep (absent)", n, 2000, func() int { return bytes.Index(buf, []byte("abcdefgZ")) })
	bench("utf8.Valid 1MiB ASCII", n, 2000, func() int { return b2i(utf8.Valid(buf)) })
	bench("utf8.Valid 1MiB mixed", n, 500, func() int { return b2i(utf8.Valid(ub)) })
	bench("RuneCount 1MiB ASCII", n, 2000, func() int { return utf8.RuneCount(buf) })
	bench("hash 1MiB", n, 2000, func() int { return int(maphash.Bytes(seed, buf)) })
	bench("hash 16B", 16, 50000000, func() int { return int(maphash.Bytes(seed, buf[sink&7:sink&7+16])) })
	bench("Equal 1MiB", n, 2000, func() int { return b2i(bytes.Equal(buf, cpy)) })
	bench("Index 64B in short string", 64, 20000000, func() int { return bytes.Index(buf[sink&1:sink&1+64], []byte("uvw")) })
	nums := []string{"1234567890123456789", "456789"}
	bench("parse 19 digits", 19, 50000000, func() int { v, _ := strconv.ParseUint(nums[sink&0], 10, 64); return int(v) })
	bench("parse 6 digits", 6, 50000000, func() int { v, _ := strconv.ParseUint(nums[1+sink&0], 10, 64); return int(v) })
	hx := make([]byte, 2*n)
	bench("hex encode 1MiB", n, 500, func() int { hex.Encode(hx, buf); return int(hx[0]) })
	bench("hex decode 1MiB", n, 500, func() int { k, _ := hex.Decode(ub, hx); return k })
	ctab := crc32.MakeTable(crc32.Castagnoli)
	bench("crc32 IEEE 1MiB", n, 500, func() int { return int(crc32.ChecksumIEEE(buf)) })
	bench("crc32 Castagnoli 1MiB", n, 500, func() int { return int(crc32.Checksum(buf, ctab)) })
	hmd5 := md5.New()
	bench("md5 blocks 1MiB", n, 200, func() int { hmd5.Write(buf); return 0 })
	h256 := sha256.New()
	bench("sha256 blocks 1MiB", n, 200, func() int { h256.Write(buf); return 0 })
	h512 := sha512.New()
	bench("sha512 blocks 1MiB", n, 200, func() int { h512.Write(buf); return 0 })
	blk, _ := aes.NewCipher([]byte("0123456789abcdef"))
	gcm, _ := cipher.NewGCM(blk)
	nonce := make([]byte, 12)
	dst := make([]byte, 0, n+16)
	bench("aes-128-gcm seal 1MiB (ctr+ghash)", n, 200, func() int { return len(gcm.Seal(dst[:0], nonce, buf, nil)) })
}
