//go:build !linux

package main

import "errors"

const freshSupported = false

func freshCopy(bin string, n int) (string, error) {
	return "", errors.New("fresh runs need Linux")
}

func residentPages(path string) (int, error) { return 0, errors.New("fresh runs need Linux") }
