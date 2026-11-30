// cgo packages that import each other (issue #2): the main package uses cgo and imports a
// and b only from that file; a and b use cgo and import internal/c, which uses cgo and
// imports the plain package d. A chain (main, a, internal/c, d) and a diamond (a and b
// over internal/c), under a module path without a dot, as std has.
package main

// static int base(void) { return 100; }
import "C"

import (
	"fmt"

	"marmotworld/cgo_graph/a"
	"marmotworld/cgo_graph/b"
)

func main() {
	fmt.Println(int(C.base()), a.F(), b.G(), a.F()+b.G())
}
