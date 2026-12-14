#!/bin/sh
# run.sh: build the SSH echo server in this directory with marmot -target
# workers -release, serve it with wrangler dev (workerd), and connect with
# OpenSSH through a WebSocket (wsproxy.mjs as the ProxyCommand). Each run
# sends 13 KB of text and checks that the echo is the same. The runs cover
# the WebSockets in a Durable Object and in the Worker itself, two key
# exchanges, and three WebSocket message sizes. In each server, the first
# request is the WebSocket upgrade.
#
# Before that, and also without wrangler, mock.mjs runs the Worker in Node
# with a mock WebSocketPair and connects client/main.go to it.
#
#   sh tests/workers/ssh/run.sh
#
# MARMOT_BIN names the marmot binary (default build/bin/marmot). WRANGLER
# names wrangler (default wrangler on PATH). NODE names node and GO names go
# (defaults on PATH). Without wrangler or ssh, the wrangler runs are skipped.
# WORKER_MJS names a worker.mjs to use in place of the one marmot writes:
# a check that the tests fail with an older one. SSH_VARS is a JSON object
# of Worker vars for the plain server (default {}).
set -u
cd "$(dirname "$0")/../../.."
ROOT=$(pwd)
MARMOT=${MARMOT_BIN:-$ROOT/build/bin/marmot}
case $MARMOT in /*) ;; *) MARMOT=$ROOT/$MARMOT ;; esac
NODE=${NODE:-node}
GO=${GO:-go}
WRANGLER=${WRANGLER:-$(command -v wrangler || true)}
work=$(mktemp -d)
pid=
cleanup() {
	[ -n "$pid" ] && kill -TERM -- -"$pid" 2> /dev/null
	rm -rf "$work"
}
trap cleanup EXIT
export WRANGLER_SEND_METRICS=false CI=1 NO_COLOR=1 XDG_CONFIG_HOME=$work/cfg
fail=0
if ! (cd tests/workers/ssh && "$MARMOT" build -target workers -release -o "$work/w/dist" .) > "$work/build.log" 2>&1; then
	echo "FAIL ssh: marmot build"
	cat "$work/build.log"
	exit 1
fi
if [ -n "${WORKER_MJS:-}" ]; then
	cp "$WORKER_MJS" "$work/w/dist/worker.mjs" || exit 1
fi
if ! (cd tests/workers/ssh && "$GO" build -o "$work/client" ./client) > "$work/client.log" 2>&1; then
	echo "FAIL ssh: go build ./client"
	cat "$work/client.log"
	exit 1
fi
"$NODE" tests/workers/ssh/mock.mjs "$work/w/dist" "$work/client" 200 2>&1 || fail=1
if [ -z "$WRANGLER" ] || ! command -v ssh > /dev/null; then
	echo "skip ssh under wrangler: wrangler or ssh is not installed. Set WRANGLER to the wrangler binary to run it."
	exit $fail
fi
head -c 10000 /dev/urandom | base64 > "$work/in.txt"
port=$("$NODE" -e 'const s=require("net").createServer().listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')
# serve: start wrangler dev in its own process group and wait until its port
# takes connections. No request is sent: the first one is the upgrade.
serve() {
	(cd "$work/w" && exec setsid "$WRANGLER" dev --test-scheduled --ip 127.0.0.1 --port "$port" --inspector-port 0 --log-level info > "$work/wrangler.log" 2>&1) &
	pid=$!
	i=0
	while [ $i -lt 120 ]; do
		"$NODE" -e 'require("net").connect(+process.argv[1], "127.0.0.1").on("connect", () => process.exit(0)).on("error", () => process.exit(1))' "$port" && return 0
		sleep 0.5
		i=$((i + 1))
	done
	echo "FAIL ssh: wrangler dev does not answer"
	tail -30 "$work/wrangler.log"
	return 1
}
stop() {
	kill -TERM -- -"$pid" 2> /dev/null
	wait "$pid" 2> /dev/null
	pid=
}
# sshrun LABEL SPLIT KEX: one session; SPLIT is the largest WebSocket message
# the proxy sends (0: whole reads).
sshrun() {
	WS_SPLIT=$2 ssh -F /dev/null -T -o BatchMode=yes -o StrictHostKeyChecking=no \
		-o ConnectTimeout=10 -o ServerAliveInterval=5 -o ServerAliveCountMax=3 \
		-o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o KexAlgorithms="$3" \
		-o "ProxyCommand=$NODE $ROOT/tests/workers/ssh/wsproxy.mjs ws://127.0.0.1:$port/ssh" \
		x@workers < "$work/in.txt" > "$work/out.txt" 2> "$work/ssh.log"
	r=$?
	if [ $r = 0 ] && cmp -s "$work/in.txt" "$work/out.txt"; then
		echo "ok   ssh $1"
	else
		echo "FAIL ssh $1: exit $r, $(wc -c < "$work/out.txt") of $(wc -c < "$work/in.txt") bytes echoed"
		tail -5 "$work/ssh.log"
		fail=1
	fi
}
# release HOW: GET /wait?k=HOW blocks until GET /release?k=HOW&how=HOW
# releases it (main.go). The wait request ends inside another request's
# event. workerd cancels a request whose answer depends on another
# request ("hung"), so the wait must still get its 200.
release() {
	curl -s --max-time 15 "http://127.0.0.1:$port/wait?k=$1" > "$work/wait.txt" 2>&1 &
	cp=$!
	sleep 1
	rel=$(curl -s --max-time 10 "http://127.0.0.1:$port/release?k=$1&how=$1")
	wait $cp
	if [ "$(cat "$work/wait.txt")" = "released $1" ]; then
		echo "ok   release from another request: $1"
	else
		echo "FAIL release from another request: $1: the wait got: $(head -c 300 "$work/wait.txt"), the release got: $rel"
		fail=1
	fi
}
# later: GET /later sets a time.AfterFunc of 1 s after its response. With
# no other request in between, it must run on time.
later() {
	curl -s --max-time 10 -o /dev/null "http://127.0.0.1:$port/later?k=l"
	sleep 4
	st=$(curl -s --max-time 10 "http://127.0.0.1:$port/state?k=l")
	if [ "$st" = "on time" ]; then
		echo "ok   a timer after the response runs on time"
	else
		echo "FAIL a timer after the response runs on time: state: $st"
		fail=1
	fi
}
# later2: the timer of /later?k=a (1 s) runs in a's context. Go then asks
# for the timer of b (22 s, set 5 s later), which falls after a's linger
# time: b's own context must run it.
later2() {
	curl -s --max-time 10 -o /dev/null "http://127.0.0.1:$port/later?k=a&ms=1000"
	sleep 5
	curl -s --max-time 10 -o /dev/null "http://127.0.0.1:$port/later?k=b&ms=22000"
	sleep 24
	st=$(curl -s --max-time 10 "http://127.0.0.1:$port/state?k=b")
	if [ "$st" = "on time" ]; then
		echo "ok   a later timer runs in the context of the request that set it"
	else
		echo "FAIL a later timer runs in the context of the request that set it: state: $st"
		fail=1
	fi
}
# burst: two streams of 300 short requests while Go's 16.7 ms ticker
# (main.go) runs. Each request ends without Go's timeout, becomes the
# backup, and releases the backup before it from its own context. There clearTimeout
# cannot cancel the old backup's wake: when that wake is already due, it
# still runs after its context is gone, and must not arm again.
burst() {
	before=$(grep -c 'Uncaught TypeError' "$work/wrangler.log")
	bp=
	for s in 1 2; do
		i=0
		while [ $i -lt 300 ]; do
			curl -s --max-time 5 -o /dev/null -w '%{http_code}\n' "http://127.0.0.1:$port/state?k=burst"
			i=$((i + 1))
		done > "$work/burst.$s.txt" &
		bp="$bp $!"
	done
	wait $bp
	cat "$work/burst.1.txt" "$work/burst.2.txt" > "$work/burst.txt"
	sleep 1
	n=$(grep -c '^200$' "$work/burst.txt")
	after=$(grep -c 'Uncaught TypeError' "$work/wrangler.log")
	if [ "$n" = 600 ] && [ "$after" = "$before" ]; then
		echo "ok   a burst of short requests while a ticker runs"
	else
		echo "FAIL a burst of short requests while a ticker runs: $n of 600 answered, $((after - before)) new uncaught TypeErrors in the wrangler log"
		fail=1
	fi
}
# uploads: request bodies above MARMOT_MAX_BODY (1M) stream into Go. A
# 50 MB upload must arrive whole while Go's memory stays under 16 MiB; a
# chunked body with no Content-Length streams too (len -1); a client that
# stops in the middle of its body ends the handler's read.
# crons: wrangler dev --test-scheduled runs a cron trigger on a request to
# /__scheduled?cron=CRON. The handler of workers.OnSchedule must run to its
# end (KV write, 1 s sleep, KV read). An error and a panic must fail the
# run, and a later run must still work.
crons() {
	code=$(curl -s -o "$work/cron.out" -w '%{http_code}' --max-time 30 "http://127.0.0.1:$port/__scheduled?cron=*+*+*+*+*")
	st=$(curl -s --max-time 10 "http://127.0.0.1:$port/state?k=cron")
	if [ "$st" = "ran * * * * * kv same" ]; then
		echo "ok   a cron trigger runs its handler (status $code)"
	else
		echo "FAIL a cron trigger runs its handler: status $code: state: $st: $(head -c 200 "$work/cron.out")"
		fail=1
	fi
	code=$(curl -s -o "$work/cron.out" -w '%{http_code}' --max-time 30 "http://127.0.0.1:$port/__scheduled?cron=1+1+1+1+1")
	if [ "$code" != 200 ] && grep -q 'cron says no' "$work/wrangler.log" "$work/cron.out"; then
		echo "ok   a cron handler error fails the run (status $code)"
	else
		echo "FAIL a cron handler error fails the run: status $code: $(head -c 200 "$work/cron.out")"
		fail=1
	fi
	code=$(curl -s -o "$work/cron.out" -w '%{http_code}' --max-time 30 "http://127.0.0.1:$port/__scheduled?cron=2+2+2+2+2")
	if [ "$code" != 200 ] && grep -q 'panic in the scheduled handler: cron panics' "$work/cron.out"; then
		echo "ok   a cron handler panic fails the run (status $code)"
	else
		echo "FAIL a cron handler panic fails the run: status $code: $(head -c 200 "$work/cron.out")"
		fail=1
	fi
	curl -s -o /dev/null --max-time 30 "http://127.0.0.1:$port/__scheduled?cron=3+3+3+3+3"
	st=$(curl -s --max-time 10 "http://127.0.0.1:$port/state?k=cron")
	if [ "$st" = "ran 3 3 3 3 3 kv same" ]; then
		echo "ok   a cron trigger runs after a failed run"
	else
		echo "FAIL a cron trigger runs after a failed run: state: $st"
		fail=1
	fi
}
uploads() {
	head -c 52428800 /dev/urandom > "$work/big"
	want=$(sha256sum "$work/big" | cut -c1-64)
	out=$(curl -s --max-time 300 -H 'Content-Type: application/octet-stream' --data-binary @"$work/big" "http://127.0.0.1:$port/sum?k=u")
	set -- $out
	if [ "${2:-}" = 52428800 ] && [ "${4:-}" = "$want" ] && [ "${6:-}" = 52428800 ] && [ "${8:-0}" -lt 16777216 ]; then
		echo "ok   a 50 MB upload streams: Go's Sys $(( ${8} / 1048576 )) MiB"
	else
		echo "FAIL a 50 MB upload streams: got: $(echo "$out" | head -c 300)"
		fail=1
	fi
	head -c 3145728 "$work/big" > "$work/med"
	want=$(sha256sum "$work/med" | cut -c1-64)
	out=$(curl -s --max-time 60 -H 'Content-Type: application/octet-stream' -H 'Transfer-Encoding: chunked' --data-binary @"$work/med" "http://127.0.0.1:$port/sum?k=c")
	set -- $out
	if [ "${2:-}" = 3145728 ] && [ "${4:-}" = "$want" ] && [ "${6:-}" = -1 ]; then
		echo "ok   a chunked upload with no Content-Length streams"
	else
		echo "FAIL a chunked upload with no Content-Length streams: got: $(echo "$out" | head -c 300)"
		fail=1
	fi
	"$NODE" -e '
const s = require("net").connect(+process.argv[1], "127.0.0.1", () => {
  s.write("POST /sum?k=m HTTP/1.1\r\nHost: x\r\nContent-Length: 10485760\r\n\r\n");
  s.write(Buffer.alloc(1 << 20, 97));
  setTimeout(() => s.destroy(), 1000);
});
s.on("error", () => {});' "$port"
	sleep 3
	st=$(curl -s --max-time 10 "http://127.0.0.1:$port/state?k=m")
	case "$st" in
	cancelled | error:*) echo "ok   a client that stops mid-body ends the handler's read" ;;
	*)
		echo "FAIL a client that stops mid-body ends the handler's read: state: $st"
		fail=1
		;;
	esac
}
# wsay MSG: one WebSocket to /later (main.go serveLater, in the Durable
# Object): sends MSG and prints the answer.
wsay() {
	"$NODE" -e '
const ws = new WebSocket(process.argv[1]);
const t = setTimeout(() => { console.log("no answer"); process.exit(0); }, 10000);
ws.binaryType = "arraybuffer";
ws.onopen = () => ws.send(process.argv[2]);
ws.onmessage = (e) => { console.log(typeof e.data === "string" ? e.data : new TextDecoder().decode(e.data)); clearTimeout(t); ws.close(); process.exit(0); };
ws.onerror = () => { console.log("websocket error"); process.exit(0); };' "ws://127.0.0.1:$port/later" "$1"
}
# objlater: a WebSocket handler in the Durable Object starts a 30 s
# time.AfterFunc, and the object then gets no event until the check. The
# timer must run on time, from the object's alarm: with MARMOT_TEST_ALARMS
# set, worker.mjs logs each alarm that calls Go. (A local workerd keeps the
# object in memory, so a plain timeout would also run the timer on time.)
# It runs first in its server: the SSH sessions start a ticker, whose
# timeouts would run the timer too.
objlater() {
	n0=$(wc -l < "$work/wrangler.log")
	a=$(wsay "set 30000")
	sleep 33
	st=$(wsay state)
	al=$(tail -n +$((n0 + 1)) "$work/wrangler.log" | grep -c 'marmot: an alarm calls Go')
	if [ "$a" = set ] && [ "$st" = "on time" ] && [ "$al" -gt 0 ]; then
		echo "ok   a timer due 30 s after the last object event runs on time, from the alarm"
	else
		echo "FAIL a timer due 30 s after the last object event runs on time: set: $a, state: $st, alarms that called Go: $al"
		fail=1
	fi
}
vars=${SSH_VARS:-}
[ -n "$vars" ] || vars='{}'
for mode in object plain; do
	if [ $mode = object ]; then
		cat > "$work/w/wrangler.jsonc" << EOF
{
  "name": "ssh",
  "main": "dist/worker.mjs",
  "compatibility_date": "2026-11-01",
  "durable_objects": { "bindings": [{ "name": "MARMOT_OBJECT", "class_name": "MarmotObject" }] },
  "vars": { "MARMOT_TEST_ALARMS": "1" },
  "migrations": [{ "tag": "v1", "new_sqlite_classes": ["MarmotObject"] }]
}
EOF
	else
		printf '{ "name": "ssh", "main": "dist/worker.mjs", "compatibility_date": "2026-11-01", "compatibility_flags": ["enable_request_signal"], "kv_namespaces": [{ "binding": "KV", "id": "local" }], "vars": %s }\n' "$vars" > "$work/w/wrangler.jsonc"
	fi
	if ! serve; then
		fail=1
		stop
		continue
	fi
	[ $mode = object ] && objlater
	sshrun "$mode, mlkem768x25519, whole messages" 0 mlkem768x25519-sha256
	sshrun "$mode, curve25519, 1-byte messages" 1 curve25519-sha256
	sshrun "$mode, mlkem768x25519, 7-byte messages" 7 mlkem768x25519-sha256
	if [ $mode = plain ]; then
		release now
		release later
		release kv
		later
		later2
		burst
		uploads
		crons
	fi
	stop
	# A JavaScript error in a timer callback does not fail a request: look
	# for it in the wrangler log.
	if grep -q 'Uncaught TypeError' "$work/wrangler.log"; then
		echo "FAIL no uncaught TypeError in the wrangler log ($mode)"
		grep -A3 'Uncaught TypeError' "$work/wrangler.log" | head -12
		fail=1
	else
		echo "ok   no uncaught TypeError in the wrangler log ($mode)"
	fi
	if [ $fail = 1 ]; then
		echo "-- wrangler log ($mode)"
		tail -30 "$work/wrangler.log"
	fi
done
# A client that hangs up ends its handler's context only on workers.dev:
# wrangler dev and a local workerd do not pass the disconnect on. edge.sh
# checks it there.
exit $fail
