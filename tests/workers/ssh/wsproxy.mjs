// ssh ProxyCommand: node wsproxy.mjs URL. Copies stdin to WebSocket binary
// messages and messages to stdout. WS_SPLIT=N sends at most N bytes per
// message, to test a server that gets odd message sizes.
const split = Number(process.env.WS_SPLIT || 0);
const ws = new WebSocket(process.argv[2]);
ws.binaryType = "arraybuffer";
const pending = [];
const send = (d) => {
  if (split > 0) for (let i = 0; i < d.length; i += split) ws.send(d.subarray(i, i + split));
  else ws.send(d);
};
process.stdin.on("data", (d) => (ws.readyState === 1 ? send(d) : pending.push(d)));
process.stdin.on("end", () => ws.readyState === 1 && ws.close());
ws.onopen = () => pending.splice(0).forEach(send);
ws.onmessage = (e) => process.stdout.write(Buffer.from(e.data));
ws.onclose = () => process.exit(0);
ws.onerror = (e) => {
  process.stderr.write("wsproxy: " + (e.message || "error") + "\n");
  process.exit(1);
};
