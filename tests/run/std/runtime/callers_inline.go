// runtime.Caller(1) and FuncForPC in a method inlined into its caller name
// the logical caller, as testify's Mock.Called needs.
package main

import (
	"fmt"
	"runtime"
	"strings"
)

type Mock struct{}

func (m *Mock) Called() string {
	pc, _, _, _ := runtime.Caller(1)
	name := runtime.FuncForPC(pc).Name()
	return name[strings.LastIndex(name, ".")+1:]
}

type Obj struct{ Mock }

func (o *Obj) TheExampleMethod() string { return o.Called() }

func (o *Obj) Other(x int) string {
	if x > 0 {
		return o.Called()
	}
	return ""
}

func main() {
	o := &Obj{}
	fmt.Println(o.TheExampleMethod())
	fmt.Println(o.Other(1))
}
