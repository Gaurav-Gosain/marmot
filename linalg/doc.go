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
//
// # Common tasks
//
//   - Multiply matrices: [Sgemm] and [Dgemm]. Set a trans flag to use the
//     transpose of an operand without a copy.
//   - Multiply a matrix by a vector: [Sgemv] and [Dgemv].
//   - Vector operations: [Sdot], [Saxpy] and [Sscal].
//   - Neural network layers: [Softmax], [RMSNorm], [LayerNorm] and [SiLU].
//   - Quantized weights in the formats of llama.cpp: [QuantizeQ4_0],
//     [QuantizeQ8_0], [MatMulQ4_0] and [MatMulQ8_0].
//
// # Differences from Go
//
// The kernels carry two directives that gc reads as comments.
// //marmot:fastmath lets marmot fuse a multiply and an add into one FMA
// instruction (contract) and reorder a sum so that it vectorizes (reassoc).
// //marmot:target x86-64-v3 makes marmot compile a second copy of the
// function for AVX2, which runs when the processor has it. A sum can then
// differ from the gc result in the last bits. Inputs whose products and
// sums are exact in float32, such as small integers, give the same results
// with both compilers.
package linalg

//go:generate go test -run TestGenerated -update
