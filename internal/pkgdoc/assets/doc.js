// marmot doc: search, filter, theme, copy buttons and the active entry
// of the contents list. The pages work without it.
(function () {
  "use strict";
  var root = (document.querySelector('meta[name="doc-root"]') || {}).content || "";
  var $ = function (s, el) { return (el || document).querySelector(s); };
  var $$ = function (s, el) { return Array.prototype.slice.call((el || document).querySelectorAll(s)); };

  // Theme: auto, dark, light.
  var themeBtn = $("#theme");
  function showTheme() {
    var t = document.documentElement.dataset.theme || "auto";
    var name = t === "auto" ? "automatic" : t;
    themeBtn.dataset.mode = t;
    themeBtn.setAttribute("aria-label", "Color theme: " + name);
    themeBtn.title = "Color theme: " + name;
  }
  if (themeBtn) {
    showTheme();
    themeBtn.addEventListener("click", function () {
      var order = ["auto", "dark", "light"];
      var t = document.documentElement.dataset.theme || "auto";
      t = order[(order.indexOf(t) + 1) % order.length];
      if (t === "auto") delete document.documentElement.dataset.theme; else document.documentElement.dataset.theme = t;
      try { if (t === "auto") localStorage.removeItem("marmot-doc-theme"); else localStorage.setItem("marmot-doc-theme", t); } catch (e) {}
      showTheme();
    });
  }

  // Copy buttons.
  function copy(text, btn) {
    var done = function () { var o = btn.textContent; btn.textContent = "Copied"; setTimeout(function () { btn.textContent = o; }, 1200); };
    if (navigator.clipboard) navigator.clipboard.writeText(text).then(done, function () {});
  }
  $$("button.copy").forEach(function (b) { b.addEventListener("click", function () { copy(b.dataset.copy, b); }); });
  // Each code block goes in a box that does not scroll: it holds the copy
  // button and the fade that marks a side with more code to scroll to.
  var edges = function (box, pre) {
    box.classList.toggle("more-right", pre.scrollLeft + pre.clientWidth < pre.scrollWidth - 1);
    box.classList.toggle("more-left", pre.scrollLeft > 0);
  };
  var sized = window.ResizeObserver ? new ResizeObserver(function (es) {
    es.forEach(function (e) { edges(e.target.parentNode, e.target); });
  }) : null;
  $$("pre.code:not(.source), .prose pre, pre.output").forEach(function (pre) {
    var box = document.createElement("div");
    box.className = "codebox";
    pre.parentNode.insertBefore(box, pre);
    box.appendChild(pre);
    if (pre.hidden) box.hidden = true;
    var b = document.createElement("button");
    b.type = "button"; b.className = "btn copy-code"; b.textContent = "Copy";
    b.setAttribute("aria-label", "Copy code");
    b.addEventListener("click", function () { copy($("code", pre).innerText, b); });
    box.appendChild(b);
    pre.addEventListener("scroll", function () { edges(box, pre); }, { passive: true });
    if (sized) sized.observe(pre);
    edges(box, pre);
  });

  // Open the collapsed parents of the target of a link.
  function reveal() {
    var id = decodeURIComponent(location.hash.slice(1));
    var el = id && document.getElementById(id);
    for (var p = el; p; p = p.parentElement) if (p.tagName === "DETAILS") p.open = true;
  }
  window.addEventListener("hashchange", reveal);
  reveal();
  if (location.hash) { var t = document.getElementById(decodeURIComponent(location.hash.slice(1))); if (t) t.scrollIntoView(); }

  // On narrow screens the contents list opens as a sheet.
  var cbtn = $("#contents"), side = $("#side");
  if (cbtn && side) {
    var setOpen = function (open) { side.classList.toggle("open", open); cbtn.setAttribute("aria-expanded", String(open)); };
    cbtn.addEventListener("click", function () { setOpen(!side.classList.contains("open")); });
    side.addEventListener("click", function (e) { if (e.target.closest("a")) setOpen(false); });
    document.addEventListener("keydown", function (e) { if (e.key === "Escape" && side.classList.contains("open")) { setOpen(false); cbtn.focus(); } });
  }

  // Language tabs of .mgo examples (shown when the column is narrow).
  $$(".pair").forEach(function (pair) {
    var tabs = $$('[role="tab"]', pair);
    var pick = function (t, focus) {
      pair.dataset.show = t.dataset.tab;
      tabs.forEach(function (b) { var on = b === t; b.setAttribute("aria-selected", on ? "true" : "false"); b.tabIndex = on ? 0 : -1; });
      if (focus) t.focus();
    };
    tabs.forEach(function (b, i) {
      b.addEventListener("click", function () { pick(b); });
      b.addEventListener("keydown", function (e) {
        if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
        e.preventDefault();
        pick(tabs[(i + (e.key === "ArrowRight" ? 1 : tabs.length - 1)) % tabs.length], true);
      });
    });
  });

  // Run an example: fetch its module, run it in a worker, compare the output.
  $$("button.run").forEach(function (btn) {
    var body = btn.closest(".ex-body"), out = $(".run-out", body), status = $(".run-status", btn.parentNode);
    var expected = $(".expected", body);
    btn.addEventListener("click", function () {
      var code = $("code", out), text = "", timer = null;
      code.textContent = ""; out.hidden = false; btn.disabled = true;
      if (out.parentNode.classList.contains("codebox")) out.parentNode.hidden = false;
      status.className = "run-status"; status.textContent = "Running";
      var done = function (msg, cls) {
        clearTimeout(timer); btn.disabled = false; btn.textContent = "Run again";
        status.className = "run-status" + (cls ? " " + cls : ""); status.textContent = msg;
      };
      var worker;
      try {
        worker = new Worker(root + "_static/run/run-worker.js", { type: "module" });
      } catch (e) {
        return done("Open the site through a web server to run examples, for example with marmot doc -serve.", "bad");
      }
      worker.onerror = function () { worker.terminate(); done("Open the site through a web server to run examples, for example with marmot doc -serve.", "bad"); };
      timer = setTimeout(function () { worker.terminate(); done("Stopped after 10 seconds.", "bad"); }, 10000);
      worker.onmessage = function (e) {
        var m = e.data;
        if (m.type === "stdout" || m.type === "stderr") {
          text += m.text;
          var span = document.createElement("span");
          if (m.type === "stderr") span.className = "err";
          span.textContent = m.text; code.appendChild(span);
        } else if (m.type === "exit" || m.type === "error") {
          worker.terminate();
          if (m.type === "error") return done("The program did not run: " + m.message, "bad");
          if (!expected) return done(m.code === 0 ? "Exited normally." : "Exit status " + m.code + ".", m.code === 0 ? "ok" : "bad");
          var norm = function (s) { s = s.replace(/\s+$/, "").split("\n").map(function (l) { return l.replace(/\s+$/, ""); }); if (btn.dataset.unordered) s.sort(); return s.join("\n"); };
          var want = norm(expected.textContent), got = norm(text), same = got === want, renamed = false;
          // The example runs as package main: type names that go test
          // prints as fmt_test.T print as main.T here.
          if (!same && btn.dataset.testpkg) {
            renamed = got === want.split(btn.dataset.testpkg + ".").join("main.");
            same = renamed;
          }
          done(same ? (renamed ? "Output matches, with package main in type names." : "Output matches.") : "Output differs from the expected output.", same ? "ok" : "bad");
        }
      };
      fetch(btn.dataset.wasm).then(function (r) {
        if (!r.ok) throw new Error(r.status);
        return r.arrayBuffer();
      }).then(function (b) { worker.postMessage({ bytes: b }); }, function () {
        worker.terminate();
        done("Open the site through a web server to run examples, for example with marmot doc -serve.", "bad");
      });
    });
  });

  // Collapse or expand every method.
  var toggle = $("#toggle-all");
  if (toggle) {
    var members = $$("details.member");
    if (!members.length) toggle.hidden = true;
    toggle.addEventListener("click", function () {
      var open = members.some(function (d) { return d.open; });
      members.forEach(function (d) { d.open = !open; });
      toggle.textContent = open ? "Expand all methods" : "Collapse all methods";
    });
  }

  // Filter the contents list, the index and the package list.
  var filter = $("#filter");
  if (filter) {
    var rows = $$(".toc [data-sym], .index [data-sym], .pkglist [data-sym]");
    var empty = $(".filter-empty");
    filter.addEventListener("input", function () {
      var q = filter.value.trim().toLowerCase();
      var shown = 0;
      rows.forEach(function (r) {
        var hit = !q || r.dataset.sym.toLowerCase().indexOf(q) >= 0 ||
          $$("[data-sym]", r).some(function (c) { return c.dataset.sym.toLowerCase().indexOf(q) >= 0; });
        r.hidden = !hit;
        if (hit) shown++;
      });
      if (empty) empty.hidden = shown > 0 || !q;
    });
  }

  // Mark the contents entry of the section in view.
  // The entry is the last section that starts above a line near the top.
  // Each list (the contents and the rail) marks its own entry.
  var spies = $$(".toc, .rail").map(function (box) {
    var links = {};
    $$("a", box).forEach(function (a) { links[decodeURIComponent(a.getAttribute("href").slice(1))] = a; });
    var targets = Object.keys(links).map(function (id) { return document.getElementById(id); }).filter(Boolean);
    targets.sort(function (a, b) { return a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1; });
    var current = null, scroller = box.closest(".side") || box;
    return function () {
      var best = targets[0];
      for (var i = 0; i < targets.length; i++) {
        if (targets[i].getBoundingClientRect().top > 170) break;
        best = targets[i];
      }
      var a = best && links[best.id];
      if (!a || a === current) return;
      if (current) { current.classList.remove("on"); current.removeAttribute("aria-current"); }
      current = a; a.classList.add("on"); a.setAttribute("aria-current", "location");
      if (!scroller.offsetParent) return;
      var r = a.getBoundingClientRect(), s = scroller.getBoundingClientRect();
      if (r.top < s.top + 40 || r.bottom > s.bottom - 20) scroller.scrollTop += r.top - s.top - s.height / 3;
    };
  });
  var queued = false;
  var spy = function () { queued = false; spies.forEach(function (f) { f(); }); };
  window.addEventListener("scroll", function () { if (!queued) { queued = true; requestAnimationFrame(spy); } }, { passive: true });
  spy();

  // Search across the site.
  var q = $("#q"), results = $("#results"), data = null, sel = -1, hits = [];
  if (!q) return;
  document.addEventListener("keydown", function (e) {
    if (e.key === "/" && document.activeElement !== q && !/^(INPUT|TEXTAREA)$/.test(document.activeElement.tagName)) {
      e.preventDefault(); q.focus(); q.select();
    }
  });
  function load(then) {
    if (data) return then();
    if (window.MARMOT_DOC_INDEX) { data = window.MARMOT_DOC_INDEX; return then(); }
    var s = document.createElement("script");
    s.src = root + "_static/search-index.js";
    s.onload = function () { data = window.MARMOT_DOC_INDEX || []; then(); };
    document.head.appendChild(s);
  }
  function score(e, ql) {
    var name = e[0].toLowerCase(), short = name.slice(name.lastIndexOf(".") + 1);
    var pkg = e[2].toLowerCase(), full = (pkg + "." + name);
    if (e[1] === "package") { short = pkg.slice(pkg.lastIndexOf("/") + 1); full = pkg; }
    if (short === ql || name === ql || full === ql) return 0;
    if (short.indexOf(ql) === 0 || name.indexOf(ql) === 0) return 1;
    if (full.indexOf(ql) >= 0) return 2;
    return -1;
  }
  function render() {
    results.innerHTML = "";
    if (!hits.length) {
      var li = document.createElement("li"); li.className = "r-none"; li.textContent = "No results";
      results.appendChild(li);
    }
    hits.forEach(function (e, i) {
      var li = document.createElement("li"); li.setAttribute("role", "option"); li.id = "r" + i;
      if (i === sel) li.setAttribute("aria-selected", "true");
      var a = document.createElement("a"); a.href = root + e[3];
      var n = document.createElement("span"); n.className = "r-name"; n.textContent = e[1] === "package" ? e[0] : e[2].slice(e[2].lastIndexOf("/") + 1) + "." + e[0];
      var k = document.createElement("span"); k.className = "r-kind"; k.textContent = e[1];
      var s = document.createElement("span"); s.className = "r-sig"; s.textContent = e[1] === "package" ? e[4] : e[4] + "  (" + e[2] + ")";
      a.appendChild(n); a.appendChild(k); a.appendChild(s); li.appendChild(a); results.appendChild(li);
    });
    results.hidden = false; q.setAttribute("aria-expanded", "true");
    if (sel >= 0) q.setAttribute("aria-activedescendant", "r" + sel); else q.removeAttribute("aria-activedescendant");
  }
  function search() {
    var ql = q.value.trim().toLowerCase();
    if (!ql) { results.hidden = true; q.setAttribute("aria-expanded", "false"); return; }
    load(function () {
      var scored = [];
      for (var i = 0; i < data.length; i++) { var s = score(data[i], ql); if (s >= 0) scored.push([s, data[i]]); }
      scored.sort(function (a, b) { return a[0] - b[0] || a[1][0].length - b[1][0].length || (a[1][0] < b[1][0] ? -1 : 1); });
      hits = scored.slice(0, 30).map(function (x) { return x[1]; });
      sel = hits.length ? 0 : -1;
      render();
    });
  }
  q.addEventListener("input", search);
  q.addEventListener("focus", function () { if (q.value) search(); });
  q.addEventListener("keydown", function (e) {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!hits.length) return;
      sel = (sel + (e.key === "ArrowDown" ? 1 : hits.length - 1)) % hits.length;
      render();
      var li = document.getElementById("r" + sel); if (li) li.scrollIntoView({ block: "nearest" });
    } else if (e.key === "Enter" && sel >= 0) {
      e.preventDefault(); location.href = root + hits[sel][3];
    } else if (e.key === "Escape") {
      q.value = ""; results.hidden = true; q.setAttribute("aria-expanded", "false"); q.blur();
    }
  });
  document.addEventListener("click", function (e) { if (!e.target.closest(".search")) { results.hidden = true; q.setAttribute("aria-expanded", "false"); } });
})();
