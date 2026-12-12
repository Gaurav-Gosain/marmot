// Command exitcode exits with os.Exit(3). Under -race the program exited 0:
// TSan's fini ran for every exit code and exited by itself.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println("exit 3")
	os.Exit(3)
}
