// Copyright 2019 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// The object reader below follows the Go object file format of
// cmd/internal/goobj (objfile.go and funcinfo.go) as of Go 1.27, the
// version in objVersion. It reads only what the importer needs and keeps
// every table flat: rows indexed by int ids, names as offsets into the
// object's own bytes. It checks every offset, so a damaged or foreign
// object is an error, not a crash.

package goasm

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// objVersion is the Go release whose object format this reader follows.
// An object from another release is refused (the package falls back to
// its pure Go files).
const objVersion = "go1.27"

// objMagic is the format magic of cmd/internal/goobj (Go 1.20 and later).
const objMagic = "\x00go120ld"

// Block numbers of the header's offset table.
const (
	blkAutolib = iota
	blkPkgIdx
	blkFile
	blkSymdef
	blkHashed64def
	blkHasheddef
	blkNonpkgdef
	blkNonpkgref
	blkRefFlags
	blkHash64
	blkHash
	blkRelocIdx
	blkAuxIdx
	blkDataIdx
	blkReloc
	blkAux
	blkData
	blkRefName
	blkEnd
	nBlk
)

// Special package indices of a symbol reference.
const (
	pkgIdxNone     = (1<<31 - 1) - iota // non-package symbols (all named symbols of an asm object)
	pkgIdxHashed64                      // short hashed symbols
	pkgIdxHashed                        // hashed symbols
	pkgIdxBuiltin                       // predefined runtime symbols
	pkgIdxSelf                          // symbols defined in this object
)

const (
	symSize      = 8 + 2 + 1 + 1 + 1 + 4 + 4
	relocSize    = 4 + 1 + 2 + 8 + 8
	auxSize      = 1 + 8
	refNameSize  = 8 + 8
	symABIStatic = ^uint16(0)
)

// Object flags.
const (
	objFlagShared       = 1 << 0
	objFlagFromAssembly = 1 << 2
)

// Symbol flags (Flag).
const (
	symFlagDupok   = 1 << 0
	symFlagLocal   = 1 << 1
	symFlagLeaf    = 1 << 3
	symFlagNoSplit = 1 << 4
)

// Aux symbol kinds.
const (
	auxFuncInfo = 1
)

// A str is a name: an offset and a length in Object.b.
type str struct{ off, n uint32 }

// symRow is one symbol: defined (def) or referenced by name.
type symRow struct {
	name             str
	abi              uint16
	kind             uint8 // objabi.SymKind
	flag, flag2      uint8
	size, align      uint32
	def              bool
	relocLo, relocHi uint32 // rows of Object.relocs
	dataLo, dataHi   uint32 // bytes of Object.b
	funcInfo         int32  // symbol id of the FuncInfo aux symbol, or -1
	aux              bool   // an aux symbol of another (FuncInfo, pcdata, DWARF)
	builtin          int16  // 1 + index in builtins for a predefined runtime symbol, else 0
}

// relocRow is one relocation of a defined symbol.
type relocRow struct {
	off int32
	siz uint8
	typ uint16
	add int64
	sym int32 // symbol id, or -1 for none
}

// Object is a Go object file read into flat tables. Symbol ids index
// syms: the object's own definitions first (self, hashed64, hashed,
// non-package), then non-package references.
type Object struct {
	b      []byte
	goos   string
	goarch string
	flags  uint32
	syms   []symRow
	relocs []relocRow
	// first symbol id of each definition block, to resolve references
	selfBase, h64Base, hBase, nonpkgBase    int32
	nSelf, nH64, nH, nNonpkgDef, nNonpkgRef int32
	builtinIDs                              map[uint32]int32 // builtin index -> symbol id
}

var errShort = errors.New("goasm: object file truncated")

