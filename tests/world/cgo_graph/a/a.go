package a

// static int one(void) { return 1; }
import "C"

import "marmotworld/cgo_graph/internal/c"

// F is 1 from C plus internal/c's H.
func F() int { return int(C.one()) + c.H() }
