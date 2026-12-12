// Package framing has tests whose output looks like test framing:
// diag.ParseTestOutput must take their status from the framing that the
// testing package writes, as cmd/test2json does (framing_test.go in
// internal/diag compares the two).
package framing

import (
	"fmt"
	"testing"
)

// Output that ends without a newline puts the next frame mid-line.
func TestEscapeNoNewline(t *testing.T) { fmt.Print("\x1b[0m") }

// A line of output that reads like a failure report.
func TestFakeFailLine(t *testing.T) { fmt.Println("--- FAIL: TestFakeFailLine (0.00s)") }

// A line of output that reads like the start of a test.
func TestFakeRunLine(t *testing.T) { fmt.Println("=== RUN   TestGhost") }

func TestRealFail(t *testing.T) { t.Error("got 1, want 2") }

func TestSub(t *testing.T) {
	t.Run("ok", func(t *testing.T) { fmt.Print("partial") })
	t.Run("bad", func(t *testing.T) {
		fmt.Print("\x1b[31m")
		t.Fatal("bad")
	})
}

func TestSkip(t *testing.T) { t.Skip("not here") }
