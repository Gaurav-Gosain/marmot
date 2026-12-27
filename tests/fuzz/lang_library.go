package main

import "fmt"

// Cycle independently through library operations and layouts. A new layout
// changes the ABI of callbacks as well as the generic bodies that call them.
var langLibraries = []struct{ pkg, body string }{
	{"", `
	less := func(a, b langElement) int { return cmp.Compare(langKey(a), langKey(b)) }
	slices.SortFunc(s, less)
	i, found := slices.BinarySearchFunc(s, langMake(target), less)
	if found { sum += i + 7 }
`},
	{"", `
	slices.SortStableFunc(s, func(a, b langElement) int {
		return cmp.Compare(langKey(a) & 1, langKey(b) & 1)
	})
	s = slices.Insert(s, 1, s[2:4]...)
	s = slices.Delete(s, 2, 3)
	slices.Reverse(s)
	s = slices.Compact(s)
`},
	{"maps", `
	m := make(map[int]langElement)
	for i, v := range s { m[i] = v }
	copy := maps.Collect(maps.All(maps.Clone(m)))
	maps.DeleteFunc(copy, func(k int, v langElement) bool { return k == target })
	// Sort keys and only add values. No observation depends on map order.
	for _, k := range slices.Sorted(maps.Keys(copy)) { sum = sum*17 + k }
	for _, v := range slices.Collect(maps.Values(copy)) { sum += langKey(v) }
`},
	{"iter", `
	next, stop := iter.Pull(slices.Chunk(s, 2))
	defer stop()
	for i := 0; i <= target; i++ {
		chunk, ok := next()
		if !ok { break }
		for _, v := range chunk { sum = sum*13 + langKey(v) }
	}
`},
	{"sync/atomic", `
	var p atomic.Pointer[langElement]
	p.Store(&s[0])
	once := sync.OnceValue(func() langElement {
		return *p.Swap(&s[target])
	})
	a := once()
	b := once()
	sum += langKey(a)*31 + langKey(b)*17 + langKey(*p.Load())
`},
}

func (g *gen) langLibrary(seed int64, body string) {
	// Each type is comparable. Even interface payloads have comparable
	// dynamic types, so Compact cannot panic on an unhashable value.
	var typ, makeValue, key, guard string
	switch uint64(seed) % 9 {
	case 0:
		typ, makeValue, key = "struct{}", "struct{}{}", "0"
	case 1:
		typ, makeValue, key = "byte", "byte(k)", "int(v)"
	case 2:
		typ, makeValue, key = "*int", "&k", "*v"
	case 3:
		typ, makeValue, key = "string", "string(rune(65+k))", "int(v[0])-65"
	case 4:
		typ, makeValue, key = "any", "k", "v.(int)"
	case 5:
		typ, makeValue = "float64", "float64(k)/float64(min(k, 1))"
		// Never convert NaN to int.
		guard, key = "if v != v { return -1 }\n\t", "int(v)"
	case 6:
		typ, makeValue, key = "struct{ P *int; S string }", "langElement{&k, string(rune(65+k))}", "*v.P + int(v.S[0])-65"
	default:
		n := 200
		if uint64(seed)%9 != 7 {
			n = 1 + g.r.Intn(200)
		}
		typ = fmt.Sprintf("[%d]byte", n)
		makeValue, key = "langElement{byte(k)}", "int(v[0]) + int(v[len(v)-1])"
	}
	g.emit(`
type langElement = %s
func langMake(k int) langElement { return %s }
func langKey(v langElement) int {
	%sreturn %s
}

var langSaved *langElement

func langLibrary(x int64) int {
	target := cmp.Or(int(x & 3), %d)
	s := []langElement{langMake(3), langMake(0), langMake(2), langMake(2), langMake(1)}
	sum := 0
	index := slices.IndexFunc(s, func(v langElement) (match bool) {
		if langSaved == nil {
			langSaved = &v
			defer func() {
				if recover() == target { sum += langKey(*langSaved) }
			}()
			var pcs [4]uintptr
			if runtime.Callers(0, pcs[:]) > 0 { sum += 5 }
			runtime.GC()
			panic(target)
		}
		return langKey(v) == target
	})
	sum += index
%s
	for _, v := range s { sum = sum*37 + langKey(v) }
	return sum
}
`, typ, makeValue, guard, key, 1+g.r.Intn(3), body)
}
