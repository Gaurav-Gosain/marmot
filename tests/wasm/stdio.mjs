// stdio.mjs: the standard output and error of a wasip1 program under
// Node's WASI, written whole when the pipe behind them is full.
//
// Node leaves fd 1 and 2 non-blocking when they are pipes, so a write to a
// full pipe fails with EAGAIN. Node's WASI hands that error to the program,
// and a Go program (gc's or marmot's) then stops with "write /dev/stdout:
// try again" and loses the rest of its output (tests/wasm/pipe). Every Node
// host of a wasip1 program takes its imports from here.
import { writeSync } from "node:fs";

const EAGAIN = 6; // the WASI errno
const nap = new Int32Array(new SharedArrayBuffer(4));

// pause waits about ms milliseconds without spinning.
export const pause = (ms) => Atomics.wait(nap, 0, 0, ms);

// drainWrites returns the wasi_snapshot_preview1 imports imp with an
// fd_write that waits while fd 1 or 2 is full instead of returning EAGAIN.
// A short write stays short: the program writes the rest.
export function drainWrites(imp) {
  const write = imp.fd_write;
  return {
    ...imp,
    fd_write: (fd, iovs, n, nw) => {
      for (let ms = 1; ; ms = Math.min(2 * ms, 50)) {
        const e = write(fd, iovs, n, nw);
        if (e !== EAGAIN || (fd !== 1 && fd !== 2)) return e;
        pause(ms);
      }
    },
  };
}

// wasiImports is wasi.getImportObject() with drainWrites.
export function wasiImports(wasi) {
  const o = wasi.getImportObject();
  return { ...o, wasi_snapshot_preview1: drainWrites(o.wasi_snapshot_preview1) };
}

// writeAll writes data (a string or bytes) to fd whole, waiting while the
// pipe is full.
export function writeAll(fd, data) {
  const b = typeof data === "string" ? Buffer.from(data) : data;
  for (let off = 0; off < b.length; ) {
    try {
      off += writeSync(fd, b, off);
    } catch (e) {
      if (e.code !== "EAGAIN") throw e;
      pause(1);
    }
  }
}
