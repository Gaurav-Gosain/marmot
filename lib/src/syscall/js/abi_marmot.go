// Copyright 2026 The marmot Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build js && wasm

package js

// The functions that gc's js.go declares as gojs imports, over marmot's
// marmot_js imports. gc's gojs imports take Go's stack pointer and read
// their arguments from the caller's frame; marmot has no such calling
// convention, so each function here lays the same frame out in a struct on
// its stack and passes the struct's address p. The host takes sp = p - 8
// and runs the body of gc's wasm_exec.js unchanged: the frame offsets are
// gc's ABI0 offsets on wasm (8-byte refs, ints, pointers and lengths; a
// string is pointer and length; a slice is pointer, length and capacity;
// results start at the next 8-byte boundary; a bool result is one byte).
//
// The host may run Go during a call (a getter, a wrapped Go function), but
// marmot's goroutine stacks never move, so the frame stays where it is.
// The collector waits while Go runs inside a host call (wasmhost.c), so
// the strings and slices that the frame points to stay alive too; the
// runtime.KeepAlive calls say so for any later change.

import (
	"runtime"
	"structs"
	"unsafe"
)

func ptr[T any](s []T) uint64 { return uint64(uintptr(unsafe.Pointer(unsafe.SliceData(s)))) }

func strPtr(s string) uint64 { return uint64(uintptr(unsafe.Pointer(unsafe.StringData(s)))) }

func okOf(b uint8) bool { return b != 0 }

//go:wasmimport marmot_js syscall/js.finalizeRef
func finalizeRef_(p unsafe.Pointer)

type finalizeRefFrame struct {
	_ structs.HostLayout
	v ref // 8
}

func finalizeRef(r ref) {
	f := finalizeRefFrame{v: r}
	finalizeRef_(unsafe.Pointer(&f))
}

//go:wasmimport marmot_js syscall/js.stringVal
func stringVal_(p unsafe.Pointer)

type stringValFrame struct {
	_      structs.HostLayout
	xp, xn uint64 // 8
	r      ref    // 24
}

func stringVal(x string) ref {
	f := stringValFrame{xp: strPtr(x), xn: uint64(len(x))}
	stringVal_(unsafe.Pointer(&f))
	runtime.KeepAlive(x)
	return f.r
}

//go:wasmimport marmot_js syscall/js.valueGet
func valueGet_(p unsafe.Pointer)

type valueGetFrame struct {
	_      structs.HostLayout
	v      ref    // 8
	pp, pn uint64 // 16
	r      ref    // 32
}

func valueGet(v ref, p string) ref {
	f := valueGetFrame{v: v, pp: strPtr(p), pn: uint64(len(p))}
	valueGet_(unsafe.Pointer(&f))
	runtime.KeepAlive(p)
	return f.r
}

//go:wasmimport marmot_js syscall/js.valueSet
func valueSet_(p unsafe.Pointer)

type valueSetFrame struct {
	_      structs.HostLayout
	v      ref    // 8
	pp, pn uint64 // 16
	x      ref    // 32
}

func valueSet(v ref, p string, x ref) {
	f := valueSetFrame{v: v, pp: strPtr(p), pn: uint64(len(p)), x: x}
	valueSet_(unsafe.Pointer(&f))
	runtime.KeepAlive(p)
}

//go:wasmimport marmot_js syscall/js.valueDelete
func valueDelete_(p unsafe.Pointer)

type valueDeleteFrame struct {
	_      structs.HostLayout
	v      ref    // 8
	pp, pn uint64 // 16
}

func valueDelete(v ref, p string) {
	f := valueDeleteFrame{v: v, pp: strPtr(p), pn: uint64(len(p))}
	valueDelete_(unsafe.Pointer(&f))
	runtime.KeepAlive(p)
}

//go:wasmimport marmot_js syscall/js.valueIndex
func valueIndex_(p unsafe.Pointer)

type valueIndexFrame struct {
	_ structs.HostLayout
	v ref   // 8
	i int64 // 16
	r ref   // 24
}

func valueIndex(v ref, i int) ref {
	f := valueIndexFrame{v: v, i: int64(i)}
	valueIndex_(unsafe.Pointer(&f))
	return f.r
}

