// A program that reads unicode's package maps: their initializers
// must stay when dead initializer removal is on.
package main

import "unicode"

func main() {
	println(len(unicode.Categories) > 30, unicode.Is(unicode.Categories["Lu"], 'A'))
	println(unicode.In('ж', unicode.Scripts["Cyrillic"]), len(unicode.Properties) > 30)
	println(unicode.FoldCategory["Lu"] != nil, unicode.FoldScript["Greek"] != nil)
}
