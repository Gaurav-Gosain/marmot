// Package wasmfile reads and rewrites a WebAssembly module at the section
// level: the last step of a wasip1/wasm link keeps only the exports the
// program needs, adds a producers section, and strips the names section
// for -s.
package wasmfile

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Section ids (the binary format, section 5.5).
const (
	SecCustom = 0
	SecImport = 2
	SecExport = 7
)

// Section is one section: its id and its contents (after the size).
type Section struct {
	ID   byte
	Data []byte
}

// Name is a custom section's name ("" for others).
func (s Section) Name() string {
	if s.ID != SecCustom {
		return ""
	}
	n, k, err := uleb(s.Data)
	if err != nil || k+int(n) > len(s.Data) {
		return ""
	}
	return string(s.Data[k : k+int(n)])
}

var magic = []byte{0, 'a', 's', 'm', 1, 0, 0, 0}

// Parse splits a module into its sections.
func Parse(b []byte) ([]Section, error) {
	if !bytes.HasPrefix(b, magic) {
		return nil, errors.New("not a wasm module (version 1)")
	}
	b = b[len(magic):]
	var ss []Section
	for len(b) > 0 {
		id := b[0]
		n, k, err := uleb(b[1:])
		if err != nil {
			return nil, err
		}
		start := 1 + k
		if uint64(len(b)-start) < n {
			return nil, fmt.Errorf("section %d cut short", id)
		}
		ss = append(ss, Section{id, b[start : start+int(n)]})
		b = b[start+int(n):]
	}
	return ss, nil
}

// Encode writes the sections back as a module.
func Encode(ss []Section) []byte {
	out := slices.Clone(magic)
	for _, s := range ss {
		out = append(out, s.ID)
		out = appendUleb(out, uint64(len(s.Data)))
		out = append(out, s.Data...)
	}
	return out
}

// Export is one export entry.
type Export struct {
	Name  string
	Kind  byte // 0 func, 1 table, 2 memory, 3 global, 4 tag
	Index uint64
}

// Exports decodes an export section.
func Exports(data []byte) ([]Export, error) {
	n, k, err := uleb(data)
	if err != nil {
		return nil, err
	}
	data = data[k:]
	es := make([]Export, 0, n)
	for i := uint64(0); i < n; i++ {
		l, k, err := uleb(data)
		if err != nil || k+int(l)+1 > len(data) {
			return nil, errors.New("export section cut short")
		}
		name := string(data[k : k+int(l)])
		kind := data[k+int(l)]
		idx, k2, err := uleb(data[k+int(l)+1:])
		if err != nil {
			return nil, err
		}
		es = append(es, Export{name, kind, idx})
		data = data[k+int(l)+1+k2:]
	}
	return es, nil
}

func encodeExports(es []Export) []byte {
	out := appendUleb(nil, uint64(len(es)))
	for _, e := range es {
		out = appendName(out, e.Name)
		out = append(out, e.Kind)
		out = appendUleb(out, e.Index)
	}
	return out
}

// Options says what Clean keeps and adds.
type Options struct {
	// Keep is the export names to keep; every other export is dropped.
	Keep []string
	// StripNames drops the "name" custom section and the DWARF sections
	// (.debug_*), as -s does.
	StripNames bool
	// StripDWARF drops only the DWARF sections: the names stay for
	// tracebacks (-target workers).
	StripDWARF bool
	// StripDataNames drops the data segment names (subsection 9) of the
	// name section and keeps the rest (-release). Only the link reads them
	// (RodataBounds, before binaryen); function names stay for the engine's
	// trap messages and profilers, and global names for Frames.
	StripDataNames bool
	// Producers, when set, replaces the producers section with one
	// processed-by entry per pair (tool name, version).
	Producers [][2]string
	// Features, when set, replaces the FeaturesSection custom section: one
	// line per feature that a host may look for.
	Features []string
}

// FeaturesSection is the custom section that names what the runtime of a
// module does, one feature per line, for hosts that must know (with
// WebAssembly.Module.customSections). "netpoll": a read or write of a
// non-blocking descriptor that returns EAGAIN parks the goroutine and the
// scheduler waits in poll_oneoff, so a host may return EAGAIN for stdin.
const FeaturesSection = "marmot.features"

// SIMDBackendArg is the backend argument of MARMOT_WASM_SIMD=1: wasm32 code
// with the 128-bit SIMD instructions. The page's build (internal/play
// static/run/build.js SIMD_ARG) passes the same.
const SIMDBackendArg = "-mattr=+simd128"

// RuntimeFeatures are the lines the driver writes in FeaturesSection for every
// module it links: "netpoll", runtime/core/src/netpoll.c. The docs page's
// in-browser build (internal/play/static/run/build.js FEATURES) writes the same.
var RuntimeFeatures = []string{"netpoll"}

