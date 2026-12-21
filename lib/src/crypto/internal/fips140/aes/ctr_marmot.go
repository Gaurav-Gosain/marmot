//go:build amd64 || arm64

// marmot overlay: CTR blocks on the C core (see aes_marmot.go).

package aes

import "unsafe"

func ctrBlocks1(b *Block, dst, src *[BlockSize]byte, ivlo, ivhi uint64) {
	ctrBlocksHW(b, dst[:], src[:], ivlo, ivhi)
}

func ctrBlocks2(b *Block, dst, src *[2 * BlockSize]byte, ivlo, ivhi uint64) {
	ctrBlocksHW(b, dst[:], src[:], ivlo, ivhi)
}

func ctrBlocks4(b *Block, dst, src *[4 * BlockSize]byte, ivlo, ivhi uint64) {
	ctrBlocksHW(b, dst[:], src[:], ivlo, ivhi)
}

func ctrBlocks8(b *Block, dst, src *[8 * BlockSize]byte, ivlo, ivhi uint64) {
	ctrBlocksHW(b, dst[:], src[:], ivlo, ivhi)
}

func ctrBlocksHW(b *Block, dst, src []byte, ivlo, ivhi uint64) {
	if !b.hw {
		ctrBlocks(b, dst, src, ivlo, ivhi)
		return
	}
	rt_aes_ctr128(int32(b.rounds), unsafe.Pointer(&b.enc[0]), unsafe.Pointer(&dst[0]), unsafe.Pointer(&src[0]), len(src)/BlockSize, ivlo, ivhi)
}
