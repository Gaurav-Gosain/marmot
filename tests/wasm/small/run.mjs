// run.mjs FILE: run a wasip1 command module under Node's WASI, with
// MARMOT_OUTPUT from this process's environment.
import { readFile } from "node:fs/promises";
import { WASI } from "node:wasi";
import { wasiImports } from "../stdio.mjs";

process.removeAllListeners("warning");
const env = process.env.MARMOT_OUTPUT ? { MARMOT_OUTPUT: process.env.MARMOT_OUTPUT } : {};
const wasi = new WASI({ version: "preview1", args: ["prog"], env, returnOnExit: true });
const mod = await WebAssembly.compile(await readFile(process.argv[2]));
const inst = await WebAssembly.instantiate(mod, wasiImports(wasi));
process.exitCode = wasi.start(inst);
