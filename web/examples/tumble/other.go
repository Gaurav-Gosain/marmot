//go:build !marmot_web

package main

import "fmt"

func main() {
	fmt.Println("tumble runs in a browser: marmot build -target web")
}
