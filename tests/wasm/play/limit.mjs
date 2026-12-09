// limit.mjs: runs a command for at most MS milliseconds and writes how it
// ended to STATUS: "exit N", "signal NAME", or "cut" when the time ran
// out (the command is then killed). The command's stdout and stderr are
// this process's.
//
//   node tests/wasm/play/limit.mjs MS STATUS CMD [ARGS...]
import { spawn } from "node:child_process";
import { writeFileSync } from "node:fs";

const [ms, status, cmd, ...args] = process.argv.slice(2);
if (!cmd) {
  process.stderr.write("usage: node limit.mjs MS STATUS CMD [ARGS...]\n");
  process.exit(2);
}
let cut = false;
const child = spawn(cmd, args, { stdio: ["ignore", "inherit", "inherit"] });
const timer = setTimeout(() => {
  cut = true;
  child.kill("SIGKILL");
}, Number(ms));
child.on("exit", (code, sig) => {
  clearTimeout(timer);
  writeFileSync(status, (cut ? "cut" : sig ? "signal " + sig : "exit " + code) + "\n");
});
