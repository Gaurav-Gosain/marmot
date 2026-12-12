// Tests of output.mjs (node --test), run by tests/wasm/workers/run.sh.
import { test } from "node:test";
import assert from "node:assert/strict";
import { outputLines } from "./output.mjs";

const enc = new TextEncoder();

function collect() {
  const got = [];
  return { got, write: outputLines((fd, line) => got.push([fd, line])) };
}

test("a rune written one byte at a time decodes whole", () => {
  const { got, write } = collect();
  for (const b of enc.encode("héllo €😀\n")) write(1, Uint8Array.of(b));
  assert.deepEqual(got, [[1, "héllo €😀"]]);
});

test("fds 1 and 2 keep their own partial rune and line", () => {
  const { got, write } = collect();
  const a = enc.encode("ö😀 out\n"), b = enc.encode("€é err\n");
  // Interleave the two streams byte by byte, so a rune of fd 1 is cut by
  // a byte of fd 2 and the other way round.
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    if (i < a.length) write(1, a.subarray(i, i + 1));
    if (i < b.length) write(2, b.subarray(i, i + 1));
  }
  assert.deepEqual(got.filter(([fd]) => fd === 1), [[1, "ö😀 out"]]);
  assert.deepEqual(got.filter(([fd]) => fd === 2), [[2, "€é err"]]);
});

test("a line waits for its newline, and one write can end several lines", () => {
  const { got, write } = collect();
  write(1, enc.encode("a"));
  write(1, new Uint8Array(0));
  assert.deepEqual(got, []);
  write(1, enc.encode("b\nc\n\nd"));
  assert.deepEqual(got, [[1, "ab"], [1, "c"], [1, ""]]);
  write(1, enc.encode("\n"));
  assert.deepEqual(got, [[1, "ab"], [1, "c"], [1, ""], [1, "d"]]);
});

test("every split of a 4-byte rune decodes whole", () => {
  const s = enc.encode("x😀y\n");
  for (let i = 1; i < s.length; i++) {
    for (let j = i; j < s.length; j++) {
      const { got, write } = collect();
      write(2, s.subarray(0, i));
      write(2, s.subarray(i, j));
      write(2, s.subarray(j));
      assert.deepEqual(got, [[2, "x😀y"]], "cuts at " + i + " and " + j);
    }
  }
});
