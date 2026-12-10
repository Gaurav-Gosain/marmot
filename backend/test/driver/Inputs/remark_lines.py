#!/usr/bin/env python3
"""Lists remarks that the backend writes to llvm::errs() piece by piece.

The backend runs modules on a thread pool, and errs() is unbuffered: each <<
is a write of its own, so the pieces of two threads' remark lines
interleave, and the driver, which keeps only lines that start with "loops: "
or "gpu: ", loses them. A remark goes through marmot::RemarkLine
(marmot/Loops/RemarkLine.h), which writes the whole line at once.

Usage: remark_lines.py DIR... prints one line per such statement and a
total.
"""
import os, re, sys

# errs() followed by a remark prefix in the same statement.
BAD = re.compile(r'errs\(\)\s*<<\s*(?:"[^"]*"\s*<<\s*)*"(?:loops|gpu): ')

bad = 0
for d in sys.argv[1:]:
    for root, dirs, files in os.walk(d):
        dirs.sort()
        for f in sorted(files):
            if not f.endswith((".cpp", ".h", ".c")):
                continue
            p = os.path.join(root, f)
            src = open(p, encoding="utf-8", errors="replace").read()
            for m in BAD.finditer(src):
                line = src.count("\n", 0, m.start()) + 1
                bad += 1
                print("%s:%d: remark written to errs() piece by piece" % (os.path.relpath(p, d), line))
print("remark-lines: %d statements" % bad)
