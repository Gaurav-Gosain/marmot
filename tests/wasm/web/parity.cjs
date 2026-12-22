// parity.cjs: checks the output of a corpus of package gpu (tests/mgo/run/
// parity or exact) in the browser against its out.golden, which the CPU
// device gives. Prints the lines that differ and the adapter.
//
//   node tests/wasm/web/parity.cjs RUN.out out.golden
//
// RUN.out is the output of harness.mjs run. Exit 0: the output equals
// out.golden and the program exited with 0.
const fs = require("fs");
const [outFile, goldenFile] = process.argv.slice(2);
const text = fs.readFileSync(outFile, "utf8");
const r = JSON.parse(text.slice(text.indexOf("{")));
// Lines the program wrote to stderr ("stderr: " first) are not in
// out.golden: they are printed after the check.
const all = r.lines || [];
const got = all.filter((l) => !l.startsWith("stderr: "));
const want = fs.readFileSync(goldenFile, "utf8").trimEnd().split("\n");
let bad = 0;
for (let i = 0; i < Math.max(got.length, want.length); i++) {
  if (got[i] === want[i]) continue;
  if (bad++ < 5) console.log("line " + (i + 1) + ": got " + String(got[i]).slice(0, 200) + "\n  want " + String(want[i]).slice(0, 200));
}
if (r.code !== 0) {
  console.log("exit code " + r.code + (r.error ? ": " + r.error : ""));
  bad++;
}
for (const l of all) if (l.startsWith("stderr: ")) console.log(l);
console.log("adapter " + r.adapter);
process.exit(bad ? 1 : 0);
