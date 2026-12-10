// harness.mjs: runs a -target web build in headless Chromium with WebGPU
// and prints what the page reports. No test framework: a small HTTP server
// serves DIR and a test page, the page posts its result to /result, and the
// harness prints it and exits.
//
//   node tests/wasm/web/harness.mjs MODE DIR
//
// MODE: run (print the program's output and exit code), events (dispatch
// pointer, wheel and key events on the canvas of tests/wasm/web/events and
// print what Go saw, at a device pixel ratio of 2), frames (run for 600
// frames and print Go's time per frame), pixels (after 30 frames, copy the
// canvas to a 2D canvas in the frame that drew it and read the center and
// corner pixels: a program that draws a shape in the middle must make them
// differ), stop
// (give run a canvas element
// that is not the first canvas, then stop the program with an AbortSignal
// after 30 frames), gc (run DIR/main.wasm, a gc GOOS=js build, with
// DIR/wasm_exec.js).
// Environment: CHROMIUM (default chromium), WEBGPU_ADAPTER (gpu, default, or
// swiftshader), TIMEOUT_MS (default 60000), PIXELS_PNG (pixels mode: write
// the frame that it read to this file).
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { join, extname } from "node:path";
import { spawn } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";

const [mode, dir] = process.argv.slice(2);
const types = { ".html": "text/html", ".mjs": "text/javascript", ".js": "text/javascript", ".wasm": "application/wasm" };

// What every page does first: the adapter, so the output says which GPU ran.
const adapterInfo = `
async function adapterInfo() {
  if (!navigator.gpu) return "no navigator.gpu";
  let a = null;
  for (let i = 0; i < 10 && !a; i++) {
    a = await navigator.gpu.requestAdapter();
    if (!a) await new Promise((r) => setTimeout(r, 50 * (i + 1)));
  }
  if (!a) return "no adapter";
  const i = a.info || {};
  const fallback = i.isFallbackAdapter !== undefined ? i.isFallbackAdapter : a.isFallbackAdapter;
  return ([i.vendor, i.architecture, i.description].filter(Boolean).join(" ") || "adapter") + (fallback ? " (fallback adapter)" : "");
}
const post = (r) => fetch("/result", { method: "POST", body: JSON.stringify(r) });
`;

