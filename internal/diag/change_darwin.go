package diag

import (
	"os"
	"syscall"
	"time"
)

func changeTime(st os.FileInfo) time.Time {
	ts := st.Sys().(*syscall.Stat_t).Ctimespec
	return time.Unix(int64(ts.Sec), int64(ts.Nsec))
}
