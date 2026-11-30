# threads-dialects.mlir: every place that turns on multithreading of an
# MLIR context (enableMultithreading) loads all dialects first
# (loadAllAvailableDialects in the 25 lines before it). A dialect loaded
# lazily from a thread races with the others: the backend crashed in
# getOrLoadDialect in the tier0 reader. Usage: threads_dialects.py ROOT
import os, re, sys
root = sys.argv[1]
sites = bad = 0
for d in ("backend/lib", "backend/tier0", "backend/tools"):
    for dp, _, fs in os.walk(os.path.join(root, d)):
        for f in fs:
            if not f.endswith(".cpp"):
                continue
            path = os.path.join(dp, f)
            lines = open(path, errors="replace").read().split("\n")
            for i, l in enumerate(lines):
                if re.search(r"enableMultithreading\(\)", l) and not l.strip().startswith("//"):
                    sites += 1
                    if not any("loadAllAvailableDialects()" in x for x in lines[max(0, i - 25):i]):
                        bad += 1
                        print("%s:%d: enableMultithreading without loadAllAvailableDialects before it" % (os.path.relpath(path, root), i + 1))
print("threads-dialects: %d sites, %d problems" % (sites, bad))
sys.exit(1 if bad or sites < 3 else 0)
