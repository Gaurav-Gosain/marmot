#!/usr/bin/env bash
# Run from the repository root in one build lane. Use the retained benchmark
# inputs, package objects, link commands and reference outputs in build/fast.
set -euo pipefail
source build/fast/env
export MARMOT_MAX_JOBS=1
unset MARMOT_TIER0_{FOLDLOAD,CMPBYTE,MEMADD,FRAMECOPY,DECFLAGS,LOOPBOUNDS,INTCMP,FIELDS,SCALED}
cmake --build build/runner --target tier0-run tier0-alloc-test -j1
build/runner/tier0-alloc-test >build/fast/faults.log
tail -1 build/fast/faults.log
printf '#!/bin/bash\nexec "%s" -x64 "$@"\n' "$runner" >build/fast/run-x64
chmod +x build/fast/run-x64
(
  export MARMOT_TIER0_MOVECHECK=1 MARMOT_TIER0_ALLOCCHECK=1 MARMOT_STACKMAPS=1
  export MARMOT_TIER0_INTCMP=1 MARMOT_TIER0_FIELDS=1 MARMOT_TIER0_SCALED=1
  sh backend/tier0/test/run.sh build/fast/run-x64 "$LLVM_BIN" "$(seq -s ' ' 1 20)"
  python3 -u build/alloc-proof.py >build/fast/coverage.log
  grep '^SUMMARY' build/fast/coverage.log
)
PYTHONPATH=build/fast python3 -u - <<'PY'
from measure import *
from native import link, measure

opts = 'FOLDLOAD CMPBYTE MEMADD FRAMECOPY DECFLAGS LOOPBOUNDS'.split()
first = 'TIEBACK CMP32 TIEFP EDGEFALL'.split()
# Retained inputs start after Go code generation. Measure the front-end
# integer and string changes separately with freshly built applications.
third = 'INTCMP FIELDS SCALED'.split()
modes = {'base': dict.fromkeys(first + opts, 0),
         'round1': dict.fromkeys(opts, 0),
         'round2': {},
         'round3': dict.fromkeys(third, 1)}
def compile_main(tag, src):
    env = {**os.environ, **check, **{'MARMOT_TIER0_' + k: str(v) for k, v in modes[tag].items()}}
    env['TIER0_MIR_WHY'] = '1'
    res = cmd([run, '-x64', src, 'user.o', 'rest.mlir', 'user.o.pcln'],
              env=env, stdout=-1, stderr=-1, text=True)
    if ' 0 fallbacks' not in res.stdout or 'mir fallback' in res.stderr:
        raise RuntimeError(res.stdout + res.stderr)
    shutil.copyfile('user.o', tag + '.o')
    shutil.copyfile('user.o.pcln', tag + '.pcln')
    with open(tag + '.s', 'w') as out:
        cmd([llvm/'llvm-objdump', '-dr', '--no-show-raw-insn', 'user.o'], stdout=out)

print('Program                  Base       Round 1       Round 2       Round 3     Saved')
ratios = []
for name in programs:
    os.chdir(base/name)
    # The text export expands go.init but drops source locations. Keep the
    # original LLVM dialect functions so MEMADD sees the real Go lines.
    globals_re = r'(?ms)^  llvm\.mlir\.global .*?(?=^  llvm\.|^\})'
    expanded = ''.join(re.findall(globals_re, P('user.mlir').read_text()))
    front = re.sub(globals_re, '', P('front.mlir').read_text())
    P('located.mlir').write_text(front.replace('module {\n', 'module {\n' + expanded, 1))
    for tag in modes:
        compile_main(tag, 'located.mlir')
        if name == 'histogram' and tag == 'round2':
            assert re.search(r'addq\s+\$0x1, [^\n(]*\(', P('round2.s').read_text()), 'histogram did not fold'
        link(tag)
    rows = {tag: [] for tag in modes}
    tags = list(modes)
    for i in range(3):
        for tag in tags[i:] + tags[:i]:
            rows[tag].append(measure(tag))
    a, b, c, d = (statistics.median(row) for row in rows.values())
    print(f'{name:16} {a:12} {b:13} {c:13} {d:13} {1-d/a:9.2%}')
    ratios.append((b/a, c/a, d/a, d/c))
for title, col in zip(('Round 1', 'Round 2', 'Round 3', 'Additional'), zip(*ratios)):
    print(f'{title} geometric mean reduction {1-statistics.geometric_mean(col):.2%}')

for name in ('panic_recover', 'caller_tailcall', 'preempt_alloc'):
    os.chdir(base/name)
    compile_main('round3', 'check.mlir')
    if name == 'preempt_alloc':
        app = link('round3', False)
        env = dict(os.environ, GOMAXPROCS='1', MARMOT_ASYNCPREEMPT='1', PREEMPT_ALLOC_CHILD='1')
        for _ in range(20):
            res = cmd([app], stdout=-1, stderr=-2, timeout=30, env=env)
            if res.stdout != P('ref').read_bytes():
                raise RuntimeError(res.stdout)
    else:
        link('round3')
    print(name, 'passed')
PY
