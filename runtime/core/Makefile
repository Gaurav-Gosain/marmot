# runtime/core: the C runtime core. Builds build/lib/librtcore.a and build/lib/rtcore.bc.
#
#   make                 library and bitcode
#   make test            build and run test/*.c against the library
#   make test-asan       tests with AddressSanitizer and UBSan
#   make test-tsan       tests with ThreadSanitizer
#   make bench           build and run bench/*.c
#   make check-targets   compile check for linux/amd64, linux/arm64, darwin/amd64
#   make check-syntax    compile every source for every target, output discarded
#   make GOOS=wasip1 GOARCH=wasm [test]   WASI preview 1 (tests run under Node)

# LLVM is the prefix of the LLVM the backend is built with, found as the
# driver finds it (internal/driver/llvm.go): LLVM_BIN, then the install
# record build/llvm-bin, then the platform default. The system clang can be
# another LLVM: its rtcore.bc then names intrinsics the backend does not
# know (llvm.returnaddress.p0 from clang 23), and -release links fail.
UNAME_S := $(shell uname -s)
LLVM_RECORD := $(abspath ../..)/build/llvm-bin
ifneq ($(LLVM_BIN),)
LLVM    ?= $(abspath $(LLVM_BIN)/..)
else ifneq ($(wildcard $(LLVM_RECORD)),)
LLVM    ?= $(abspath $(shell cat $(LLVM_RECORD))/..)
else ifeq ($(UNAME_S),Darwin)
LLVM    ?= /opt/homebrew/opt/llvm@22
else
LLVM    ?= /usr
endif
CC      := $(LLVM)/bin/clang
AR      := $(LLVM)/bin/llvm-ar
LINK    := $(LLVM)/bin/llvm-link

ROOT    := $(abspath ../..)

# Cross builds: make GOOS=linux GOARCH=arm64 [SYSROOT_DIR=...] puts the
# library in build/lib/linux-arm64. Without GOOS/GOARCH the host build goes
# to build/lib (what the driver uses by default).
#
# LIBC=musl (with GOOS=linux) builds for musl instead of glibc, for static
# binaries (marmot build -static): build/lib/linux-ARCH-musl, against the
# sysroot that marmot sysroot add -libc musl linux/ARCH creates in
# build/cache/sysroot/linux-ARCH-musl (or SYSROOT_DIR).
GOOS    ?=
GOARCH  ?=
LIBC    ?=
ifeq ($(LIBC),musl)
ifneq ($(GOOS),linux)
$(error LIBC=musl needs GOOS=linux)
endif
SYSROOT_DIR ?= $(ROOT)/build/cache/sysroot/linux-$(GOARCH)-musl
endif
# WASM_SWITCH=jspi (wasip1/wasm): goroutines switch with JSPI instead of
# Asyncify (src/arch_wasm32.c), in build/lib/wasip1-wasm-jspi.
WASM_SWITCH ?=
ifneq ($(GOOS)$(GOARCH),)
SUFFIX  := /$(GOOS)-$(GOARCH)$(if $(filter musl,$(LIBC)),-musl,)$(if $(filter jspi,$(WASM_SWITCH)),-jspi,)
LIBCTRIPLE := $(if $(filter musl,$(LIBC)),musl,gnu)
TRIPLE_linux_amd64  := x86_64-linux-$(LIBCTRIPLE)
TRIPLE_linux_arm64  := aarch64-linux-$(LIBCTRIPLE)
TRIPLE_darwin_arm64 := arm64-apple-macosx11.0
TRIPLE_darwin_amd64 := x86_64-apple-macosx11.0
TRIPLE_wasip1_wasm  := wasm32-unknown-wasip1
TRIPLE  := $(TRIPLE_$(GOOS)_$(GOARCH))
TARGET_FLAGS := --target=$(TRIPLE) $(if $(SYSROOT_DIR),--sysroot=$(SYSROOT_DIR),)
endif