const pages = {
  run: `<!doctype html><canvas width="64" height="64"></canvas><script type="module">
${adapterInfo}
import { run, exit } from "./app.mjs";
const lines = [];
const adapter = await adapterInfo();
try {
  await run({ output: (fd, l) => lines.push((fd === 2 ? "stderr: " : "") + l) });
  const code = await exit;
  post({ adapter, lines, code });
} catch (e) { post({ adapter, lines, error: String(e && e.stack || e) }); }
</script>`,
  frames: `<!doctype html><style>canvas{width:640px;height:480px}</style><canvas></canvas><script type="module">
${adapterInfo}
import { run, stats } from "./app.mjs";
const adapter = await adapterInfo();
const lines = [];
const t0 = performance.now();
try {
  await run({ output: (fd, l) => lines.push(l) });
  const want = 600;
  const timer = setInterval(() => {
    if (stats.frames >= want || performance.now() - t0 > 30000) {
      clearInterval(timer);
      const ms = stats.frameMs.slice(60).sort((a, b) => a - b);
      const q = (f) => ms.length ? ms[Math.min(ms.length - 1, Math.floor(f * ms.length))] : NaN;
      post({ adapter, lines, frames: stats.frames, wallMs: performance.now() - t0, median: q(0.5), p90: q(0.9), p99: q(0.99), max: ms[ms.length - 1], resolution: crossOriginIsolated });
    }
  }, 100);
} catch (e) { post({ adapter, lines, error: String(e && e.stack || e) }); }
</script>`,
  pixels: `<!doctype html><style>html,body{margin:0;background:#f0f}canvas{display:block;width:320px;height:240px}</style><canvas></canvas><script type="module">
${adapterInfo}
import { run, stats } from "./app.mjs";
const adapter = await adapterInfo();
const lines = [];
const canvas = document.querySelector("canvas");
const cerr = console.error;
console.error = (...a) => { lines.push("console: " + a.join(" ")); cerr(...a); };
let sent = false;
// A WebGPU canvas is read on the GPU: its textures can be copied
// (COPY_SRC), and the current texture is copied to a buffer in the frame
// that drew it. drawImage of a WebGPU canvas gives zeros in headless
// Chromium. A WebGL or 2D canvas is read with drawImage.
const devices = new WeakMap();
if (globalThis.GPUCanvasContext) {
  const configure = GPUCanvasContext.prototype.configure;
  GPUCanvasContext.prototype.configure = function (c) {
    devices.set(this, c.device);
    return configure.call(this, { ...c, usage: (c.usage ?? GPUTextureUsage.RENDER_ATTACHMENT) | GPUTextureUsage.COPY_SRC });
  };
}
async function gpuPixels(ctx) {
  const dev = devices.get(ctx), tex = ctx.getCurrentTexture();
  const w = tex.width, h = tex.height, bpr = Math.ceil((w * 4) / 256) * 256;
  const buf = dev.createBuffer({ size: bpr * h, usage: GPUBufferUsage.COPY_DST | GPUBufferUsage.MAP_READ });
  const e = dev.createCommandEncoder();
  e.copyTextureToBuffer({ texture: tex }, { buffer: buf, bytesPerRow: bpr }, [w, h]);
  dev.queue.submit([e.finish()]);
  await buf.mapAsync(GPUMapMode.READ);
  const d = new Uint8Array(buf.getMappedRange());
  const bgra = tex.format.startsWith("bgra");
  const px = (x, y) => { const o = y * bpr + x * 4; return bgra ? [d[o + 2], d[o + 1], d[o], d[o + 3]] : Array.from(d.subarray(o, o + 4)); };
  // The frame as a PNG (harness.mjs writes it to PIXELS_PNG).
  const img = new ImageData(w, h);
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) img.data.set(px(x, y), (y * w + x) * 4);
  const c2 = document.createElement("canvas");
  c2.width = w;
  c2.height = h;
  c2.getContext("2d").putImageData(img, 0, 0);
  return { size: [w, h], center: px(w >> 1, (h >> 1) + 2), corner: px(1, 1), format: tex.format, png: c2.toDataURL("image/png") };
}
function canvasPixels() {
  const c2 = document.createElement("canvas");
  c2.width = canvas.width;
  c2.height = canvas.height;
  const g = c2.getContext("2d");
  g.drawImage(canvas, 0, 0);
  const px = (x, y) => Array.from(g.getImageData(x, y, 1, 1).data);
  return { size: [c2.width, c2.height], center: px(c2.width >> 1, (c2.height >> 1) + 2), corner: px(1, 1), png: c2.toDataURL("image/png") };
}
// Read the canvas in the frame that drew it (afterFrame), after 30 frames.
async function check() {
  if (sent || stats.frames < 30) return;
  sent = true;
  try {
    const ctx = globalThis.GPUCanvasContext && canvas.getContext("webgpu");
    const r = ctx && devices.has(ctx) ? await gpuPixels(ctx) : canvasPixels();
    const ok = r.center.join() !== r.corner.join() && r.corner[3] === 255;
    post({ adapter, lines, frames: stats.frames, ...r, ok, error: ok ? undefined : "the canvas shows no shape in the middle" });
  } catch (e) { post({ adapter, lines, error: String(e && e.stack || e) }); }
}
try {
  await run({ output: (fd, l) => lines.push((fd === 2 ? "stderr: " : "") + l), afterFrame: check });
  setTimeout(() => { if (!sent) { sent = true; post({ adapter, lines, frames: stats.frames, error: "fewer than 30 frames in 20 s" }); } }, 20000);
} catch (e) { post({ adapter, lines, error: String(e && e.stack || e) }); }
</script>`,
  // jsgpu: the triangle in JavaScript alone, read back the way pixels
  // reads it: a check of the browser setup, not of marmot.
  jsgpu: `<!doctype html><style>canvas{display:block;width:320px;height:240px}</style><canvas></canvas><script type="module">
${adapterInfo}
const canvas = document.querySelector("canvas");
canvas.width = 320; canvas.height = 240;
try {
  let adapter = null, tries = 0;
  while (!adapter && tries++ < 20) {
    adapter = await navigator.gpu.requestAdapter();
    if (!adapter) await new Promise((r) => setTimeout(r, 100));
  }
  const device = await adapter.requestDevice();
  const ctx = canvas.getContext("webgpu");
  const format = navigator.gpu.getPreferredCanvasFormat();
  ctx.configure({ device, format, alphaMode: "opaque", usage: GPUTextureUsage.RENDER_ATTACHMENT | GPUTextureUsage.COPY_SRC });
  const m = device.createShaderModule({ code: "@vertex fn vs(@builtin(vertex_index) i: u32) -> @builtin(position) vec4f { var p = array(vec2f(0, 0.8), vec2f(-0.7, -0.5), vec2f(0.7, -0.5)); return vec4f(p[i], 0, 1); } @fragment fn fs() -> @location(0) vec4f { return vec4f(1, 0.5, 0, 1); }" });
  const pipe = device.createRenderPipeline({ layout: "auto", vertex: { module: m, entryPoint: "vs" }, fragment: { module: m, entryPoint: "fs", targets: [{ format }] } });
  let n = 0;
  const frame = async () => {
    const e = device.createCommandEncoder();
    const pass = e.beginRenderPass({ colorAttachments: [{ view: ctx.getCurrentTexture().createView(), loadOp: "clear", storeOp: "store", clearValue: { r: 0.07, g: 0.07, b: 0.09, a: 1 } }] });
    pass.setPipeline(pipe); pass.draw(3); pass.end();
    device.queue.submit([e.finish()]);
    if (++n < 30) { requestAnimationFrame(frame); return; }
    const tex = ctx.getCurrentTexture(), bpr = 320 * 4;
    const buf = device.createBuffer({ size: bpr * 240, usage: GPUBufferUsage.COPY_DST | GPUBufferUsage.MAP_READ });
    const e2 = device.createCommandEncoder();
    e2.copyTextureToBuffer({ texture: tex }, { buffer: buf, bytesPerRow: bpr }, [320, 240]);
    device.queue.submit([e2.finish()]);
    await buf.mapAsync(GPUMapMode.READ);
    const d = new Uint8Array(buf.getMappedRange());
    const px = (x, y) => Array.from(d.subarray(y * bpr + x * 4, y * bpr + x * 4 + 4));
    const center = px(160, 122), corner = px(1, 1);
    const ok = center.join() !== corner.join() && corner[3] === 255;
    post({ adapter: String(adapter && adapter.info && adapter.info.architecture), tries, format, center, corner, ok, error: ok ? undefined : "no shape" });
  };
  requestAnimationFrame(frame);
} catch (e) { post({ error: String(e && e.stack || e) }); }
</script>`,
  events: `<!doctype html><style>html,body{margin:0}canvas{display:block;margin:30px 0 0 40px;width:200px;height:100px;border:3px solid #333}</style><canvas></canvas><script type="module">
${adapterInfo}
import { run, exit } from "./app.mjs";
const lines = [];
const c = document.querySelector("canvas");
const seen = (s) => new Promise((r) => { const t = setInterval(() => { if (lines.includes(s)) { clearInterval(t); r(); } }, 10); });
const attached = () => new Promise((r) => { const t = setInterval(() => { if (c.getAttribute("tabindex") !== null) { clearInterval(t); r(); } }, 10); });
try {
  await run({ output: (fd, l) => lines.push(l) });
  await seen("ready");
  // positions are from the bounding box, which includes the 3 px border: Go gets them from
  // inside the border, as web.CanvasSize measures the canvas
  // before the program asks for input, the canvas is as the page made it
  const before = { tabindex: c.getAttribute("tabindex"), touchAction: c.style.touchAction };
  await attached();
  const after = { tabindex: c.getAttribute("tabindex"), touchAction: c.style.touchAction };
  const r = c.getBoundingClientRect();
  const P = (type, x, y, o = {}) => c.dispatchEvent(new PointerEvent(type, { bubbles: true, clientX: r.left + x, clientY: r.top + y, pointerId: 7, pointerType: "touch", ...o }));
  P("pointerdown", 10, 20, { button: 0, buttons: 1 });
  P("pointermove", 11, 21, { button: -1, buttons: 1 });
  P("pointermove", 50, 50, { button: -1, buttons: 0, pointerId: 8 }); // another pointer
  P("pointermove", 12, 22, { button: -1, buttons: 1 }); // replaces the first move of pointer 7
  P("pointerup", 12, 22, { button: 0, buttons: 0 });
  c.dispatchEvent(new WheelEvent("wheel", { bubbles: true, cancelable: true, clientX: r.left + 30, clientY: r.top + 40, deltaY: 3, deltaMode: 1 }));
  c.dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, cancelable: true, key: "ArrowLeft", code: "ArrowLeft", shiftKey: true }));
  c.dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, cancelable: true, key: "ArrowLeft", code: "ArrowLeft", repeat: true }));
  c.dispatchEvent(new KeyboardEvent("keyup", { bubbles: true, key: "q", code: "KeyQ" }));
  const code = await exit;
  post({ lines, code, before, after, dpr: devicePixelRatio, restored: { tabindex: c.getAttribute("tabindex"), touchAction: c.style.touchAction } });
} catch (e) { post({ lines, error: String(e && e.stack || e) }); }
</script>`,
  stop: `<!doctype html><style>canvas{width:200px;height:100px}</style><canvas id="decoy"></canvas><canvas id="mine"></canvas><script type="module">
${adapterInfo}
import { run, stats, exit } from "./app.mjs";
const lines = [];
const mine = document.getElementById("mine"), decoy = document.getElementById("decoy");
const ac = new AbortController();
try {
  await run({ output: (fd, l) => lines.push(l), canvas: mine, signal: ac.signal });
  const timer = setInterval(async () => {
    if (stats.frames < 30) return;
    clearInterval(timer);
    ac.abort();
    const at = stats.frames;
    const code = await exit;
    await new Promise((r) => setTimeout(r, 300));
    const sizes = { mine: [mine.width, mine.height], decoy: [decoy.width, decoy.height] };
    const ok = code === 130 && stats.frames === at && mine.width === Math.round(200 * devicePixelRatio) && decoy.width === 300;
    post({ lines, code, framesAtStop: at, framesAfter: stats.frames, sizes, ok, error: ok ? undefined : "canvas or stop check failed" });
  }, 50);
} catch (e) { post({ lines, error: String(e && e.stack || e) }); }
</script>`,
  bench: `<!doctype html><script type="module">
${adapterInfo}
import { run, exit } from "./app.mjs";
const lines = [];
const obj = { draw(v, i, fv, fi) {} };
const objs = [null, obj];
try {
  await run({ output: (fd, l) => lines.push(l), imports: { bench: { noop(a) {}, draw: (h, v, i, fv, fi) => objs[h].draw(v, i, fv, fi) } } });
  const code = await exit;
  post({ lines, code, isolated: crossOriginIsolated });
} catch (e) { post({ lines, error: String(e && e.stack || e) }); }
</script>`,
  gc: `<!doctype html><script src="wasm_exec.js"></script><script type="module">
${adapterInfo}
const lines = [];
globalThis.bench = { noop(a) {}, obj: { draw(v, i, fv, fi) {} } };
// wasm_exec.js writes to the console through fs.writeSync: collect the lines.
let buf = "";
const dec = new TextDecoder();
globalThis.fs.writeSync = (fd, b) => { buf += dec.decode(b); let k; while ((k = buf.indexOf("\\n")) >= 0) { lines.push(buf.slice(0, k)); buf = buf.slice(k + 1); } return b.length; };
const go = new Go();
const { instance } = await WebAssembly.instantiateStreaming(fetch("main.wasm"), go.importObject);
await go.run(instance);
post({ lines, code: go.exitCode ?? 0, isolated: crossOriginIsolated });
</script>`,
};
if (!pages[mode]) {
  console.error("harness.mjs: unknown mode " + mode);
  process.exit(2);
}

