// crypto/subtle.WithDataIndependentTiming sets PSTATE.DIT on arm64 CPUs
// with FEAT_DIT, as in gc: inside f, in goroutines that f starts (for their
// whole life), and not elsewhere; GODEBUG=dataindependenttiming=1 sets it
// everywhere. Before, marmot ran f without DIT. C reads the bit of the
// thread it runs on. On other CPUs every line checks that nothing is set.
package main

/*
#include <stdint.h>
#if defined(__aarch64__) && defined(__linux__)
#include <sys/auxv.h>
static int has_dit(void) { return (getauxval(AT_HWCAP) >> 24) & 1; }
#elif defined(__aarch64__) && defined(__APPLE__)
#include <sys/sysctl.h>
static int has_dit(void) { int v = 0; size_t n = sizeof v; return sysctlbyname("hw.optional.arm.FEAT_DIT", &v, &n, 0, 0) == 0 && v; }
#else
static int has_dit(void) { return 0; }
#endif
static int dit(void) {
#if defined(__aarch64__)
	if (!has_dit()) return 0;
	uint64_t v;
	__asm__ volatile("mrs %0, s3_3_c4_c2_5" : "=r"(v));
	return (v >> 24) & 1;
#else
	return 0;
#endif
}
*/
import "C"

import (
	"crypto/subtle"
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

var supported = C.has_dit() != 0

func on() bool { return C.dit() != 0 }

// check prints whether DIT is as gc sets it: on where want is true (on a
// CPU with DIT), off elsewhere.
func check(what string, want bool) {
	fmt.Printf("%s: DIT as gc sets it %v\n", what, on() == (want && supported))
}

func main() {
	if os.Getenv("DIT_CHILD") == "1" {
		check("GODEBUG=dataindependenttiming=1, main", true)
		done := make(chan bool)
		go func() {
			check("GODEBUG=dataindependenttiming=1, a goroutine", true)
			done <- true
		}()
		<-done
		return
	}
	runtime.GOMAXPROCS(2)
	check("before", false)
	child := make(chan bool)
	release := make(chan bool)
	subtle.WithDataIndependentTiming(func() {
		check("inside f", true)
		for i := 0; i < 100; i++ {
			runtime.Gosched() // other goroutines run on this thread meanwhile
		}
		check("inside f after yields", true)
		subtle.WithDataIndependentTiming(func() { check("nested", true) })
		check("after the nested call", true)
		go func() {
			<-release
			check("goroutine started in f, after f returned", true)
			child <- true
		}()
	})
	check("after f", false)
	other := make(chan bool)
	stop := make(chan bool)
	go func() { // runs on the threads the DIT goroutine ran on, too
		for {
			select {
			case <-stop:
				other <- on() == false
				return
			default:
				runtime.Gosched()
			}
		}
	}()
	release <- true
	<-child
	stop <- true
	fmt.Println("other goroutine: DIT as gc sets it", <-other)
	func() {
		defer func() { recover(); check("after a panic in f", false) }()
		subtle.WithDataIndependentTiming(func() { panic("x") })
	}()

	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "DIT_CHILD=1", "GODEBUG=dataindependenttiming=1")
	out, err := cmd.CombinedOutput()
	fmt.Printf("%s", out)
	if err != nil {
		fmt.Println(err)
	}
}