# wasip1/wasm: no libc (os_wasi.c has the few C functions the compiler
# calls); programs are linked with wasm-ld and then rewritten by wasm-opt's
# Asyncify pass for goroutine switching (src/arch_wasm32.c). These are the
# flags of that pass.
WASM    := $(filter wasm,$(GOARCH))
WASM_TARGET_FLAGS := -ffreestanding -nostdlibinc
ifneq ($(WASM),)
TARGET_FLAGS += $(WASM_TARGET_FLAGS)
ifeq ($(WASM_SWITCH),jspi)
TARGET_FLAGS += -DRT_WASM_JSPI=1
endif
endif
ifeq ($(UNAME_S),Darwin)
WASMLD  ?= /opt/homebrew/opt/lld@22/bin/wasm-ld
else
WASMLD  ?= $(LLVM)/bin/wasm-ld
endif
WASMOPT ?= wasm-opt
NODE    ?= node
# Asyncify runs before any optimization (wasm-opt runs passes in order):
# the optimizer may inline ctx_run, which must stay out of the rewrite.
# clang's own wasm-opt run after linking is turned off (--no-wasm-opt).
# Code that calls setjmp (Go functions with defer frames) is compiled with
# WASM_SJLJ_FLAGS.
WASM_SJLJ_FLAGS := -mexception-handling -mllvm -wasm-enable-sjlj -mllvm -wasm-use-legacy-eh=true
ASYNCIFY_FLAGS := --asyncify --pass-arg=asyncify-imports@asyncify.start_unwind \
	--pass-arg=asyncify-removelist@ctx_run
# JSPI: pointers live across calls go to the shadow stack, where the
# collector sees them (arch_wasm32.c).
JSPI_FLAGS := --spill-pointers
OUT     := $(ROOT)/build/lib$(SUFFIX)
OBJ     := $(ROOT)/build/rtcore$(SUFFIX)
# build/lib only ever holds a committed state: with uncommitted changes
# under runtime/core (in a git checkout), build into .work/rtcore instead;
# commit, then make again to install.
DIRTY   := $(shell git -C $(ROOT) status --porcelain -- runtime/core 2>/dev/null | head -1)
ifneq ($(DIRTY),)
OUT     := $(ROOT)/.work/rtcore/lib$(SUFFIX)
OBJ     := $(ROOT)/.work/rtcore/obj$(SUFFIX)
$(info runtime/core has uncommitted changes: building into .work/rtcore, not build/lib)
endif

ifeq ($(UNAME_S),Darwin)
SDK     := $(shell xcrun --show-sdk-path 2>/dev/null)
SYSROOT := $(if $(SDK),-isysroot $(SDK),)
endif
ifneq ($(WASM),)
SYSROOT :=
endif

CFLAGS_LANG := -std=c11 -Wall -Wextra -Wno-unused-parameter -Iinclude -Isrc
CFLAGS_CODE := -fno-exceptions -fno-unwind-tables -fno-asynchronous-unwind-tables \
	-ffunction-sections -fdata-sections -fno-stack-protector -fno-common \
	-fvisibility=hidden -D_DARWIN_C_SOURCE -D_GNU_SOURCE
CFLAGS_COMMON := $(TARGET_FLAGS) $(CFLAGS_LANG) $(SYSROOT) $(CFLAGS_CODE)
CFLAGS  ?= -O2
# Frame pointers: the wakeup trace (trace.c) walks the frame chain from
# runtime functions into the program.
ifeq ($(WASM),)
CFLAGS_COMMON += -fno-omit-frame-pointer
endif
ALL_CFLAGS := $(CFLAGS_COMMON) $(CFLAGS)
ifeq ($(WASM_SWITCH),jspi)
# The JSPI engine stack loop calls setjmp, lowered with wasm exceptions.
$(OBJ)/jspi_wasm32.o $(OBJ)/jspi_wasm32.bc $(OBJ)/rtroots/jspi_wasm32.o: ALL_CFLAGS += $(WASM_SJLJ_FLAGS)
endif

