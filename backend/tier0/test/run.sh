# Link-and-run tests of tier0 against LLVM-compiled C.
#   sh run.sh <tier0-run> <llvm bin dir> [abi seeds]
# The ABI test builds random signatures twice: tier0 and LLVM code calling
# each other, and all LLVM; the outputs must be identical.
# Each test runs in its own subshell with set -e: a failing step fails that
# test only. The script runs every test, then names the failures and exits 1
# when there is one.
bin=$(cd "$(dirname "$1")" && pwd) || exit 2
T0=$bin/$(basename "$1"); L=$2; SEEDS=${3:-"1 2 3 4 5"}
src=$(cd "$(dirname "$0")" && pwd) || exit 2
w=$(mktemp -d) || exit 2
trap 'rm -rf "$w"' EXIT
cd "$w" || exit 2

fails=; n=0
# run NAME FUNC ARGS: runs one test in a subshell with set -e.
run() {
  name=$1; shift; n=$((n + 1))
  ( set -e; "$@" ); rc=$?
  [ $rc = 0 ] || { echo "$name: FAIL (exit $rc)"; fails="$fails $name"; }
}

# One small program per file: tier0 code called from LLVM-compiled C.
t_basic() {
  t=$1
  "$T0" "$src/$t.mlir" $t.o > /dev/null
  "$L/clang" -O1 -w "$src/${t}_main.c" $t.o -o $t
  ./$t > /dev/null
  echo "$t: ok"
}
t_foldlines() {
  [ "$(uname -m)" = x86_64 ] || return 0
  MARMOT_TIER0_MIR=1 MARMOT_TIER0_FOLDLOAD=1 MARMOT_TIER0_CMPBYTE=1 MARMOT_TIER0_MEMADD=1 \
    "$T0" "$src/foldlines.mlir" lines.o rest.mlir lines.pcln >lines.log
  grep -q ' 0 fallbacks' lines.log
  "$L/llvm-objdump" -d --no-show-raw-insn lines.o >lines.s
  if [ "$(uname -s)" = Linux ]; then
    "$L/clang" -O1 "$src/foldlines_main.c" lines.o -o faults
    ./faults nil >nil.pc
    ./faults readonly >readonly.pc
  fi
  # Look up the row that covers each faulting instruction, relative to its function.
  awk -v rd="$(cat nil.pc 2>/dev/null)" -v wr="$(cat readonly.pc 2>/dev/null)" '
    NR == FNR {
      if ($1 == "F") f = $3
      if ($1 == "R") { off[f, ++n[f]] = $2; line[f, n[f]] = $3 }
      next
    }
    /^[[:xdigit:]]+ <.*>:$/ { base = strtonum("0x" $1); f = $2; gsub(/[<>:]/, "", f) }
    $2 ~ /^(imulq|cmpb|movq)$/ && /[(]/ {
      pc = strtonum("0x" substr($1, 1, length($1)-1)) - base
      for (i = n[f]; i && off[f, i] > pc; --i) {}
      if (f == "mul" && $2 == "imulq" && line[f,i] == 11) mul++
      if (f == "eq" && $2 == "cmpb" && line[f,i] == 21) eq++
      if (f == "inc" && /[(]%rdi[)],/ && line[f,i] == 31 && (rd == "" || pc == rd)) load++
      if (f == "inc" && /[(]%rdi[)]$/ && line[f,i] == 33 && (wr == "" || pc == wr)) store++
    }
    END { exit !(mul == 1 && eq == 1 && load == 1 && store == 1) }
  ' lines.pcln lines.s
  echo "foldlines: ok"
}
# Keep the output name fixed because it contributes to local symbols.
# The shape and execution tests below also exercise each explicit 0.
t_defaults() {
  for pair in intcmp:INTCMP fields:FIELDS scaled:SCALED; do
    file=$src/${pair%:*}.mlir
    key=MARMOT_TIER0_${pair#*:}
    unset "$key"
    MARMOT_TIER0_MIR=1 "$T0" "$file" mode.o > /dev/null
    cp mode.o default.o
    for value in 1 0extra 0; do
      env MARMOT_TIER0_MIR=1 "$key=$value" "$T0" "$file" mode.o > /dev/null
      if [ "$value" = 0 ] && [ "$(uname -m)" = x86_64 ]; then
        if cmp -s mode.o default.o; then echo "$key=0 did not change the object."; exit 1; fi
      else
        cmp default.o mode.o
      fi
    done
  done
  echo "defaults: ok"
}
t_memory() {
  t=$1
  for mode in 0 1; do
    env MARMOT_TIER0_MIR=1 MARMOT_TIER0_ALLOCCHECK=1 "MARMOT_TIER0_$2=$mode" TIER0_MIR_STATS=1 TIER0_MIR_DUMP=1 \
      "$T0" "$src/$t.mlir" "$t.o" > "$t.log" 2> "$t.dump"
    grep -q ' 0 fallbacks' "$t.log"
    "$L/clang" -O1 "$src/${t}_main.c" "$t.o" -o "$t"
    "./$t"
    if [ "$(uname -m)" = x86_64 ]; then
      [ "$(grep -Ec "$3" "$t.dump" || true)" = "$((mode * $4))" ]
    fi
  done
  echo "$t: ok"
}
t_scaled() {
  for mode in 0 1; do
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_ALLOCCHECK=1 MARMOT_TIER0_MOVECHECK=1 MARMOT_TIER0_SCALED=$mode \
      "$T0" "$src/scaled.mlir" scaled.o >scaled.log
    grep -q ' 0 fallbacks' scaled.log
    "$L/clang" -O1 "$src/scaled_main.c" scaled.o -o scaled
    ./scaled
    "$L/llvm-objdump" -d --no-show-raw-insn scaled.o >scaled$mode.s
  done
  if [ "$(uname -m)" = x86_64 ]; then
    grep -Eq 'leaq.*,[[:space:]]*2[)]' scaled1.s
    grep -Eq 'imulq[[:space:]]+[$]' scaled1.s
    [ "$(grep -Ec 'movq[[:space:]]+-(0x)?8[(].*,[[:space:]]*8[)]' scaled1.s)" = 1 ]
    ! grep -Eq 'movq[[:space:]]+-(0x)?8[(].*,[[:space:]]*8[)]' scaled0.s
  fi
  echo "scaled: ok"
}
t_loopbounds() {
  for mode in 0 1; do
    TIER0_MIR_STATS=1 TIER0_MIR_DUMP=1 MARMOT_TIER0_MIR=1 MARMOT_TIER0_LOOPBOUNDS=$mode \
      "$T0" "$src/loopbounds.mlir" bounds.o >bounds.log 2>bounds.dump
    grep -q ' 0 fallbacks' bounds.log
    "$L/clang" -O1 "$src/loopbounds_main.c" bounds.o -o bounds
    ./bounds
    if [ "$(uname -m)" = x86_64 ]; then
      [ "$(grep -c 'condbr[.]' bounds.dump)" = "$((3 - mode))" ]
    fi
  done
  echo "loopbounds: ok"
}
t_decflags() {
  for mode in 0 1; do
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_DECFLAGS=$mode "$T0" "$src/decflags.mlir" dec$mode.o > /dev/null
    "$L/clang" -O1 "$src/decflags_main.c" dec$mode.o -o dec
    ./dec
  done
  if [ "$(uname -m)" = x86_64 ]; then
    tests() { "$L/llvm-objdump" -d "$1" | grep -Ec '[[:space:]]test[q ]' || true; }
    [ "$(tests dec0.o)" -eq "$(($(tests dec1.o) + 1))" ]
  fi
  echo "decflags: ok"
}
t_access() {
  TIER0_MIR_STATS=1 TIER0_MIR_DUMP=1 MARMOT_TIER0_MIR=1 "$T0" "$src/access.mlir" access.o > /dev/null 2>access.dump
  for op in load store; do
    [ "$(grep -c "$op[.]64 .* atomic$" access.dump)" = 1 ]
    [ "$(grep -c "$op[.]64 .* atomic volatile$" access.dump)" = 1 ]
    [ "$(grep -c "$op[.]64 .* volatile" access.dump)" = 4 ]
  done
  echo "access: ok"
}
t_cmp32() {
  for i in 0 1; do
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_CMP32=$i "$T0" "$src/cmp32.mlir" cmp32.o > /dev/null
    "$L/clang" -O1 "$src/cmp32_main.c" cmp32.o -o cmp32
    ./cmp32
  done
  echo "cmp32: ok"
}
t_sat() {
  MARMOT_TIER0_MIR=1 MARMOT_TIER0_SATNARROW=1 "$T0" "$src/sat.mlir" sat.o > /dev/null
  "$L/clang" -O1 -w "$src/sat_main.c" sat.o -o sat
  ./sat
  echo "sat: ok"
}
t_inline() {
  # Leaf inlining (MARMOT_TIER0_INLINE=1, MIR): same results; the calls to the leaves are gone, the
  # no_inline one stays.
  for i in 0 1; do
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_INLINE=$i "$T0" "$src/inline.mlir" inline$i.o > /dev/null
    "$L/clang" -O1 -w "$src/inline_main.c" inline$i.o -o inline$i
    ./inline$i
  done
  pat='[ _](a|swaplen|keep)(-0x4)?$'
  n0=$("$L/llvm-objdump" -r inline0.o | grep -cE "$pat"); n1=$("$L/llvm-objdump" -r inline1.o | grep -cE "$pat")
  [ "$n0" = 5 ] && [ "$n1" = 1 ] && echo "inline: ok ($n0 -> $n1 calls)" || { echo "inline: $n0 -> $n1 calls (want 5 -> 1)"; exit 1; }
}
t_inlconst() {
  # Leaf inlining with constants not counted (MARMOT_TIER0_INLCONST=1): same results; the call to vbyte goes.
  for k in 0 1; do
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_INLCONST=$k "$T0" "$src/inline2.mlir" inl$k.o > /dev/null
    "$L/clang" -O1 -w "$src/inline2_main.c" inl$k.o -o inl$k
    ./inl$k
  done
  n0=$("$L/llvm-objdump" -r inl0.o | grep -cE '[ _]vbyte(-0x4)?$' || true); n1=$("$L/llvm-objdump" -r inl1.o | grep -cE '[ _]vbyte(-0x4)?$' || true)
  [ "$n0" = 1 ] && [ "$n1" = 0 ] && echo "inlconst: ok ($n0 -> $n1 calls)" || { echo "inlconst: $n0 -> $n1 calls (want 1 -> 0)"; exit 1; }
}
t_alloccheck() {
  # Keep the output path (the unit name) fixed for the byte comparison.
  for c in 0 1; do
    TIER0_MIR_WHY=1 MARMOT_TIER0_MIR=1 MARMOT_STACKMAPS=1 MARMOT_TIER0_ALLOCCHECK=$c \
      "$T0" "$src/alloccheck.mlir" alloc.o >alloc.log 2>&1 || { cat alloc.log; exit 1; }
    if grep -q 'mir fallback' alloc.log || ! grep -q '3 functions, 0 fallbacks' alloc.log; then
      cat alloc.log
      exit 1
    fi
    if [ "$c" = 0 ]; then cp alloc.o control.o; else cmp control.o alloc.o; fi
  done
  echo "alloccheck: ok"
}
t_callsave() {
  # Values saved around calls (MARMOT_TIER0_CALLSAVE=1, MIR, x86-64): same result, other code.
  for c in 0 1; do
    MARMOT_TIER0_ALLOCCHECK=1 MARMOT_STACKMAPS=1 MARMOT_TIER0_MIR=1 MARMOT_TIER0_CALLSAVE=$c \
      "$T0" "$src/callsave.mlir" cs$c.o > /dev/null
    "$L/clang" -O1 -w "$src/callsave_main.c" cs$c.o -o cs$c
    ./cs$c
  done
  if [ "$(uname)" = Darwin ] || cmp -s cs0.o cs1.o; then echo "callsave: ok (same code)"; else echo "callsave: ok"; fi
}
t_rotate() {
  # Loops tested at the bottom (MARMOT_TIER0_ROTATE=1, MIR, with MARMOT_TIER0_ROTFIX=1 for chk): same results; on x86-64 the rotated
  # functions have no backward jmp (the test jumps back), the others keep theirs.
  for r in 0 1; do
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_ROTATE=$r MARMOT_TIER0_ROTFIX=1 "$T0" "$src/rotate.mlir" rot$r.o > /dev/null
    "$L/clang" -O1 -w "$src/rotate_main.c" rot$r.o -o rot$r
    ./rot$r
  done
  if [ "$(uname)" = Darwin ]; then echo "rotate: ok"; else
    bj() { "$L/llvm-objdump" -d --no-show-raw-insn "$1" | awk '/^[0-9a-f]+ <.*>:$/ { f = $2 } $2 == "jmp" { a = strtonum("0x" substr($1, 1, length($1) - 1)); if (strtonum($3) <= a) n[f]++ } END { for (k in n) printf "%s%d ", k, n[k] }' | tr -d '<>:'; }
    b0=$(bj rot0.o); b1=$(bj rot1.o)
    case "$b1" in *sum*|*nest*|*far*|*chk*) echo "rotate: backward jmp left: $b1 (before: $b0)"; exit 1;; esac
    case "$b0" in *sum*) echo "rotate: ok (backward jmp: $b0-> $b1)";; *) echo "rotate: no backward jmp before: $b0"; exit 1;; esac
  fi
}
t_edgefall() {
  if [ "$(uname)" = Darwin ]; then return; fi
  for i in 0 1; do
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_ROTATE=1 MARMOT_TIER0_TIEPARAM=1 MARMOT_TIER0_EDGEFALL=$i \
      "$T0" "$src/rotate.mlir" edge$i.o > /dev/null
    "$L/clang" -O1 "$src/rotate_main.c" edge$i.o -o edge$i
    ./edge$i
  done
  jumps() {
    "$L/llvm-objdump" -d --no-show-raw-insn "$1" |
      awk '/^[0-9a-f]+ <.*>:$/ { count = $2 == "<countOdd>:" } count && $2 == "jmp" { n++ } END { print n+0 }'
  }
  before=$(jumps edge0.o)
  after=$(jumps edge1.o)
  [ "$after" -lt "$before" ] || { echo "Expected fewer jumps in countOdd. Check the false edge."; exit 1; }
  echo "edgefall: ok ($before -> $after jumps)"
}
t_loopalign() {
  # Rotated loop bodies aligned (MARMOT_TIER0_LOOPALIGN=16): same results; on x86-64 every backward
  # conditional branch of the rotated functions targets a 16-byte boundary.
  MARMOT_TIER0_MIR=1 MARMOT_TIER0_ROTATE=1 MARMOT_TIER0_ROTFIX=1 MARMOT_TIER0_LOOPALIGN=16 "$T0" "$src/rotate.mlir" rotal.o > /dev/null
  "$L/clang" -O1 -w "$src/rotate_main.c" rotal.o -o rotal
  ./rotal
  if [ "$(uname)" = Darwin ]; then echo "loopalign: ok"; else
    al=$("$L/llvm-objdump" -d --no-show-raw-insn rotal.o | awk '/^[0-9a-f]+ <.*>:$/ { f = $2 } $2 ~ /^j/ && $2 != "jmp" { a = strtonum("0x" substr($1, 1, length($1) - 1)); t = strtonum($3); if (t < a && f ~ /<(sum|nest|far|chk)>:/) { n++; if (t % 16) bad++ } } END { printf "%d %d", n, bad }')
    set -- $al
    [ "$1" -gt 0 ] && [ "$2" = 0 ] && echo "loopalign: ok ($1 backward branches to 16-byte boundaries)" || { echo "loopalign: $al (backward branches, misaligned)"; exit 1; }
  fi
}
t_loopinv() {
  # Loop inversion (MARMOT_TIER0_LOOPINV=1 on rotated loops, alone and with LOOPALIGN=16, whose padding the
  # entry then runs): same results; on x86-64 sum has no jmp left, and the rotated functions have fewer.
  for v in inv invla; do
    la=0; [ $v = invla ] && la=16
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_ROTATE=1 MARMOT_TIER0_ROTFIX=1 MARMOT_TIER0_LOOPINV=1 MARMOT_TIER0_LOOPALIGN=$la "$T0" "$src/rotate.mlir" rot$v.o > /dev/null
    "$L/clang" -O1 -w "$src/rotate_main.c" rot$v.o -o rot$v && ./rot$v || { echo "loopinv: $v: wrong results"; exit 1; }
  done
  if [ "$(uname)" = Darwin ]; then echo "loopinv: ok"; else
    nj() { "$L/llvm-objdump" -d --no-show-raw-insn "$1" | awk -v want="$2" '/^[0-9a-f]+ <.*>:$/ { f = $2 } $2 == "jmp" && f ~ want { n++ } END { print n + 0 }'; }
    s1=$(nj rot1.o '<sum>'); si=$(nj rotinv.o '<sum>'); a1=$(nj rot1.o '<(sum|nest|far|chk)>'); ai=$(nj rotinv.o '<(sum|nest|far|chk)>')
    [ "$s1" -gt 0 ] && [ "$si" = 0 ] && [ "$ai" -lt "$a1" ] && echo "loopinv: ok (jmp in rotated functions: $a1 -> $ai)" ||
      { echo "loopinv: jmp in sum $s1 -> $si, in rotated functions $a1 -> $ai"; exit 1; }
  fi
}
t_edgestub() {
  # Edge stubs (MARMOT_TIER0_EDGESTUB=1, with ROTATE=1, alone and with LOOPINV=1): same results; on x86-64 first's
  # exit edge moves to a stub after its ret, and alt (an edge with moves that stays in the loop) is the same code.
  for v in es esinv; do
    li=0; [ $v = esinv ] && li=1
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_ROTATE=1 MARMOT_TIER0_ROTFIX=1 MARMOT_TIER0_EDGESTUB=1 MARMOT_TIER0_LOOPINV=$li "$T0" "$src/rotate.mlir" rot$v.o > /dev/null
    "$L/clang" -O1 -w "$src/rotate_main.c" rot$v.o -o rot$v && ./rot$v || { echo "edgestub: $v: wrong results"; exit 1; }
  done
  if [ "$(uname)" = Darwin ]; then echo "edgestub: ok"; else
    fn() { "$L/llvm-objdump" -d --no-show-raw-insn "$1" | awk -v f="<$2>:" '$2 == f { on = 1; next } /^[0-9a-f]+ <.+>:$/ { on = 0 } on && NF > 1 { $1 = ""; print }'; }
    after() { fn "$1" "$2" | awk '/retq/ { r = 1; next } r && /jmp/ { n++ } END { print n + 0 }'; }
    [ "$(after rotes.o first)" -gt 0 ] && [ "$(after rot1.o first)" = 0 ] || { echo "edgestub: first has no stub after its ret ($(after rot1.o first) -> $(after rotes.o first))"; exit 1; }
    [ "$(fn rot1.o alt)" = "$(fn rotes.o alt)" ] || { echo "edgestub: alt changed"; exit 1; }
    echo "edgestub: ok (first: the exit edge in a stub; alt: unchanged)"
  fi
}
t_leafregs() {
  # r10 for values, move cycles by xchg or the temporary slot, unused parameters without a
  # register (MARMOT_TIER0_LEAFREGS=1, MIR, x86-64): same results; the leaf five needs fewer
  # callee saved registers.
  if [ "$(uname)" != Darwin ]; then
    for r in 0 1; do
      MARMOT_TIER0_MIR=1 MARMOT_TIER0_LEAFREGS=$r MARMOT_TIER0_MOVECHECK=1 MARMOT_TIER0_ALLOCCHECK=1 \
        "$T0" "$src/leafregs.mlir" lr$r.o > /dev/null
      "$L/clang" -O1 -w "$src/leafregs_main.c" lr$r.o -o lr$r
      ./lr$r
      MARMOT_TIER0_LEAFREGS=$r "$T0" "$src/intrinsics.mlir" in$r.o > /dev/null
      "$L/clang" -O1 -w "$src/intrinsics_main.c" in$r.o -o in$r
      ./in$r > /dev/null
    done
    cs() { "$L/llvm-objdump" -d --no-show-raw-insn "$1" | awk '/^[0-9a-f]+ <five>:$/ { f = 1; next } /^[0-9a-f]+ </ { f = 0 } f && /%(rbx|r12|r13|r14|r15)/ { n++ } END { print n + 0 }'; }
    x1=$("$L/llvm-objdump" -d --no-show-raw-insn lr1.o | grep -c xchg || true)
    c0=$(cs lr0.o); c1=$(cs lr1.o)
    [ "$c1" -lt "$c0" ] && [ "$x1" -gt 0 ] && echo "leafregs: ok (five callee saved uses $c0 -> $c1, xchg $x1)" || { echo "leafregs: five callee saved uses $c0 -> $c1, xchg $x1"; exit 1; }
  fi
}
t_noptr() {
  if [ "$(uname)" = Darwin ]; then nd=__DATA,__noptrdata; nb=__DATA,__noptrbss,zerofill; nz=$nb; else nd=.data.marmot.noptr.np_data; nb=.bss.marmot.noptr.np_bss; nz=.bss.marmot.noptr.np_zero; fi
  sed -e "s/DATASECT/$nd/" -e "s/BSSSECT/$nb/" -e "s/ZEROSECT/$nz/" "$src/noptr.mlir" > noptr.mlir
  "$T0" noptr.mlir noptr.o > /dev/null
  s=$("$L/llvm-objdump" -h noptr.o)
  if [ "$(uname)" = Darwin ]; then pd=noptrdata; pb=noptrbss; else pd=.data.marmot.noptr.; pb=.bss.marmot.noptr.; fi
  echo "$s" | grep -qF "$pd" && echo "$s" | grep -qF "$pb" || { echo "noptr: sections missing"; echo "$s"; exit 1; }
  "$L/llvm-objdump" -t noptr.o | grep -E "np_zero" | grep -qE "noptr" || { echo "noptr: np_zero not in noptrbss"; "$L/llvm-objdump" -t noptr.o; exit 1; }
  "$L/clang" -O1 -w "$src/noptr_main.c" noptr.o -o noptr
  ./noptr
  echo "noptr: ok"
}
t_initsect() {
  if [ "$(uname)" = Darwin ]; then is=__TEXT,__StaticInit,regular,pure_instructions; else is=.text.startup.pkg.init; fi
  sed "s/INITSECT/$is/" "$src/initsect.mlir" > initsect.mlir
  for m in 0 1; do
    MARMOT_TIER0_MIR=$m "$T0" initsect.mlir initsect$m.o > /dev/null
    "$L/llvm-objdump" -t initsect$m.o | grep -E "(StaticInit|text.startup).*pkg.init" > /dev/null || { echo "initsect: pkg.init not in the init section"; "$L/llvm-objdump" -t initsect$m.o; exit 1; }
    "$L/clang" -O1 -w "$src/initsect_main.c" initsect$m.o -o initsect$m
    ./initsect$m
  done
  echo "initsect: ok"
}
t_domchecks() {
  # Checks decided by dominating compares, with MIR and MARMOT_TIER0_DOMCHECKS=1:
  # same results, the nil path still panics, fewer calls to the panic.
  for d in 0 1; do
    MARMOT_TIER0_MIR=1 MARMOT_TIER0_DOMCHECKS=$d "$T0" "$src/domchecks.mlir" dc$d.o > /dev/null
    "$L/clang" -O1 -w "$src/domchecks_main.c" dc$d.o -o dc$d
    ./dc$d
    rc=0; ./dc$d nil || rc=$?; [ $rc = 11 ] || { echo "domchecks $d: nil exit $rc"; exit 1; }
    rc=0; ./dc$d neg || rc=$?; [ $rc = 14 ] || { echo "domchecks $d: neg exit $rc"; exit 1; }
  done
  n0=$("$L/llvm-objdump" -r dc0.o | grep -c panic_hit); n1=$("$L/llvm-objdump" -r dc1.o | grep -c panic_hit)
  [ "$n1" -lt "$n0" ] && echo "domchecks: ok ($n0 -> $n1 panic calls)" || { echo "domchecks: $n0 -> $n1 panic calls"; exit 1; }
}
t_tlinks() {
  if [ "$(uname)" = Darwin ]; then sec=__DATA,__marmot_tlinks,regular,live_support; gc=-dead_strip; else sec=marmot_tlinks; gc=--gc-sections,-z,start-stop-gc; fi
  sed "s/SECTION/$sec/" "$src/tlinks.mlir" > tlinks.mlir
  "$T0" tlinks.mlir tlinks.o > /dev/null
  "$L/clang" -O1 -w "$src/tlinks_main.c" tlinks.o -Wl,$gc -o tlinks
  ./tlinks
  echo "tlinks: ok"
}
t_parmove() {
  "$L/clang++" -std=c++17 -O2 -I"$src/.." "$src/parmove_test.cpp" -o parmove
  ./parmove
}
t_limm() {
  "$L/clang++" -std=c++17 -O2 -I"$src/.." "$src/limm_test.cpp" -o limm
  ./limm > /dev/null
  echo "limm: ok"
}
t_divconst() {
  # Division by constants (MARMOT_TIER0_DIVCONST=1, x86-64): the same results as div and idiv for every
  # function of divconst.mlir; with the switch, no div or idiv is left (it fails before the lowering).
  # divconst_test checks the model of the sequences (DivConst.h) against the hardware divide.
  for v in 0 1; do
    MARMOT_TIER0_DIVCONST=$v "$T0" "$src/divconst.mlir" dv$v.o > /dev/null
    "$L/clang" -O1 -w "$src/divconst_main.c" dv$v.o -o dvm$v
    ./dvm$v > dvm$v.txt || { echo "divconst $v: wrong results"; head dvm$v.txt; exit 1; }
  done
  if [ "$(uname)" != Darwin ]; then
    n0=$("$L/llvm-objdump" -d --no-show-raw-insn dv0.o | grep -cE '[[:space:]]i?div[bwlq]?[[:space:]]' || true)
    n1=$("$L/llvm-objdump" -d --no-show-raw-insn dv1.o | grep -cE '[[:space:]]i?div[bwlq]?[[:space:]]' || true)
    [ "$n0" -gt 0 ] && [ "$n1" = 0 ] || { echo "divconst: $n0 -> $n1 div instructions (want some -> 0)"; exit 1; }
  fi
  "$L/clang++" -std=c++17 -O2 -I"$src/.." "$src/divconstcheck_test.cpp" -o dcc
  ./dcc > dcc.txt || { echo "divconst proof conditions:"; tail dcc.txt; exit 1; }
  "$L/clang++" -std=c++17 -O2 -I"$src/.." "$src/divconst_test.cpp" -o dct
  ./dct > dct.txt || { echo "divconst model:"; cat dct.txt; exit 1; }
  echo "divconst: ok ($(cat dct.txt | sed 's/divconst: //'); div instructions ${n0:-?} -> ${n1:-?})"
}
t_walks() {
  # tier0 throws Unsupported to fall back. A throw must not unwind through MLIR's out-of-line walk (with the macOS
  # LLVM release the process aborts), so tier0 walks operations with walkOps and walkOf (Common.h). Every other
  # walk is marked walk-ok with the reason its callback cannot throw.
  bad=$(grep -nE '(\.|->)walk\(' "$src"/../*.cpp "$src"/../*.h | grep -v 'walk-ok' || true)
  [ -z "$bad" ] && echo "walks: ok" || { echo "walks: a library walk without walk-ok: $bad"; exit 1; }
}
t_narrowabi() {
  # Apple arm64 callers rely on the callee to extend a narrow result (i8,
  # i16) by the C type's sign; Linux callers extend it themselves, so a
  # result without llvm.signext or llvm.zeroext passes there and is wrong on
  # macOS. Every test function with a narrow result says which it is, as the
  # front end does for C-facing functions.
  bad=$(grep -nE 'llvm[.]func @[A-Za-z0-9_]+[(][^)]*[)] -> i(8|16) [{]' "$src"/*.mlir || true)
  [ -z "$bad" ] && echo "narrowabi: ok" || { echo "narrowabi: narrow results without llvm.signext or llvm.zeroext:"; echo "$bad"; exit 1; }
}
t_abi() {
  s=$1
  python3 "$src/abi_gen.py" $s 80
  for m in a b; do
    "$L/mlir-translate" --mlir-to-llvmir $m.mlir -o $m.ll
    "$L/clang" -O0 -c -w $m.ll -o $m.llvm.o
  done
  MARMOT_TIER0_MOVECHECK=1 MARMOT_TIER0_ALLOCCHECK=1 MARMOT_STACKMAPS=1 "$T0" a.mlir a.t0.o > /dev/null
  "$L/clang" -O1 -w main.c a.llvm.o b.llvm.o -o ref
  "$L/clang" -O1 -w main.c a.t0.o b.llvm.o -o t0
  ./ref > ref.txt; ./t0 > t0.txt
  cmp -s ref.txt t0.txt && echo "abi seed $s: ok" || { echo "abi seed $s: differs"; diff ref.txt t0.txt | head; exit 1; }
}

for t in intrinsics wide ext card cse; do run $t t_basic $t; done
run foldload t_memory foldload FOLDLOAD '(mul|fadd|fmul)mem[.]' 5
run cmpbyte t_memory cmpbyte CMPBYTE 'cmpbyte[.]' 2
run memadd t_memory memadd MEMADD 'memadd[.]' 2
run framecopy t_memory framecopy FRAMECOPY 'frameword[.]' 12
run defaults t_defaults
run intcmp t_memory intcmp INTCMP 'iminmax[.]' 3
run fields t_memory fields FIELDS 'copy[.]64' 4
run scaled t_scaled
run loopbounds t_loopbounds
run decflags t_decflags
run foldlines t_foldlines
run access t_access
run cmp32 t_cmp32
run sat t_sat
run inline t_inline
run inlconst t_inlconst
run alloccheck t_alloccheck
run callsave t_callsave
run rotate t_rotate
run edgefall t_edgefall
run loopalign t_loopalign
run loopinv t_loopinv
run edgestub t_edgestub
run leafregs t_leafregs
run noptr t_noptr
run initsect t_initsect
run domchecks t_domchecks
run tlinks t_tlinks
for s in $SEEDS; do run "abi seed $s" t_abi $s; done
run limm t_limm
run parmove t_parmove
run narrowabi t_narrowabi
run divconst t_divconst
run walks t_walks
if [ -n "$fails" ]; then echo "tier0 tests: $n run, failed:$fails"; exit 1; fi
echo "tier0 tests: $n run, all ok"
