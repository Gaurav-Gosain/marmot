package c

// static int three(void) { return 3; }
import "C"

import "marmotworld/cgo_graph/d"

// H is 3 from C plus d.K.
func H() int { return int(C.three()) + d.K }
