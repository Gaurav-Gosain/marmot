package main

// remyoudompheng/bigfft's pulls of math/big's vector kernels, with its
// declarations: gc's default build has them (the assembly path), and
// marmot, which builds math/big pure Go, must define them too.

import (
	"fmt"
	"math/big"
	_ "unsafe"
)

type Word = big.Word

//go:linkname addMulVVW math/big.addMulVVW
func addMulVVW(z, x []Word, y Word) (c Word)

//go:linkname shlVU math/big.shlVU
func shlVU(z, x []Word, s uint) (c Word)

func main() {
	z := []Word{1, 2, 3, ^Word(0)}
	x := []Word{^Word(0), 5, 0, 7}
	c := addMulVVW(z, x, 3)
	fmt.Println("addMulVVW:", z, c)

	y := make([]Word, 4)
	c = shlVU(y, []Word{1, ^Word(0), 3, 1 << 62}, 5)
	fmt.Println("shlVU:", y, c)
	c = shlVU(y, []Word{9, 8, 7, 6}, 0)
	fmt.Println("shlVU 0:", y, c)
}
