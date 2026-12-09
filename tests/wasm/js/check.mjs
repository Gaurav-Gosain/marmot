// check.mjs OUT.json WANT.txt: compares what harness.mjs saw with WANT.txt.
// The text that the page saw is the console text of each entry, without its
// type (gc logs standard error with console.log), split into lines (one
// write can carry several lines, and gc's fake fs logs up to the last
// newline of each write), then "exit N" (or the
// page's error), then one "exception: ..." line per uncaught exception.
// In WANT.txt a line "..." matches any number of lines (also none), and every
// other line must match a whole line exactly. On a difference it prints both
// texts. Exit status 0 on a match.
import { readFileSync } from "node:fs";

const [outFile, wantFile] = process.argv.slice(2);
const out = JSON.parse(readFileSync(outFile, "utf8"));
const got = out.console.flatMap((l) => l.replace(/^[a-z]+: /, "").split("\n"));
const r = out.result || {};
if (r.error) got.push("error: " + r.error.split("\n")[0]);
else if (out.ready) got.push("exit " + r.code);
else got.push("not ready: " + (out.error || ""));
for (const e of out.exceptions) got.push("exception: " + String(e).split("\n")[0]);
const want = readFileSync(wantFile, "utf8").replace(/\n$/, "").split("\n");

// match reports whether want[i:] matches got[j:].
const memo = new Map();
function match(i, j) {
  const k = i * 100003 + j;
  if (memo.has(k)) return memo.get(k);
  let m;
  if (i === want.length) m = j === got.length;
  else if (want[i] === "...") m = match(i + 1, j) || (j < got.length && match(i, j + 1));
  else m = j < got.length && want[i] === got[j] && match(i + 1, j + 1);
  memo.set(k, m);
  return m;
}
const ok = match(0, 0);
if (!ok) {
  // The first want line that has no match in order, for the report.
  let j = 0, at = -1;
  for (let i = 0; i < want.length; i++) {
    if (want[i] === "...") continue;
    const k = got.indexOf(want[i], j);
    if (k < 0) {
      at = i;
      break;
    }
    j = k + 1;
  }
  console.log("--- got");
  console.log(got.join("\n"));
  console.log("--- want");
  console.log(want.join("\n"));
  if (at >= 0) console.log("--- first want line not found in order: " + JSON.stringify(want[at]));
}
process.exit(ok ? 0 : 1);
