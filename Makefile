# Top-level build. Each component owns its own build script; this file only dispatches.
ROOT := $(abspath .)
export MARMOT_ROOT := $(ROOT)

.PHONY: install diagrams all frontend check-tool backend rtcore test conform bench clean dist

all: frontend check-tool backend rtcore

# GOEXPERIMENT=nogreenteagc: with the Green Tea collector (default since Go
# 1.26) code generation sometimes spends most of its CPU time in the
# collector's span scanning (tryDeferToSpanScan) when every core generates a
# package; the classic collector is steady. Temporary, until that is fixed
# upstream or the experiment goes away.
frontend:
	GOEXPERIMENT=nogreenteagc go build -o build/bin/marmot ./cmd/marmot

# The analyzers of marmot check, a separate binary that marmot runs.
check-tool:
	go build -o build/bin/marmot-check ./cmd/marmot-check

# check-llvm.sh stops with what to do when there is no LLVM 22 with MLIR, before CMake does.
backend:
	./scripts/check-llvm.sh
	./backend/build.sh

# The runtime's bitcode is linked into programs, so it is compiled with the backend's LLVM:
# the release with LLVM_RELEASE=1, else LLVM_PREFIX when it is set. A newer clang writes
# bitcode that LLVM 22 cannot read.
ifeq ($(LLVM_RELEASE),1)
RT_LLVM = $(shell ./scripts/llvm-release.sh)
else ifneq ($(LLVM_PREFIX),)
RT_LLVM = $(LLVM_PREFIX)
endif
# The default runtime core and the trace build of it (build/lib/tracev2, for
# MARMOT_TRACE_V2=1 builds and marmot top).
rtcore:
	$(MAKE) -C runtime/core $(if $(RT_LLVM),LLVM=$(RT_LLVM))
	$(MAKE) -C runtime/core $(if $(RT_LLVM),LLVM=$(RT_LLVM)) tracev2

# Slow tests (several minutes each) run only with MARMOT_TEST_SLOW=1: make test MARMOT_TEST_SLOW=1.
test: all
	go test ./...
	$(MAKE) conform

conform: all
	go run ./tests/conform

bench: all
	./bench/run.sh

# Copy the built compiler to ~/.marmot and link it into ~/.local/bin (PREFIX, BINDIR override).
install:
	./scripts/install.sh

# A release tarball, dist/marmot-VERSION-OS-ARCH.tar.xz, and dist/SHA256SUMS, built against the
# official LLVM release: make dist VERSION=v0.1.0. See scripts/dist/build.sh.
dist:
	./scripts/dist/build.sh $(VERSION)

clean:
	rm -rf build

# Render docs/diagrams/*.mmd to light and dark SVG with sketch.
diagrams:
	./scripts/diagrams.sh
