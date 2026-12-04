package big

// addMulVVW and shlVU are in gc's default build (arith_decl.go, the assembly
// path) but not in the math_big_pure_go build that marmot compiles.
// remyoudompheng/bigfft pulls both with //go:linkname, so each is defined
// here with gc's signature, on the pure Go kernels. A whole-program build
// emits them only when a program pulls them (codegen compatPushes).

//go:linkname compat_addMulVVW math/big.addMulVVW
func compat_addMulVVW(z, x []Word, y Word) (c Word) {
	return addMulVVWW(z, z, x, y, 0)
}

//go:linkname compat_shlVU math/big.shlVU
func compat_shlVU(z, x []Word, s uint) (c Word) {
	if s == 0 {
		copy(z, x)
		return 0
	}
	return lshVU(z, x, s)
}
