#!/bin/sh
# Build and run runtime core tests.
#
# Environment: CC, CFLAGS, LIB (archive or source files), OUT (build dir),
# LDLIBS (default -lpthread), POSTLINK (a command run as POSTLINK BIN -o BIN
# after linking), RUN (a command the test runs under, as RUN BIN), WASM (set
# for wasm: tests marked "// wasm: skip" are left out).
# Tests run one at a time under nice (shared machine). On the laptop run a
# subset: make test TESTS="test/sort.c test/simd.c"; full runs go to the Linux test host
# (linux-build.sh).
# Each test is a C file defining marmot_main. Header comments set expectations:
#   // expect-exit: N        exit status (default 0)
#   // expect-stdout: TEXT   stdout must equal TEXT (one line, \n appended)
#   // expect-stderr: TEXT   stderr must contain TEXT
#   // env: K=V ...          environment for the run
#   // timeout: SECONDS      default 60
#   // ldflags-OS: FLAGS     extra compiler flags on OS (uname -s, lower case)
set -u
# Every test starts with SIGPIPE ignored, whatever the caller's disposition
# (an interactive shell leaves it at the default, a systemd unit ignores it).
# A test that needs the default says so with RTEST_SIGPIPE_DEFAULT (rtest.h).
trap '' PIPE
mkdir -p "$OUT"
os=$(uname -s | tr '[:upper:]' '[:lower:]')
pass=0
fail=0
failed=""
for src in "$@"; do
  name=$(basename "$src" .c)
  if [ -n "${TSAN:-}" ] && grep -q '^// tsan: skip' "$src"; then
    echo "skip $name (tsan)"; continue
  fi
  if [ -n "${WASM:-}" ] && grep -q '^// wasm: skip' "$src"; then
    echo "skip $name (wasm)"; continue
  fi
  bin="$OUT/$name"
  extra=""
  [ -n "${WASM:-}" ] || extra=$(sed -n "s|^// ldflags-$os: *||p" "$src" | head -1)
  if ! { $CC $CFLAGS $extra "$src" $LIB ${LDLIBS--lpthread} -o "$bin" &&
         { [ -z "${POSTLINK:-}" ] || $POSTLINK "$bin" -o "$bin"; }; } 2> "$OUT/$name.build"; then
    echo "FAIL $name (build)"; cat "$OUT/$name.build"
    fail=$((fail+1)); failed="$failed $name"; continue
  fi
  want_exit=$(sed -n 's|^// expect-exit: *||p' "$src" | head -1); want_exit=${want_exit:-0}
  want_out=$(sed -n 's|^// expect-stdout: *||p' "$src" | head -1)
  want_err=$(sed -n 's|^// expect-stderr: *||p' "$src" | head -1)
  env_vars=$(sed -n 's|^// env: *||p' "$src" | head -1)
  tmo=$(sed -n 's|^// timeout: *||p' "$src" | head -1); tmo=${tmo:-60}
  start=$(date +%s)
  # The test runs in its own process group. At the timeout the whole group
  # gets SIGKILL, so a child the test started cannot outlive the run; so do
  # children still running when the test ends. Both sides set the group, so
  # it exists before the alarm starts whichever runs first. INT, TERM and
  # HUP (make interrupted) go on to the group: they stay blocked from before
  # the fork until the parent forwards them, and the child restores the mask
  # before exec. The exit code is the test's (128 + N for signal N), or 142
  # at the timeout, as with SIGALRM.
  env $env_vars nice -n 10 perl -e '
    use POSIX ();
    my $t = shift;
    my $fwd = POSIX::SigSet->new(POSIX::SIGINT(), POSIX::SIGTERM(), POSIX::SIGHUP());
    my $old = POSIX::SigSet->new;
    POSIX::sigprocmask(POSIX::SIG_BLOCK(), $fwd, $old) or die "sigprocmask: $!";
    my $p = fork;
    die "fork: $!" unless defined $p;
    if (!$p) {
      setpgrp(0, 0) or die "setpgrp: $!";
      POSIX::sigprocmask(POSIX::SIG_SETMASK(), $old) or die "sigprocmask: $!";
      exec @ARGV or exit 127;
    }
    # EACCES: the child has already run exec (and set its group); ESRCH: it
    # has already ended.
    setpgrp($p, $p) or $!{EACCES} or $!{ESRCH} or warn "setpgrp: $!\n";
    for my $sig (qw(INT TERM HUP)) { $SIG{$sig} = sub { kill $sig, -$p } }
    $SIG{ALRM} = sub { kill "KILL", -$p; waitpid($p, 0); exit 142 };
    POSIX::sigprocmask(POSIX::SIG_SETMASK(), $old) or die "sigprocmask: $!";
    alarm $t;
    my $w;
    do { $w = waitpid($p, 0) } while ($w == -1 && $!{EINTR});
    my $s = $?;
    alarm 0;
    kill "KILL", -$p;
    exit(($s & 127) ? 128 + ($s & 127) : $s >> 8);
  ' "$tmo" ${RUN:-} "$bin" > "$OUT/$name.out" 2> "$OUT/$name.err"
  code=$?
  dur=$(( $(date +%s) - start ))
  ok=1
  [ "$code" = "$want_exit" ] || ok=0
  if [ -n "$want_out" ] && [ "$(cat "$OUT/$name.out")" != "$want_out" ]; then ok=0; fi
  if [ -n "$want_err" ] && ! grep -qF -- "$want_err" "$OUT/$name.err"; then ok=0; fi
  if [ $ok = 1 ]; then
    echo "ok   $name (${dur}s)"; pass=$((pass+1))
  else
    echo "FAIL $name: exit $code (want $want_exit)"
    echo "--- stdout"; head -20 "$OUT/$name.out"
    echo "--- stderr"; head -20 "$OUT/$name.err"
    fail=$((fail+1)); failed="$failed $name"
  fi
done
echo "$pass passed, $fail failed"
[ $fail = 0 ] || { echo "failed:$failed"; exit 1; }