// readObject reads the output of go tool asm: a text header
// ("go object GOOS GOARCH VERSION ...\n!\n") and the binary object.
func readObject(b []byte) (*Object, error) {
	nl := bytes.IndexByte(b[:min(len(b), 256)], '\n')
	if nl < 0 || !bytes.HasPrefix(b, []byte("go object ")) {
		return nil, errors.New("goasm: not a Go object file")
	}
	f := strings.Fields(string(b[:nl]))
	if len(f) < 5 {
		return nil, fmt.Errorf("goasm: bad object header %q", b[:nl])
	}
	if v := f[4]; v != objVersion && !strings.HasPrefix(v, objVersion+".") && !strings.HasPrefix(v, objVersion+"-") && !strings.HasPrefix(v, objVersion+"rc") {
		return nil, fmt.Errorf("goasm: object from %s, the reader follows %s", v, objVersion)
	}
	rest := b[nl+1:]
	if len(rest) < 2 || rest[0] != '!' || rest[1] != '\n' {
		return nil, errors.New("goasm: object header without !")
	}
	o := &Object{b: rest[2:], goos: f[2], goarch: f[3]}
	if err := o.read(); err != nil {
		return nil, err
	}
	return o, nil
}

func (o *Object) u32(off uint32) (uint32, error) {
	if uint64(off)+4 > uint64(len(o.b)) {
		return 0, errShort
	}
	return binary.LittleEndian.Uint32(o.b[off:]), nil
}

func (o *Object) read() error {
	b := o.b
	if len(b) < len(objMagic) || string(b[:len(objMagic)]) != objMagic {
		return errors.New("goasm: wrong object magic")
	}
	off := uint32(len(objMagic)) + 8 // magic, fingerprint
	var err error
	if o.flags, err = o.u32(off); err != nil {
		return err
	}
	off += 4
	var blk [nBlk]uint32
	for i := range blk {
		if blk[i], err = o.u32(off); err != nil {
			return err
		}
		off += 4
		if blk[i] > uint32(len(b)) || i > 0 && blk[i] < blk[i-1] {
			return errors.New("goasm: bad block offsets")
		}
	}
	count := func(k, size int) int32 { return int32((blk[k+1] - blk[k]) / uint32(size)) }
	o.nSelf, o.nH64, o.nH = count(blkSymdef, symSize), count(blkHashed64def, symSize), count(blkHasheddef, symSize)
	o.nNonpkgDef, o.nNonpkgRef = count(blkNonpkgdef, symSize), count(blkNonpkgref, symSize)
	nDef := o.nSelf + o.nH64 + o.nH + o.nNonpkgDef
	o.selfBase, o.h64Base, o.hBase, o.nonpkgBase = 0, o.nSelf, o.nSelf+o.nH64, o.nSelf+o.nH64+o.nH
	o.syms = make([]symRow, 0, nDef+o.nNonpkgRef)
	for _, k := range []int{blkSymdef, blkHashed64def, blkHasheddef, blkNonpkgdef, blkNonpkgref} {
		for p := blk[k]; p+symSize <= blk[k+1]; p += symSize {
			s := b[p : p+symSize]
			r := symRow{
				name:     str{n: binary.LittleEndian.Uint32(s), off: binary.LittleEndian.Uint32(s[4:])},
				abi:      binary.LittleEndian.Uint16(s[8:]),
				kind:     s[10],
				flag:     s[11],
				flag2:    s[12],
				size:     binary.LittleEndian.Uint32(s[13:]),
				align:    binary.LittleEndian.Uint32(s[17:]),
				def:      k != blkNonpkgref,
				funcInfo: -1,
			}
			if uint64(r.name.off)+uint64(r.name.n) > uint64(len(b)) {
				return errShort
			}
			o.syms = append(o.syms, r)
		}
	}
	// Relocations, aux symbols and data of the nDef defined symbols.
	idx := func(k int, i int32) (uint32, error) { return o.u32(blk[k] + uint32(i)*4) }
	nReloc := (blk[blkReloc+1] - blk[blkReloc]) / relocSize
	o.relocs = make([]relocRow, 0, nReloc)
	for i := int32(0); i < nDef; i++ {
		lo, err1 := idx(blkRelocIdx, i)
		hi, err2 := idx(blkRelocIdx, i+1)
		dlo, err3 := idx(blkDataIdx, i)
		dhi, err4 := idx(blkDataIdx, i+1)
		alo, err5 := idx(blkAuxIdx, i)
		ahi, err6 := idx(blkAuxIdx, i+1)
		if err := errors.Join(err1, err2, err3, err4, err5, err6); err != nil {
			return err
		}
		if lo > hi || hi > nReloc || dlo > dhi || uint64(blk[blkData])+uint64(dhi) > uint64(blk[blkData+1]) || alo > ahi || uint64(ahi)*auxSize > uint64(blk[blkAux+1]-blk[blkAux]) {
			return errors.New("goasm: bad symbol index")
		}
		// o.ref appends a row for each new builtin it meets, which can move
		// o.syms: write symbol i by index after the references.
		relocLo := uint32(len(o.relocs))
		for j := lo; j < hi; j++ {
			p := blk[blkReloc] + j*relocSize
			rb := b[p : p+relocSize]
			sym, err := o.ref(binary.LittleEndian.Uint32(rb[15:]), binary.LittleEndian.Uint32(rb[19:]))
			if err != nil {
				return err
			}
			o.relocs = append(o.relocs, relocRow{
				off: int32(binary.LittleEndian.Uint32(rb)),
				siz: rb[4],
				typ: binary.LittleEndian.Uint16(rb[5:]),
				add: int64(binary.LittleEndian.Uint64(rb[7:])),
				sym: sym,
			})
		}
		o.syms[i].relocLo, o.syms[i].relocHi = relocLo, uint32(len(o.relocs))
		o.syms[i].dataLo, o.syms[i].dataHi = blk[blkData]+dlo, blk[blkData]+dhi
		for j := alo; j < ahi; j++ {
			p := blk[blkAux] + j*auxSize
			a, err := o.ref(binary.LittleEndian.Uint32(b[p+1:]), binary.LittleEndian.Uint32(b[p+5:]))
			if err != nil {
				return err
			}
			if a < 0 {
				continue
			}
			o.syms[a].aux = true
			if b[p] == auxFuncInfo {
				o.syms[i].funcInfo = a
			}
		}
	}
	return nil
}

