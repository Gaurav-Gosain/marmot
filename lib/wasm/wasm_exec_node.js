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
go.env = Object.assign({ TMPDIR: require("os").tmpdir() }, process.env);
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
		return go.run(instance);
	})
	.catch((err) => {
		console.error(err);
		process.exit(1);
	});
