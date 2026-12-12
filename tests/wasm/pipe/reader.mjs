// reader.mjs: reads standard input slowly (it sleeps between reads, so the
// pipe fills and the writer must wait) and checks that it is exactly the
// stream of main.go. It prints "ok BYTES" or the first difference, and
// exits 1 on a difference.
import { readSync } from "node:fs";
import { pause } from "../stdio.mjs";

// want is main.go's stream.
const want = (() => {
  const total = 16 << 20;
  const runes = ["é", "€", "😀", "\n"].map((s) => Buffer.from(s));
  const b = Buffer.alloc(total + 4);
  let n = 0, x = 1;
  while (n < total) {
    x = (Math.imul(x, 1664525) + 1013904223) >>> 0;
    const k = x >>> 27;
    if (k < 26) b[n++] = 97 + k;
    else n += runes[(k - 26) % 4].copy(b, n);
  }
  return b.subarray(0, n);
})();

const buf = Buffer.alloc(1 << 16);
let got = 0, reads = 0;
pause(300); // the writer fills the pipe first
for (;;) {
  let n;
  try {
    n = readSync(0, buf, 0, buf.length, null);
  } catch (e) {
    if (e.code === "EAGAIN") { pause(1); continue; }
    throw e;
  }
  if (n === 0) break;
  for (let i = 0; i < n; i++) {
    if (got + i >= want.length || buf[i] !== want[got + i]) {
      console.log(`FAIL: byte ${got + i} differs (stream of ${want.length} bytes)`);
      process.exit(1);
    }
  }
  got += n;
  if (++reads % 16 === 0) pause(20);
}
if (got !== want.length) {
  console.log(`FAIL: ${got} bytes, want ${want.length}`);
  process.exit(1);
}
console.log(`ok ${got}`);