C_SRCS  := $(wildcard src/*.c) $(if $(WASM),,$(wildcard gpu/*.c))
# src/jspi_wasm32.c is only for the JSPI library.
ifneq ($(WASM_SWITCH),jspi)
C_SRCS  := $(filter-out src/jspi_wasm32.c,$(C_SRCS))
endif
# src/snap.c is only for the snapshot library (make snap).
ifeq ($(findstring -DRT_SNAP=1,$(CFLAGS)),)
C_SRCS  := $(filter-out src/snap.c,$(C_SRCS))
endif
# Cold code (startup, signals, timers, I/O, OS glue) is built for size.
COLD    := cpu entry io libcall netpoll os_darwin os_linux pcln gcpar poison signal timer util par gpu vulkan watchdog
COLD_OBJS := $(patsubst %,$(OBJ)/%.o,$(COLD))
COLD_BCS  := $(patsubst %,$(OBJ)/%.bc,$(COLD))
S_SRCS  := $(if $(WASM),,$(wildcard src/*.S))
C_OBJS  := $(patsubst %.c,$(OBJ)/%.o,$(notdir $(C_SRCS)))
S_OBJS  := $(patsubst src/%.S,$(OBJ)/%.o,$(S_SRCS))
BCS     := $(patsubst %.c,$(OBJ)/%.bc,$(notdir $(C_SRCS)))
HDRS    := $(wildcard src/*.h) include/rt.h

.PHONY: all test stack-depth test-asan test-tsan bench clean check-targets check-syntax print-llvm race tracev2 msample snap

all: $(OUT)/librtcore.a $(OUT)/rtcore.bc $(if $(WASM),$(OUT)/wasm-callers.o $(OUT)/wasm-frames.o $(OBJ)/rtroots.ok) $(OUT)/rtcore.src

vpath %.c src gpu

# wasm: clang writes each function's frame size beside its object (.su) for
# make stack-depth.
$(OBJ)/%.o: %.c $(HDRS) | $(OBJ)
	$(CC) $(ALL_CFLAGS) $(if $(filter $@,$(COLD_OBJS)),-Oz) $(if $(WASM),-fstack-usage) -c $< -o $@

$(OBJ)/%.o: src/%.S | $(OBJ)
	$(CC) $(TARGET_FLAGS) $(SYSROOT) -c $< -o $@

$(OBJ)/%.bc: %.c $(HDRS) | $(OBJ)
	$(CC) $(ALL_CFLAGS) $(if $(filter $@,$(COLD_BCS)),-Oz) -emit-llvm -c $< -o $@

# wasm: verify/rtroots reads the DWARF of the runtime and fails the build
# when a writable static has no RT_ROOT, RT_NOTPTR or RT_DATA marker, or is
# RT_DATA with a pointer or pointer-sized integer in its type (src/internal.h).
# The objects are built again with -g and linked into a module for it. The
# checker runs on the host: GOOS and GOARCH here name the runtime's target.
RTROOTS_OBJS := $(patsubst %.c,$(OBJ)/rtroots/%.o,$(notdir $(C_SRCS)))

$(OBJ)/rtroots/%.o: %.c $(HDRS) | $(OBJ)
	@mkdir -p $(dir $@)
	$(CC) $(ALL_CFLAGS) $(if $(filter $(OBJ)/$*.o,$(COLD_OBJS)),-Oz) -g -gdwarf-4 -c $< -o $@

$(OBJ)/rtroots.ok: $(RTROOTS_OBJS) $(wildcard $(ROOT)/verify/rtroots/*.go)
	$(WASMLD) --no-entry --no-gc-sections --unresolved-symbols=ignore-all --export=__data_end \
		-o $(OBJ)/rtroots.wasm $(RTROOTS_OBJS)
	cd $(ROOT) && env -u GOOS -u GOARCH go run ./verify/rtroots $(OBJ)/rtroots.wasm
	touch $@

$(OUT)/librtcore.a: $(C_OBJS) $(S_OBJS) | $(OUT)
	rm -f $@
	$(AR) rcs $@ $^

$(OUT)/rtcore.bc: $(BCS) | $(OUT)
	$(LINK) $^ -o $@

# wasm: the host imports for tracebacks, linked only on request (wasm/callers.c).
$(OUT)/wasm-callers.o: wasm/callers.c | $(OUT)
	$(CC) $(ALL_CFLAGS) -c $< -o $@

# wasm: the frame chain's runtime half, linked with MARMOT_WASM_FRAMES (wasm/frames.c).
$(OUT)/wasm-frames.o: wasm/frames.c src/internal.h | $(OUT)
	$(CC) $(ALL_CFLAGS) -c $< -o $@

# The source stamp, written on every make after the library: marmot stops
# when runtime/core is newer than this library (scripts/srcstamp.sh). Before
# make reads any time, the files that changed since the last build are
# touched: a git archive can bring them with older times.
SRCLIST := $(OBJ)/srcfiles.sha256
ifeq ($(filter check-syntax print-llvm,$(MAKECMDGOALS)),)
_ := $(shell sh $(ROOT)/scripts/srcstamp.sh touch runtime $(SRCLIST))
endif
$(OUT)/rtcore.src: $(OUT)/librtcore.a $(OUT)/rtcore.bc FORCE | $(OBJ)
	sh $(ROOT)/scripts/srcstamp.sh write runtime $(SRCLIST) $@
	sh $(ROOT)/scripts/srcstamp.sh check $(OUT)/rtcore.ck $(OUT)/librtcore.a $(OUT)/rtcore.bc

.PHONY: FORCE
FORCE:

$(OBJ) $(OUT):
	mkdir -p $@

# ---- tests ----

TESTS ?= $(wildcard test/*.c)
TEST_SRCS := $(TESTS)

ifneq ($(WASM),)
# stack-depth: the deepest C call chain from each extern runtime function
# must fit in the margin of the stack limit, less a reserve; a chain that
# the call graph cannot bound must be named in test/wasm/stackdepth.allow
# (test/wasm/stackdepth.mjs).
stack-depth: all
	$(LLVM)/bin/opt -passes=print-callgraph -disable-output $(OUT)/rtcore.bc 2> $(OBJ)/callgraph.txt
	$(LLVM)/bin/llvm-nm --defined-only --extern-only $(OUT)/rtcore.bc > $(OBJ)/entries.txt
	$(NODE) test/wasm/stackdepth.mjs -mode $(if $(filter jspi,$(WASM_SWITCH)),jspi,asyncify) -arch src/arch_wasm32.c -reserve 512 -allow test/wasm/stackdepth.allow \
		-callgraph $(OBJ)/callgraph.txt -entries $(OBJ)/entries.txt $(wildcard $(C_OBJS:.o=.su))

# Tests marked "// wasm: skip" (threads, signals, processes, libc) are left
# out; test/wasm has the libc headers the others include.
test: all stack-depth
	@WASM=1 OUT=$(OBJ)/test LIB=$(OUT)/librtcore.a LDLIBS= CC="$(CC)" \
		CFLAGS="$(TARGET_FLAGS) $(WASM_SJLJ_FLAGS) -O1 -g -Iinclude -Itest/wasm -nostdlib -fuse-ld=$(WASMLD) --no-wasm-opt" \
		POSTLINK="$(WASMOPT) $(if $(filter jspi,$(WASM_SWITCH)),$(JSPI_FLAGS),$(ASYNCIFY_FLAGS)) -O" \
		RUN="$(NODE) $(if $(filter jspi,$(WASM_SWITCH)),$(abspath test/wasm/jspi.mjs),$(ROOT)/tests/wasm/run.mjs)" \
		sh test/run.sh $(TEST_SRCS)
else
test: all
	@OUT=$(OBJ)/test-runner LIB=$(OUT)/librtcore.a CC="$(CC)" CFLAGS="-O1 -g $(SYSROOT) -Iinclude" \
		sh test/runner/orphan.sh
	@OUT=$(OBJ)/test LIB=$(OUT)/librtcore.a CC="$(CC)" CFLAGS="-O1 -g $(SYSROOT) -Iinclude" \
		sh test/run.sh $(TEST_SRCS)
endif

# Sanitizer builds compile the runtime sources directly into each test,
# with weak stand-ins for what the Go side defines (test/san/stubs.c).
SAN_SRC := $(C_SRCS) $(S_SRCS) test/san/stubs.c

test-asan:
	@OUT=$(OBJ)/test-asan LIB="$(abspath $(SAN_SRC))" CC="$(CC)" \
		CFLAGS="-O1 -g $(CFLAGS_COMMON) -DRT_SANITIZE=1 -fsanitize=address,undefined -fno-sanitize=alignment -fno-omit-frame-pointer" \
		sh test/run.sh $(TEST_SRCS)

test-tsan:
	@TSAN=1 OUT=$(OBJ)/test-tsan LIB="$(abspath $(SAN_SRC))" CC="$(CC)" \
		CFLAGS="-O1 -g $(CFLAGS_COMMON) -DRT_SANITIZE=1 -fsanitize=thread" \
		sh test/run.sh $(TEST_SRCS)

# ---- benchmarks ----

bench: all
	@mkdir -p $(OBJ)/bench
	@for f in bench/*.c; do \
		n=$$(basename $$f .c); \
		$(CC) -O2 $(SYSROOT) -Iinclude $$f $(OUT)/librtcore.a -o $(OBJ)/bench/$$n || exit 1; \
		echo "== $$n"; $(OBJ)/bench/$$n || exit 1; \
	done

# ---- cross compile checks (untested targets) ----

# Compile every source for another target (needs that target's C headers;
# darwin targets use the macOS SDK). Example: make check-targets TARGETS=x86_64-apple-macosx11.0
# A darwin triple needs a version: without one, clang assumes a macOS too old for TLS.
TARGETS ?= x86_64-apple-macosx11.0
check-targets:
	@for t in $(TARGETS); do \
		echo "== $$t"; \
		for f in $(C_SRCS) $(S_SRCS); do \
			$(CC) --target=$$t $(CFLAGS_COMMON) -O2 -c $$f -o /dev/null || exit 1; \
		done; \
	done

# check-syntax: every source compiled to /dev/null for each target
# the driver builds a runtime for (linux/amd64, linux/arm64, wasip1/wasm
# with Asyncify and with JSPI), each also with the trace hooks
# (RT_TRACE=1) and, on linux, with the race hooks (RT_RACE=1) and the
# fast-path heap profile (RT_MSAMPLE=1); darwin/arm64
# and darwin/amd64 too when a macOS SDK is found (xcrun, or DARWIN_SDK=dir).
# The tests (test/*.c) are checked too, for i686 and darwin (see
# SYNTAX_TESTS). A preprocessor guard that leaves a call without its definition on one
# target fails here, and so does code the target's backend rejects
# (__builtin_return_address on wasm), which -fsyntax-only does not reach.
# It writes nothing. go test ./internal/driver
# runs it (TestRuntimeSyntax).
DARWIN_SDK ?= $(SDK)
SYNTAX_JOBS ?= 8
SYNTAX_SRCS := $(filter-out src/jspi_wasm32.c,$(wildcard src/*.c))
SYNTAX_NATIVE := $(SYNTAX_SRCS) $(wildcard gpu/*.c)
# A release clang does not add Debian's multiarch include directory for a
# --target (bits/libc-header-start.h is not found): the target's own, else
# the host's, comes after the system ones.
# The tests (test/*.c) for i686, where intptr_t (int) and int64_t (long
# long) differ as they do on darwin (long and long long), so a test that
# passes an intptr_t * for an int64_t * out-pointer fails on Linux too; and
# for darwin when a macOS SDK is found.
SYNTAX_TESTS := $(wildcard test/*.c)
SYNTAX_TESTFLAGS := -Iinclude -Werror=incompatible-pointer-types
SYNTAX_HOSTMA := $(firstword $(wildcard /usr/include/x86_64-linux-gnu /usr/include/aarch64-linux-gnu))
check-syntax:
	@fail=0; \
	ma() { if [ -d /usr/include/$$1 ]; then echo -idirafter /usr/include/$$1; \
		elif [ -n "$(SYNTAX_HOSTMA)" ]; then echo -idirafter $(SYNTAX_HOSTMA); fi; }; \
	run() { name=$$1; shift; srcs=$$1; shift; \
		out=$$(printf '%s\n' $$srcs | xargs -P $(SYNTAX_JOBS) -I{} sh -c 'o=$$($(CC) "$$@" -c -o /dev/null {} 2>&1) && exit 0; printf "%s\n" "$$o"; r=$$(printf "%s\n" "$$o" | grep -m1 "error:" || printf "%s\n" "$$o" | head -1); echo "check-syntax: {} fails: $$r"' sh "$$@" 2>&1); \
		if printf '%s\n' "$$out" | grep -q -e 'error:' -e '^check-syntax:'; then \
			echo "== $$name: FAIL"; printf '%s\n' "$$out" | grep -e 'error:' -e '^check-syntax:' | head -20; fail=1; \
		else echo "== $$name: ok"; fi; }; \
	for v in "" -DRT_TRACE=1 -DRT_RACE=1 -DRT_MSAMPLE=1; do \
		for t in x86_64-linux-gnu aarch64-linux-gnu; do \
			run "$$t$$v" "$(SYNTAX_NATIVE)" --target=$$t $$(ma $$t) $(CFLAGS_LANG) $(CFLAGS_CODE) -fno-omit-frame-pointer $$v; \
		done; \
		if [ -n "$(DARWIN_SDK)" ]; then for t in arm64-apple-macosx11.0 x86_64-apple-macosx11.0; do \
			run "$$t$$v" "$(SYNTAX_NATIVE)" --target=$$t $(CFLAGS_LANG) -isysroot $(DARWIN_SDK) $(CFLAGS_CODE) -fno-omit-frame-pointer $$v; \
		done; fi; \
		[ "$$v" = -DRT_RACE=1 ] || [ "$$v" = -DRT_MSAMPLE=1 ] && continue; \
		run "wasip1$$v" "$(SYNTAX_SRCS)" --target=wasm32-unknown-wasip1 $(WASM_TARGET_FLAGS) $(CFLAGS_LANG) $(CFLAGS_CODE) $$v; \
		run "wasip1-jspi$$v" "$(SYNTAX_SRCS) src/jspi_wasm32.c" --target=wasm32-unknown-wasip1 $(WASM_TARGET_FLAGS) -DRT_WASM_JSPI=1 $(CFLAGS_LANG) $(CFLAGS_CODE) $(WASM_SJLJ_FLAGS) $$v; \
	done; \
	[ -n "$(DARWIN_SDK)" ] || echo "check-syntax: darwin skipped: no macOS SDK (set DARWIN_SDK)"; \
	if printf '#include <stdint.h>\n#include <stdio.h>\n#include <signal.h>\n' | $(CC) --target=i686-linux-gnu -fsyntax-only -x c - 2>/dev/null; then \
		run "tests-i686" "$(SYNTAX_TESTS)" -fsyntax-only --target=i686-linux-gnu $(SYNTAX_TESTFLAGS); \
	else echo "check-syntax: tests-i686 skipped: no 32-bit libc headers (lib32-glibc, libc6-dev-i386)"; fi; \
	if [ -n "$(DARWIN_SDK)" ]; then for t in arm64-apple-macosx11.0 x86_64-apple-macosx11.0; do \
		run "tests-$$t" "$(SYNTAX_TESTS)" -fsyntax-only --target=$$t -isysroot $(DARWIN_SDK) $(SYNTAX_TESTFLAGS); \
	done; fi; \
	exit $$fail

# print-llvm: the LLVM prefix and the clang this Makefile uses (it writes
# nothing). go test ./internal/driver runs it (TestRuntimeMakefileLLVM).
print-llvm:
	@echo $(LLVM) $(CC)

clean:
	rm -rf $(OBJ) $(OUT)/librtcore.a $(OUT)/rtcore.bc

# ---- race detector (marmot build -race) ----
# build/lib/race: librtcore.a and rtcore.bc built with RT_RACE=1 (src/race.c),
# and the Go flavor of the TSan runtime, race_GOOS_GOARCH.o, built from an LLVM
# source tree: make race COMPILER_RT=<llvm-project>/compiler-rt (race/build-tsan.sh).
RACE_OUT := $(OUT)/race
race:
	@test -n "$(COMPILER_RT)" || { echo "make race: set COMPILER_RT to the compiler-rt directory of an LLVM source tree"; exit 2; }
	$(MAKE) OUT=$(RACE_OUT) OBJ=$(OBJ)-race CFLAGS="$(CFLAGS) -DRT_RACE=1" all
	CC=$(CC) OBJCOPY=$(LLVM)/bin/llvm-objcopy sh race/build-tsan.sh $(COMPILER_RT) $(RACE_OUT)

# ---- execution tracer (MARMOT_TRACE_V2=1 marmot build) ----
# build/lib/tracev2: librtcore.a and rtcore.bc built with RT_TRACE=1 (the
# scheduler's trace hooks and src/tracev2.c). The default build has none of it.
TRACEV2_OUT := $(OUT)/tracev2
tracev2:
	$(MAKE) OUT=$(TRACEV2_OUT) OBJ=$(OBJ)-tracev2 CFLAGS="$(CFLAGS) -DRT_TRACE=1" all

# ---- allocation profile in the fast paths (MARMOT_MSAMPLE=1 marmot build) ----
# build/lib/msample: librtcore.a and rtcore.bc built with RT_MSAMPLE=1 (the
# allocation fast paths count bytes to the next heap profile sample,
# src/memprof.c). The default build samples in the slow path only.
MSAMPLE_OUT := $(OUT)/msample
msample:
	$(MAKE) OUT=$(MSAMPLE_OUT) OBJ=$(OBJ)-msample CFLAGS="$(CFLAGS) -DRT_MSAMPLE=1" all

# build/lib/snap: librtcore.a and rtcore.bc built with RT_SNAP=1 (the init
# snapshot runner and apply step, src/snap.c, and its taint hooks), for
# MARMOT_INIT_SNAPSHOT=1 builds. The default build has none of it.
SNAP_OUT := $(OUT)/snap
snap:
	$(MAKE) OUT=$(SNAP_OUT) OBJ=$(OBJ)-snap CFLAGS="$(CFLAGS) -DRT_SNAP=1" all
