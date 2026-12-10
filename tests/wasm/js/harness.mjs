// harness.mjs: loads a GOOS=js program in headless Chromium and prints what
// the page did, as JSON. No test framework and no npm packages: a small HTTP
// server serves DIR, Chromium runs with the DevTools protocol on, and the
// harness reads the console, uncaught exceptions and a ready expression over
// that protocol.
//
//   node tests/wasm/js/harness.mjs DIR [flags]
//
// Without -page, the harness serves page.html (beside this file) as
// /__harness.html: it loads DIR/wasm_exec.js and DIR/main.wasm the way Go's
// documentation shows (new Go(), instantiateStreaming with go.importObject,
// go.run) and sets harnessDone when go.run resolves. The page is the same for
// a gc and a marmot build: only wasm_exec.js and main.wasm differ.
//
// Flags:
//   -page PATH      open PATH (a URL path under DIR, query allowed) instead
//   -wasm NAME      the wasm file of the harness page (default main.wasm)
//   -ready EXPR     done when EXPR is truthy (default: harnessDone for the
//                   harness page, document.readyState for -page)
//   -result EXPR    evaluate EXPR at the end (awaited) and print it as result
//   -timeout MS     give up after MS (default 30000, at most 55000)
//   -isolate        serve with COOP and COEP (cross-origin isolation)
//   -width PX       lay the page out PX wide (a phone is 390), 800 high
//
// Output: {ok, ms, ready, result, console, exceptions, error}. Each console
// entry is "TYPE: TEXT", where TYPE is the console method (log, error,
// warning, ...) or browser for an error that the browser logged itself. Exit status: 0 when the page was ready and no exception was
// uncaught, 1 otherwise, 2 for a usage or setup error. A file X with X.br or
// X.gz beside it is served compressed, as the docs site serves tuios.wasm.
//
// Environment: CHROMIUM (default chromium). The harness refuses to start when
// the host has less than 3 GB of memory available, and it kills the browser's
// whole process group at the end.
import { createServer } from "node:http";
import { spawn } from "node:child_process";
import { existsSync, statSync, createReadStream, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { join, extname, resolve, sep, dirname } from "node:path";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";

const usage = () => {
  console.error("usage: node harness.mjs DIR [-page PATH] [-wasm NAME] [-ready EXPR] [-result EXPR] [-timeout MS] [-isolate] [-width PX]");
  process.exit(2);
};
const argv = process.argv.slice(2);
if (argv.length < 1 || argv[0].startsWith("-")) usage();
const dir = resolve(argv[0]);
const opt = { page: null, wasm: "main.wasm", ready: null, result: null, timeout: 30000, isolate: false, width: null };
for (let i = 1; i < argv.length; i++) {
  const k = argv[i].replace(/^--?/, "");
  if (k === "isolate") opt.isolate = true;
  else if (k in opt && i + 1 < argv.length) opt[k] = argv[++i];
  else usage();
}
opt.timeout = Math.min(Number(opt.timeout) || 30000, 55000);
opt.ready ??= opt.page ? "document.readyState === 'complete'" : "window.harnessDone";
if (!opt.page) opt.result ??= "window.harnessDone";

const avail = Number((/MemAvailable:\s+(\d+)/.exec(readFileSync("/proc/meminfo", "utf8")) || [])[1] || 0) * 1024;
if (avail < 3 * 2 ** 30) {
  console.error("harness.mjs: the host has " + Math.round(avail / 2 ** 20) + " MB of memory available. Run again when it has 3 GB.");
  process.exit(2);
}

const harnessPage = readFileSync(join(dirname(fileURLToPath(import.meta.url)), "page.html"), "utf8").replace("WASM_URL", JSON.stringify(opt.wasm));
const types = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".mjs": "text/javascript", ".css": "text/css", ".wasm": "application/wasm", ".json": "application/json", ".woff2": "font/woff2", ".ttf": "font/ttf" };
const isFile = (p) => existsSync(p) && statSync(p).isFile();
const server = createServer((req, res) => {
  if (opt.isolate) {
    res.setHeader("Cross-Origin-Opener-Policy", "same-origin");
    res.setHeader("Cross-Origin-Embedder-Policy", "require-corp");
  }
  res.setHeader("Cache-Control", "no-store");
  let p = decodeURIComponent(new URL(req.url, "http://x").pathname);
  if (p === "/favicon.ico" && !isFile(join(dir, "favicon.ico"))) {
    res.writeHead(204);
    return res.end();
  }
  if (p === "/__harness.html") {
    res.setHeader("Content-Type", types[".html"]);
    return res.end(harnessPage);
  }
  if (p.endsWith("/")) p += "index.html";
  const file = join(dir, p);
  if (file !== dir && !file.startsWith(dir + sep)) {
    res.writeHead(403);
    return res.end();
  }
  const accepts = req.headers["accept-encoding"] || "";
  let body = null;
  if (accepts.includes("br") && isFile(file + ".br")) {
    body = file + ".br";
    res.setHeader("Content-Encoding", "br");
  } else if (accepts.includes("gzip") && isFile(file + ".gz")) {
    body = file + ".gz";
    res.setHeader("Content-Encoding", "gzip");
  } else if (isFile(file)) body = file;
  if (!body) {
    res.writeHead(404);
    return res.end();
  }
  res.setHeader("Content-Type", types[extname(file)] || "application/octet-stream");
  res.setHeader("Content-Length", statSync(body).size);
  createReadStream(body).pipe(res);
});

