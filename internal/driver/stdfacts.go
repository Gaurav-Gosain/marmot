package driver

import (
	"encoding/json"
	"os"
	"slices"

	"github.com/Gaurav-Gosain/marmot/internal/loader"
)

// StdFactsEnv names a file where an incremental build writes, for every
// package of the program, its imports and the reflect facts that set the
// program flags (progFlags). The program flags are in every module key, so
// cached std modules serve only programs with the same flags. marmot
// install-std sets this on the build of its all-std program (whose flags are
// ke=true rc=true: text/template and net/rpc look up methods) and reads the
// file to choose the std packages of a second program without those facts,
// whose modules then serve programs with ke=false rc=false hr=true, and of a
// third without package reflect too, for ke=false rc=false hr=false. Internal: set
// by install-std only, not a user switch, and it does not change the build.
const StdFactsEnv = "MARMOT_INSTALLSTD_FACTS"

// StdFact is one package's entry in the StdFactsEnv file.
type StdFact struct {
	Imports      []string `json:",omitempty"` // package paths of the direct imports
	MethodLookup bool     `json:",omitempty"`
	ReflectCall  bool     `json:",omitempty"`
}

// writeStdFacts writes the StdFactsEnv file of a loaded program.
func writeStdFacts(path string, lp *loader.Program) error {
	out := map[string]StdFact{}
	for _, p := range lp.All {
		var f StdFact
		for _, d := range p.Imports {
			f.Imports = append(f.Imports, d.PkgPath)
		}
		slices.Sort(f.Imports)
		if ip := lp.Incremental[p.PkgPath]; ip != nil && ip.Facts != nil {
			f.MethodLookup, f.ReflectCall = ip.Facts.MethodLookup, ip.Facts.ReflectCall
		}
		out[p.PkgPath] = f
	}
	data, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return loader.WriteAtomic(path, data)
}

// ReadStdFacts reads a StdFactsEnv file.
func ReadStdFacts(path string) (map[string]StdFact, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var facts map[string]StdFact
	if err := json.Unmarshal(data, &facts); err != nil {
		return nil, err
	}
	return facts, nil
}
