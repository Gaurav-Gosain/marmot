#!/bin/sh
# Exercise setup failures without a compiler or special directory permissions.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
mkdir -p bin verify/check corpus
cp "$root/verify/check/ssacheck.sh" verify/check/
# A failed traversal can still produce a partial list. No worker may start.
cat >bin/find <<'SH'
#!/bin/sh
echo corpus/ok.go
exit 1
SH
cat >bin/xargs <<'SH'
#!/bin/sh
touch workers-started
exit 1
SH
cp bin/xargs bin/tier0
touch bin/marmot corpus/ok.go
chmod +x bin/*
failed=0
status=0
PATH="$work/bin:$PATH" CORPUS_BIN="$work/bin" sh verify/check/ssacheck.sh corpus >ssa.log 2>&1 || status=$?
if [ "$status" != 2 ] || [ -e workers-started ]; then
    echo "ssacheck did not stop at the failed traversal" >&2
    cat ssa.log >&2
    failed=1
fi

# Keep a caller file in the disposable directory. Even the first test
# must not run here when the runner cannot create its work directory.
rm -f workers-started
echo sentinel >main.c
status=0
TMPDIR=/dev/null sh "$root/backend/tier0/test/run.sh" "$work/bin/tier0" "$work/bin" 1 >tier0.log 2>&1 || status=$?
if [ "$status" != 2 ] || [ -e workers-started ] || [ "$(cat main.c)" != sentinel ]; then
    echo "tier0 did not stop at the failed mktemp" >&2
    cat tier0.log >&2
    exit 1
fi
exit "$failed"
