package driver

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// The macOS deployment target of a darwin build. Each object records the
// macOS version it was compiled for (the minos of LC_BUILD_VERSION), and ld
// warns once per object whose version is newer than the link's ("object file
// was built for newer 'macOS' version (27.2.1) than being linked (27.2)").
// clang links for MACOSX_DEPLOYMENT_TARGET, else for its own default (the
// SDK's version). The backend took MACOSX_DEPLOYMENT_TARGET, else the running
// macOS version, so with the variable unset every link printed one warning
// per object (about 150 for a test binary) whenever the two differed. The
// driver now sets the variable, when it is unset, to clang's default, so the
// backend, the cgo compiles and the link all use the same version.

var macosTarget struct {
	once sync.Once
	v    string
}

// setMacOSTarget sets MACOSX_DEPLOYMENT_TARGET to clang's default deployment
// target when it is unset. Builds on a macOS host for darwin only.
func setMacOSTarget() {
	if os.Getenv("MACOSX_DEPLOYMENT_TARGET") != "" {
		return
	}
	if v := clangMacOSTarget(); v != "" {
		_ = os.Setenv("MACOSX_DEPLOYMENT_TARGET", v) // only fails for a bad name
	}
}

// clangMacOSTarget is the deployment target clang uses when nothing sets
// one, read once from its predefined macros; "" if clang does not say.
func clangMacOSTarget() string {
	macosTarget.once.Do(func() {
		out, err := exec.Command(llvmTool("clang"), "-x", "c", "-E", "-dM", os.DevNull).Output()
		if err == nil {
			macosTarget.v = macOSVersionMin(string(out))
		}
	})
	return macosTarget.v
}

// macOSVersionMin reads __ENVIRONMENT_MAC_OS_X_VERSION_MIN_REQUIRED__ from
// clang's predefined macros as a version: 270200 is 27.2, 270201 is 27.2.1,
// 101500 is 10.15, and the old four digit form 1090 is 10.9. "" if absent.
func macOSVersionMin(macros string) string {
	const name = "__ENVIRONMENT_MAC_OS_X_VERSION_MIN_REQUIRED__ "
	for line := range strings.SplitSeq(macros, "\n") {
		_, rest, ok := strings.Cut(line, name)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(rest))
		if err != nil || n <= 0 {
			return ""
		}
		var major, minor, patch int
		if n < 10000 { // 1090: 10.9
			major, minor, patch = n/100, (n/10)%10, n%10
		} else {
			major, minor, patch = n/10000, (n/100)%100, n%100
		}
		v := strconv.Itoa(major) + "." + strconv.Itoa(minor)
		if patch != 0 {
			v += "." + strconv.Itoa(patch)
		}
		return v
	}
	return ""
}
