package main

// Keep each observation independent so the reducer can drop whole experiments.
// Inputs come from the random statements in main.
func (g *gen) langCalls() {
	for exit, label := range []string{"continue", "break", "return", "goto", "inner", "exhaust"} {
		g.emit(`println("lang-range-%s", langRange(int64(%s), %d))`, label, g.anyVar(), exit)
	}
}

// Exercise the yield protocol on exhaustion and on five different early exits.
// Defers belong to langRange, even when control leaves the loop via the iterator.
func (g *gen) langRange() {
	n := 4 + g.r.Intn(6)
	stop := 1 + g.r.Intn(n-2)
	g.emit(`
func langRange(x int64, exit int) (total int64) {
	calls := 0
	defer func() { total += int64(calls) }()
	iter := func(yield func(int, %[1]s) bool) {
		for i := 0; i < %[2]d; i++ {
			calls++
			if !yield(i, %[1]s(x + int64(i)*%[3]d)) {
				return
			}
		}
	}
outer:
	for pass := 0; pass < 2; pass++ {
		for i, v := range iter {
			defer func(w %[1]s) { total = total*31 + int64(w) }(v)
			if i == %[4]d {
				continue
			}
			total += int64(v) ^ int64(pass)
			if i == %[5]d {
				switch exit {
				case 0:
					continue outer
				case 1:
					break outer
				case 2:
					return total + 7
				case 3:
					goto done
				}
				if exit == 4 {
					break
				}
			}
		}
		total += 11
	}
	total ^= 13
done:
	return total + 17
}
`, types[g.r.Intn(len(types))].typ, n, 1+g.r.Intn(31), g.r.Intn(stop), stop)
}
