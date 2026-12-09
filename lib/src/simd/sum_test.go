// marmot: sum_test.go of Go 1.27.4 (GOROOT/src/simd/sum_test.go) with the architecture
// condition removed from the build constraint, so that marmot builds the
// emulated package on every target. Go gates the package on
// GOEXPERIMENT=simd; this file keeps that gate. Nothing else differs.

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build goexperiment.simd

package simd_test

import (
	"simd"
)

func sum(x simd.Float32s) float32 {
	return boringSum(x)
}
