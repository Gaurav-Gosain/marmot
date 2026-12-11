// follow_check.js: TestFollowCursor loads it after play.js and calls followCheck(). It drives the
// page with events and returns {fail, stats}: fail lists what is wrong.
'use strict';

window.followCheck = async () => {
  const fail = [];
  const frame = () => new Promise((r) => requestAnimationFrame(() => r()));
  const wait = async (f, ms = 10000) => { const t = performance.now(); while (!f()) { if (performance.now() - t > ms) return false; await frame(); } return true; };
  if (!(await wait(() => state.rows.length > 0))) return { fail: ['the stage did not render'], stats: '' };
  const hot = () => document.querySelectorAll('.hot').length;
  const badge = () => ($('blocks').hidden ? '' : $('blk-text').textContent);
  const lineStart = (n) => { const v = src.value; let at = 0; for (let i = 1; i < n; i++) at = v.indexOf('\n', at) + 1; return at; };

  // 1. the pointer lights nothing: move over 200 source lines and 200 stage rows
  for (let i = 0; i < 200; i++) {
    const ln = layer.children[i % layer.children.length], row = state.rows[i * 7 % state.rows.length];
    for (const el of [ln, row, gutter.children[i % gutter.children.length]]) {
      const r = el.getBoundingClientRect();
      for (const type of ['mouseover', 'mousemove', 'mouseenter']) el.dispatchEvent(new MouseEvent(type, { bubbles: true, clientX: r.left + 5, clientY: r.top + 2 }));
    }
    if (i % 20 === 0) await frame();
  }
  await frame();
  if (hot()) fail.push('hover lit ' + hot() + ' elements');

  // 2. the cursor moves over 200 lines, one line a frame: the frame times, the selection, no scroll
  src.focus();
  const top0 = stageEl.scrollTop;
  const gaps = [];
  let last = performance.now();
  for (let n = 2; n <= 201; n++) {
    src.setSelectionRange(lineStart(n), lineStart(n));
    await frame();
    const now = performance.now();
    gaps.push(now - last);
    last = now;
  }
  await frame();
  await frame();
  gaps.sort((a, b) => a - b);
  const q = (p) => gaps[Math.min(gaps.length - 1, Math.floor(p * gaps.length))];
  const stats = 'p50 ' + q(0.5).toFixed(1) + ' ms, p95 ' + q(0.95).toFixed(1) + ' ms, max ' + gaps[gaps.length - 1].toFixed(1) + ' ms';
  if (q(0.95) > 50) fail.push('95th percentile frame ' + q(0.95).toFixed(1) + ' ms while the cursor moved (limit 50 ms)');
  if (gaps[gaps.length - 1] > 200) fail.push('slowest frame ' + gaps[gaps.length - 1].toFixed(1) + ' ms while the cursor moved (limit 200 ms)');
  if (state.sel !== 201) fail.push('the cursor is on line 201, the selected line is ' + state.sel);
  if (!hot()) fail.push('the selected line lights nothing');
  if (stageEl.scrollTop !== top0) fail.push('the stage scrolled while the cursor moved');

  // 3. Esc clears the selection
  src.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await frame();
  if (state.sel || hot() || badge()) fail.push('Esc leaves a selection: line ' + state.sel + ', ' + hot() + ' lit, badge "' + badge() + '"');

  // 4. a click on a line number selects the line, the badge counts its blocks, n jumps to one
  const two = [...state.blocks].find(([, bs]) => bs.length === 2);
  if (!two) fail.push('no source line has 2 blocks');
  else {
    gutter.children[two[0] - 1].dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await frame();
    if (badge() !== '2 blocks') fail.push('a click on line number ' + two[0] + ' shows the badge "' + badge() + '"');
    src.blur();
    const t0 = stageEl.scrollTop;
    for (let i = 0; i < 2; i++) document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'n', bubbles: true }));
    await frame();
    if (badge() !== '2 of 2 blocks') fail.push('after n twice the badge reads "' + badge() + '"');
    if (stageEl.scrollTop === t0) fail.push('n did not scroll the stage to a block');
    const row = state.rows[two[1][1][0]];
    if (!row.classList.contains('hot')) fail.push('the second block of line ' + two[0] + ' is not lit');
    // a click on a stage line selects its source line
    const other = state.rows.find((r) => +r.dataset.src && +r.dataset.src !== two[0]);
    other.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await frame();
    if (state.sel !== +other.dataset.src) fail.push('a click on a stage line selects line ' + state.sel + ', not ' + other.dataset.src);
  }

  // 5. Follow cursor off: the cursor selects nothing
  document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  $('follow').click();
  if ($('follow').textContent !== 'Follow cursor off') fail.push('the follow button reads "' + $('follow').textContent + '" after a click');
  src.focus();
  src.setSelectionRange(lineStart(40), lineStart(40));
  await frame();
  await frame();
  if (state.sel) fail.push('with Follow cursor off the cursor selects line ' + state.sel);
  $('follow').click();
  return { fail, stats };
};
