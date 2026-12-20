package main

import (
	"fmt"
	"strings"
)

// Fifth generator (with -ext3): package variables with initializers, for MARMOT_DEADINIT (it drops
// the initializers that nothing reads) and MARMOT_MAPLIT_ALL (map literals with constant keys
// fold their constant entries, and an init load of a static package variable is a static
// value). The initializers read each other and call a function, some map entries are not
// constant, and main reads a random part of them, so a dropped initializer that something
// reads, or a wrong static map, changes the output.

// dataDecls emits the package variables and returns the statements of main that read some of
// them. The others are dead.
func (g *gen) dataDecls() []string {
	c := func() int { return 1 + g.r.Intn(90) }
	g.emit("func ddf(x int) int { return x*x + 3 }")
	g.emit("")
	g.emit("var dd0 = ddf(%d)", c())
	g.emit("var dd1 = dd0*%d + %d", c(), c())
	g.emit("var dd2 = [3]int{dd1, %d, dd0}", c())
	g.emit("var dd3 = struct{ a, b int }{dd0 + %d, %d}", c(), c())
	n := 3 + g.r.Intn(10)
	var kv []string
	for i := range n {
		if g.r.Intn(4) == 0 {
			kv = append(kv, fmt.Sprintf("%q: dd%d", fmt.Sprintf("k%d", i), g.r.Intn(2))) // not constant
		} else {
			kv = append(kv, fmt.Sprintf("%q: %d", fmt.Sprintf("k%d", i), c()))
		}
	}
	g.emit("var dd4 = map[string]int{%s}", strings.Join(kv, ", "))
	var kv2 []string
	key := 0
	for i := range n {
		k := i*100 + g.r.Intn(90)
		if i == n/2 {
			key = k
		}
		kv2 = append(kv2, fmt.Sprintf("%d: %q", k, fmt.Sprintf("v%d", i)))
	}
	g.emit("var dd5 = map[int]string{%s}", strings.Join(kv2, ", "))
	g.emit("var dd6 = [2]int{%d, %d}", c(), c())
	g.emit("var dd7 = dd6")
	g.emit("var dd8 = dd4[%q] + len(dd5)", fmt.Sprintf("k%d", g.r.Intn(n)))
	g.emit("var dd9 = map[[2]int]int{{1, 2}: %d, {3, 4}: %d}", c(), c())
	g.emit("")
	// Map literals in a function, with updates right after them that look like part of the
	// literal in SSA: ddUpd updates a key of the literal with a run-time value before the last
	// constant update, and ddRead reads the map before its last update.
	var kv3 []string
	for i := range 9 {
		kv3 = append(kv3, fmt.Sprintf("%q: %d", fmt.Sprintf("k%d", i), c()))
	}
	g.emit("func ddUpd(x int) map[string]int {")
	g.emit("\tm := map[string]int{%s}", strings.Join(kv3, ", "))
	g.emit("\tm[%q] = x", fmt.Sprintf("k%d", g.r.Intn(9)))
	g.emit("\tm[\"k9\"] = %d", c())
	g.emit("\treturn m")
	g.emit("}")
	g.emit("")
	g.emit("func ddRead() int {")
	g.emit("\tm := map[string]int{%s}", strings.Join(kv3, ", "))
	g.emit("\tr := m[%q]", fmt.Sprintf("k%d", g.r.Intn(9)))
	g.emit("\tm[\"k9\"] = %d", c())
	g.emit("\treturn r*100 + len(m)")
	g.emit("}")
	g.emit("")
	cands := []string{"dd0", "dd1", "dd2[0]", "dd2[2]", "dd3.a", "dd3.b",
		fmt.Sprintf("dd4[%q]", fmt.Sprintf("k%d", g.r.Intn(n))), "len(dd4)",
		fmt.Sprintf("dd5[%d]", key), "len(dd5)", "dd7[1]", "dd8", "dd9[[2]int{3, 4}]",
		fmt.Sprintf("ddUpd(dd0)[%q]", fmt.Sprintf("k%d", g.r.Intn(9))), "ddRead()"}
	var reads []string
	for _, x := range cands {
		if g.r.Intn(2) == 0 {
			reads = append(reads, x)
		}
	}
	if len(reads) == 0 {
		reads = append(reads, cands[g.r.Intn(len(cands))])
	}
	return []string{fmt.Sprintf("println(\"dd\", %s)", strings.Join(reads, ", "))}
}
