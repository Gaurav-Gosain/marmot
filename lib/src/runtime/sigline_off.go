//go:build !marmot_sigline

package runtime

// Without MARMOT_SIGLINE=1 a panic prints no "[signal ...]" line: the hooks
// of sigfault.go are empty, and sigInfo takes no room in g.

type sigInfo struct{}

func nilFault(uintptr) {}

func printsig(*g) {}

func recordSig(int32, int32, uintptr, uintptr) {}

func clearSig(*g) {}
