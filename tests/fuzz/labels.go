package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Only the reduction copy contains these markers. The byte position in
// the original is unique and the literal survives subsequent deletions.
var marker = regexp.MustCompile(`__fuzz[0-9]+(?:key)?__ ?`)

// A loop prints several observations at the same site. Keep the map
// key in the identity before normalizing the numeric values.
func observation(line string) (string, string) {
	var text, labels strings.Builder
	last := 0
	for _, span := range marker.FindAllStringIndex(line, -1) {
		text.WriteString(line[last:span[0]])
		last = span[1]
		label := strings.TrimSpace(line[span[0]:last])
		labels.WriteString(label)
		if strings.HasSuffix(label, "key__") {
			key, _, _ := strings.Cut(line[last:], " ")
			labels.WriteString("key=" + key)
		}
	}
	text.WriteString(line[last:])
	return text.String(), labels.String()
}

// Require the original identity even after labeling, including the
// differing field. An unrelated mismatch on the same stream is not enough.
func labeledMatch(first, probe comparison) bool {
	if !probe.id.marked() {
		return false
	}
	for _, pair := range [][2]outcome{{first.want, probe.want}, {first.got, probe.got}} {
		if pair[0].stdout != marker.ReplaceAllString(pair[1].stdout, "") ||
			pair[0].stderr != marker.ReplaceAllString(pair[1].stderr, "") {
			return false
		}
	}
	probe.id.wantLabel, probe.id.gotLabel = "", ""
	return first.sameFailure(probe)
}

// Each nonempty side of the differing line must identify its print.
// One side can be absent when a compiler dropped a line.
func (id failureID) marked() bool {
	return (id.wantLabel != "" || id.gotLabel != "") &&
		(id.want == "" || id.wantLabel != "") && (id.got == "" || id.gotLabel != "")
}

// Count all print sites on the differing stream, even when the return
// values prevent instrumentation. A leading string can occur at many sites.
// Insert text without reformatting: some generated calls observe their line.
func labelPrints(src, stream string) (string, bool) {
	if stream != "stdout" && stream != "stderr" {
		return src, false
	}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "p.go", src, parser.SkipObjectResolution)
	if err != nil {
		return src, false
	}
	type insertion struct {
		at, skip int
		text     string
	}
	var add []insertion
	insert := func(pos token.Pos, text string) {
		add = append(add, insertion{set.File(pos).Offset(pos), 0, text})
	}
	sites, keyed := 0, false
	alreadyMarked := marker.MatchString(src)
	discarded := make(map[*ast.CallExpr]bool)
	for n := range ast.Preorder(file) {
		// Parents appear before their calls. A marker changes the byte
		// count returned by fmt.Print*, so only edit discarded calls.
		switch stmt := n.(type) {
		case *ast.ExprStmt:
			call, _ := ast.Unparen(stmt.X).(*ast.CallExpr)
			discarded[call] = true
		case *ast.DeferStmt:
			discarded[stmt.Call] = true
		case *ast.GoStmt:
			discarded[stmt.Call] = true
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			continue
		}
		var name string
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			if stream != "stderr" || fn.Name != "println" && fn.Name != "print" {
				continue
			}
			name = fn.Name
		case *ast.SelectorExpr:
			pkg, ok := fn.X.(*ast.Ident)
			if stream != "stdout" || !ok || pkg.Name != "fmt" {
				continue
			}
			switch fn.Sel.Name {
			case "Print", "Println", "Printf":
				name = strings.ToLower(fn.Sel.Name)
			default:
				continue
			}
		default:
			continue
		}
		sites++
		if alreadyMarked || !discarded[call] || call.Ellipsis.IsValid() {
			continue
		}
		label := fmt.Sprintf("__fuzz%d", call.Pos())
		if len(call.Args) == 2 {
			// The generated map loop emits println(k, m[k]).
			key, ok := call.Args[0].(*ast.Ident)
			index, subscript := call.Args[1].(*ast.IndexExpr)
			if ok && subscript {
				if id, ok := index.Index.(*ast.Ident); ok && id.Name == key.Name {
					label += "key"
					keyed = true
				}
			}
		}
		label += "__"
		if name == "printf" {
			if len(call.Args) > 0 {
				if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					insert(lit.Pos()+1, label+" ")
				}
			}
			continue
		}
		if stream == "stdout" && len(call.Args) == 1 {
			if _, ok := call.Args[0].(*ast.CallExpr); ok {
				// fmt.Println(rm(k)) can take several results. Keep that
				// argument list intact inside fmt.Sprintln.
				at := set.File(call.Pos()).Offset(call.Pos())
				wrap := "fmt.Print(" + strconv.Quote(label+" ") + ", fmt.S" + name
				add = append(add, insertion{at, int(call.Fun.End() - call.Pos()), wrap})
				insert(call.End(), ")")
				continue
			}
		}
		if name == "print" {
			label += " "
		}
		prefix := strconv.Quote(label)
		if len(call.Args) != 0 {
			prefix += ", "
		}
		insert(call.Lparen+1, prefix)
	}
	sort.SliceStable(add, func(i, j int) bool { return add[i].at < add[j].at })
	var b strings.Builder
	last := 0
	for _, a := range add {
		b.WriteString(src[last:a.at])
		b.WriteString(a.text)
		last = a.at + a.skip
	}
	b.WriteString(src[last:])
	return b.String(), sites > 1 || keyed
}
