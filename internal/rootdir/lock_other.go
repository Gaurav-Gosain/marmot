//go:build !unix

package rootdir

import "os"

// lockFile: no file locks here (wasip1: one process, the browser playground's front end).
func lockFile(*os.File, bool) bool { return true }

func unlockFile(*os.File) {}

func lockShared(*os.File) bool { return true }

func processAlive(int) bool { return true }

// lockHeld: one process, so a registration is always live.
func lockHeld(*os.File) bool { return true }
