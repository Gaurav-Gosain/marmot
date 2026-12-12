package driver

import (
	_ "embed"
	"strings"
)

// outputMJS is the output module that the workers and web glue share
// (glue/output.mjs).
//
//go:embed glue/output.mjs
var outputMJS string

// glueImport is the line of the workers and web glue that imports the
// output module. The file loads as it is from the repository (the node
// tests import it); a build puts the module in its place, so the glue that
// marmot writes is one file.
const glueImport = "import { outputLines } from \"../glue/output.mjs\"; // marmot:output\n"

// withGlue returns src with its glueImport line replaced by the output
// module, as a plain function. It panics when src has no such line, so an
// embedded file without one fails every build of its target.
func withGlue(src string) []byte {
	const mark = glueImport
	if strings.Count(src, mark) != 1 {
		panic("glue: no single " + strings.TrimSpace(mark) + " line")
	}
	return []byte(strings.Replace(src, mark, strings.Replace(outputMJS, "export function", "function", 1), 1))
}
