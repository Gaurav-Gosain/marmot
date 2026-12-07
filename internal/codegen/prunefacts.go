package codegen

import (
	"fmt"
	"go/types"
	"os"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
)

// Method pruning facts (MARMOT_PRUNE_METHODS=1). A separate build compiles
// each package without the whole program, so every method table entry
// points at its method (methodLive is true for all) and the linker keeps
// every method of every type with a descriptor. With this switch each
// wasm module records, in the data symbol marmot.prune.facts, the facts the whole program
// analysis (computeUsedMethods) takes from its code: the interface methods
// it calls, by name and signature descriptor, and whether it looks methods
// up through reflect. The link step reads the facts of all objects and cuts
// the method table entries no object calls, as a whole program build
// leaves them nil.

// pruneFactsHeader starts the facts of a module; the lines after it are
// "ke" (a reflect method lookup: keep every exported method), "rc"
// (reflect.Value.Call: keep the method value wrappers) and one line per
// interface method called: its name, a tab, the symbol of its signature's
// type descriptor (the mtyp of method table entries).
const pruneFactsHeader = "marmot.prune.v1"

func pruneFactsOn() bool { return os.Getenv("MARMOT_PRUNE_METHODS") == "1" }

// scanPruneFacts adds the facts of fn's code to the module's. The facts
// cover every function the module compiles, a superset of the reachable
// code computeUsedMethods scans, so the cut keeps at least its methods.
// computeUsedMethods keeps every exported method once a reflect method
// lookup is reachable: called, named as a value, or reached through an
// interface (reflect.Type.Method calls (*rtype).Method). Every interface
// call of a method named Method or MethodByName therefore counts as one.
func (m *moduleGen) scanPruneFacts(fn *ssa.Function) {
	if m.pruneInvokes == nil {
		m.pruneInvokes = map[string]bool{}
	}
	var ops []*ssa.Value
	for _, b := range fn.Blocks {
		for _, instr := range b.Instrs {
			if c, ok := instr.(ssa.CallInstruction); ok && c.Common().IsInvoke() {
				mt := c.Common().Method
				m.pruneInvokes[m.invokeFact(mt)] = true
				if mt.Name() == "Method" || mt.Name() == "MethodByName" {
					m.pruneKE = true
				}
			}
			ops = instr.Operands(ops[:0])
			for _, o := range ops {
				if o == nil {
					continue
				}
				f, ok := (*o).(*ssa.Function)
				if !ok {
					continue
				}
				if m.p.isReflectMethodLookup(f) {
					m.pruneKE = true
				}
				if f.Pkg != nil && f.Pkg.Pkg.Path() == "reflect" && (f.Name() == "Call" || f.Name() == "CallSlice") {
					m.pruneRC = true
				}
			}
		}
	}
}

// invokeFact is the fact line of a call of interface method fn.
func (m *moduleGen) invokeFact(fn *types.Func) string {
	return methodName(fn) + "\t" + m.p.typeSym(types.Unalias(stripRecv(fn.Type().(*types.Signature))))
}

// pruneFactsText is the module's facts as the section holds them.
func (m *moduleGen) pruneFactsText() string {
	var b strings.Builder
	b.WriteString(pruneFactsHeader + "\n")
	if m.pruneKE {
		b.WriteString("ke\n")
	}
	if m.pruneRC {
		b.WriteString("rc\n")
	}
	keys := make([]string, 0, len(m.pruneInvokes))
	for k := range m.pruneInvokes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(k + "\n")
	}
	return b.String()
}

// emitPruneFacts writes the module's facts into the data symbol
// marmot.prune.facts, kept in the object by llvm.compiler.used; the link
// pass finds it by its header (pruneFactsHeader): a module merged with
// others renames it with a suffix, and the backend's split of a large
// module names local constants by their contents. wasm-ld drops it, since
// no code reads it. It has no section
// of its own: the dev back end (tier0) places only plain globals.
func (m *moduleGen) emitPruneFacts() {
	if !m.p.pruneFacts {
		return
	}
	s := m.pruneFactsText()
	fmt.Fprintf(&m.defs, "  llvm.mlir.global internal constant @marmot.prune.facts(%s) {addr_space = 0 : i32, alignment = 1 : i64} : !llvm.array<%d x i8>\n",
		mlir.Quote(s), len(s))
	m.compilerUsed = append(m.compilerUsed, cAddr("marmot.prune.facts"))
}
