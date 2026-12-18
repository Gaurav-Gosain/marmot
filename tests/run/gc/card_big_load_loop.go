// A big value (over 256 bytes) with a pointer field, copied by a range loop
// and passed to a value method, as dnsmessage's (*Message).GoString does
// with its Resources. With MARMOT_WB=cards the copy into the loop's
// temporary also marks the temporary's cards (rt_card_range), so the
// temporary is an argument of that call. The bigval checker rejected it as
// a big value given to a C function, and every -release cards build that
// reached net/http failed (the checker runs in -release builds). Meant for
// conform -dir run/gc -modes release with MARMOT_WB=cards.
package main

import (
	"fmt"
	"strings"
)

type name struct {
	data   [255]byte
	length uint8
}

type body struct{ n int }

func (b *body) String() string { return fmt.Sprint(b.n) }

type resource struct {
	name name
	kind uint16
	body fmt.Stringer
}

func (r resource) GoString() string {
	return string(r.name.data[:r.name.length]) + "/" + fmt.Sprint(r.kind) + "/" + r.body.String()
}

type message struct {
	answers []resource
}

func (m *message) GoString() string {
	s := "{"
	if len(m.answers) > 0 {
		s += m.answers[0].GoString()
		for _, r := range m.answers[1:] {
			s += " " + r.GoString()
		}
	}
	return s + "}"
}

func main() {
	m := &message{}
	for i := 0; i < 500; i++ {
		var r resource
		r.name.length = uint8(copy(r.name.data[:], fmt.Sprint("r", i)))
		r.kind = uint16(i % 7)
		r.body = &body{n: i * 3}
		m.answers = append(m.answers, r)
	}
	s := ""
	for round := 0; round < 20; round++ {
		s = m.GoString()
		for i := range m.answers { // new bodies: the old ones live only in the copies
			m.answers[i].body = &body{n: i * 3}
		}
	}
	f := strings.Fields(strings.Trim(s, "{}"))
	fmt.Println(len(f), f[0], f[len(f)-1])
}
