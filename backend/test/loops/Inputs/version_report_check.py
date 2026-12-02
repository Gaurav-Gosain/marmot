# versioning-report.mlir: checks the shape of a -loops-version-report file.
import json
import sys

kinds = set()
n = 0
for line in open(sys.argv[1]):
    o = json.loads(line)
    n += 1
    ids = {e["id"] for e in o["exprs"]}
    assert ids == set(range(len(o["exprs"]))), "expr ids are not 0..n-1"

    def ref(x, what):
        assert isinstance(x, int) and (x in ids or x == -1), f"{o['func']}: {what}: bad id {x}"

    for e in o["exprs"]:
        assert e["op"] in ("const", "sym", "add", "mul", "other"), e
        for a in e.get("args", []):
            ref(a, "expr arg")
            assert a < e["id"], "args come before their expr"
    ref(o["btc"], "btc")
    for c in o["conds"]:
        ref(c["lhs"], "cond lhs")
        ref(c["rhs"], "cond rhs")
    exits = 0
    for ch in o["checks"]:
        kinds.add(ch["kind"])
        assert ch["kind"] in ("slt", "sle", "ult", "ule", "ne", "nil", "nez", "stride", "inv"), ch["kind"]
        if not ch.get("growth"):
            exits += 1
            assert ch["panic"], "a dropped check names its panic"
        for c in ch["conds"]:
            assert 0 <= c < len(o["conds"])
        for side in ("x", "y"):
            s = ch.get(side)
            if s is None:
                continue
            if "aff" in s:
                a = s["aff"]
                for k in ("value", "lo", "hi", "coef", "mn", "mx"):
                    ref(a[k], side + "." + k)
                assert a["coefSign"] in ("zero", "pos", "neg", "rtsign")
                assert len(a["terms"]) <= 4
                for t in a["terms"]:
                    ref(t["step"], "term step")
                    ref(t["count"], "term count")
                    assert t["sign"] in ("nonneg", "nonpos", "check")
                if a["coefSign"] in ("pos", "neg") and a["terms"]:
                    want = "nonneg" if a["coefSign"] == "pos" else "nonpos"
                    assert a["terms"][-1]["sign"] == want, "the (coef, btc) term has coef's sign"
    for p in o["pruned"]:
        assert 0 <= p["cond"] < len(o["conds"]) and 0 <= p["by"] < len(o["conds"])
    assert o["panics"]["original"] - o["panics"]["fast"] == exits, (o["func"], o["panics"], exits)
print("report ok:", n, "loops", " ".join(sorted(kinds)))