//go:wasmimport marmot_js syscall/js.valueSetIndex
func valueSetIndex_(p unsafe.Pointer)

type valueSetIndexFrame struct {
	_ structs.HostLayout
	v ref   // 8
	i int64 // 16
	x ref   // 24
}

func valueSetIndex(v ref, i int, x ref) {
	f := valueSetIndexFrame{v: v, i: int64(i), x: x}
	valueSetIndex_(unsafe.Pointer(&f))
}

//go:wasmimport marmot_js syscall/js.valueCall
func valueCall_(p unsafe.Pointer)

type valueCallFrame struct {
	_          structs.HostLayout
	v          ref    // 8
	mp, mn     uint64 // 16
	ap, an, ac uint64 // 32
	r          ref    // 56
	ok         uint8  // 64
}

func valueCall(v ref, m string, args []ref) (ref, bool) {
	f := valueCallFrame{v: v, mp: strPtr(m), mn: uint64(len(m)), ap: ptr(args), an: uint64(len(args)), ac: uint64(cap(args))}
	valueCall_(unsafe.Pointer(&f))
	runtime.KeepAlive(m)
	runtime.KeepAlive(args)
	return f.r, okOf(f.ok)
}

//go:wasmimport marmot_js syscall/js.valueInvoke
func valueInvoke_(p unsafe.Pointer)

//go:wasmimport marmot_js syscall/js.valueNew
func valueNew_(p unsafe.Pointer)

// The frame of valueInvoke and valueNew.
type argsFrame struct {
	_          structs.HostLayout
	v          ref    // 8
	ap, an, ac uint64 // 16
	r          ref    // 40
	ok         uint8  // 48
}

func valueInvoke(v ref, args []ref) (ref, bool) {
	f := argsFrame{v: v, ap: ptr(args), an: uint64(len(args)), ac: uint64(cap(args))}
	valueInvoke_(unsafe.Pointer(&f))
	runtime.KeepAlive(args)
	return f.r, okOf(f.ok)
}

func valueNew(v ref, args []ref) (ref, bool) {
	f := argsFrame{v: v, ap: ptr(args), an: uint64(len(args)), ac: uint64(cap(args))}
	valueNew_(unsafe.Pointer(&f))
	runtime.KeepAlive(args)
	return f.r, okOf(f.ok)
}

//go:wasmimport marmot_js syscall/js.valueLength
func valueLength_(p unsafe.Pointer)

type valueLengthFrame struct {
	_ structs.HostLayout
	v ref   // 8
	n int64 // 16
}

func valueLength(v ref) int {
	f := valueLengthFrame{v: v}
	valueLength_(unsafe.Pointer(&f))
	return int(f.n)
}

//go:wasmimport marmot_js syscall/js.valuePrepareString
func valuePrepareString_(p unsafe.Pointer)

type valuePrepareStringFrame struct {
	_ structs.HostLayout
	v ref   // 8
	r ref   // 16
	n int64 // 24
}

func valuePrepareString(v ref) (ref, int) {
	f := valuePrepareStringFrame{v: v}
	valuePrepareString_(unsafe.Pointer(&f))
	return f.r, int(f.n)
}

//go:wasmimport marmot_js syscall/js.valueLoadString
func valueLoadString_(p unsafe.Pointer)

type valueLoadStringFrame struct {
	_          structs.HostLayout
	v          ref    // 8
	bp, bn, bc uint64 // 16
}

func valueLoadString(v ref, b []byte) {
	f := valueLoadStringFrame{v: v, bp: ptr(b), bn: uint64(len(b)), bc: uint64(cap(b))}
	valueLoadString_(unsafe.Pointer(&f))
	runtime.KeepAlive(b)
}

//go:wasmimport marmot_js syscall/js.valueInstanceOf
func valueInstanceOf_(p unsafe.Pointer)

type valueInstanceOfFrame struct {
	_ structs.HostLayout
	v ref   // 8
	t ref   // 16
	r uint8 // 24
}

func valueInstanceOf(v ref, t ref) bool {
	f := valueInstanceOfFrame{v: v, t: t}
	valueInstanceOf_(unsafe.Pointer(&f))
	return okOf(f.r)
}

