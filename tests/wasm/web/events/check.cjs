// check.cjs: reads the output of harness.mjs events (FILE) and exits 1 when Go did not see the
// events that the page dispatched, at a device pixel ratio of 2, or when the canvas was not as
// the page made it before the first web.Events and after the program ended. The canvas has a
// 3 px border: positions are from inside it. Moves of two pointers in turn merge per pointer.
//
//   node tests/wasm/web/events/check.cjs FILE
const s = require("fs").readFileSync(process.argv[2], "utf8");
const r = JSON.parse(s.slice(s.indexOf("{"), s.lastIndexOf("}") + 1));
const e = (k, x, y, b, bs, id, t, dy, key, code, shift, rep) => "ev " + k + " x=" + x + " y=" + y + " button=" + b + " buttons=" + bs + " id=" + id + " type=" + t + " dx=0 dy=" + dy + " key=" + JSON.stringify(key) + " code=" + JSON.stringify(code) + " shift=" + shift + " repeat=" + rep;
const want = ["ready",
  e("PointerDown", 14, 34, 0, 1, 7, "touch", 0, "", "", false, false),
  e("PointerMove", 94, 94, -1, 0, 8, "touch", 0, "", "", false, false),
  e("PointerMove", 18, 38, -1, 1, 7, "touch", 0, "", "", false, false),
  e("PointerUp", 18, 38, 0, 0, 7, "touch", 0, "", "", false, false),
  e("Wheel", 54, 74, -1, 0, 1, "mouse", 48, "", "", false, false),
  e("KeyDown", 54, 74, -1, 0, 0, "mouse", 0, "ArrowLeft", "ArrowLeft", true, false),
  e("KeyDown", 54, 74, -1, 0, 0, "mouse", 0, "ArrowLeft", "ArrowLeft", false, true),
  e("KeyUp", 54, 74, -1, 0, 0, "mouse", 0, "q", "KeyQ", false, false)];
const bad = [];
if (r.code !== 0) bad.push("exit " + r.code + " " + (r.error || ""));
if (JSON.stringify(r.lines) !== JSON.stringify(want)) bad.push("lines " + JSON.stringify(r.lines, null, 1) + " want " + JSON.stringify(want, null, 1));
if (r.before?.tabindex !== null || r.before?.touchAction !== "") bad.push("the canvas changed before web.Events: " + JSON.stringify(r.before));
if (r.after?.tabindex !== "0" || r.after?.touchAction !== "none") bad.push("web.Events did not make the canvas take input: " + JSON.stringify(r.after));
if (r.restored?.tabindex !== null || r.restored?.touchAction !== "") bad.push("the canvas kept the input settings after the end: " + JSON.stringify(r.restored));
if (bad.length) { console.log(bad.join("\n")); process.exit(1); }
