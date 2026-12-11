package driver

import (
	"fmt"
	"os"
)

// staticNoCgo reports whether the build links a static executable with musl
// because the environment sets CGO_ENABLED=0: gc's output is static then,
// and users rely on it for images with no C library (FROM scratch). Opt-in
// with MARMOT_STATIC_NOCGO=1 until its timing gate. Only Linux executables
// without -race, -gpu, -buildmode=pie or MARMOT_TRACE_V2, and only when the
// musl sysroot and runtime of the target are installed. Otherwise the build
// stays dynamic, and -v says why.
func (b *build) staticNoCgo() bool {
	if os.Getenv("MARMOT_STATIC_NOCGO") != "1" || b.cfg.Static {
		return false
	}
	if v, set := os.LookupEnv("CGO_ENABLED"); !set || v != "0" {
		return false
	}
	if b.goos != "linux" || b.cfg.Emit != "exe" || b.cfg.Race || b.cfg.GPU != "" || b.cfg.BuildMode == "pie" || b.traceV2() || b.msample() {
		return false
	}
	// rtLib and crossSysroot answer for a static build.
	b.cfg.Static = true
	rt, sr := b.rtLib("librtcore.a"), b.crossSysroot()
	b.cfg.Static = false
	if !fileExists(rt) || sr == "" {
		b.logf("%s", staticNoCgoMissing(b.goos, b.goarch))
		return false
	}
	return true
}

// staticNoCgoMissing says why a CGO_ENABLED=0 build stays dynamic.
func staticNoCgoMissing(goos, goarch string) string {
	return fmt.Sprintf("CGO_ENABLED=0 with MARMOT_STATIC_NOCGO=1: the executable is dynamic, because the musl sysroot or runtime of %s/%s is not installed. Run marmot sysroot add -libc musl %s/%s", goos, goarch, goos, goarch)
}
