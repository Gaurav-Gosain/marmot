# setup.sh: the prerequisite checks of the tests/wasm runners. A runner
# sources it from the root of the tree, after it sets MARMOT and NODE. A
# missing prerequisite is a setup error: the runner prints "setup: " and
# what is missing to standard error, and exits with status 2. A test that
# fails exits with status 1.
GO=${GO:-go}

# setup_fail MESSAGE: report a setup error and stop.
setup_fail() {
	echo "setup: $*" >&2
	exit 2
}

need_marmot() {
	[ -x "$MARMOT" ] || setup_fail "no marmot binary at $MARMOT. Build marmot or set MARMOT_BIN."
	if [ -n "${LLVM_BIN:-}" ] && [ ! -x "$LLVM_BIN/wasm-ld" ]; then
		setup_fail "LLVM_BIN=$LLVM_BIN has no wasm-ld."
	fi
}

# need_node: Node 22 or later (WASI and the wasm features the hosts use).
need_node() {
	v=$("$NODE" --version 2>/dev/null) || setup_fail "no node at $NODE. Set NODE."
	m=${v#v}
	m=${m%%.*}
	[ "$m" -ge 22 ] 2>/dev/null || setup_fail "node $v is too old. Use node 22 or later."
}

# need_go: the gc toolchain, for the runs that compare with gc.
need_go() {
	"$GO" env GOROOT > /dev/null 2>&1 || setup_fail "no go at $GO. Set GO."
}

need_chromium() {
	c=${CHROMIUM:-chromium}
	command -v "$c" > /dev/null 2>&1 || setup_fail "no Chromium at $c. Set CHROMIUM."
}

# need_dirs DIR...: directories of the tree that the runner builds from.
need_dirs() {
	for d in "$@"; do
		[ -d "$d" ] || setup_fail "the tree at $(pwd) has no $d/. Use a whole marmot tree."
	done
}
