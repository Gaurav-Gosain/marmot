// runtime/debug.SetCrashOutput: an unrecovered panic is printed to the
// file as well as to standard error, as in gc. Before, marmot dropped the
// file.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
)

func main() {
	if f := os.Getenv("CRASH_CHILD"); f != "" {
		out, err := os.Create(f)
		if err != nil {
			fmt.Println(err)
			return
		}
		if err := debug.SetCrashOutput(out, debug.CrashOptions{}); err != nil {
			fmt.Println(err)
		}
		out.Close()
		fmt.Println("before the panic")
		panic("boom")
	}
	f := filepath.Join(os.TempDir(), fmt.Sprintf("crashout-%d.txt", os.Getpid()))
	defer os.Remove(f)
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "CRASH_CHILD="+f)
	out, _ := cmd.CombinedOutput()
	b, _ := os.ReadFile(f)
	s := string(b)
	fmt.Println("stderr has the panic:", strings.Contains(string(out), "panic: boom"))
	fmt.Println("file has the panic:", strings.Contains(s, "panic: boom"))
	fmt.Println("file has the goroutine:", strings.Contains(s, "goroutine 1 [running]:"))
	fmt.Println("file has no program output:", !strings.Contains(s, "before the panic"))
}
