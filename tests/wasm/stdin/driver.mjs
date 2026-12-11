// driver.mjs: runs host.mjs PROG.wasm with late standard input. It writes
// each line only after the program printed "waiting" (five timer ticks while
// its read had no data), then closes the input after the last "waiting".
// A program whose read blocks it never ticks: after STDIN_LIMIT seconds
// (default 60) with no output the driver stops it, exits 1, and the output so far does not
// match late.golden.
//
//   node tests/wasm/stdin/driver.mjs PROG.wasm
import { spawn } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const host = join(dirname(fileURLToPath(import.meta.url)), "host.mjs");
const child = spawn(process.execPath, ["--no-warnings", host, process.argv[2]], {
  stdio: ["pipe", "pipe", "inherit"],
});
child.stdout.setEncoding("utf8");
const lines = ["one", "two"];
let buf = "";
child.stdout.on("data", (d) => {
  clearTimeout(limit);  // the limit is on time without output, not on the run
  limit = setTimeout(stop, secs * 1000);
  process.stdout.write(d);
  buf += d;
  let i;
  while ((i = buf.indexOf("\n")) >= 0) {
    const l = buf.slice(0, i);
    buf = buf.slice(i + 1);
    if (l !== "waiting") continue;
    if (lines.length) child.stdin.write(lines.shift() + "\n");
    else child.stdin.end();
  }
});
const secs = Number(process.env.STDIN_LIMIT) || 60;
let stopped = false;
const stop = () => {
  stopped = true;
  process.stdout.write(`driver: no progress in ${secs} s\n`);
  child.kill("SIGKILL");
};
let limit = setTimeout(stop, secs * 1000);
child.on("exit", (code) => {
  clearTimeout(limit);
  process.exitCode = stopped ? 1 : (code ?? 1);
});
