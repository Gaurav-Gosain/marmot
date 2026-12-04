package main

// strings and bytes TrimLeft, TrimRight and Trim with constant cutsets:
// one ASCII byte, several, the same byte twice, non-ASCII, and inputs that
// are empty, all cutset, or have the cutset only inside. A dev build calls
// the overlay's helpers for the ASCII ones (codegen trimFold); the results
// must match gc's.

import (
	"bytes"
	"fmt"
)
import "strings"

func main() {
	for _, s := range []string{"", "   ", "  hello  ", "xxhixx", "a b", "\t\n go \r\n", "héllo", "/a/b/"} {
		fmt.Printf("%q %q %q %q\n", strings.TrimLeft(s, " "), strings.TrimRight(s, " \t\r\n"), strings.Trim(s, "x/"), strings.Trim(s, "xx"))
		fmt.Printf("%q %q %q\n", strings.TrimLeft(s, "é h"), strings.TrimRight(s, "o"), strings.Trim(s, "\t\n"))
		b := []byte(s)
		fmt.Printf("%q %q %q\n", bytes.TrimLeft(b, " \t"), bytes.TrimRight(b, "/"), bytes.Trim(b, " xh"))
	}
	fmt.Println(bytes.TrimLeft(nil, "ab") == nil, len(bytes.Trim([]byte{}, "a")))
}
