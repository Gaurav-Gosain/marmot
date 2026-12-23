package diag

import (
	"strings"
)

// Codes are stable: a code never changes meaning once released. New codes
// are added at the end.
const (
	CodeOther         = "M0000" // an error without a more specific code
	CodeSyntax        = "M0001"
	CodeUndefined     = "M0002"
	CodeNoFieldMethod = "M0003"
	CodeUnusedVar     = "M0004"
	CodeUnusedImport  = "M0005"
	CodeCannotUse     = "M0006"
	CodeMismatched    = "M0007"
	CodeReturnCount   = "M0008"
	CodeArgCount      = "M0009"
	CodeMissingReturn = "M0010"
	CodePkgNotFound   = "M0011"
	CodeAssignCount   = "M0012"
	CodeNoNewVars     = "M0013"
	CodeNotImplement  = "M0014"
	CodeRedeclared    = "M0015"
	CodeInvalidOp     = "M0016"
	CodeUsage         = "M0017"
	CodeLink          = "M0018"
	CodeInternal      = "M0019"
	CodePanic         = "M0020"
	CodeFatal         = "M0021"
	CodeTestFail      = "M0022"
	CodeImportCycle   = "M0023"
	CodeNotExported   = "M0024"
	CodeUnsupported   = "M0025"
	CodeNotSatisfy    = "M0026"
	CodeCannotInfer   = "M0027"
	CodeShadow        = "M0028"
	CodeUnknownField  = "M0029"
	CodeC             = "M0030" // an error in C code (cgo preamble or C files), from clang
	CodeSetup         = "M0031" // a sysroot or runtime library the build needs is not installed

	// marmot check findings, one code per check family.
	CodeVet        = "M0100"
	CodeLint       = "M0101"
	CodeModernize  = "M0102"
	CodeNotFmt     = "M0103"
	CodeGopls      = "M0104"
	CodeVuln       = "M0105"
	CodeNotTidy    = "M0106"
	CodeCross      = "M0107"
	CodeDeadcode   = "M0108"
	CodeExhaustive = "M0109"
	CodeNil        = "M0110"
	CodeHeapAlloc  = "M0111"

	// marmot verify findings.
	CodeVerify = "M0120"

	// .mgo superset errors, reported by marmot gen and by builds with
	// MARMOT_MGO=1.
	CodeMgoNested    = "M0400"
	CodeMgoAfterTry  = "M0404"
	CodeMgoReserved  = "M0407"
	CodeMgoTryFunc   = "M0408"
	CodeMgoTryCall   = "M0409"
	CodeMgoCImport   = "M0410"
	CodeMgoMissing   = "M0401"
	CodeMgoOther     = "M0412"
	CodeMgoPattern   = "M0413"
	CodeMgoFall      = "M0414"
	CodeMgoEnumDecl  = "M0415"
	CodeMgoStale     = "M0416"
	CodeMgoArrayOrd  = "M0417"
	CodeMgoArrayAsg  = "M0418"
	CodeMgoArrayType = "M0419"
	CodeMgoRedundant = "M0402"
	CodeMgoNoOutput  = "M0405"
	CodeMgoParen     = "M0406"
	CodeMgoGoFor     = "M0411"
	CodeMgoGoForForm = "M0420"
	CodeMgoKernel    = "M0421"
	CodeMgoBarrier   = "M0422"
	CodeMgoNotLoaded = "M0423"
	CodeMgoArrayLeft = "M0424"
)

