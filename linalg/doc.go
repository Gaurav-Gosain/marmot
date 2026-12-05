// Package linalg holds dense linear algebra kernels for float32 and float64
// in plain Go: matrix products (GEMM), matrix-vector products (GEMV), and the
// vector operations that neural network inference needs.
//
// Matrices are row-major slices with a leading dimension, as in CBLAS with
// CblasRowMajor: element (i, j) of an m x n matrix a with leading dimension
// lda is a[i*lda+j], and lda >= n.
//
// The matrix product follows the design of GotoBLAS and BLIS: the operands
// are copied into packed blocks sized for the caches, and a small
// register-blocked micro-kernel does all the arithmetic. See K. Goto and
// R. van de Geijn, "Anatomy of high-performance matrix multiplication", ACM
// TOMS 34(3), 2008, and F. Van Zee and R. van de Geijn, "BLIS: A framework
// for rapidly instantiating BLAS functionality", ACM TOMS 41(3), 2015.
//
// Every function is plain Go that any Go compiler builds. marmot compiles
// the micro-kernels to vector code.
package linalg

//go:generate go test -run TestGenerated -update
