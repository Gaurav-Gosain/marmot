//go:build !(marmot_web && wasip1)

package webgl

import "errors"

// GetContext fails outside a web page: build with -target web.
func GetContext(selector string) (Context, error) {
	return Context{}, errors.New("webgl: the program does not run in a web page (build with -target web)")
}
