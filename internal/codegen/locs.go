package codegen

import (
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Source locations. Every op of a function and the function
// itself carry loc("/abs/file.go":line:col) through #locN aliases defined
// before the module, so the backend can emit DWARF line tables and
// marmot-pcln can build the pc -> function, file:line table for
// tracebacks. Instructions without a position take the last position seen
// in the function. MARMOT_NO_LOCS=1 turns locations off. Optimized builds
// give every location column 1 (Options.LineLocs, set by the driver;
// MARMOT_LOC_COLS=1 keeps columns): on tuios -O 2 about half of the location
// aliases differ only by column.

var locsOff = os.Getenv("MARMOT_NO_LOCS") != ""

// loc returns the " loc(#locN)" suffix for pos, or "".
func (m *moduleGen) loc(pos token.Pos) string {
	if locsOff || !pos.IsValid() {
		return ""
	}
	if pos == m.locLast {
		return m.locLastRef
	}
	if n, ok := m.locPos[pos]; ok {
		m.locLast, m.locLastRef = pos, m.locRef[n]
		return m.locLastRef
	}
	tf := m.locTF
	if tf == nil || int(pos) < tf.Base() || int(pos) > tf.Base()+tf.Size() {
		if tf = m.p.fset.File(pos); tf == nil {
			return ""
		}
		m.locTF = tf
	}
	own := true
	if m.p.opts.Separate {
		ok, o := m.locAllowed(tf)
		if !ok {
			return ""
		}
		own = o
	}
	p := tf.Position(pos)
	if p.Filename == "" {
		return ""
	}
	if !own || m.p.opts.LineLocs {
		// Another package's position: loaded from export data it has
		// lines only, so use the line alone whatever the load.
		p.Column = 1
	}
	if p.Filename != m.locName {
		q, ok := m.locFiles[p.Filename]
		if !ok {
			name := m.p.locFile(p.Filename)
			// MLIR unquotes the name before either tier writes a P record.
			// Diagnose at the physical position, outside the directive.
			if m.p.opts.PCFragments && strings.ContainsAny(name, "\r\n") {
				m.errorf(&Error{Pos: tf.PositionFor(pos, false), Msg: "the source filename contains a line break. Use a filename on one line."})
			}
			if m.p.opts.RelativeLines && strings.HasPrefix(name, RelativeFilePrefix) {
				name = LiteralFilePrefix + name
			}
			q = strconv.Quote(name)
			if m.locFiles == nil {
				m.locFiles = map[string]string{}
			}
			m.locFiles[p.Filename] = q
		}
		m.locName, m.locQuoted = p.Filename, q
	}
	key := locKey{m.locQuoted, p.Line, p.Column}
	if r := m.relative; r != nil && pos >= r.start && pos < r.end && p.Line >= r.line {
		key.file = strconv.Quote(r.id)
		key.line -= r.line - 1
	}
	n, ok := m.locs[key]
	if !ok {
		if m.locs == nil {
			m.locs = map[locKey]int{}
			m.locPos = map[token.Pos]int{}
		}
		n = len(m.locs)
		m.locs[key] = n
		ref := " loc(#loc" + strconv.Itoa(n) + ")"
		m.locRef = append(m.locRef, ref)
		d := &m.locDefs
		d.WriteString(ref[5 : len(ref)-1])
		d.WriteString(" = loc(")
		d.WriteString(key.file)
		d.WriteByte(':')
		d.WriteString(strconv.Itoa(key.line))
		d.WriteByte(':')
		d.WriteString(strconv.Itoa(key.col))
		d.WriteString(")\n")
	}
	m.locPos[pos] = n
	m.locLast, m.locLastRef = pos, m.locRef[n]
	return m.locLastRef
}

// locAllowed reports whether a module of separate compilation may carry
// positions in tf: its own package's files and those of packages whose API
// exposes generic code, whose source is in the module's key (instances of
// it are compiled here). A position elsewhere (a wrapper of another package's
// method) would go stale when that package's lines move but not its API.
func (m *moduleGen) locAllowed(tf *token.File) (ok, own bool) {
	path := m.p.opts.FilePkgs[tf.Name()]
	if path == "" {
		return false, false
	}
	own = m.pkg != nil && path == m.pkg.Pkg.Path()
	return own || m.p.genericPkg[path], own
}

// locKey is a location: quoted file name, line and column.
type locKey struct {
	file      string
	line, col int
}

// opLoc is the location suffix for the op being emitted.
func (f *funcGen) opLoc() string {
	if f.curPos.IsValid() {
		f.lastPos = f.curPos
	}
	if f.wrapperNoLocs() {
		return ""
	}
	return f.m.loc(f.lastPos)
}

// wrapperNoLocs: in separate compilation a synthetic function that is not
// an instance (a wrapper of another package's method, a bound method)
// carries no positions. They would come from the wrapped declaration, which
// export data keeps less exactly than source, so the module would differ
// with how that package was loaded.
func (f *funcGen) wrapperNoLocs() bool {
	return f.m.p.opts.Separate && f.fn != nil && f.fn.Synthetic != "" && f.fn.Origin() == nil
}

// locFile maps a file in the merged GOROOT (a symlink) to the file it
// links to, so tracebacks name $GOROOT/src/... or lib/src/... as the
// source really is.
func (p *Program) locFile(name string) string {
	if r, ok := p.opts.FileNames[name]; ok {
		return r
	}
	if p.opts.TrimDirs != nil {
		// a //line name that is no source file of the program
		return trimDir(p.opts.TrimDirs, name)
	}
	if p.opts.MergedGOROOT == "" || !strings.HasPrefix(name, p.opts.MergedGOROOT+string(os.PathSeparator)) {
		return name
	}
	if r, ok := p.locFiles.Load(name); ok {
		return r.(string)
	}
	r := name
	if t, err := filepath.EvalSymlinks(name); err == nil {
		r = t
	}
	if r != name && isStockCopy(r) {
		// A lib/src copy of a stock file (only its build line differs)
		// keeps the stock file's name, so the program is the same as with
		// the stock file and tracebacks name what gc names.
		if real := p.realGOROOT(); real != "" {
			stock := filepath.Join(real, strings.TrimPrefix(name, p.opts.MergedGOROOT+string(os.PathSeparator)))
			if _, err := os.Stat(stock); err == nil {
				r = stock
			}
		}
	}
	p.locFiles.Store(name, r)
	return r
}

// trimDir names file f by the nearest directory of dirs (Options.TrimDirs)
// that holds it, or returns f when no directory holds it (gc's -trimpath
// keeps such a name too).
func trimDir(dirs map[string]string, f string) string {
	for d := filepath.Dir(f); ; d = filepath.Dir(d) {
		if to, ok := dirs[d]; ok {
			rel, err := filepath.Rel(d, f)
			if err != nil {
				return f
			}
			if to == "" {
				return filepath.ToSlash(rel)
			}
			return to + "/" + filepath.ToSlash(rel)
		}
		if filepath.Dir(d) == d {
			return f
		}
	}
}

// stockCopyMark marks a lib/src file that is a stock file with only its
// //go:build line changed (internal/loader's TestStockCopies checks them).
const stockCopyMark = "// marmot: a copy of the stock file except its build line"

// isStockCopy reports whether the file at path carries stockCopyMark in its
// header.
func isStockCopy(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [512]byte
	n, _ := io.ReadFull(f, buf[:])
	return strings.Contains(string(buf[:n]), stockCopyMark+"\n")
}

// realGOROOT is the GOROOT the merged one links to: every entry of the
// merged GOROOT but src is a symlink into it.
func (p *Program) realGOROOT() string {
	p.realRootOnce.Do(func() {
		ents, err := os.ReadDir(p.opts.MergedGOROOT)
		if err != nil {
			return
		}
		for _, e := range ents {
			if e.Name() == "src" || e.Type()&os.ModeSymlink == 0 {
				continue
			}
			if t, err := filepath.EvalSymlinks(filepath.Join(p.opts.MergedGOROOT, e.Name())); err == nil {
				p.realRoot = filepath.Dir(t)
				return
			}
		}
	})
	return p.realRoot
}