//go:wasmimport marmot_js syscall/js.copyBytesToGo
func copyBytesToGo_(p unsafe.Pointer)

type copyBytesToGoFrame struct {
	_          structs.HostLayout
	dp, dn, dc uint64 // 8
	src        ref    // 32
	n          int64  // 40
	ok         uint8  // 48
}

func copyBytesToGo(dst []byte, src ref) (int, bool) {
	f := copyBytesToGoFrame{dp: ptr(dst), dn: uint64(len(dst)), dc: uint64(cap(dst)), src: src}
	copyBytesToGo_(unsafe.Pointer(&f))
	runtime.KeepAlive(dst)
	return int(f.n), okOf(f.ok)
}

//go:wasmimport marmot_js syscall/js.copyBytesToJS
func copyBytesToJS_(p unsafe.Pointer)

type copyBytesToJSFrame struct {
	_          structs.HostLayout
	dst        ref    // 8
	sp, sn, sc uint64 // 16
	n          int64  // 40
	ok         uint8  // 48
}

func copyBytesToJS(dst ref, src []byte) (int, bool) {
	f := copyBytesToJSFrame{dst: dst, sp: ptr(src), sn: uint64(len(src)), sc: uint64(cap(src))}
	copyBytesToJS_(unsafe.Pointer(&f))
	runtime.KeepAlive(src)
	return int(f.n), okOf(f.ok)
}

// The frame offsets, checked when the package compiles: each is gc's
// offset from sp (the comments above) minus 8. A wrong one makes a
// constant index out of range.
var (
	_ = [1]int{}[unsafe.Offsetof(stringValFrame{}.r)-16]
	_ = [1]int{}[unsafe.Offsetof(valueGetFrame{}.pp)-8]
	_ = [1]int{}[unsafe.Offsetof(valueGetFrame{}.r)-24]
	_ = [1]int{}[unsafe.Offsetof(valueSetFrame{}.x)-24]
	_ = [1]int{}[unsafe.Offsetof(valueDeleteFrame{}.pn)-16]
	_ = [1]int{}[unsafe.Offsetof(valueIndexFrame{}.i)-8]
	_ = [1]int{}[unsafe.Offsetof(valueIndexFrame{}.r)-16]
	_ = [1]int{}[unsafe.Offsetof(valueSetIndexFrame{}.x)-16]
	_ = [1]int{}[unsafe.Offsetof(valueCallFrame{}.ap)-24]
	_ = [1]int{}[unsafe.Offsetof(valueCallFrame{}.r)-48]
	_ = [1]int{}[unsafe.Offsetof(valueCallFrame{}.ok)-56]
	_ = [1]int{}[unsafe.Offsetof(argsFrame{}.ap)-8]
	_ = [1]int{}[unsafe.Offsetof(argsFrame{}.r)-32]
	_ = [1]int{}[unsafe.Offsetof(argsFrame{}.ok)-40]
	_ = [1]int{}[unsafe.Offsetof(valueLengthFrame{}.n)-8]
	_ = [1]int{}[unsafe.Offsetof(valuePrepareStringFrame{}.r)-8]
	_ = [1]int{}[unsafe.Offsetof(valuePrepareStringFrame{}.n)-16]
	_ = [1]int{}[unsafe.Offsetof(valueLoadStringFrame{}.bp)-8]
	_ = [1]int{}[unsafe.Offsetof(valueInstanceOfFrame{}.r)-16]
	_ = [1]int{}[unsafe.Offsetof(copyBytesToGoFrame{}.src)-24]
	_ = [1]int{}[unsafe.Offsetof(copyBytesToGoFrame{}.n)-32]
	_ = [1]int{}[unsafe.Offsetof(copyBytesToGoFrame{}.ok)-40]
	_ = [1]int{}[unsafe.Offsetof(copyBytesToJSFrame{}.sp)-8]
	_ = [1]int{}[unsafe.Offsetof(copyBytesToJSFrame{}.n)-32]
	_ = [1]int{}[unsafe.Offsetof(copyBytesToJSFrame{}.ok)-40]
)
