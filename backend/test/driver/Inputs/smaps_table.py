# smaps_table.py TABLE: the functions of a marmot pc table (version 4 or 6)
# that have stack maps: name, number of maps, number of sites (version 6: and
# the number of sites with candidates).
import struct, sys

t = open(sys.argv[1], "rb").read()
i = t.find(b"MRMTPCLN")
if i < 0:
    sys.exit("no table")
t = t[i:]
r32 = lambda o: struct.unpack_from("<I", t, o)[0]
ver, nf = r32(8), r32(12)
func_off, pkg_off, str_off = r32(36), r32(48), r32(56)
print("table version %d" % ver)
if ver < 4:
    sys.exit()
nsm, idx_off, sm_off = r32(72), r32(76), r32(80)


def cstr(o):
    return t[str_off + o:t.index(b"\0", str_off + o)]


def uv(buf, p):
    x = s = 0
    while True:
        c = buf[p]
        p += 1
        x |= (c & 0x7F) << s
        s += 7
        if c < 0x80:
            return x, p


def fname(rec_off):
    rec = cstr(rec_off)
    k, p = uv(rec, 0)
    pk = cstr(r32(pkg_off + 4 * (k - 1))).decode() if k else ""
    return pk + rec[p:].decode()


for a in range(nsm):
    fn, o = r32(idx_off + 8 * a), r32(idx_off + 8 * a + 4)
    p = sm_off + o
    nm, p = uv(t, p)
    for _ in range(nm):
        nw, p = uv(t, p)
        p += (nw + 7) // 8
    ns, p = uv(t, p)
    nc = 0
    for _ in range(ns):
        _, p = uv(t, p)
        _, p = uv(t, p)
        if ver == 6:
            c, p = uv(t, p)
            nc += c != 0
    extra = " cand %d" % nc if ver == 6 else ""
    print("%s maps %d sites %d%s" % (fname(r32(func_off + 12 * fn + 4)), nm, ns, extra))
