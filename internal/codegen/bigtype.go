package codegen

import (
	"bytes"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

// A field address names the struct type it indexes. For a struct of a few
// hundred fields that is tens of kilobytes of text at every access, which
// the writer of the module replaced with a short alias later: a third of the
// text that codegen made for tuios. An address of such a type gets a
// reference in the text instead, "!llvm.struct<@00000042>", which the module
// writer resolves (BigType). References have one length, so the length of a
// text does not depend on the order in which modules met their types.
const (
	bigTypeMin    = 256
	bigTypePrefix = "!llvm.struct<@"
	// BigTypeRef is the length of a reference.
	BigTypeRef = len(bigTypePrefix) + 8 + 1
)

// The types with a reference, for the life of the process: a text can name
// one until it is written.
var bigTypes struct {
	mu   sync.RWMutex
	ids  map[string]int
	text []string
}

// typeRef is st, or a reference to it when st is a large struct type. Only
// text that the module writer handles may hold a reference.
func (m *typeMapper) typeRef(st string) string {
	if len(st) < bigTypeMin || !strings.HasPrefix(st, "!llvm.struct<") {
		return st
	}
	p := unsafe.StringData(st)
	if r, ok := m.refs[p]; ok && r.n == len(st) {
		return r.ref
	}
	bigTypes.mu.Lock()
	id, ok := bigTypes.ids[st]
	if !ok {
		if bigTypes.ids == nil {
			bigTypes.ids = map[string]int{}
		}
		id = len(bigTypes.text)
		bigTypes.ids[st] = id
		bigTypes.text = append(bigTypes.text, st)
	}
	bigTypes.mu.Unlock()
	n := strconv.Itoa(id)
	if len(n) > 8 {
		return st
	}
	ref := bigTypePrefix + strings.Repeat("0", 8-len(n)) + n + ">"
	if m.refs == nil {
		m.refs = map[*byte]typeRef{}
	}
	m.refs[p] = typeRef{len(st), ref}
	return ref
}

// typeRef is the reference to a type text of n bytes; the text is the key.
type typeRef struct {
	n   int
	ref string
}

// BigType returns the type that ref names, or false when ref is not a
// reference.
func BigType(ref []byte) (string, bool) {
	if len(ref) != BigTypeRef || ref[BigTypeRef-1] != '>' || !bytes.HasPrefix(ref, []byte(bigTypePrefix)) {
		return "", false
	}
	id := 0
	for _, c := range ref[len(bigTypePrefix) : BigTypeRef-1] {
		if c < '0' || c > '9' {
			return "", false
		}
		id = id*10 + int(c-'0')
	}
	bigTypes.mu.RLock()
	defer bigTypes.mu.RUnlock()
	if id >= len(bigTypes.text) {
		return "", false
	}
	return bigTypes.text[id], true
}

// resolveTypes is text with its references replaced by their types. String
// literals keep what they hold.
func resolveTypes(text string) string {
	var out strings.Builder
	last := 0
	for i := 0; i < len(text); {
		switch {
		case text[i] == '"':
			for i++; i < len(text) && text[i] != '"'; i++ {
				if text[i] == '\\' {
					i++
				}
			}
			i++
		case text[i] == '!' && i+BigTypeRef <= len(text):
			ty, ok := BigType(unsafe.Slice(unsafe.StringData(text[i:]), BigTypeRef))
			if !ok {
				i++
				continue
			}
			out.WriteString(text[last:i])
			out.WriteString(ty)
			i += BigTypeRef
			last = i
		default:
			i++
		}
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}
