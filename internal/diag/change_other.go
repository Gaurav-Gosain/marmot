//go:build !linux && !darwin

package diag

import (
	"os"
	"time"
)

func changeTime(st os.FileInfo) time.Time { return st.ModTime() }
