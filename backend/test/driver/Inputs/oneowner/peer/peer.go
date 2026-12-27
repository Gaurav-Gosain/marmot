package peer

import "github.com/Gaurav-Gosain/marmot/backend/test/driver/Inputs/oneowner/source"

var Function = source.Identity[int]

func Method(v int) func() int { return source.Box[int]{Value: v}.Get }

func Unbox(v any) int {
	switch b := v.(type) {
	case source.Box[int]:
		return b.Get()
	case source.Box[string]:
		return len(b.Get())
	default:
		return -1
	}
}
