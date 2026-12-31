package runtime

import "unsafe"

// concatbuf2, concatbuf3 and concatbuf5 join strings whose sum does not
// outlive the caller: in buf, a buffer in the caller's frame, when it fits.

func concatbuf2(buf *[32]byte, a, b string) string {
	l := len(a) + len(b)
	if uint(l) > uint(len(buf)) {
		return concatstring2(a, b)
	}
	n := copy(buf[:], a)
	copy(buf[n:], b)
	return unsafe.String(&buf[0], l)
}

func concatbuf3(buf *[32]byte, a, b, c string) string {
	l := len(a) + len(b) + len(c)
	if uint(l) > uint(len(buf)) {
		return concatstring3(a, b, c)
	}
	n := copy(buf[:], a)
	n += copy(buf[n:], b)
	copy(buf[n:], c)
	return unsafe.String(&buf[0], l)
}

func concatbuf5(buf *[32]byte, a, b, c, d, e string) string {
	l := len(a) + len(b) + len(c) + len(d) + len(e)
	if uint(l) > uint(len(buf)) {
		return concatstrings([]string{a, b, c, d, e})
	}
	n := copy(buf[:], a)
	n += copy(buf[n:], b)
	n += copy(buf[n:], c)
	n += copy(buf[n:], d)
	copy(buf[n:], e)
	return unsafe.String(&buf[0], l)
}
