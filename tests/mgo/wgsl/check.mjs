// check.mjs: compiles the WGSL of every kernel in the .go.golden files of
// tests/mgo/run and examples/mgo in headless Chromium, and creates a
// compute pipeline for each. A shader that WGSL rejects (syntax, types or
// the uniformity of workgroupBarrier) fails the check.
//
//   node tests/mgo/wgsl/check.mjs [FILE.go.golden...]
//
// Environment: CHROMIUM (default chromium), WEBGPU_ADAPTER (gpu, default,
// or swiftshader), TIMEOUT_MS (default 60000). Exit 0: every shader
// compiled. Exit 1: a shader failed. Exit 3: the browser has no WebGPU.
import { createServer } from "node:http";
import { readFileSync, readdirSync, existsSync, mkdtempSync, rmSync } from "node:fs";
import { join } from "node:path";
import { spawn } from "node:child_process";
import { tmpdir } from "node:os";

let files = process.argv.slice(2);
if (files.length === 0) {
  for (const root of ["tests/mgo/run", "examples/mgo"]) {
    for (const d of readdirSync(root)) {
      const f = join(root, d, "main.mgo.go.golden");
      if (existsSync(f)) files.push(f);
    }
  }
}
const shaders = [];
for (const f of files) {
  const src = readFileSync(f, "utf8");
  for (const m of src.matchAll(/Info\{Name: "(\w+)", WGSL: ("(?:[^"\\]|\\.)*")/g)) {
    shaders.push({ name: f + ": " + m[1], code: JSON.parse(m[2]).replaceAll("MGO_WX", "16u").replaceAll("MGO_WY", "16u").replaceAll("MGO_WZ", "1u") });
  }
}
if (shaders.length === 0) {
  console.log("check.mjs: no kernels found");
  process.exit(1);
}

const page = `<!doctype html><script type="module">
const post = (r) => fetch("/result", { method: "POST", body: JSON.stringify(r) });
const shaders = await (await fetch("/shaders.json")).json();
// The GPU process can be busy for a moment (a browser that just exited):
// ask again before reporting no WebGPU.
// Each failed attempt goes into the result, so a flaky adapter shows in
// the log.
let a = null;
const retries = [];
for (let i = 1; i <= 5 && !a; i++) {
  a = navigator.gpu && await navigator.gpu.requestAdapter();
  if (!a) {
    retries.push("attempt " + i + ": " + (navigator.gpu ? "requestAdapter returned null" : "no navigator.gpu"));
    await new Promise((r) => setTimeout(r, 1000));
  }
}
if (!a) { post({ nogpu: true, retries }); } else {
  const d = await a.requestDevice();
  const out = [];
  for (const s of shaders) {
    d.pushErrorScope("validation");
    const m = d.createShaderModule({ code: s.code });
    const info = await m.getCompilationInfo();
    const msgs = info.messages.filter((x) => x.type === "error").map((x) => x.lineNum + ":" + x.linePos + " " + x.message);
    let perr = null;
    if (msgs.length === 0) {
      d.createComputePipeline({ layout: "auto", compute: { module: m, entryPoint: "main" } });
    }
    const e = await d.popErrorScope();
    if (e && msgs.length === 0) perr = e.message;
    out.push({ name: s.name, errors: msgs, pipeline: perr });
  }
  // Every field of the adapter's info, so the output says which GPU, and
  // whether a software fallback, compiled the shaders.
  const i = a.info || {};
  const fallback = i.isFallbackAdapter !== undefined ? i.isFallbackAdapter : a.isFallbackAdapter;
  post({ adapter: { vendor: i.vendor, architecture: i.architecture, device: i.device, description: i.description, fallback }, out, retries });
}
</script>`;

let browser, profile;
const finish = (r, code) => {
  if (browser) browser.kill("SIGKILL");
  if (profile) rmSync(profile, { recursive: true, force: true });
  console.log(JSON.stringify(r, null, 1));
  process.exit(code);
};
const timer = setTimeout(() => finish({ error: "timeout" }, 1), Number(process.env.TIMEOUT_MS || 60000));
const server = createServer((req, res) => {
  if (req.url === "/result") {
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      res.end();
      clearTimeout(timer);
      const r = JSON.parse(body);
      for (const m of r.retries || []) console.log("adapter " + m);
      if (r.nogpu) finish({ skip: "the browser has no WebGPU" }, 3);
      const bad = r.out.filter((s) => s.errors.length || s.pipeline);
      for (const s of r.out) console.log((s.errors.length || s.pipeline ? "FAIL " : "ok   ") + s.name);
      finish({ adapter: r.adapter, shaders: r.out.length, failed: bad }, bad.length ? 1 : 0);
    });
    return;
  }
  if (req.url === "/shaders.json") {
    res.setHeader("content-type", "application/json");
    res.end(JSON.stringify(shaders));
    return;
  }
  res.setHeader("content-type", "text/html");
  res.end(page);
});
server.listen(0, "127.0.0.1", () => {
  const port = server.address().port;
  profile = mkdtempSync(join(tmpdir(), "wgslcheck-"));
  const flags = ["--headless=new", "--no-sandbox", "--no-first-run", "--user-data-dir=" + profile, "--enable-unsafe-webgpu", "--ignore-gpu-blocklist"];
  switch (process.env.WEBGPU_ADAPTER || "gpu") {
    case "gpu":
      flags.push("--enable-features=Vulkan", "--use-angle=vulkan");
      break;
    case "swiftshader":
      flags.push("--use-webgpu-adapter=swiftshader", "--enable-features=Vulkan", "--use-vulkan=swiftshader");
      break;
  }
  browser = spawn(process.env.CHROMIUM || "chromium", [...flags, "http://127.0.0.1:" + port + "/"], { stdio: ["ignore", "ignore", "ignore"] });
});
