#!/bin/sh
# Exercise the selftest's selection and exit codes without an LLVM install.
set -eu
cd "$(dirname "$0")"
LLVM_BIN=$(mktemp -d)
export LLVM_BIN
trap 'rm -rf "$LLVM_BIN"' EXIT
unset CTAES_FUNCS
for tool in clang llvm-nm; do
	printf '#!/bin/sh\nexit 0\n' > "$LLVM_BIN/$tool"
done
cat > "$LLVM_BIN/llvm-objdump" <<'SH'
#!/bin/sh
case $fixture in
	broken) exit 1 ;;
	empty) exit 0 ;;
esac
echo '0000 <rt_aes_mutant_branch>:'
echo ' 0: R_X86_64_PC32 TABLE'
echo '0010 <rt_aes_mutant_table>:'
if [ "$fixture" = both ]; then echo ' 10: R_X86_64_PC32 TABLE'; fi
SH
chmod +x "$LLVM_BIN"/*
for fixture in both one empty broken; do
	case $fixture in both) want=0 ;; one) want=1 ;; *) want=2 ;; esac
	got=0
	fixture=$fixture sh ctaes.sh -selftest > "$LLVM_BIN/log" 2>&1 || got=$?
	if [ "$got" != "$want" ]; then
		cat "$LLVM_BIN/log"
		echo "$fixture returned $got, want $want" >&2
		exit 1
	fi
done
