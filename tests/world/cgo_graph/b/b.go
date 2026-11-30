package b

// static int two(void) { return 2; }
import "C"

import "marmotworld/cgo_graph/internal/c"

// G is 2 from C plus internal/c's H.
func G() int { return int(C.two()) + c.H() }
