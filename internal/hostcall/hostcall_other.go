//go:build !wasip1

package hostcall

import (
	"context"
	"errors"
)

var errNoHost = errors.New("the program does not run in a wasm host")

// RunIdle returns -1 outside wasm.
func RunIdle() int64 { return -1 }

// Await fails outside wasm.
func Await(ctx context.Context, h int32) (int32, []byte, error) { return 0, nil, errNoHost }

// Bytes fails outside wasm.
func Bytes(read func(p *byte, n int32) int32) ([]byte, error) { return nil, errNoHost }
