#!/usr/bin/env python3
"""Checks that every stack map site of a pc table fragment is a call return
address in the disassembly: smaps_sites.py FRAGMENT OBJDUMP_OUTPUT.

Prints one line per function with sites: "<name> sites <n> ok", or
"<name> site <offset> is not after a call" for each bad site."""
import re, sys

frag, dis = sys.argv[1], sys.argv[2]
sites = {}
cur = None
for line in open(frag):
    f = line.rstrip("\n").split("\t")
    if f[0] == "F":
        cur = f[2]
    elif f[0] == "S" and cur is not None:
        sites.setdefault(cur, []).append(int(f[1]))

rets = {}  # function -> return offsets
fn, start, prev_call = None, 0, False
for line in open(dis):
    m = re.match(r"^([0-9a-f]+) <(.+)>:$", line)
    if m:
        fn, start, prev_call = m.group(2), int(m.group(1), 16), False
        rets.setdefault(fn, set())
        continue
    m = re.match(r"^\s+([0-9a-f]+):\s+(\S+)", line)
    if not m or fn is None:
        continue
    addr, op = int(m.group(1), 16), m.group(2)
    if prev_call:
        rets[fn].add(addr - start)
    prev_call = op.startswith("call") or op in ("bl", "blr")

for name in sorted(sites):
    bad = [s for s in sites[name] if s not in rets.get(name, set())]
    for s in bad:
        print("%s site %d is not after a call" % (name, s))
    if not bad:
        print("%s sites %d ok" % (name, len(sites[name])))
