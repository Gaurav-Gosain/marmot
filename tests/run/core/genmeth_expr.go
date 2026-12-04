package main

// Method expressions of generic methods (Go 1.27) whose type arguments are
// type parameters of the enclosing function: x/tools' SSA builder cannot
// make their thunks, so the loader rewrites them into function literals
// (internal/loader/genmethexpr.go). Value and pointer receivers, a variadic
// method, several results and none; and a method expression whose type
// arguments are concrete, which is left as it is.

import (
	"fmt"
	"strings"
)

type S[A any] struct{ a A }

func (s S[A]) Pair[B any](b B) string { return fmt.Sprintf("%v/%v", s.a, b) }

func (s *S[A]) Set[B any](a A, b B) string {
	s.a = a
	return fmt.Sprintf("%v<-%v", s.a, b)
}

func (s S[A]) Join[B any](sep string, bs ...B) string {
	var parts []string
	for _, b := range bs {
		parts = append(parts, fmt.Sprint(b))
	}
	return fmt.Sprint(s.a) + ":" + strings.Join(parts, sep)
}

func (s S[A]) Two[B any](b B) (A, B, error) { return s.a, b, nil }

func (s S[A]) None[B any](out *[]string, b B) { *out = append(*out, fmt.Sprint(s.a, b)) }

func pair[A, B any]() func(S[A], B) string { return S[A].Pair[B] }

func set[A, B any]() func(*S[A], A, B) string { return (*S[A]).Set[B] }

func join[A, B any]() func(S[A], string, ...B) string { return S[A].Join[B] }

func two[A, B any]() func(S[A], B) (A, B, error) { return S[A].Two[B] }

func none[A, B any]() func(S[A], *[]string, B) { return S[A].None[B] }

func main() {
	fmt.Println(pair[int, string]()(S[int]{1}, "x"))
	s := &S[string]{"old"}
	fmt.Println(set[string, float64]()(s, "new", 2.5), s.a)
	fmt.Println(join[int, rune]()(S[int]{7}, ",", 'a', 'b'), join[int, int]()(S[int]{8}, "-"))
	fmt.Println(two[bool, uint8]()(S[bool]{true}, 3))
	var out []string
	none[int, string]()(S[int]{4}, &out, "z")
	fmt.Println(out)
	static := S[int].Pair[bool]
	fmt.Println(static(S[int]{9}, false))
}