const t0 = Date.now();
const out = { ok: false, ms: 0, ready: false, result: undefined, console: [], exceptions: [] };
let browser = null;
const profile = mkdtempSync(join(process.env.TMPDIR || tmpdir(), "jsharness-"));
let finished = false;
function finish(code) {
  if (finished) return;
  finished = true;
  out.ms = Date.now() - t0;
  out.ok = code === 0;
  process.stdout.write(JSON.stringify(out, null, 1) + "\n");
  if (browser && browser.pid) {
    try {
      process.kill(-browser.pid, "SIGKILL");
    } catch {}
  }
  server.close();
  // Chromium may still write to the profile for a moment after the kill.
  setTimeout(() => {
    try {
      rmSync(profile, { recursive: true, force: true });
    } catch {}
    process.exit(code);
  }, 200);
}
const timer = setTimeout(() => {
  out.error ??= "timeout: the page was not ready after " + opt.timeout + " ms";
  finish(1);
}, opt.timeout);

// cdp is a minimal DevTools protocol client over one WebSocket.
function cdp(url) {
  const ws = new WebSocket(url);
  let id = 0;
  const pending = new Map(), handlers = new Map();
  ws.onmessage = (m) => {
    const msg = JSON.parse(m.data);
    if (msg.id && pending.has(msg.id)) {
      const { ok, fail } = pending.get(msg.id);
      pending.delete(msg.id);
      msg.error ? fail(new Error(msg.error.message)) : ok(msg.result);
    } else if (msg.method && handlers.has(msg.method)) handlers.get(msg.method)(msg.params);
  };
  return {
    open: new Promise((r, e) => {
      ws.onopen = r;
      ws.onerror = () => e(new Error("DevTools connection failed"));
    }),
    send: (method, params = {}) =>
      new Promise((ok, fail) => {
        const i = ++id;
        pending.set(i, { ok, fail });
        ws.send(JSON.stringify({ id: i, method, params }));
      }),
    on: (method, f) => handlers.set(method, f),
    close: () => ws.close(),
  };
}

const text = (a) => (a.type === "string" ? a.value : a.type === "undefined" ? "undefined" : "value" in a ? String(a.value) : a.description || a.unserializableValue || a.type);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

server.listen(0, "127.0.0.1", async () => {
  try {
    const port = server.address().port;
    const flags = ["--headless=new", "--no-sandbox", "--no-first-run", "--no-default-browser-check", "--mute-audio",
      "--user-data-dir=" + profile, "--remote-debugging-port=0", "--window-size=1400,900", "about:blank"];
    browser = spawn(process.env.CHROMIUM || "chromium", flags, { stdio: ["ignore", "ignore", "pipe"], detached: true });
    let errs = "";
    browser.stderr.on("data", (d) => (errs = (errs + d).slice(-4000)));
    browser.on("exit", (c) => {
      if (finished) return;
      out.error = "chromium exited with " + c;
      out.stderr = errs;
      finish(1);
    });
    // Chromium writes the port it chose to DevToolsActivePort in the profile
    // (the port, a newline and a path), then serves DevTools on it. Under load
    // either step can take seconds, so the harness waits for both until the
    // program's timeout ends the run. A partly written file and a refused
    // connection are tried again. The last failure goes into the result
    // (launch) if the time runs out.
    const portFile = join(profile, "DevToolsActivePort");
    let target = null;
    while (!target && !finished) {
      try {
        const lines = isFile(portFile) ? readFileSync(portFile, "utf8").split("\n") : [];
        if (lines.length < 2 || !lines[0]) throw new Error("no complete DevToolsActivePort yet");
        const list = await (await fetch("http://127.0.0.1:" + lines[0] + "/json/list")).json();
        target = list.find((t) => t.type === "page");
        if (!target) throw new Error("no page target yet");
      } catch (e) {
        out.launch = String(e);
        await sleep(50);
      }
    }
    if (!target) return;
    delete out.launch;
    const c = cdp(target.webSocketDebuggerUrl);
    await c.open;
    c.on("Runtime.consoleAPICalled", (p) => out.console.push(p.type + ": " + p.args.map(text).join(" ")));
    c.on("Runtime.exceptionThrown", (p) => {
      const d = p.exceptionDetails;
      out.exceptions.push((d.exception && d.exception.description) || d.text);
    });
    c.on("Log.entryAdded", (p) => {
      if (p.entry.level === "error") out.console.push("browser: " + p.entry.text + (p.entry.url ? " " + p.entry.url : ""));
    });
    await Promise.all([c.send("Runtime.enable"), c.send("Page.enable"), c.send("Log.enable")]);
    const page = opt.page ? (opt.page.startsWith("/") ? opt.page : "/" + opt.page) : "/__harness.html";
    if (opt.width) await c.send("Emulation.setDeviceMetricsOverride", { width: Number(opt.width), height: 800, deviceScaleFactor: 1, mobile: false });
    await c.send("Page.navigate", { url: "http://127.0.0.1:" + port + page });
    const evaluate = async (expression) => {
      const r = await c.send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
      if (r.exceptionDetails) throw new Error((r.exceptionDetails.exception && r.exceptionDetails.exception.description) || r.exceptionDetails.text);
      return r.result.value;
    };
    for (;;) {
      let v = false;
      try {
        v = await evaluate("!!(" + opt.ready + ")");
      } catch {}
      if (v) break;
      await sleep(50);
    }
    out.ready = true;
    if (opt.result) {
      try {
        out.result = await evaluate(opt.result);
      } catch (e) {
        out.error = "result: " + e.message;
      }
    }
    clearTimeout(timer);
    c.close();
    const failed = out.exceptions.length > 0 || out.error || (out.result && out.result.error);
    finish(failed ? 1 : 0);
  } catch (e) {
    out.error = String((e && e.stack) || e);
    finish(2);
  }
});
