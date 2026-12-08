package reflect

import (
	"internal/rtabi"
	"unsafe"
)

// SetIterKey and SetIterValue (value.go) read the map entry in place, as in
// gc's reflect. They were v.Set(iter.Key()) and v.Set(iter.Value()), and Key
// and Value box a copy of every entry that does not fit in a pointer. This
// file holds the code so that value.go keeps its line numbers.

func (v Value) setIterKey(iter *MapIter) {
	if !iter.init {
		panic("reflect: Value.SetIterKey called before Next")
	}
	if iter.hiter.Key == nil {
		panic("reflect: Value.SetIterKey called on exhausted iterator")
	}
	t := (*rtabi.MapType)(unsafe.Pointer(iter.m.typ_))
	v.setFromMap("reflect.MapIter.SetKey", t.Key, iter.m.flag, iter.hiter.Key)
}

func (v Value) setIterValue(iter *MapIter) {
	if !iter.init {
		panic("reflect: Value.SetIterValue called before Next")
	}
	if iter.hiter.Key == nil {
		panic("reflect: Value.SetIterValue called on exhausted iterator")
	}
	t := (*rtabi.MapType)(unsafe.Pointer(iter.m.typ_))
	v.setFromMap("reflect.MapIter.SetValue", t.Elem, iter.m.flag, iter.hiter.Elem)
}

// setFromMap is v.Set of the value of type typ that ptr points to inside a
// map whose Value flags are mfl. The value is read in place. flagAddr makes
// a conversion to an interface copy it, so no interface aliases map memory
// (gc's SetIterKey leaves such an interface pointing into the map).
func (v Value) setFromMap(context string, typ *rtabi.Type, mfl flag, ptr unsafe.Pointer) {
	v.mustBeAssignable()
	mfl.mustBeExported() // do not let an unexported map leak
	x := Value{typ, ptr, mfl.ro() | flag(typ.Kind()) | flagIndir | flagAddr}
	var target unsafe.Pointer
	if v.kind() == Interface {
		target = v.ptr
	}
	x = x.assignTo(context, v.typ_, target)
	typedmemmove(v.typ_, v.ptr, x.ptr)
}
