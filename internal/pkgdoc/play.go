package pkgdoc

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"go/format"
	"strconv"
	"strings"
)

// playLink returns the URL that opens ex in the playground of
// Options.PlayURL, or "" when there is none or the playground cannot build
// the example. The link holds the Go program of the example, also for an
// example written in .mgo.
func (s *site) playLink(p *Package, ex *exampleView) string {
	if s.opt.PlayURL == "" || ex.play == nil {
		return ""
	}
	for _, imp := range ex.play.Imports {
		ip, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return ""
		}
		if !strings.Contains(strings.SplitN(ip, "/", 2)[0], ".") {
			continue // the standard library
		}
		q := s.byPath[ip]
		if q == nil || s.opt.PlayFor == nil || !s.opt.PlayFor(q) {
			return ""
		}
	}
	var src bytes.Buffer
	if err := format.Node(&src, p.Fset, ex.play); err != nil {
		return ""
	}
	return s.opt.PlayURL + "#src=" + playEncode(src.String())
}

// playEncode compresses src with raw DEFLATE and encodes it as unpadded
// base64url, as the playground reads #src=.
func playEncode(src string) string {
	var z bytes.Buffer
	w, _ := flate.NewWriter(&z, flate.BestCompression)
	w.Write([]byte(src))
	w.Close()
	return base64.RawURLEncoding.EncodeToString(z.Bytes())
}
