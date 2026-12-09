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

WebAssembly.instantiate(fs.readFileSync(process.argv[2]), go.importObject)
	.then((result) => go.run(result.instance))
	.catch((err) => {
		console.error(err);
		process.exit(1);
	});
