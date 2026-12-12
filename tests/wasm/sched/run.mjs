// run.mjs FILE: run a wasip1 command module under Node's WASI.
import { readFile } from "node:fs/promises";
import { WASI } from "node:wasi";
import { wasiImports } from "../stdio.mjs";

const wasi = new WASI({ version: "preview1", args: ["prog"], env: {}, returnOnExit: true });
const mod = await WebAssembly.compile(await readFile(process.argv[2]));
const inst = await WebAssembly.instantiate(mod, wasiImports(wasi));
process.exitCode = wasi.start(inst);
