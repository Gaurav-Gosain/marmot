package source

type Box[T any] struct{ Value T }

func (b Box[T]) Get() T { return b.Value }

//go:noinline
func Identity[T any](v T) T { return v }

var Function = Identity[int]

func Method(v int) func() int { return Box[int]{v}.Get }
