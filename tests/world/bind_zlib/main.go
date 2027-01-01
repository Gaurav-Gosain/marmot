package main

import (
	"fmt"
	"os"
	"path/filepath"

	"marmotworld/bind_zlib/zlib"
)

func main() {
	fmt.Println(zlib.LibVersion() != "", zlib.Crc32(0, []byte("hello")))
	dir, err := os.MkdirTemp("", "marmot-bind-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "test.gz")
	f := zlib.Open(path, "wb")
	if f == nil {
		fmt.Println("open failed")
		return
	}
	data := []byte("the quick brown fox jumps over the lazy dog\n")
	fmt.Println(f.Write(data))
	if err := f.Close(); err != nil {
		fmt.Println(err)
	}
	r := zlib.Open(path, "rb")
	buf := make([]byte, 100)
	n := r.Read(buf)
	fmt.Printf("%d %q\n", n, buf[:n])
	fmt.Println(r.Close())
	var s zlib.Stream
	fmt.Println(zlib.InflateEnd(&s))
}