// Clean rewrites a module as Options say.
func Clean(b []byte, o Options) ([]byte, error) {
	ss, err := Parse(b)
	if err != nil {
		return nil, err
	}
	var out []Section
	for _, s := range ss {
		switch {
		case s.ID == SecExport:
			es, err := Exports(s.Data)
			if err != nil {
				return nil, err
			}
			es = slices.DeleteFunc(es, func(e Export) bool { return !slices.Contains(o.Keep, e.Name) })
			s.Data = encodeExports(es)
		case s.ID == SecCustom && o.StripNames && (s.Name() == "name" || strings.HasPrefix(s.Name(), ".debug_")):
			continue
		case s.ID == SecCustom && o.StripDWARF && strings.HasPrefix(s.Name(), ".debug_"):
			continue
		case s.ID == SecCustom && o.StripDataNames && s.Name() == "name":
			d, err := dropNameSubsections(s.Data, nameData)
			if err != nil {
				return nil, err
			}
			s.Data = d
		case s.ID == SecCustom && s.Name() == "producers" && o.Producers != nil:
			continue
		case s.ID == SecCustom && s.Name() == FeaturesSection && o.Features != nil:
			continue
		}
		out = append(out, s)
	}
	if o.Producers != nil {
		out = append(out, producers(o.Producers))
	}
	if o.Features != nil {
		d := appendName(nil, FeaturesSection)
		for _, f := range o.Features {
			d = append(d, f+"\n"...)
		}
		out = append(out, Section{SecCustom, d})
	}
	return Encode(out), nil
}

// producers is the tool-conventions producers section with one field,
// processed-by.
func producers(tools [][2]string) Section {
	d := appendName(nil, "producers")
	d = appendUleb(d, 1)
	d = appendName(d, "processed-by")
	d = appendUleb(d, uint64(len(tools)))
	for _, t := range tools {
		d = appendName(d, t[0])
		d = appendName(d, t[1])
	}
	return Section{SecCustom, d}
}

// nameData is the name section's subsection of data segment names.
const nameData = 9

// NameSubsections returns the ids of the subsections of a name section's
// data (the custom section's name included), in order.
func NameSubsections(d []byte) ([]byte, error) {
	var ids []byte
	err := walkNames(d, func(id byte, _ []byte) { ids = append(ids, id) })
	return ids, err
}

// dropNameSubsections returns the data of a name section without the
// subsections whose id is drop.
func dropNameSubsections(d []byte, drop byte) ([]byte, error) {
	n, k, err := uleb(d)
	if err != nil || k+int(n) > len(d) {
		return nil, errors.New("name section: bad name")
	}
	out := append([]byte(nil), d[:k+int(n)]...)
	err = walkNames(d, func(id byte, sub []byte) {
		if id != drop {
			out = append(out, sub...)
		}
	})
	return out, err
}

// walkNames calls f with the id and the whole encoding (id, size, body) of
// each subsection of a name section's data.
func walkNames(d []byte, f func(id byte, sub []byte)) error {
	n, k, err := uleb(d)
	if err != nil || k+int(n) > len(d) {
		return errors.New("name section: bad name")
	}
	p := k + int(n)
	for p < len(d) {
		size, m, err := uleb(d[p+1:])
		if err != nil || p+1+m+int(size) > len(d) {
			return errors.New("name section cut short")
		}
		end := p + 1 + m + int(size)
		f(d[p], d[p:end])
		p = end
	}
	return nil
}

func appendName(b []byte, s string) []byte {
	b = appendUleb(b, uint64(len(s)))
	return append(b, s...)
}

func uleb(b []byte) (uint64, int, error) {
	var v uint64
	for i := 0; i < len(b) && i < 10; i++ {
		v |= uint64(b[i]&0x7f) << (7 * i)
		if b[i]&0x80 == 0 {
			return v, i + 1, nil
		}
	}
	return 0, 0, errors.New("bad LEB128")
}

func appendUleb(b []byte, v uint64) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			c |= 0x80
		}
		b = append(b, c)
		if v == 0 {
			return b
		}
	}
}

// ImportModules returns the module names of a module's imports, each once,
// in the order of their first import.
func ImportModules(data []byte) ([]string, error) {
	ss, err := Parse(data)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range ss {
		if s.ID != SecImport {
			continue
		}
		b := s.Data
		n, k, err := uleb(b)
		if err != nil {
			return nil, err
		}
		b = b[k:]
		name := func() (string, error) {
			n, k, err := uleb(b)
			if err != nil || uint64(len(b)-k) < n {
				return "", errors.New("import section: bad name")
			}
			s := string(b[k : k+int(n)])
			b = b[k+int(n):]
			return s, nil
		}
		skip := func() error { // one uleb
			_, k, err := uleb(b)
			b = b[k:]
			return err
		}
		for range n {
			mod, err := name()
			if err != nil {
				return nil, err
			}
			if _, err := name(); err != nil {
				return nil, err
			}
			if len(b) == 0 {
				return nil, errors.New("import section cut short")
			}
			kind := b[0]
			b = b[1:]
			limits := func() error {
				if len(b) == 0 {
					return errors.New("import section cut short")
				}
				flags := b[0]
				b = b[1:]
				if err := skip(); err != nil {
					return err
				}
				if flags&1 != 0 {
					return skip()
				}
				return nil
			}
			switch kind {
			case 0: // function: type index
				err = skip()
			case 1: // table: reference type, limits
				if len(b) == 0 {
					return nil, errors.New("import section cut short")
				}
				b = b[1:]
				err = limits()
			case 2: // memory
				err = limits()
			case 3: // global: value type, mutability
				if len(b) < 2 {
					return nil, errors.New("import section cut short")
				}
				b = b[2:]
			case 4: // tag: attribute, type index
				if len(b) == 0 {
					return nil, errors.New("import section cut short")
				}
				b = b[1:]
				err = skip()
			default:
				return nil, fmt.Errorf("import section: unknown kind %d", kind)
			}
			if err != nil {
				return nil, err
			}
			if !slices.Contains(out, mod) {
				out = append(out, mod)
			}
		}
	}
	return out, nil
}
