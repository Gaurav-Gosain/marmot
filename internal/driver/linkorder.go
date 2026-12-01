package driver

import (
	"debug/elf"
	"fmt"
	"os"
	"sort"
	"strings"
)

// MARMOT_CHECK_LINKS=1 checks the objects of an ELF link before it runs:
// a record in a section tied to what it describes by SHF_LINK_ORDER (type
// link entries in marmot_tlinks, GC scan records in marmot_gcvars) is kept
// by --gc-sections only while its own object's copy of that symbol is kept.
// When several objects define the symbol (linkonce or weak copies), the
// linker keeps one of them, so every object that defines a copy must carry
// the record too, or the record can go with a discarded copy (protobuf-go
// -release lost the entry of a type descriptor that a whole-program import
// had copied, and reflect built a second descriptor of the type). The check
// fails the build with the symbols and objects at fault.
func checkLinksOn() bool { return os.Getenv("MARMOT_CHECK_LINKS") == "1" }

var linkOrderSections = map[string]bool{"marmot_tlinks": true, "marmot_gcvars": true}

// checkLinkOrderRecords returns an error naming each symbol that some
// object's link order record names and some other object defines without
// a record of its own. Objects that are not ELF are skipped.
func checkLinkOrderRecords(objs []string) error {
	recordIn := map[string]map[string]bool{} // symbol -> objects with a record naming it
	defIn := map[string][]string{}           // symbol -> objects defining it (not local)
	for _, o := range objs {
		f, err := elf.Open(o)
		if err != nil {
			continue // not ELF (or not readable): the link reports it
		}
		syms, err := f.Symbols()
		if err != nil {
			f.Close()
			continue
		}
		for _, s := range syms {
			if s.Section == elf.SHN_UNDEF || s.Section >= elf.SHN_LORESERVE {
				continue
			}
			if b := elf.ST_BIND(s.Info); b == elf.STB_GLOBAL || b == elf.STB_WEAK {
				defIn[s.Name] = append(defIn[s.Name], o)
			}
		}
		for _, rs := range f.Sections {
			if rs.Type != elf.SHT_RELA || int(rs.Info) >= len(f.Sections) {
				continue
			}
			target := f.Sections[rs.Info]
			if !linkOrderSections[target.Name] {
				continue
			}
			data, err := rs.Data()
			if err != nil {
				continue
			}
			for off := 0; off+24 <= len(data); off += 24 {
				r := f.ByteOrder
				roff := r.Uint64(data[off:])
				info := r.Uint64(data[off+8:])
				symIdx := info >> 32
				// The record's first word names what it describes (a type
				// link entry is one pointer; a scan record starts with its
				// variable).
				if roff != 0 || symIdx == 0 || int(symIdx) > len(syms) {
					continue
				}
				s := syms[symIdx-1]
				if elf.ST_TYPE(s.Info) == elf.STT_SECTION || elf.ST_BIND(s.Info) == elf.STB_LOCAL {
					continue // a local definition has one copy
				}
				if recordIn[s.Name] == nil {
					recordIn[s.Name] = map[string]bool{}
				}
				recordIn[s.Name][o] = true
			}
		}
		f.Close()
	}
	var bad []string
	for name, with := range recordIn {
		for _, o := range defIn[name] {
			if !with[o] {
				var others []string
				for w := range with {
					others = append(others, w)
				}
				sort.Strings(others)
				bad = append(bad, fmt.Sprintf("%s defines %s without the record that %s has", o, name, strings.Join(others, ", ")))
			}
		}
	}
	if len(bad) == 0 {
		return nil
	}
	sort.Strings(bad)
	if len(bad) > 20 {
		bad = append(bad[:20], fmt.Sprintf("and %d more", len(bad)-20))
	}
	return fmt.Errorf("MARMOT_CHECK_LINKS: a copy of a symbol has no link order record (marmot_tlinks or marmot_gcvars), so the linker may keep that copy and drop the record:\n\t%s", strings.Join(bad, "\n\t"))
}
