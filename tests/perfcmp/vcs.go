package main

import (
	"bytes"
	"os/exec"
	"sync"
)

// noVCSArgs is -buildvcs=false when the marmot binary takes the flag, else
// nothing. A build that stamps version control state writes vcs.revision,
// vcs.time and vcs.modified of the git repository that holds the program's
// directory, read when it builds (as go build). When that checkout moves or
// changes between the A and B builds, the same code gives different bytes:
// -skip-identical then times programs that are the same, and an identity
// check reports a difference the compiler did not make. A marmot without the
// flag writes no such stamp.
func noVCSArgs(marmot string) []string {
	if v, ok := vcsArgs.Load(marmot); ok {
		return v.([]string)
	}
	out, _ := exec.Command(marmot, "build", "-h").CombinedOutput()
	var a []string
	if bytes.Contains(out, []byte("-buildvcs")) {
		a = []string{"-buildvcs=false"}
	}
	vcsArgs.Store(marmot, a)
	return a
}

var vcsArgs sync.Map // marmot binary path -> its noVCSArgs
