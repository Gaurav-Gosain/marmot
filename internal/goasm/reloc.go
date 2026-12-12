// Copyright 2013 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package goasm

// Relocation types of cmd/internal/objabi (reloctype.go) that assembler
// output for amd64 and arm64 uses, numbered as in Go 1.27 (objVersion).
// TestRelocTypes checks the numbers against the installed GOROOT.
const (
	rADDR               = 1
	rADDRARM64          = 3
	rCALL               = 7
	rCALLARM64          = 9
	rCALLIND            = 10
	rPCREL              = 14
	rTLS_LE             = 15
	rTLS_IE             = 16
	rGOTPCREL           = 29
	rARM64_TLS_LE       = 32
	rARM64_TLS_IE       = 33
	rARM64_GOTPCREL     = 34
	rARM64_GOT          = 35
	rARM64_PCREL        = 36
	rARM64_PCREL_LDST8  = 37
	rARM64_PCREL_LDST16 = 38
	rARM64_PCREL_LDST32 = 39
	rARM64_PCREL_LDST64 = 40
	rARM64_LDST8        = 41
	rARM64_LDST16       = 42
	rARM64_LDST32       = 43
	rARM64_LDST64       = 44
	rARM64_LDST128      = 45
)

// relocNames maps each type above to its objabi name, for the check
// against GOROOT and for error messages.
var relocNames = map[uint16]string{
	rADDR: "R_ADDR", rADDRARM64: "R_ADDRARM64", rCALL: "R_CALL", rCALLARM64: "R_CALLARM64",
	rCALLIND: "R_CALLIND", rPCREL: "R_PCREL", rTLS_LE: "R_TLS_LE", rTLS_IE: "R_TLS_IE",
	rGOTPCREL: "R_GOTPCREL", rARM64_TLS_LE: "R_ARM64_TLS_LE", rARM64_TLS_IE: "R_ARM64_TLS_IE",
	rARM64_GOTPCREL: "R_ARM64_GOTPCREL", rARM64_GOT: "R_ARM64_GOT", rARM64_PCREL: "R_ARM64_PCREL",
	rARM64_PCREL_LDST8: "R_ARM64_PCREL_LDST8", rARM64_PCREL_LDST16: "R_ARM64_PCREL_LDST16",
	rARM64_PCREL_LDST32: "R_ARM64_PCREL_LDST32", rARM64_PCREL_LDST64: "R_ARM64_PCREL_LDST64",
	rARM64_LDST8: "R_ARM64_LDST8", rARM64_LDST16: "R_ARM64_LDST16", rARM64_LDST32: "R_ARM64_LDST32",
	rARM64_LDST64: "R_ARM64_LDST64", rARM64_LDST128: "R_ARM64_LDST128",
}
