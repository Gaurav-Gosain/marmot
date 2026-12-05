//go:build !linux && !darwin

package driver

import "io/fs"

func statExtra(fs.FileInfo) string { return "" }
