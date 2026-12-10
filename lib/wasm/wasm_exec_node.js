// wasm_exec_node.js runs a js/wasm program that marmot built under Node.js,
// as Go's lib/wasm/wasm_exec_node.js runs gc's:
//
//   node wasm_exec_node.js PROGRAM.wasm [ARGS...]
//
// marmot test and marmot run use it for -target js/wasm (and GOOS=js
// GOARCH=wasm). The program's output goes to the process's stdout and stderr
// through Node's fs. Its arguments are PROGRAM.wasm and ARGS, its environment
// is the process's, and its exit code is the process's.
"use strict";

if (process.argv.length < 3) {
	console.error("usage: node wasm_exec_node.js PROGRAM.wasm [ARGS...]");
	process.exit(2);
}

globalThis.require = require;
globalThis.fs = require("fs");
globalThis.path = require("path");
const fs = globalThis.fs;

require("./wasm_exec");

const go = new Go();
go.argv = process.argv.slice(2);
go.env = Object.assign({ TMPDIR: require("os").tmpdir() }, process.env, { PWD: process.cwd() });

// Files. The js target keeps the wasip1 system layer of std, so package os
// reaches files through WASI imports, and wasm_exec.js answers those with
// ENOSYS, as gc's wasm_exec.js does in a browser, which has no real fs. Under
// Node, gc's js/wasm reaches the file system through require("fs"). Here
// Node's own WASI serves the file and path calls, with / preopened and PWD
// set to the working directory, as go_wasip1_wasm_exec runs a wasip1 program
// under wasmtime (--dir=/::/). Standard input, output and error (fds 0 to 2),
// the clocks, poll_oneoff, random numbers, the arguments, the environment and
// exit stay with wasm_exec.js.
process.removeAllListeners("warning"); // Node's WASI is experimental; stderr is the program's
const { WASI } = require("node:wasi");
const wasi = new WASI({ version: "preview1", preopens: { "/": "/" }, returnOnExit: true });
{
	const own = go.importObject.wasi_snapshot_preview1;
	const files = {};
	for (const [name, f] of Object.entries(wasi.wasiImport)) {
		if (name.startsWith("fd_") || name.startsWith("path_")) {
			files[name] = (fd, ...rest) => (fd > 2 ? f(fd, ...rest) : own[name](fd, ...rest));
		}
	}
	go.importObject.wasi_snapshot_preview1 = new Proxy(own, { get: (t, k) => files[k] || t[k] });
}
go.exit = (code) => {
	process.exitCode = code;
};

// Node exits when nothing is left to run. A program that has not exited by
// then waits for nothing: as gc reports it, that is a deadlock.
process.on("exit", (code) => {
	if (!go.exited && code === 0) {
		console.error("fatal error: all goroutines are asleep - deadlock!");
		process.exitCode = 2;
	}
});

// marmot test links its js/wasm test binaries with two imports from module
// marmot, for runtime.Callers (package testing needs it) and tracebacks:
//
//   callers(buf, max) -> n: the module byte offsets of the wasm frames on
//     the stack, innermost first, as u32 values at buf. V8 reports them in
//     Error().stack as "wasm-function[N]:0xOFFSET".
//   pcln(ptr, cap) -> len: the length of the module's ".marmot_pcln" custom
//     section, copied to ptr only when cap >= len.
const bytes = fs.readFileSync(process.argv[2]);
const mod = new WebAssembly.Module(bytes);
let inst;
if (WebAssembly.Module.imports(mod).some((i) => i.module === "marmot")) {
	Error.stackTraceLimit = 256;
	go.importObject.marmot = {
		callers(buf, max) {
			const out = [];
			for (const line of new Error().stack.split("\n")) {
				const m = line.match(/wasm-function\[\d+\]:0x([0-9a-f]+)/);
				if (m) out.push(parseInt(m[1], 16));
			}
			const n = Math.min(max, out.length);
			new Uint32Array(inst.exports.memory.buffer, buf, n).set(out.slice(0, n));
			return n;
		},
		pcln(ptr, cap) {
			const s = WebAssembly.Module.customSections(mod, ".marmot_pcln");
			if (!s.length) return 0;
			const b = new Uint8Array(s[0]);
			if (cap >= b.length) new Uint8Array(inst.exports.memory.buffer, ptr, b.length).set(b);
			return b.length;
		},
	};
}

WebAssembly.instantiate(mod, go.importObject)
	.then((instance) => {
		inst = instance;
		// Node's WASI gets the memory only: wasm_exec.js runs _initialize.
		wasi.finalizeBindings(instance, { memory: instance.exports.memory });
		return go.run(instance);
	})
	.catch((err) => {
		console.error(err);
		process.exit(1);
	});