// ref resolves a symbol reference to a symbol id, -1 for the nil
// reference. Asm objects name every non-static symbol (pkgIdxNone).
func (o *Object) ref(pkg, idx uint32) (int32, error) {
	var base, n int32
	switch pkg {
	case 0:
		if idx == 0 {
			return -1, nil
		}
		return 0, errors.New("goasm: bad symbol reference")
	case pkgIdxSelf:
		base, n = o.selfBase, o.nSelf
	case pkgIdxHashed64:
		base, n = o.h64Base, o.nH64
	case pkgIdxHashed:
		base, n = o.hBase, o.nH
	case pkgIdxNone:
		base, n = o.nonpkgBase, o.nNonpkgDef+o.nNonpkgRef
	case pkgIdxBuiltin:
		// A predefined runtime symbol (runtime.morestack in the prologue of
		// a function with a stack check) gets a row of its own on first use.
		if idx >= uint32(len(builtins)) {
			return 0, errors.New("goasm: builtin symbol index out of range")
		}
		if id, ok := o.builtinIDs[idx]; ok {
			return id, nil
		}
		if o.builtinIDs == nil {
			o.builtinIDs = map[uint32]int32{}
		}
		id := int32(len(o.syms))
		o.syms = append(o.syms, symRow{abi: uint16(builtins[idx].abi), builtin: int16(idx + 1), funcInfo: -1})
		o.builtinIDs[idx] = id
		return id, nil
	default:
		// Indexed references to other packages do not occur in assembler
		// output.
		return 0, fmt.Errorf("goasm: unsupported symbol reference (package index %d)", pkg)
	}
	if int64(idx) >= int64(n) {
		return 0, errors.New("goasm: symbol index out of range")
	}
	return base + int32(idx), nil
}

// name is the name of symbol id.
func (o *Object) name(id int32) string {
	if b := o.syms[id].builtin; b > 0 {
		return builtins[b-1].name
	}
	s := o.syms[id].name
	return string(o.b[s.off : s.off+s.n])
}

// data is the content of defined symbol id.
func (o *Object) data(id int32) []byte {
	s := &o.syms[id]
	return o.b[s.dataLo:s.dataHi]
}

// frame returns the args and locals (frame) sizes of a TEXT symbol from
// its FuncInfo, and ok false when it has none.
func (o *Object) frame(id int32) (args, locals uint32, ok bool) {
	fi := o.syms[id].funcInfo
	if fi < 0 || !o.syms[fi].def {
		return 0, 0, false
	}
	d := o.data(fi)
	if len(d) < 8 {
		return 0, 0, false
	}
	return binary.LittleEndian.Uint32(d), binary.LittleEndian.Uint32(d[4:]), true
}
