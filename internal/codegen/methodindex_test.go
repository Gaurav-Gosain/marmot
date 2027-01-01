package codegen

import (
	"go/types"
	"slices"
	"testing"
)

// Filtering by method name must retain every implementation, in order.
// Include promoted methods, pointer receivers and two instantiations with
// the same method name but different signatures.
func TestMethodIndexAgainstScan(t *testing.T) {
	prog, pkgs, _, _ := buildTestProg(t, []testSrc{{"p", `package p
type Box[T any] struct{ V T }
func (b Box[T]) Read() T { return b.V }
func (b *Box[T]) Write(t T) { b.V = t }
type A struct{ Box[int] }
type B struct{ *Box[string] }
type C struct{ Box[int]; B }
type Reader interface{ Read() int }
type Both interface{ Read() string; Write(string) }
type Empty interface{}
type Absent interface{ Missing() }
`}})
	p := &Program{prog: prog}
	for _, name := range []string{"A", "B", "C", "Reader"} {
		typ := pkgs[0].Type(name).Type()
		p.ifaceTypeList = append(p.ifaceTypeList, typ, types.NewPointer(typ))
	}
	for _, name := range []string{"Reader", "Both", "Empty", "Absent"} {
		it := pkgs[0].Type(name).Type().Underlying().(*types.Interface)
		var got, want []types.Type
		for _, typ := range p.ifaceTypeList {
			if !types.IsInterface(typ) && types.Implements(typ, it) {
				want = append(want, typ)
			}
		}
		for typ := range p.withMethodsOf(it) {
			if types.Implements(typ, it) {
				got = append(got, typ)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
}