let browser;
let finishing = false;
const timeout = setTimeout(() => finish({ error: "timeout: no result from the page" }, 1), Number(process.env.TIMEOUT_MS || 60000));
// finish prints the result and exits with code. Cleanup cannot change the
// verdict: the browser runs in its own process group, and the whole group is
// killed (GPU and renderer processes kept writing the profile after the main
// process died, and the profile's removal failed with ENOTEMPTY after the
// result was printed). The profile goes after the browser has exited, with
// retries; if it stays, a warning goes to stderr.
function finish(r, code) {
  if (finishing) return;
  finishing = true;
  clearTimeout(timeout);
  if (r && r.png) {
    if (process.env.PIXELS_PNG) writeFileSync(process.env.PIXELS_PNG, Buffer.from(r.png.split(",")[1], "base64"));
    delete r.png;
  }
  process.stdout.write(JSON.stringify(r, null, 1) + "\n");
  server.close();
  const end = () => {
    try {
      rmSync(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
    } catch (e) {
      process.stderr.write("harness.mjs: the browser profile stays: " + e.message + "\n");
    }
    process.exit(code);
  };
  if (!browser || browser.exitCode !== null || browser.signalCode !== null) return end();
  browser.once("exit", end);
  try {
    process.kill(-browser.pid, "SIGKILL");
  } catch {
    browser.kill("SIGKILL");
  }
  setTimeout(end, 5000);
}

const server = createServer(async (req, res) => {
  // Cross-origin isolation: performance.now() in 5 us steps, not 100 us.
  res.setHeader("Cross-Origin-Opener-Policy", "same-origin");
  res.setHeader("Cross-Origin-Embedder-Policy", "require-corp");
  const url = new URL(req.url, "http://x");
  if (req.method === "POST" && url.pathname === "/result") {
    let body = "";
    for await (const c of req) body += c;
    res.end("ok");
    const r = JSON.parse(body);
    finish(r, r.error ? 1 : 0);
    return;
  }
  if (url.pathname === "/test.html") {
    res.setHeader("Content-Type", "text/html");
    res.end(pages[mode]);
    return;
  }
  try {
    const data = await readFile(join(dir, url.pathname.replace(/^\/+/, "")));
    res.setHeader("Content-Type", types[extname(url.pathname)] || "application/octet-stream");
    res.end(data);
  } catch {
    res.statusCode = 404;
    res.end();
  }
});
const profile = mkdtempSync(join(process.env.TMPDIR || tmpdir(), "chromium-"));
server.listen(0, "127.0.0.1", () => {
  const port = server.address().port;
  const flags = ["--headless=new", "--no-sandbox", "--no-first-run", "--user-data-dir=" + profile, "--enable-unsafe-webgpu", "--ignore-gpu-blocklist"];
  // events: positions in device pixels, at a device pixel ratio that is not 1
  if (mode === "events") flags.push("--force-device-scale-factor=2");
  switch (process.env.WEBGPU_ADAPTER || "gpu") {
    case "gpu":
      flags.push("--enable-features=Vulkan", "--use-angle=vulkan");
      break;
    case "swiftshader":
      flags.push("--use-webgpu-adapter=swiftshader", "--enable-features=Vulkan", "--use-vulkan=swiftshader");
      break;
  }
  browser = spawn(process.env.CHROMIUM || "chromium", [...flags, "http://127.0.0.1:" + port + "/test.html"], { stdio: ["ignore", "ignore", "pipe"], detached: true });
  let errs = "";
  browser.stderr.on("data", (d) => (errs = (errs + d).slice(-4000)));
  browser.on("exit", (c) => finish({ error: "chromium exited with " + c, stderr: errs }, 1));
});
