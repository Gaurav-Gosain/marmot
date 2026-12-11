// Package mgolsp is the language server for .mgo files: a proxy between
// the editor and gopls. It lowers each .mgo file in memory (mgo.Gen),
// shows gopls the outputs as open documents, and maps every position
// between a .mgo file and its output through the source map. .go files
// pass through unchanged.
package mgolsp

import (
	"bufio"
	"encoding/json"
	"io"

	"github.com/Gaurav-Gosain/marmot/internal/golsp"
)

// message is one JSON-RPC message, kept as raw fields so that what the
// proxy does not touch passes through byte for byte.
type message map[string]json.RawMessage

func (m message) method() string {
	var s string
	if raw, ok := m["method"]; ok {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

func (m message) id() (string, bool) {
	raw, ok := m["id"]
	if !ok || string(raw) == "null" {
		return "", false
	}
	return string(raw), true
}

// reader reads Content-Length framed messages.
type reader struct{ r *bufio.Reader }

func newReader(r io.Reader) *reader { return &reader{bufio.NewReaderSize(r, 1<<16)} }

func (r *reader) read() (message, error) {
	body, err := golsp.ReadFrame(r.r)
	if err != nil {
		return nil, err
	}
	var m message
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
