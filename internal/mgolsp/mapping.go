package mgolsp

import (
	"encoding/json"
	"strconv"
)

// toGo maps the parameters of a request on a .mgo file to its output: the
// document URI, and every position and range in the request.
func (p *proxy) toGo(params any, g *gen, mgoPath string) any {
	d := p.docs[mgoPath]
	if d == nil {
		return params
	}
	conv := func(v any) any {
		pp, ok := asPos(v)
		if !ok {
			return v
		}
		return position(g.text, g.sm.ToGoText(d.text, g.text, offset(d.text, pp)))
	}
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				switch k {
				case "uri":
					if s, ok := e.(string); ok && uriPath(s) == mgoPath {
						x[k] = pathURI(mgoOutput(g, p))
					}
				case "position":
					x[k] = conv(e)
				case "range":
					if r, ok := e.(map[string]any); ok {
						r["start"], r["end"] = conv(r["start"]), conv(r["end"])
					}
				default:
					x[k] = walk(e)
				}
			}
		case []any:
			for i := range x {
				x[i] = walk(x[i])
			}
		}
		return v
	}
	return walk(params)
}

// mgoOutput returns the output path of g.
func mgoOutput(g *gen, p *proxy) string {
	for name, h := range p.gens {
		if h == g {
			return name
		}
	}
	return ""
}

// rangeKeys hold ranges in the document of the object that has them.
var rangeKeys = map[string]bool{"range": true, "selectionRange": true, "targetRange": true,
	"targetSelectionRange": true, "insert": true, "replace": true, "fullRange": true}

// toMgo maps a result or a notification from gopls back to .mgo files.
// cur is the output of the request's document, for ranges without a URI
// (hover, highlights, completion edits, symbols).
func (p *proxy) toMgo(v any, cur *gen) any {
	switch x := v.(type) {
	case map[string]any:
		local := cur
		for _, k := range []string{"uri", "targetUri"} {
			if s, ok := x[k].(string); ok {
				if g := p.gens[uriPath(s)]; g != nil {
					local = g
					x[k] = pathURI(g.mgo)
				}
			}
		}
		if td, ok := x["textDocument"].(map[string]any); ok {
			if s, ok := td["uri"].(string); ok {
				if g := p.gens[uriPath(s)]; g != nil {
					local = g
				}
			}
		}
		for k, e := range x {
			switch {
			case k == "uri" || k == "targetUri":
			case rangeKeys[k] && local != nil:
				x[k] = p.rangeToMgo(e, local)
			case k == "originSelectionRange" && cur != nil:
				x[k] = p.rangeToMgo(e, cur)
			case k == "position" && local != nil:
				x[k] = p.posToMgo(e, local)
			case (k == "startLine" || k == "endLine") && local != nil && x["range"] == nil:
				if n, ok := toInt(e); ok {
					if pp, ok := p.posToMgo(map[string]any{"line": n, "character": 0}, local).(pos); ok {
						x[k] = pp.Line
					}
				}
			case k == "changes":
				if ch, ok := e.(map[string]any); ok {
					out := map[string]any{}
					for uri, edits := range ch {
						if g := p.gens[uriPath(uri)]; g != nil {
							out[pathURI(g.mgo)] = p.toMgo(edits, g)
						} else {
							out[uri] = edits
						}
					}
					x[k] = out
				}
			default:
				x[k] = p.toMgo(e, local)
			}
		}
		return x
	case []any:
		out := x[:0]
		for _, e := range x {
			if cur != nil && p.inGenerated(e, cur) {
				continue // an edit or an inlay hint in generated text: no .mgo text to show it on
			}
			out = append(out, p.toMgo(e, cur))
		}
		return out
	}
	return v
}

// inGenerated reports whether e is a text edit whose range starts or ends
// inside text the lowering wrote, or an inlay hint at a position inside
// it. Inside a span every position maps to the span's start, so the hints
// of a lowered statement would pile up at one place in the .mgo file.
func (p *proxy) inGenerated(e any, g *gen) bool {
	m, ok := e.(map[string]any)
	if !ok {
		return false
	}
	inside := func(v any) bool {
		pp, ok := asPos(v)
		if !ok {
			return false
		}
		off := offset(g.text, pp)
		for _, s := range g.sm.Spans {
			if off > s.G0 && off < s.G1 {
				return true
			}
		}
		return false
	}
	if m["label"] != nil {
		return inside(m["position"])
	}
	if m["newText"] == nil {
		return false
	}
	r, ok := m["range"].(map[string]any)
	return ok && (inside(r["start"]) || inside(r["end"]))
}

func (p *proxy) rangeToMgo(v any, g *gen) any {
	r, ok := v.(map[string]any)
	if !ok {
		return v
	}
	start, okStart := asPos(r["start"])
	end, okEnd := asPos(r["end"])
	d := p.docs[g.mgo]
	if d != nil && okStart && okEnd {
		a, b := g.sm.ToMgoRange(d.text, g.text, offset(g.text, start), offset(g.text, end))
		r["start"], r["end"] = position(d.text, a), position(d.text, b)
	}
	return r
}

func (p *proxy) posToMgo(v any, g *gen) any {
	pp, ok := asPos(v)
	d := p.docs[g.mgo]
	if !ok || d == nil {
		return v
	}
	return position(d.text, g.sm.ToMgoText(d.text, g.text, offset(g.text, pp)))
}

func asPos(v any) (pos, bool) {
	switch x := v.(type) {
	case pos:
		return x, true
	case map[string]any:
		l, ok1 := toInt(x["line"])
		c, ok2 := toInt(x["character"])
		return pos{l, c}, ok1 && ok2
	}
	return pos{}, false
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case json.Number:
		n, err := strconv.Atoi(string(x))
		return n, err == nil
	case float64:
		return int(x), true
	case int:
		return x, true
	}
	return 0, false
}
