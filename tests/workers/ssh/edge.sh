#!/bin/sh
# edge.sh: deploy the server in this directory to workers.dev under a
# temporary name and check two things in wrangler tail: a client hangs up on
# GET /hang after 2 s and the Go handler sees its context end, and a
# time.AfterFunc after the response of GET /later runs on time with no
# later request, a 20 MB upload streams into Go, and a cron trigger of
# every minute runs the handler of workers.OnSchedule. wrangler dev and a
# local workerd do not pass a client's disconnect on, so the first check
# needs the edge. It
# needs a wrangler login, sends at most 65 requests and deletes the Worker
# at the end.
#
#   sh tests/workers/ssh/edge.sh DIST
#
# DIST holds app.wasm and worker.mjs of this directory, built with marmot
# build -target workers -release. WRANGLER names wrangler (default wrangler
# on PATH).
set -u
dist=$1
WRANGLER=${WRANGLER:-wrangler}
work=$(mktemp -d)
name=marmot-hangup-$(date +%s)-$$
tp=
cp "$dist/app.wasm" "$dist/worker.mjs" "$work/" || exit 1
printf '{ "name": "%s", "main": "worker.mjs", "compatibility_date": "2025-09-01", "compatibility_flags": ["enable_request_signal"], "triggers": { "crons": ["* * * * *"] }, "vars": { "CRON_KV": "off" } }\n' "$name" > "$work/wrangler.jsonc"
cleanup() {
	[ -n "$tp" ] && kill "$tp" 2> /dev/null
	(cd "$work" && "$WRANGLER" delete --name "$name" --force > /dev/null 2>&1)
	rm -rf "$work"
}
trap cleanup EXIT
url=$(cd "$work" && "$WRANGLER" deploy 2>&1 | grep -o 'https://[^ ]*workers\.dev' | head -1)
if [ -z "$url" ]; then
	echo "FAIL edge: wrangler deploy gave no workers.dev URL"
	exit 1
fi
up=0
for i in $(seq 1 30); do
	[ "$(curl -s -o /dev/null -w '%{http_code}' "$url/state?k=x")" = 200 ] && up=1 && break
	sleep 2
done
if [ $up = 0 ]; then
	echo "FAIL edge: $url does not answer"
	exit 1
fi
(cd "$work" && exec "$WRANGLER" tail "$name" --format json > "$work/tail.json" 2>&1) &
tp=$!
# Wait until tail shows a request: before that, tail drops events.
seen=0
for i in $(seq 1 30); do
	curl -s -o /dev/null "$url/state?k=ping$i"
	sleep 2
	grep -q 'k=ping' "$work/tail.json" && seen=1 && break
done
if [ $seen = 0 ]; then
	echo "FAIL edge: wrangler tail shows no request"
	exit 1
fi
st=0
# The handler's lines come with the end of its request: at once when its
# context ends, after 20 s when it does not.
curl -s --max-time 2 "$url/hang?k=h" > /dev/null
for i in $(seq 1 30); do
	grep -q 'state h: [ct]' "$work/tail.json" && break
	sleep 1
done
if grep -q 'state h: cancelled' "$work/tail.json"; then
	echo "ok   edge: client hangs up: the handler's context ends"
else
	echo "FAIL edge: client hangs up: the handler's context ends: $(grep -o 'state h: [a-z ]*' "$work/tail.json" | tr '\n' ' ')"
	st=1
fi
# GET /later sets a time.AfterFunc of 1 s after its response. No request
# follows: the timer must run on its own, in the request's context.
curl -s --max-time 10 -o /dev/null "$url/later?k=l"
for i in $(seq 1 15); do
	grep -q 'state l: [ol]' "$work/tail.json" && break
	sleep 1
done
if grep -q 'state l: on time' "$work/tail.json"; then
	echo "ok   edge: a timer after the response runs on time"
else
	echo "FAIL edge: a timer after the response runs on time: $(grep -o 'state l: [a-z0-9. ]*' "$work/tail.json" | tr '\n' ' ')"
	st=1
fi
# A 20 MB upload streams into Go: the right length and hash, with Go's
# memory under 16 MiB.
head -c 20971520 /dev/urandom > "$work/up"
want=$(sha256sum "$work/up" | cut -c1-64)
out=$(curl -s --max-time 300 -H 'Content-Type: application/octet-stream' --data-binary @"$work/up" "$url/sum?k=u")
set -- $out
if [ "${2:-}" = 20971520 ] && [ "${4:-}" = "$want" ] && [ "${8:-0}" -lt 16777216 ]; then
	echo "ok   edge: a 20 MB upload streams: Go's Sys $(( ${8} / 1048576 )) MiB"
else
	echo "FAIL edge: a 20 MB upload streams: got: $(echo "$out" | head -c 300)"
	st=1
fi
# The cron trigger runs once a minute. Its log lines show in tail like a
# request's.
for i in $(seq 1 150); do
	grep -q 'state cron: ran' "$work/tail.json" && break
	sleep 1
done
if grep -q 'state cron: ran \* \* \* \* \*' "$work/tail.json"; then
	echo "ok   edge: a cron trigger runs its handler"
else
	echo "FAIL edge: a cron trigger runs its handler: $(grep -o 'state cron: [^"]*' "$work/tail.json" | head -3 | tr '\n' ' ')"
	st=1
fi
exit $st
