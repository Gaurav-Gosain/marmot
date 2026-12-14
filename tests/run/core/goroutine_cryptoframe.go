package main

import (
	"bytes"
	"crypto/mldsa"
	"crypto/mlkem"
	"fmt"
)

// ML-DSA and ML-KEM keep many buffers of a few KiB in their frames. In an
// optimized build the inliner can put the buffers of several callees in one
// frame: more than the frames of a wasm32 goroutine can use (about 28 KiB).
// The work runs on goroutines, whose stacks are small on wasm32; the
// compiler must keep each frame within the stack of the target.

func sign(seed byte) bool {
	s := bytes.Repeat([]byte{seed}, mldsa.PrivateKeySize)
	sk, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), s)
	if err != nil {
		panic(err)
	}
	msg := []byte("frames fit the goroutine stack")
	sig, err := sk.SignDeterministic(msg, nil)
	if err != nil {
		panic(err)
	}
	return mldsa.Verify(sk.PublicKey(), msg, sig, nil) == nil
}

func kem(seed byte) bool {
	dk, err := mlkem.NewDecapsulationKey1024(bytes.Repeat([]byte{seed}, mlkem.SeedSize))
	if err != nil {
		panic(err)
	}
	key, ct := dk.EncapsulationKey().Encapsulate()
	got, err := dk.Decapsulate(ct)
	return err == nil && bytes.Equal(key, got)
}

func main() {
	done := make(chan string)
	for i := range 3 {
		go func() { done <- fmt.Sprint(sign(byte(i)), kem(byte(i))) }()
	}
	for range 3 {
		fmt.Println(<-done)
	}
}
