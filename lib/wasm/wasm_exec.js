// wasm_exec.js for marmot's js/wasm target: the same surface as Go's
// $GOROOT/lib/wasm/wasm_exec.js, over marmot's host model. A page uses it as
// it uses Go's:
//
//   <script src="wasm_exec.js"></script>
//   const go = new Go();
//   const { instance } = await WebAssembly.instantiateStreaming(fetch("main.wasm"), go.importObject);
//   await go.run(instance);
//
// The Go object keeps gc's fields: argv, env, exit, exited, importObject,
// run, _pendingEvent, _makeFuncWrapper, _resume and _scheduledTimeouts.
//
// How it differs inside. A marmot js/wasm program is a wasip1 reactor:
// _initialize runs the package initializers, and marmot_js_start runs main in
// a goroutine. Every export that runs Go returns when no goroutine can run,
// with the nanoseconds to Go's next timer (-1: none). This file keeps one
// setTimeout for that timer in _scheduledTimeouts and calls marmot_js_tick
// when it fires. Go never blocks the event loop.
//
// Three import modules: wasi_snapshot_preview1 (the program's system layer:
// output, clocks, arguments, environment, random bytes, exit),
// marmot_host (results of host calls, internal/hostcall) and marmot_js
// (syscall/js). Each marmot_js import takes one i32, the address p of a
// frame laid out as gc's wasm ABI0 frame at sp = p - 8, so the bodies are
// gc's. Where gc refreshes sp after a call that can run Go, this file
// refreshes its view of the memory instead: marmot's stacks never move, but
// the memory can grow.
"use strict";