// CodeInfo describes one code for marmot explain.
type CodeInfo struct {
	Code  string `json:"code"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Wrong string `json:"wrong,omitempty"` // code with the mistake
	Right string `json:"right,omitempty"` // the same code fixed
	Fix   string `json:"fix,omitempty"`   // the usual fix pattern
	match *lazyRE
}

// codeTable is in match order: the first pattern that matches a message
// gives its code.
var codeTable = []CodeInfo{
	{Code: CodeMgoNested, Title: "? inside an expression",
		Wrong: "func load(p string) error {\n\tuse(os.ReadFile(p)?)\n\treturn nil\n}",
		Right: "func load(p string) error {\n\tdata := os.ReadFile(p)?\n\tuse(data)\n\treturn nil\n}",
		Text:  "In a .mgo file, ? ends a statement: `v := call?`, `v = call?`, `call?` or `return call?`. It cannot be part of a larger expression, or of the header of an if, for or switch statement.",
		Fix:   "Assign the result of the call in its own statement, then use the variable.",
		match: lazy(`^use \? only at the end of a statement`)},
	{Code: CodeMgoAfterTry, Title: "token after ?",
		Wrong: "data := os.ReadFile(p)? \"read config\"",
		Right: "data := os.ReadFile(p)?",
		Text:  "Nothing may follow ? in a .mgo statement yet. The space after ? is kept free for a later form that wraps the error.",
		Fix:   "End the statement after ?. To wrap the error, write the if statement in Go.",
		match: lazy(`^nothing may follow \? yet`)},
	{Code: CodeMgoReserved, Title: "reserved name",
		Wrong: "_mgoErr1 := 1",
		Right: "errCount := 1",
		Text:  "Names that start with _mgo, and names that start with mgo and end with _, are reserved in .mgo files. The lowering uses them for hidden variables and markers.",
		Fix:   "Rename the variable.",
		match: lazy(`^the name \S+ is reserved in \.mgo files`)},
	{Code: CodeMgoTryFunc, Title: "? in a function without an error result",
		Wrong: "func main() {\n\tos.Remove(p)?\n}",
		Right: "func run() error {\n\tos.Remove(p)?\n\treturn nil\n}",
		Text:  "? returns the error from the enclosing function. So the last result of that function must have type error. A function without results cannot use ?.",
		Fix:   "Move the code into a function that returns an error, or handle the error with an if statement.",
		match: lazy(`^\? returns an error, but the enclosing function`)},
	{Code: CodeMgoMissing, Title: "match misses variants",
		Wrong: "match s {\ncase Circle{R: r}:\n\ta = r * r\n}",
		Right: "match s {\ncase Circle{R: r}:\n\ta = r * r\ncase Rect, Empty:\n}",
		Text:  "A match statement without a default clause must name every variant of its enum. The message lists the variants it does not handle.",
		Fix:   "Add a case for each missing variant, or a default clause.",
		match: lazy(`^match on \S+ does not handle`)},
	{Code: CodeMgoOther, Title: "match on an enum of another package",
		Text:  "A match statement works on the enums of its own package for now. An enum of another package is a sealed interface or a constant set in its lowered Go: use a type switch or a switch there.",
		Fix:   "Use a type switch (union enum) or a switch (plain enum) on the value.",
		match: lazy(`^match on an enum of another package`)},
	{Code: CodeMgoPattern, Title: "bad match pattern",
		Wrong: "case Circle{Radius: r}:",
		Right: "case Circle{R: r}:",
		Text:  "A case of a match names variants of the enum, nil for a union enum, or one variant with field patterns Field: name. Each field must be a field of the variant.",
		Fix:   "Name a variant of the enum, and fields that the variant declares.",
		match: lazy(`^(\S+ is not (an enum variant|a variant)|match needs a case|a value of \S+ cannot be nil|\S+ has no field|bind fields only|write a field pattern)`)},
	{Code: CodeMgoFall, Title: "fallthrough in match",
		Text:  "A match clause cannot fall through to the next one, as in a type switch.",
		Fix:   "Name both variants in one case: case Red, Green:.",
		match: lazy(`^fallthrough is not allowed in match`)},
	{Code: CodeMgoEnumDecl, Title: "bad enum declaration",
		Text:  "An enum needs at least one variant. An enum whose variants have no payloads lowers to an integer type with constants, so it cannot have type parameters.",
		Fix:   "Add a variant, or remove the type parameters.",
		match: lazy(`^(an enum needs at least one variant|an enum without payloads cannot have type parameters|expected \{ after the enum name|expected a comma or a new line after an enum variant|expected an enum variant name)`)},
	{Code: CodeMgoRedundant, Title: "redundant ? after return",
		Wrong: "func load(p string) ([]byte, error) {\n\treturn os.ReadFile(p)?\n}",
		Right: "func load(p string) ([]byte, error) {\n\treturn os.ReadFile(p)\n}",
		Text:  "return call? lowers to return call: the call's error goes back unchanged with or without ?. marmot check reports the ? as redundant. The build is not affected.",
		Fix:   "Remove the ?.",
		match: lazy(`^\? after return call changes nothing`)},
	{Code: CodeMgoNoOutput, Title: "library .mgo file without its output",
		Text:  "A library checks in the NAME.mgo.go files that marmot gen writes, because module zips hold only checked in files. Without them, gc and go get cannot build the package. marmot check reports a .mgo file outside package main whose output is not on disk.",
		Fix:   "Run marmot gen ./... and commit the outputs. Add marmot gen -check to the CI of the library.",
		match: lazy(`is in a library package without`)},
	{Code: CodeMgoParen, Title: "match subject with a brace",
		Wrong: "match Point{1, 2} {",
		Right: "match (Point{1, 2}) {",
		Text:  "The first { after match opens the body of the match. A subject that contains { itself, such as a composite literal or a function literal, must be in parentheses, as in the header of a Go switch.",
		Fix:   "Put the subject in parentheses.",
		match: lazy(`^put the match subject in parentheses`)},
	{Code: CodeMgoStale, Title: "stale marmot gen output",
		Text:  "A library checks in the NAME.mgo.go files that marmot gen writes, so that gc and go get build it. marmot check reports an output on disk that is not what marmot gen writes from its .mgo file now.",
		Fix:   "Run marmot gen ./... and commit the outputs.",
		match: lazy(`is not what marmot gen writes from`)},
	{Code: CodeMgoArrayOrd, Title: "order operator on arrays",
		Wrong: "if a < b {",
		Right: "if a[0] < b[0] {",
		Text:  "In a .mgo file, arithmetic, bit and shift operators work on arrays element by element. The operators < <= > >= have no element-wise form, because their result would not be one bool. == and != compare whole arrays, as in Go.",
		Fix:   "Compare the elements you need.",
		match: lazy(`^operator \S+ is not defined on arrays`)},
	{Code: CodeMgoArrayAsg, Title: "bad array assignment",
		Wrong: "v.xx = w\nnext()[0] += b",
		Right: "v.xy = w\np := next()\np[0] += b",
		Text:  "A write through a swizzle names each element once and is the only left-hand side of its assignment. The left side of op= on an array, and of a write through a swizzle, is read more than once in the lowering, so it may not call a function or receive from a channel.",
		Fix:   "Assign the left side to a variable first, or name each element once.",
		match: lazy(`^(a swizzle written to names each element once|the left side of .* may not call functions or receive|a write through a swizzle must be the only left-hand side)`)},
	{Code: CodeMgoArrayType, Title: "array type the file cannot name",
		Text:  "The lowering of an array operator writes the result type, for example q.T{...}. When the type comes from a package that the file does not import, the file cannot name it.",
		Fix:   "Import the package of the type.",
		match: lazy(`^the lowering needs the type .* which this file cannot name`)},
	{Code: CodeMgoCImport, Title: "bad C header import",
		Wrong: "import z \"c:zlib.h?pkgconfig=zlib\"",
		Right: "import z \"c:zlib.h?pkg-config=zlib\"",
		Text:  "In a .mgo file, `import NAME \"c:HEADER?OPTIONS\"` imports a C header through cgo. The options are pkg-config, cflags and ldflags. Each one becomes a #cgo line. The file uses NAME for the C names, so the import needs a name other than _ or the dot.",
		Fix:   "Use one of the options pkg-config, cflags or ldflags, and give the import a name.",
		match: lazy(`^(bad C header name|bad C import options|unknown C import option|a C import needs a name|a \.mgo file with a C import builds)`)},
	{Code: CodeMgoGoFor, Title: "go for body leaves the loop",
		Wrong: "go for i := range xs {\n\tif xs[i] < 0 {\n\t\tbreak\n\t}\n\txs[i] *= 2\n}",
		Right: "go for i := range xs {\n\tif xs[i] < 0 {\n\t\tcontinue\n\t}\n\txs[i] *= 2\n}",
		Text:  "The iterations of a go for run in any order and at the same time. Each one runs as a call of its own. So the body cannot break out of the loop, return, use goto or ? to leave it, or defer. continue ends the iteration.",
		Fix:   "Use continue to skip an iteration. Find a result first with a plain for loop, then run the go for.",
		match: lazy(`^(break cannot leave a go for body|a go for body cannot (return|defer)|\? cannot return from a go for body|goto cannot leave a go for body|continue cannot go to a loop outside a go for body)`)},
	{Code: CodeMgoGoForForm, Title: "bad go for statement",
		Wrong: "go for i = range n {",
		Right: "go for i := range n {",
		Text:  "A go for is a for range loop over an integer, a slice or an array. It declares its variables with :=, or has none.",
		Fix:   "Write go for i := range n, or go for i, v := range s.",
		match: lazy(`^(go for needs a range clause|declare the variables of a go for|go for ranges over an integer)`)},
	{Code: CodeMgoBarrier, Title: "barrier in non-uniform control flow",
		Wrong: "if t.Global.X >= n {\n\treturn\n}\ntile[t.Local.X] = x[t.Global.X]\nt.Barrier()",
		Right: "var v float32\nif t.Global.X < n {\n\tv = x[t.Global.X]\n}\ntile[t.Local.X] = v\nt.Barrier()",
		Text:  "Every thread of a block must reach each t.Barrier(). WGSL checks this as uniform control flow. A barrier cannot follow an if or for whose condition depends on the thread: t.Local, t.Global, shared variables, slices the kernel writes, or values computed from them. A return, break or continue in such a branch makes the rest of the kernel non-uniform too.",
		Fix:   "Keep every thread running to the barrier. Guard the work with the condition, not the barrier. Conditions on t.Group, t.Grid, scalar parameters and constants are uniform.",
		match: lazy(`^t\.Barrier\(\) must run in every thread`)},
	{Code: CodeMgoNotLoaded, Title: ".mgo file outside the type pass",
		Text:  "marmot gen and builds with MARMOT_MGO=1 load each .mgo file with the go command to find the types of its operators, swizzles, ? calls and go for loops. A file that this load leaves out cannot be lowered. Usually a build constraint, such as //go:build marmot_web, excludes the file for the target of the load.",
		Fix:   "Give the target that the file needs: marmot gen -target web, or -tags with the tags of its constraint. Without a constraint, run go vet on the package to see why it does not load.",
		match: lazy(`^the type pass did not load`)},
	{Code: CodeMgoArrayLeft, Title: "array operator not lowered",
		Text:  "marmot gen lowers each operator on arrays in rounds of the type pass. The lowering runs 8 rounds. A chain of declarations, each one typed from the one before, needs one round for each declaration. An operator with an operand that has no type after the last round stays in the output, and the output does not compile.",
		Fix:   "Give one declaration in the chain its type, such as var a vec.Vec3 = b + c.",
		match: lazy(`^(operator|swizzle|conversion) .*on an array was not lowered`)},
	{Code: CodeMgoKernel, Title: "kernel uses what the GPU lacks",
		Wrong: "kernel func scale(t gpu.Thread, a float64, x []float64) {\n\tx[t.Global.X] *= a\n}",
		Right: "kernel func scale(t gpu.Thread, a float32, x []float32) {\n\tx[t.Global.X] *= a\n}",
		Text:  "A kernel runs as a WGSL compute shader. WGSL has 32-bit integers and floats only: int32, uint32, float32 and bool. It has no int, int64, float64, strings, maps, pointers, interfaces or calls to Go functions. A kernel uses its parameters, its own variables, if, for, min, max, len of a parameter slice, and the math and atomic functions of package gpu. An atomic function takes &s[i] of an int32 or uint32 slice parameter s. A kernel that uses atomic functions on a slice reads and writes that slice only with them.",
		Fix:   "Use int32, uint32 or float32. Move other work out of the kernel into the Go code that launches it.",
		match: lazy(`^(a kernel |an atomic function |a shared variable is an array|the first parameter of a kernel|call t\.Barrier|the constant \S+ overflows float32)`)},
	{Code: CodeMgoTryCall, Title: "? on something other than a call with an error result",
		Wrong: "n := strconv.Itoa(1)?",
		Right: "n := strconv.Atoi(s)?",
		Text:  "? applies to a call whose last result has type error. The other results go to the left side of the statement.",
		Fix:   "Remove the ?, or call a function that returns an error.",
		match: lazy(`^\? applies only to a call`)},
	{Code: CodeSyntax, Title: "syntax error",
		Wrong: "func main() {\n\tx := 1 +\n}",
		Right: "func main() {\n\tx := 1 + 2\n\t_ = x\n}",
		Text:  "The file does not parse. The position is where the parser gave up, which is often just after the real mistake: look at the end of the previous line for a missing bracket, comma or operand.",
		Fix:   "Complete the expression or statement, or close the open bracket.",
		match: lazy(`^(expected |missing '|illegal |syntax error|unexpected |string literal not terminated|raw string literal not terminated|rune literal |comment not terminated|invalid character|exponent has no digits|invalid digit|'_' must separate)`)},
	{Code: CodeImportCycle, Title: "import cycle",
		Wrong: "// package a imports b, package b imports a",
		Right: "// move what both need into package c; a and b import c",
		Text:  "Two or more packages import each other. Go does not allow import cycles. Move the shared code into a third package that both import.",
		match: lazy(`import cycle not allowed`)},
	{Code: CodePkgNotFound, Title: "package not found",
		Wrong: "import \"example.com/lib\" // not in go.mod",
		Right: "// go get example.com/lib, then\nimport \"example.com/lib\"",
		Text:  "An imported package is not in the standard library, the main module, or any required module.",
		Fix:   "Run go get for the module, fix the import path, or remove the import.",
		match: lazy(`(no required module provides package|cannot find package|is not in std|could not import|package .* is not in GOROOT|no non-test Go files|matched no packages|directory not found|cannot find module providing)`)},
	{Code: CodeNotExported, Title: "name not exported",
		Wrong: "i := strings.indexFunc(s, unicode.IsSpace)",
		Right: "i := strings.IndexFunc(s, unicode.IsSpace)",
		Text:  "The name exists in the package but starts with a lower case letter, so only that package can use it.",
		Fix:   "Use the exported name (upper case first letter).",
		match: lazy(`(not exported by package|cannot refer to unexported)`)},
	{Code: CodeUndefined, Title: "undefined name",
		Wrong: "fmt.Printn(\"hi\")\nn := strings.Count(s, \"a\") // strings not imported",
		Right: "import \"strings\"\n\nfmt.Println(\"hi\")\nn := strings.Count(s, \"a\")",
		Text:  "The name is not declared in this scope, the package, or the universe scope. It may be misspelled, declared in a file excluded by build tags, or belong to a package that is not imported.",
		Fix:   "Fix the spelling, or import the package that declares it.",
		match: lazy(`^undefined: `)},
	{Code: CodeNoFieldMethod, Title: "no such field or method",
		Wrong: "var b strings.Builder\nb.WriteStrin(\"x\")",
		Right: "var b strings.Builder\nb.WriteString(\"x\")",
		Text:  "The selector names a field or method the type does not have. For methods, check the receiver: a method with a pointer receiver is not in the method set of the value type when the value is not addressable.",
		Fix:   "Use one of the fields or methods of the type.",
		match: lazy(`undefined \(type .* has no (field or )?method|has no field or method`)},
	{Code: CodeUnusedVar, Title: "declared and not used",
		Wrong: "count := len(xs) // never read",
		Right: "// remove it, or use it:\ncount := len(xs)\nfmt.Println(count)",
		Text:  "Go rejects local variables that are never read. Assigning to a variable does not count as a use.",
		Fix:   "Use the variable, remove it, or assign the value to _.",
		match: lazy(`(declared and not used|declared but not used)`)},
	{Code: CodeUnusedImport, Title: "imported and not used",
		Wrong: "import \"os\" // nothing uses os",
		Right: "// remove the import, or for side effects only:\nimport _ \"net/http/pprof\"",
		Text:  "Go rejects imports that the file does not use.",
		Fix:   "Remove the import, or use _ as its name if it is imported only for its init side effects.",
		match: lazy(`imported( as \w+)? and not used`)},
	{Code: CodeNotImplement, Title: "does not implement interface",
		Wrong: "type Shape interface{ Area() float64 }\ntype Square struct{ s float64 }\nfunc (q *Square) Area() float64 { return q.s * q.s }\n\nvar s Shape = Square{2}",
		Right: "var s Shape = &Square{2} // *Square has Area",
		Text:  "A value is used as an interface but its type lacks a method of the interface, or has it with a different signature or with a pointer receiver only.",
		Fix:   "Add the missing method, fix its signature, or pass a pointer when the method has a pointer receiver.",
		match: lazy(`does not implement`)},
	{Code: CodeCannotInfer, Title: "cannot infer type argument",
		Wrong: "func Zero[T any]() T\n\nx := Zero()",
		Right: "x := Zero[int]()",
		Text:  "A type parameter appears in no argument, so the call does not say what it is. Give the type argument explicitly.",
		Fix:   "Write the type arguments in brackets after the function name.",
		match: lazy(`cannot infer `)},
	{Code: CodeUnknownField, Title: "unknown struct field",
		Wrong: "u := User{Nmae: \"ada\"}",
		Right: "u := User{Name: \"ada\"}",
		Text:  "A composite literal names a field the struct type does not have.",
		Fix:   "Use one of the struct's fields.",
		match: lazy(`^unknown field `)},
	{Code: CodeShadow, Title: "shadowed variable",
		Wrong: "var err error\nif ok {\n\tdata, err := load() // a new err\n\tuse(data)\n}\nreturn err // always nil",
		Right: "var err error\nif ok {\n\tvar data []byte\n\tdata, err = load()\n\tuse(data)\n}\nreturn err",
		Text:  "A := in an inner block declares a new variable with the same name as one in an outer block. Assignments go to the inner one, which is then unused, and the outer one keeps its old value. This often loses an error.",
		Fix:   "Declare the other variables first and assign with =."},
	{Code: CodeNotSatisfy, Title: "type argument does not satisfy constraint",
		Wrong: "type Number interface{ ~int | ~float64 }\nfunc Sum[T Number](xs []T) T\n\nSum([]float32{1})",
		Right: "type Number interface{ ~int | ~float32 | ~float64 }\nfunc Sum[T Number](xs []T) T\n\nSum([]float32{1})",
		Text:  "A generic function or type was instantiated with a type argument outside the type set of its constraint. For a ~T term, the underlying type of the argument must be T.",
		Fix:   "Use a type in the set, or widen the constraint.",
		match: lazy(`does not satisfy`)},
	{Code: CodeCannotUse, Title: "type mismatch",
		Wrong: "func add(a, b int) int\n\nadd(1, \"two\")",
		Right: "add(1, 2)",
		Text:  "A value of one type is used where another type is required: as a function argument, in an assignment, in a return statement, or in a composite literal.",
		Fix:   "Convert the value, or change the declaration of the destination.",
		match: lazy(`^cannot use `)},
	{Code: CodeMismatched, Title: "mismatched types",
		Wrong: "var n int\nvar f float64\n_ = n + f",
		Right: "_ = float64(n) + f",
		Text:  "Both operands of a binary operator must have identical types (untyped constants convert implicitly).",
		Fix:   "Convert one operand to the type of the other.",
		match: lazy(`mismatched types`)},
	{Code: CodeReturnCount, Title: "wrong number of return values",
		Wrong: "func main() {\n\treturn 1\n}",
		Right: "func f() int {\n\treturn 1\n}",
		Text:  "The return statement gives a different number of values than the function signature declares.",
		Fix:   "Return exactly the values in the signature, or change the signature.",
		match: lazy(`^(too many|not enough) return values`)},
	{Code: CodeArgCount, Title: "wrong number of arguments",
		Wrong: "func pair() (int, int)\n\npair(1)",
		Right: "pair()",
		Text:  "The call passes a different number of arguments than the function takes.",
		Fix:   "Pass the arguments the signature lists.",
		match: lazy(`^(too many|not enough) arguments in call`)},
	{Code: CodeMissingReturn, Title: "missing return",
		Wrong: "func sign(x int) int {\n\tif x < 0 {\n\t\treturn -1\n\t}\n}",
		Right: "func sign(x int) int {\n\tif x < 0 {\n\t\treturn -1\n\t}\n\treturn 1\n}",
		Text:  "A function with results can reach its closing brace without a return statement.",
		Fix:   "Add a return at the end, or a panic for a case that cannot happen.",
		match: lazy(`^missing return`)},
	{Code: CodeAssignCount, Title: "assignment count mismatch",
		Wrong: "n := strconv.Atoi(s)",
		Right: "n, err := strconv.Atoi(s)\nif err != nil {\n\treturn err\n}",
		Text:  "The number of variables on the left does not match the number of values on the right.",
		Fix:   "Receive every result, using _ for the ones you do not need.",
		match: lazy(`^assignment mismatch|in single-value context`)},
	{Code: CodeNoNewVars, Title: "no new variables",
		Wrong: "x := 1\nx := 2",
		Right: "x := 1\nx = 2",
		Text:  "A short variable declaration (:=) must declare at least one new variable.",
		Fix:   "Use = instead of :=.",
		match: lazy(`no new variables on left side of :=`)},
	{Code: CodeRedeclared, Title: "redeclared",
		Wrong: "func f() {}\nfunc f() {}",
		Right: "func f() {}\nfunc g() {}",
		Text:  "The same name is declared twice in one scope.",
		Fix:   "Rename one of the declarations or remove the duplicate.",
		match: lazy(`(redeclared|already declared|method .* already declared)`)},
	{Code: CodeInvalidOp, Title: "invalid operation",
		Wrong: "var m, n map[string]int\n_ = m < n // maps have no order",
		Right: "_ = len(m) < len(n)",
		Text:  "The operator or conversion is not defined for the operand types.",
		match: lazy(`^(invalid operation|cannot convert|invalid argument|cannot call|cannot assign|cannot range|cannot index|cannot slice|invalid composite literal|non-boolean)`)},
	{Code: CodeC, Title: "error in C code",
		Text:  "clang rejected the C code of a cgo package: the preamble (the comment above import \"C\"), or a .c file of the package. The position is in the Go file for the preamble.",
		Fix:   "Fix the C as clang says; a help line shows clang's own fix when it has one.",
		match: lazy(`$^`)},
	{Code: CodeUsage, Title: "bad command line",
		Text:  "The command line is not one marmot understands: an unknown command or flag, a missing argument or flag value, a flag value that is not valid, or no buildable main package named.",
		Fix:   "Follow the help lines: the closest command or flag when one is close, and the command that prints the usage (marmot --help, or marmot CMD -h).",
		match: lazy(`(is not a main package|is not supported; name one main package|^bad -|^unsupported -target|no packages matched|^flag provided but not defined)`)},
	{Code: CodeSetup, Title: "build setup incomplete",
		Text:  "The build needs a file that is not installed: the C headers and libraries of the target (a sysroot) for cgo or a cross build, the musl sysroot for -static, or a runtime library built for the target or mode (-race, the trace build).",
		Fix:   "Run the command the error names: marmot sysroot add TARGET (add -libc musl for -static), marmot runtime add TARGET, or the make command for the runtime library. MARMOT_SYSROOT points at a copy of the target's root instead.",
		match: lazy(`(run marmot sysroot add|needs the musl sysroot|needs the target's C headers|no C target for|^no (musl )?sysroot for|is missing; run make -C runtime/core|run marmot runtime add)`)},
	{Code: CodeLink, Title: "link error",
		Text:  "The program compiled but did not link: a function has no body (no assembly or runtime overlay provides it), a symbol is missing from the runtime library, or two object files define the same symbol. The message names the symbols and the source lines that reference them. A missing C function that marmot calls itself (for example floorf) is a marmot bug. Another missing C function needs its library.",
		Fix:   "If the function comes from the standard library, marmot does not support it yet; report it. For your own code, give the function a body. For a missing C function of your cgo code, link its library with #cgo LDFLAGS: -lNAME or #cgo pkg-config: NAME. For a C function that marmot calls itself, report the bug with the bundle.",
		match: lazy(`(` + linkText + `|missing function body|ld: )`)},
	{Code: CodeInternal, Title: "internal compiler error",
		Text:  "marmot failed on a valid program. This is a bug in marmot, not in your code. The report bundle has what is needed to reproduce it.",
		Fix:   "Report the bug with the bundle. As a workaround try -O 0, or MARMOT_TIER0=0.",
		match: lazy(`(marmot-backend failed|internal error|marmot-backend timed out|LLVM ERROR|Assertion .* failed|^panic: |marmot-pcln|dsymutil failed|clang failed|failed: signal)`)},
	{Code: CodeUnsupported, Title: "not supported by marmot",
		Text: "The program uses a feature marmot does not support yet (for example plugins, or a body-less function without an overlay).",
		// After CodeInternal: an internal error whose text holds
		// "unsupported" (an LLVM "unsupported relocation") is internal.
		match: lazy(`(not supported|unsupported)`)},
	{Code: CodePanic, Title: "runtime panic",
		Text: "The program panicked and no deferred recover stopped it. The trace lists the goroutine's frames, innermost first."},
	{Code: CodeFatal, Title: "fatal runtime error",
		Text: "The runtime stopped the program: a deadlock, out of memory, a concurrent map write, or a broken invariant. Fatal errors cannot be recovered."},
	{Code: CodeTestFail, Title: "test failed",
		Text: "A test called t.Error, t.Fatal or panicked."},
	{Code: CodeVet, Title: "vet finding",
		Text: "go vet's analyzers found code that compiles but is likely wrong: a Printf format that does not match its arguments, a copied lock, an unreachable statement, a struct tag that does not parse. The note names the analyzer.",
		Fix:  "Follow the finding; marmot fix applies the machine applicable ones."},
	{Code: CodeLint, Title: "lint finding",
		Text: "A staticcheck style analyzer found a bug pattern, a deprecated API, or code that can be simpler. The note names the analyzer (SA, S, ST and QF numbers follow staticcheck).",
		Fix:  "Follow the finding, or silence it for one line with a //lint:ignore comment that says why."},
	{Code: CodeModernize, Title: "modernize suggestion",
		Text: "The code can use a newer language or library feature that the module's go version allows (min and max, range over int, slices and maps functions, strings.Cut, ...). Behavior is unchanged.",
		Fix:  "marmot fix applies these."},
	{Code: CodeNotFmt, Title: "not formatted",
		Text: "The file is not in gofmt layout, or its imports are not as goimports would write them.",
		Fix:  "Run marmot fmt."},
	{Code: CodeGopls, Title: "gopls finding",
		Text: "An analyzer of gopls (simplifications, unused parameters, ...) has a suggestion.",
		Fix:  "Follow the finding; marmot fix applies the machine applicable ones."},
	{Code: CodeVuln, Title: "known vulnerability",
		Text: "The program calls code of a module version with a known vulnerability (from the Go vulnerability database). Only vulnerabilities in reached code are reported.",
		Fix:  "Upgrade the module to the fixed version the finding names."},
	{Code: CodeNotTidy, Title: "go.mod not tidy",
		Text: "go.mod or go.sum lists modules the build does not need, or lacks ones it does.",
		Fix:  "Run go mod tidy."},
	{Code: CodeCross, Title: "cross build failure",
		Text: "The module builds for this platform but not for another one it is checked for: a file with a build tag or a platform name is missing a function or uses one that does not exist there.",
		Fix:  "Add the missing implementation for that platform, or a build tag that excludes the package there."},
	{Code: CodeDeadcode, Title: "unreachable function",
		Text: "No path from main or a test reaches the function, so it is dead code.",
		Fix:  "Remove it, or use it."},
	{Code: CodeExhaustive, Title: "switch misses cases",
		Wrong: "type Color int\nconst (Red Color = iota; Green; Blue)\n\nswitch c {\ncase Red, Green:\n}",
		Right: "switch c {\ncase Red, Green:\ncase Blue:\n\t// handled, or nothing to do\n}",
		Text:  "A switch on an enum-like type (a defined integer or string type with package level constants of that type) does not handle every constant, or a type switch on a sealed interface (one with an unexported method, so only its package implements it) does not handle every implementation, and there is no default clause. A value added to the enum later then goes unnoticed.",
		Fix:   "Handle the missing values, add a default clause, or write //exhaustive:ignore on the line before the switch. marmot fix adds the missing cases with empty bodies, which keeps the behavior."},
	{Code: CodeNil, Title: "possible nil dereference",
		Wrong: "func find(id int) (*User, error) {\n\tif id == 0 {\n\t\treturn nil, nil\n\t}\n\t...\n}\n\nu, err := find(id)\nif err != nil {\n\treturn err\n}\nfmt.Println(u.Name) // u is nil for id 0",
		Right: "u, err := find(id)\nif err != nil {\n\treturn err\n}\nif u == nil {\n\treturn errNotFound\n}\nfmt.Println(u.Name)",
		Text:  "A pointer is dereferenced, or a map written to, where it can be nil: it is nil on one path into the use (var p *T; if c { p = &T{} }; p.f), or it comes from a function that returns nil with a nil error (or with ok true), in this package or another. A use dominated by a nil check is not reported.",
		Fix:   "Check for nil before the use, or make the function return an error instead of nil, nil."},
	{Code: CodeHeapAlloc, Title: "heap allocation",
		Wrong: "func newPoint() *Point {\n\treturn &Point{1, 2} // returned: heap\n}",
		Right: "func point() Point {\n\treturn Point{1, 2} // a value: no allocation\n}",
		Text:  "marmot build -allocs lists where the program allocates on the heap and why the object could not live in the frame: it is returned, stored in memory that outlives the function or in a global, passed to a call that may keep it, captured by an escaping closure, converted to an interface, kept across loop iterations, or too large for the frame. Heap allocations cost time in the allocator and the garbage collector; those in loops cost on every iteration.",
		Fix:   "Return values instead of pointers, pass buffers in, keep large arrays out of loops, or avoid interfaces on hot paths."},
	{Code: CodeVerify, Title: "possible run-time panic",
		Wrong: "func Header(b []byte) (byte, uint16) {\n\tif len(b) < 2 {\n\t\treturn 0, 0\n\t}\n\treturn b[0], uint16(b[1])<<8 | uint16(b[2]) // len(b) == 2 panics\n}",
		Right: "func Header(b []byte) (byte, uint16) {\n\tif len(b) < 3 {\n\t\treturn 0, 0\n\t}\n\treturn b[0], uint16(b[1])<<8 | uint16(b[2])\n}",
		Text:  "marmot verify found an operation that can panic at run time (index or slice out of range, nil dereference, division by zero, ...). A manifest finding is a panic that a guard in the code fails to exclude: the code tests the quantity, but with a weaker bound than the operation needs, so the input the message names passes the guard and panics. A latent finding is a panic for some inputs of the function, a precondition its callers must meet; latent findings are notes and are shown with -latent. The verify object in JSON has the obligation, the condition, the status and the assumptions the result depends on.",
		Fix:   "Tighten the guard to the bound the operation needs, or check the input before the operation. A fix that returns early silences the panic but can change behavior: the program's tests decide."},
	{Code: CodeOther, Title: "error",
		Text: "An error without a more specific code. The message says what is wrong."},
}

var codeIndex = func() map[string]*CodeInfo {
	m := map[string]*CodeInfo{}
	for i := range codeTable {
		m[codeTable[i].Code] = &codeTable[i]
	}
	return m
}()

// Classify returns the code for a message.
func Classify(msg string) string {
	first, _, _ := strings.Cut(msg, "\n")
	for i := range codeTable {
		if m := codeTable[i].match; m != nil && m.MatchString(first) {
			return codeTable[i].Code
		}
	}
	return CodeOther
}

// Lookup returns the description of a code, or nil.
func Lookup(code string) *CodeInfo {
	return codeIndex[strings.ToUpper(code)]
}

// AllCodes lists every code in numeric order.
func AllCodes() []CodeInfo {
	out := make([]CodeInfo, 0, len(codeTable))
	for i := 0; i <= 499; i++ {
		if c := codeIndex[codeName(i)]; c != nil {
			out = append(out, *c)
		}
	}
	return out
}

func codeName(i int) string {
	const digits = "0123456789"
	return "M0" + string(digits[i/100]) + string(digits[i/10%10]) + string(digits[i%10])
}
