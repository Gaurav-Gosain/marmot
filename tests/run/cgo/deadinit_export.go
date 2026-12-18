// A map read only by a Go function that C calls through //export. Dead
// initializer removal must keep its initializer (gc prints 7).
package main

/*
extern int goGet(void);
static int callGet(void) { return goGet(); }
*/
import "C"

//go:noinline
func val(n int) int { return n }

var seven = val(7)

var tab = map[string]int{"a": seven}

//export goGet
func goGet() C.int { return C.int(tab["a"]) }

func main() { println(C.callGet()) }