(() => {
	const enosys = () => {
		const err = new Error("not implemented");
		err.code = "ENOSYS";
		return err;
	};

	// The fake fs, process and path of gc's wasm_exec.js. Output goes through
	// fs.writeSync, so a page that sets globalThis.fs (or replaces writeSync)
	// sees the program's output as it does under gc.
	if (!globalThis.fs) {
		let outputBuf = "";
		const outputDecoder = new TextDecoder("utf-8"); // stream: a rune can span two writes
		globalThis.fs = {
			constants: { O_WRONLY: -1, O_RDWR: -1, O_CREAT: -1, O_TRUNC: -1, O_APPEND: -1, O_EXCL: -1, O_DIRECTORY: -1 }, // unused
			writeSync(fd, buf) {
				outputBuf += outputDecoder.decode(buf, { stream: true });
				const nl = outputBuf.lastIndexOf("\n");
				if (nl != -1) {
					console.log(outputBuf.substring(0, nl));
					outputBuf = outputBuf.substring(nl + 1);
				}
				return buf.length;
			},
			write(fd, buf, offset, length, position, callback) {
				if (offset !== 0 || length !== buf.length || position !== null) {
					callback(enosys());
					return;
				}
				const n = this.writeSync(fd, buf);
				callback(null, n);
			},
			chmod(path, mode, callback) { callback(enosys()); },
			chown(path, uid, gid, callback) { callback(enosys()); },
			close(fd, callback) { callback(enosys()); },
			fchmod(fd, mode, callback) { callback(enosys()); },
			fchown(fd, uid, gid, callback) { callback(enosys()); },
			fstat(fd, callback) { callback(enosys()); },
			fsync(fd, callback) { callback(null); },
			ftruncate(fd, length, callback) { callback(enosys()); },
			lchown(path, uid, gid, callback) { callback(enosys()); },
			link(path, link, callback) { callback(enosys()); },
			lstat(path, callback) { callback(enosys()); },
			mkdir(path, perm, callback) { callback(enosys()); },
			open(path, flags, mode, callback) { callback(enosys()); },
			read(fd, buffer, offset, length, position, callback) { callback(enosys()); },
			readdir(path, callback) { callback(enosys()); },
			readlink(path, callback) { callback(enosys()); },
			rename(from, to, callback) { callback(enosys()); },
			rmdir(path, callback) { callback(enosys()); },
			stat(path, callback) { callback(enosys()); },
			symlink(path, link, callback) { callback(enosys()); },
			truncate(path, length, callback) { callback(enosys()); },
			unlink(path, callback) { callback(enosys()); },
			utimes(path, atime, mtime, callback) { callback(enosys()); },
		};
	}

	if (!globalThis.process) {
		globalThis.process = {
			getuid() { return -1; },
			getgid() { return -1; },
			geteuid() { return -1; },
			getegid() { return -1; },
			getgroups() { throw enosys(); },
			pid: -1,
			ppid: -1,
			umask() { throw enosys(); },
			cwd() { throw enosys(); },
			chdir() { throw enosys(); },
		}
	}

	if (!globalThis.path) {
		globalThis.path = {
			resolve(...pathSegments) {
				return pathSegments.join("/");
			}
		}
	}

	if (!globalThis.crypto) {
		throw new Error("globalThis.crypto is not available, polyfill required (crypto.getRandomValues only)");
	}

	if (!globalThis.performance) {
		throw new Error("globalThis.performance is not available, polyfill required (performance.now only)");
	}

	if (!globalThis.TextEncoder) {
		throw new Error("globalThis.TextEncoder is not available, polyfill required");
	}

	if (!globalThis.TextDecoder) {
		throw new Error("globalThis.TextDecoder is not available, polyfill required");
	}

	const encoder = new TextEncoder("utf-8");
	const decoder = new TextDecoder("utf-8");

	// writeAll writes b to fd whole. Under Node, fs.writeSync to a full pipe
	// writes part of b or fails with EAGAIN (Node leaves stdout pipes
	// non-blocking): wait for the reader and write the rest. A writeSync
	// that returns no count (a page's own) counts as a whole write.
	const writeAll = (fd, b) => {
		for (let o = 0; o < b.length; ) {
			let n;
			try {
				n = globalThis.fs.writeSync(fd, o === 0 ? b : b.subarray(o));
			} catch (e) {
				if (e.code !== "EAGAIN") throw e;
				Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1);
				continue;
			}
			o += typeof n === "number" ? n : b.length - o;
		}
	};

	// Exit is what proc_exit throws: it unwinds Go's stack back to the export
	// that the host called.
	class Exit extends Error {
		constructor(code) {
			super("exit " + code);
			this.code = code;
		}
	}

	// WASI errno values.
	const ESUCCESS = 0, EBADF = 8, ENOSYS = 52;

	globalThis.Go = class {
		constructor() {
			this.argv = ["js"];
			this.env = {};
			this.exit = (code) => {
				if (code !== 0) {
					console.warn("exit code:", code);
				}
			};
			this._exitPromise = new Promise((resolve) => {
				this._resolveExitPromise = resolve;
			});
			this._pendingEvent = null;
			this._scheduledTimeouts = new Map();
			this._nextCallbackTimeoutID = 1;
			this._timerAt = Infinity; // when the timer in _scheduledTimeouts fires
			this._depth = 0; // marmot_js imports in flight (section 4 of the contract)
			this._results = new Map(); // host call results (internal/hostcall)

			// The memory view: taken again whenever the memory may have grown.
			const refresh = () => {
				const b = this._inst.exports.memory.buffer;
				if (!this.mem || this.mem.buffer !== b) {
					this.mem = new DataView(b);
				}
			};
			const u8 = (p, n) => new Uint8Array(this._inst.exports.memory.buffer, p, n);

			const setInt64 = (addr, v) => {
				this.mem.setUint32(addr + 0, v, true);
				this.mem.setUint32(addr + 4, Math.floor(v / 4294967296), true);
			}

			const getInt64 = (addr) => {
				const low = this.mem.getUint32(addr + 0, true);
				const high = this.mem.getInt32(addr + 4, true);
				return low + high * 4294967296;
			}

			const loadValue = (addr) => {
				const f = this.mem.getFloat64(addr, true);
				if (f === 0) {
					return undefined;
				}
				if (!isNaN(f)) {
					return f;
				}

				const id = this.mem.getUint32(addr, true);
				return this._values[id];
			}

			const storeValue = (addr, v) => {
				const nanHead = 0x7FF80000;

				if (typeof v === "number" && v !== 0) {
					if (isNaN(v)) {
						this.mem.setUint32(addr + 4, nanHead, true);
						this.mem.setUint32(addr, 0, true);
						return;
					}
					this.mem.setFloat64(addr, v, true);
					return;
				}

				if (v === undefined) {
					this.mem.setFloat64(addr, 0, true);
					return;
				}

				let id = this._ids.get(v);
				if (id === undefined) {
					id = this._idPool.pop();
					if (id === undefined) {
						id = this._values.length;
					}
					this._values[id] = v;
					this._goRefCounts[id] = 0;
					this._ids.set(v, id);
				}
				this._goRefCounts[id]++;
				let typeFlag = 0;
				switch (typeof v) {
					case "object":
						if (v !== null) {
							typeFlag = 1;
						}
						break;
					case "string":
						typeFlag = 2;
						break;
					case "symbol":
						typeFlag = 3;
						break;
					case "function":
						typeFlag = 4;
						break;
				}
				this.mem.setUint32(addr + 4, nanHead | typeFlag, true);
				this.mem.setUint32(addr, id, true);
			}

			const loadSlice = (addr) => {
				const array = getInt64(addr + 0);
				const len = getInt64(addr + 8);
				return u8(array, len);
			}

			const loadSliceOfValues = (addr) => {
				const array = getInt64(addr + 0);
				const len = getInt64(addr + 8);
				const a = new Array(len);
				for (let i = 0; i < len; i++) {
					a[i] = loadValue(array + i * 8);
				}
				return a;
			}

			const loadString = (addr) => {
				const saddr = getInt64(addr + 0);
				const len = getInt64(addr + 8);
				return decoder.decode(u8(saddr, len));
			}

			// js wraps the body of a marmot_js import: sp = p - 8, a fresh
			// memory view, and the depth count of nested calls.
			const js = (body) => (p) => {
				this._depth++;
				try {
					refresh();
					body((p >>> 0) - 8);
				} finally {
					this._depth--;
				}
			};

			// ---- WASI preview 1, as far as Go's wasip1 system layer needs it ----

			const strings = (list) => list.map((s) => encoder.encode(s + "\0"));
			const args = () => strings(this.argv.map(String));
			const environ = () => strings(Object.keys(this.env).sort().map((k) => k + "=" + this.env[k]));
			const sizes = (list, pn, pb) => {
				refresh();
				this.mem.setUint32(pn, list.length, true);
				this.mem.setUint32(pb, list.reduce((n, b) => n + b.length, 0), true);
				return ESUCCESS;
			};
			const fill = (list, p, b) => {
				refresh();
				for (const s of list) {
					this.mem.setUint32(p, b, true);
					u8(b, s.length).set(s);
					p += 4;
					b += s.length;
				}
				return ESUCCESS;
			};
			const timeOrigin = Date.now() - performance.now();
			const wasi = {
				args_sizes_get: (pn, pb) => sizes(args(), pn, pb),
				args_get: (p, b) => fill(args(), p, b),
				environ_sizes_get: (pn, pb) => sizes(environ(), pn, pb),
				environ_get: (p, b) => fill(environ(), p, b),
				clock_res_get: (id, p) => {
					refresh();
					this.mem.setBigUint64(p, 1000n, true);
					return ESUCCESS;
				},
				clock_time_get: (id, prec, p) => {
					refresh();
					const ms = id === 0 ? timeOrigin + performance.now() : performance.now();
					this.mem.setBigUint64(p, BigInt(Math.round(ms * 1e6)), true);
					return ESUCCESS;
				},
				fd_write: (fd, iovs, n, pw) => {
					if (fd !== 1 && fd !== 2) return EBADF;
					refresh();
					let total = 0;
					const parts = [];
					for (let i = 0; i < n; i++) {
						const p = this.mem.getUint32(iovs + 8 * i, true), len = this.mem.getUint32(iovs + 8 * i + 4, true);
						parts.push(u8(p, len).slice());
						total += len;
					}
					let b = parts.length === 1 ? parts[0] : new Uint8Array(total);
					if (parts.length !== 1) {
						let o = 0;
						for (const part of parts) {
							b.set(part, o);
							o += part.length;
						}
					}
					writeAll(fd, b);
					refresh();
					this.mem.setUint32(pw, total, true);
					return ESUCCESS;
				},
				fd_read: () => EBADF,
				fd_close: () => ESUCCESS,
				fd_seek: () => ESUCCESS,
				fd_sync: () => ESUCCESS,
				// fds 0 to 2 are of unknown type (0), not character devices (2): the
				// runtime takes a character device for a terminal and colours its
				// panic reports, and the console of a page is not one.
				fd_fdstat_get: (fd, p) => {
					if (fd > 2) return EBADF;
					refresh();
					this.mem.setUint8(p, 0);
					this.mem.setUint16(p + 2, 0, true);
					this.mem.setBigUint64(p + 8, 0xffffffffffffffffn, true);
					this.mem.setBigUint64(p + 16, 0xffffffffffffffffn, true);
					return ESUCCESS;
				},
				fd_fdstat_set_flags: () => ESUCCESS,
				fd_prestat_get: () => EBADF,
				fd_prestat_dir_name: () => EBADF,
				random_get: (p, n) => {
					const b = u8(p, n);
					for (let i = 0; i < n; i += 65536) crypto.getRandomValues(b.subarray(i, Math.min(n, i + 65536)));
					return ESUCCESS;
				},
				sched_yield: () => ESUCCESS,
				proc_exit: (code) => {
					throw new Exit(code);
				},
				// A sleep outside the idle loop: every subscription is ready at once.
				poll_oneoff: (inp, outp, nsubs, pn) => {
					refresh();
					for (let i = 0; i < nsubs; i++) {
						const s = inp + 48 * i, e = outp + 32 * i;
						this.mem.setBigUint64(e, this.mem.getBigUint64(s, true), true);
						this.mem.setUint16(e + 8, 0, true);
						this.mem.setUint8(e + 10, this.mem.getUint8(s + 8));
					}
					this.mem.setUint32(pn, nsubs, true);
					return ESUCCESS;
				},
			};

			const testCallExport = (a, b) => {
				this._inst.exports.testExport0();
				return this._inst.exports.testExport(a, b);
			}

			this.importObject = {
				_gotest: {
					add: (a, b) => a + b,
					callExport: testCallExport,
				},
				wasi_snapshot_preview1: new Proxy(wasi, { get: (t, k) => t[k] || (() => ENOSYS) }),
				// The results of host calls that waited for a promise (internal/hostcall).
				marmot_host: {
					result_status: (h) => this._results.get(h).status,
					result_read: (h, p, n) => {
						const b = this._results.get(h).bytes;
						if (b.length <= n) u8(p, b.length).set(b);
						return b.length;
					},
					result_drop: (h) => this._results.delete(h),
				},
				marmot_js: {
					// func finalizeRef(v ref)
					"syscall/js.finalizeRef": js((sp) => {
						const id = this.mem.getUint32(sp + 8, true);
						this._goRefCounts[id]--;
						if (this._goRefCounts[id] === 0) {
							const v = this._values[id];
							this._values[id] = null;
							this._ids.delete(v);
							this._idPool.push(id);
						}
					}),

					// func stringVal(value string) ref
					"syscall/js.stringVal": js((sp) => {
						storeValue(sp + 24, loadString(sp + 8));
					}),

					// func valueGet(v ref, p string) ref
					"syscall/js.valueGet": js((sp) => {
						const result = Reflect.get(loadValue(sp + 8), loadString(sp + 16));
						refresh();
						storeValue(sp + 32, result);
					}),

					// func valueSet(v ref, p string, x ref)
					"syscall/js.valueSet": js((sp) => {
						Reflect.set(loadValue(sp + 8), loadString(sp + 16), loadValue(sp + 32));
					}),

					// func valueDelete(v ref, p string)
					"syscall/js.valueDelete": js((sp) => {
						Reflect.deleteProperty(loadValue(sp + 8), loadString(sp + 16));
					}),

					// func valueIndex(v ref, i int) ref
					"syscall/js.valueIndex": js((sp) => {
						const result = Reflect.get(loadValue(sp + 8), getInt64(sp + 16));
						refresh();
						storeValue(sp + 24, result);
					}),

					// valueSetIndex(v ref, i int, x ref)
					"syscall/js.valueSetIndex": js((sp) => {
						Reflect.set(loadValue(sp + 8), getInt64(sp + 16), loadValue(sp + 24));
					}),

					// func valueCall(v ref, m string, args []ref) (ref, bool)
					"syscall/js.valueCall": js((sp) => {
						try {
							const v = loadValue(sp + 8);
							const m = Reflect.get(v, loadString(sp + 16));
							const args = loadSliceOfValues(sp + 32);
							const result = Reflect.apply(m, v, args);
							refresh();
							storeValue(sp + 56, result);
							this.mem.setUint8(sp + 64, 1);
						} catch (err) {
							if (err instanceof Exit || this.exited) throw err;
							refresh();
							storeValue(sp + 56, err);
							this.mem.setUint8(sp + 64, 0);
						}
					}),

					// func valueInvoke(v ref, args []ref) (ref, bool)
					"syscall/js.valueInvoke": js((sp) => {
						try {
							const v = loadValue(sp + 8);
							const args = loadSliceOfValues(sp + 16);
							const result = Reflect.apply(v, undefined, args);
							refresh();
							storeValue(sp + 40, result);
							this.mem.setUint8(sp + 48, 1);
						} catch (err) {
							if (err instanceof Exit || this.exited) throw err;
							refresh();
							storeValue(sp + 40, err);
							this.mem.setUint8(sp + 48, 0);
						}
					}),

					// func valueNew(v ref, args []ref) (ref, bool)
					"syscall/js.valueNew": js((sp) => {
						try {
							const v = loadValue(sp + 8);
							const args = loadSliceOfValues(sp + 16);
							const result = Reflect.construct(v, args);
							refresh();
							storeValue(sp + 40, result);
							this.mem.setUint8(sp + 48, 1);
						} catch (err) {
							if (err instanceof Exit || this.exited) throw err;
							refresh();
							storeValue(sp + 40, err);
							this.mem.setUint8(sp + 48, 0);
						}
					}),

					// func valueLength(v ref) int
					"syscall/js.valueLength": js((sp) => {
						const n = parseInt(loadValue(sp + 8).length);
						refresh();
						setInt64(sp + 16, n);
					}),

					// valuePrepareString(v ref) (ref, int)
					"syscall/js.valuePrepareString": js((sp) => {
						const str = encoder.encode(String(loadValue(sp + 8)));
						refresh();
						storeValue(sp + 16, str);
						setInt64(sp + 24, str.length);
					}),

					// valueLoadString(v ref, b []byte)
					"syscall/js.valueLoadString": js((sp) => {
						const str = loadValue(sp + 8);
						loadSlice(sp + 16).set(str);
					}),

					// func valueInstanceOf(v ref, t ref) bool
					"syscall/js.valueInstanceOf": js((sp) => {
						const r = loadValue(sp + 8) instanceof loadValue(sp + 16);
						refresh();
						this.mem.setUint8(sp + 24, r ? 1 : 0);
					}),

					// func copyBytesToGo(dst []byte, src ref) (int, bool)
					"syscall/js.copyBytesToGo": js((sp) => {
						const dst = loadSlice(sp + 8);
						const src = loadValue(sp + 32);
						if (!(src instanceof Uint8Array || src instanceof Uint8ClampedArray)) {
							this.mem.setUint8(sp + 48, 0);
							return;
						}
						const toCopy = src.subarray(0, dst.length);
						dst.set(toCopy);
						setInt64(sp + 40, toCopy.length);
						this.mem.setUint8(sp + 48, 1);
					}),

					// func copyBytesToJS(dst ref, src []byte) (int, bool)
					"syscall/js.copyBytesToJS": js((sp) => {
						const dst = loadValue(sp + 8);
						const src = loadSlice(sp + 16);
						if (!(dst instanceof Uint8Array || dst instanceof Uint8ClampedArray)) {
							this.mem.setUint8(sp + 48, 0);
							return;
						}
						const toCopy = src.subarray(0, dst.length);
						dst.set(toCopy);
						setInt64(sp + 40, toCopy.length);
						this.mem.setUint8(sp + 48, 1);
					}),
				},
			};
		}

		async run(instance) {
			if (!(instance instanceof WebAssembly.Instance)) {
				throw new Error("Go.run: WebAssembly.Instance expected");
			}
			const ex = instance.exports;
			if (!ex.marmot_js_start || !ex.marmot_js_tick || !ex._initialize) {
				throw new Error("Go.run: the module has no marmot_js_start, marmot_js_tick or _initialize export. Build it with marmot for the js/wasm target, or use the wasm_exec.js of the Go toolchain that built it");
			}
			this._inst = instance;
			this.mem = new DataView(ex.memory.buffer);
			this._values = [ // JS values that Go currently has references to, indexed by reference id
				NaN,
				0,
				null,
				true,
				false,
				globalThis,
				this,
			];
			this._goRefCounts = new Array(this._values.length).fill(Infinity); // number of references that Go has to a JS value, indexed by reference id
			this._ids = new Map([ // mapping from JS values to reference ids
				[0, 1],
				[null, 2],
				[true, 3],
				[false, 4],
				[globalThis, 5],
				[this, 6],
			]);
			this._idPool = [];   // unused ids that have been garbage collected
			this.exited = false; // whether the Go program has exited

			this._enter(ex._initialize);
			if (!this.exited) {
				this._enter(ex.marmot_js_start);
			}
			await this._exitPromise;
		}

		// _enter calls export f from the event loop and handles what it
		// returns: the time to Go's next timer, or the end of the program. An
		// exception other than the program's exit ends the program with code
		// 2 and propagates to the caller.
		_enter(f, ...args) {
			let ns;
			try {
				ns = f(...args);
			} catch (e) {
				if (e instanceof Exit) {
					this._exited(e.code);
					return;
				}
				if (!this.exited) {
					this._exited(2);
				}
				throw e;
			}
			if (this.exited) {
				return;
			}
			if (ns === undefined) {
				return; // _initialize returns nothing
			}
			ns = Number(ns);
			if (!(ns >= 0)) {
				return; // -1: no timer. A timer still set fires once more and finds nothing to do.
			}
			const at = performance.now() + ns / 1e6;
			if (this._scheduledTimeouts.size > 0 && this._timerAt <= at) {
				return;
			}
			this._clearTimer();
			const id = this._nextCallbackTimeoutID++;
			this._timerAt = at;
			this._scheduledTimeouts.set(id, setTimeout(() => {
				this._scheduledTimeouts.delete(id);
				this._timerAt = Infinity;
				if (!this.exited) {
					this._enter(this._inst.exports.marmot_js_tick);
				}
			}, ns / 1e6));
		}

		_clearTimer() {
			for (const t of this._scheduledTimeouts.values()) {
				clearTimeout(t);
			}
			this._scheduledTimeouts.clear();
			this._timerAt = Infinity;
		}

		_exited(code) {
			this.exited = true;
			this._clearTimer();
			delete this._inst;
			delete this._values;
			delete this._goRefCounts;
			delete this._ids;
			delete this._idPool;
			this.exit(code);
			this._resolveExitPromise();
		}

		_resume() {
			if (this.exited) {
				throw new Error("Go program has already exited");
			}
			const resume = this._inst.exports.marmot_js_resume;
			if (this._depth > 0) {
				// Nested in a marmot_js import: Go runs the event inline, and the
				// outer export's return sets the timer.
				resume();
			} else {
				this._enter(resume);
			}
		}

		_makeFuncWrapper(id) {
			const go = this;
			return function () {
				const event = { id: id, this: this, args: arguments };
				go._pendingEvent = event;
				go._resume();
				return event.result;
			};
		}
	}
})();
