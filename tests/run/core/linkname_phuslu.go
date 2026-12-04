package main

// phuslu/log's fast caller lookup (fastcaller.go): gc's findfunc,
// funcInfo.entry, funcline1, newInlineUnwinder and srcFunc.name with its
// declarations of gc's types, and its pcFileLineName. The program prints
// the file, line and function of known call sites.

import (
	"fmt"
	"path/filepath"
	"runtime"
	"unsafe"
)

type funcInfo struct {
	*_func
	datap *moduledata
}

type srcFunc struct {
	datap     *moduledata
	nameOff   int32
	startLine int32
	funcID    uint8
}

type _func struct {
	entryOff    uint32
	nameOff     int32
	args        int32
	deferreturn uint32
	pcsp        uint32
	pcfile      uint32
	pcln        uint32
	npcdata     uint32
	cuOffset    uint32
	startLine   int32
	funcID      uint8
	flag        uint8
	_           [1]byte
	nfuncdata   uint8
}

type moduledata struct {
	pcHeader    unsafe.Pointer
	funcnametab []byte
	cutab       []uint32
	filetab     []byte
	pctab       []byte
	pclntable   []byte
}

type inlinedCall struct {
	funcID    uint8
	_         [3]byte
	nameOff   int32
	parentPc  int32
	startLine int32
}

type inlineUnwinder struct {
	f       funcInfo
	inlTree *[1 << 20]inlinedCall
}

type inlineFrame struct {
	pc    uintptr
	index int32
}

//go:linkname findfunc runtime.findfunc
func findfunc(pc uintptr) funcInfo

//go:linkname funcInfoEntry runtime.funcInfo.entry
func funcInfoEntry(f funcInfo) uintptr

//go:linkname funcline1 runtime.funcline1
func funcline1(f funcInfo, targetpc uintptr, strict bool) (file string, line int32)

//go:linkname newInlineUnwinder runtime.newInlineUnwinder
func newInlineUnwinder(f funcInfo, pc uintptr) (inlineUnwinder, inlineFrame)

//go:linkname srcFunc_name runtime.srcFunc.name
func srcFunc_name(srcFunc) string

func pcFileLineName(pc uintptr) (file string, line int, name string) {
	f := findfunc(pc)
	if f._func == nil {
		return
	}
	entry := funcInfoEntry(f)
	if pc > entry {
		pc--
	}
	file1, line32 := funcline1(f, pc, false)
	file, line = file1, int(line32)
	u, uf := newInlineUnwinder(f, pc)
	var sf srcFunc
	if uf.index < 0 {
		sf = srcFunc{f.datap, f._func.nameOff, f._func.startLine, f._func.funcID}
	} else {
		t := &u.inlTree[uf.index]
		sf = srcFunc{u.f.datap, t.nameOff, t.startLine, t.funcID}
	}
	name = srcFunc_name(sf)
	return
}

//go:noinline
func site() uintptr {
	pc, _, _, _ := runtime.Caller(0)
	return pc
}

type logger struct{}

//go:noinline
func (logger) where() uintptr {
	var pcs [1]uintptr
	runtime.Callers(1, pcs[:])
	return pcs[0]
}

func main() {
	for _, pc := range []uintptr{site(), logger{}.where()} {
		file, line, name := pcFileLineName(pc)
		fmt.Println(filepath.Base(file), line, name)
	}
	f := findfunc(0)
	fmt.Println("findfunc(0) nil:", f._func == nil)
}
