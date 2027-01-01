package codegen

// programKeys says, for every field of Program, why a module that the
// cache reuses in another program is still right when the field differs
// between the two programs. A field either enters the cache key or is
// key-neutral, for each of the two caches:
//
//   - separate: the module key of separate (dev) builds, driver moduleKey:
//     the flags and toolchain, the program flags (driver progFlags: hr, ke,
//     rc) and the loader's ModBase of the package (its files, its imports'
//     API and facts).
//   - whole: the package key of whole-program builds, driver packageKeys:
//     the package's source key and PackageKey (usedMethodsHash, dead
//     globals, dropped pushes).
//
// An entry is "key: WHERE" (the field enters that key; TestProgramKeys
// checks that WHERE's code names it) or "neutral: REASON". A field without
// an entry fails TestProgramKeys: whole-program facts that change a module
// and are missing from its key made modules of one program wrong in another
// twice (bd41e1aa: the dropped compatibility pushes; the hr program flag:
// reflect's type links).
var programKeys = map[string][2]string{
	// Locks, once-guards and memo tables: computed again from the same
	// inputs, they hold no fact of their own.
	"verifyOnce": {"neutral: guards verifyEnvV", "neutral: guards verifyEnvV"},
	"fb": {"neutral: checker fallbacks of this build; their switches are in the key base, and a module with a fallback is not left in the cache (driver spillParts)",
		"neutral: checker fallbacks of this build; their switches are in the key base, and a module with a fallback is not left in the cache (driver spillParts)"},
	"allocMu":    {"neutral: a lock", "neutral: a lock"},
	"recMu":      {"neutral: a lock", "neutral: a lock"},
	"mu":         {"neutral: a lock", "neutral: a lock"},
	"escMu":      {"neutral: a lock", "neutral: a lock"},
	"tagAdd":     {"neutral: a lock", "neutral: a lock"},
	"tagsFinal":  {"neutral: a phase flag of the tag computation", "neutral: a phase flag of the tag computation"},
	"syms":       {"neutral: a memo of symbol names, from the function and its package", "neutral: a memo of symbol names, from the function and its package"},
	"locFiles":   {"neutral: a memo of file names, from the file and the trim options (flags)", "neutral: a memo of file names, from the file and the trim options (flags)"},
	"wrDone":     {"neutral: a memo of paramWritten summaries over code the module may read", "neutral: a memo of paramWritten summaries over code the module may read"},
	"panicMemo":  {"neutral: a memo over the function's own code", "neutral: a memo over the function's own code"},
	"goForSites": {"neutral: a memo over the code of the literal's parent, in the same package", "neutral: a memo over the code of the literal's parent, in the same package"},

	// The build configuration and the escape checker's inputs: flags and
	// MARMOT_* variables are in the key base (driver initKeyBase).
	"opts":         {"neutral: build options from flags and the target (key base); KeepExported and ReflectCall are ke and rc", "neutral: build options from flags and the target (key base)"},
	"verifyEnvV":   {"neutral: the switches in force (key base) and functions of this program's code", "neutral: the switches in force (key base) and functions of this program's code"},
	"passcheck":    {"neutral: the checkers only read decisions (noCodeEffect); a reject fails the build", "neutral: the checkers only read decisions (noCodeEffect); a reject fails the build"},
	"realRootOnce": {"neutral: guards realRoot", "neutral: guards realRoot"},
	"realRoot":     {"neutral: the GOROOT of the toolchain and root (key base)", "neutral: the GOROOT of the toolchain and root (key base)"},

	// The loaded program. A module's code comes from its own package and
	// what it may look into: its source and its imports' API and facts are
	// in both keys.
	"prog":         {"neutral: the SSA program; a module reads its own package and dependencies (ModBase)", "neutral: the SSA program; a module reads its own package and dependencies (source key)"},
	"fset":         {"neutral: positions of files in the key", "neutral: positions of files in the key"},
	"runtime":      {"neutral: package runtime, a dependency of every module", "neutral: package runtime, a dependency of every module"},
	"pkgs":         {"neutral: the list of packages; a whole-program fact read from it needs its own entry (hasReflect)", "neutral: the list of packages; a whole-program fact read from it needs its own entry (hasReflect)"},
	"pkgOf":        {"neutral: an index of pkgs", "neutral: an index of pkgs"},
	"files":        {"neutral: the syntax of packages in the key", "neutral: the syntax of packages in the key"},
	"infos":        {"neutral: the type information of packages in the key", "neutral: the type information of packages in the key"},
	"budget":       {"neutral: only when modules are generated, not what they contain", "neutral: only when modules are generated, not what they contain"},
	"exportPkg":    {"neutral: packages loaded from export data (dependencies, in ModBase)", "neutral: not used: whole-program builds load everything from source"},
	"bodylessDecl": {"neutral: functions of export-data packages (dependencies)", "neutral: not used: whole-program builds load everything from source"},
	"byPkg":        {"neutral: each package's functions, from its source", "neutral: each package's functions, from its source (dropped pushes are in PackageKey)"},
	"owner":        {"neutral: the package that emits each function, from the sources (shared generic instances: genericPkg)", "neutral: the package that emits each function, from the sources"},
	"home":         {"neutral: unused in separate builds", "neutral: modules are not cached with home instances (driver cacheable)"},
	"recursive":    {"neutral: recursion cycles inside a package, from its source", "neutral: recursion cycles inside a package, from its source"},
	"recWrap":      {"neutral: from the function's own code", "neutral: from the function's own code"},
	"loops":        {"neutral: the loop statements and //marmot:unroll lines of a file, from its source", "neutral: the loop statements and //marmot:unroll lines of a file, from its source"},
	"genericPkg":   {"neutral: packages whose API exposes generic code (genapi), from their API (ModBase)", "neutral: unused in whole-program builds"},
	"importTags":   {"neutral: escape tags of dependencies, from their facts (ModBase)", "neutral: escape tags of dependencies, from their source (source key)"},

	// Source directives, each from the file that has it.
	"linkname":        {"neutral: //go:linkname, from the package's source", "neutral: //go:linkname, from the package's source"},
	"dynamic":         {"neutral: //go:cgo_import_dynamic, from the package's source", "neutral: //go:cgo_import_dynamic, from the package's source"},
	"pragmas":         {"neutral: pragmas, from the package's source (other packages': their API)", "neutral: pragmas, from the sources"},
	"marmotDirs":      {"neutral: //marmot:fastmath and //marmot:target, from the package's source", "neutral: //marmot:fastmath and //marmot:target, from the package's source"},
	"wasmImports":     {"neutral: //go:wasmimport, from the package's source", "neutral: //go:wasmimport, from the package's source"},
	"wasmExports":     {"neutral: //go:wasmexport, from the package's source", "neutral: //go:wasmexport, from the package's source"},
	"wasmExportFirst": {"neutral: an index of wasmExports", "neutral: an index of wasmExports"},
	"wasmImportLines": {"neutral: //go:wasmimport lines, from the package's source", "neutral: //go:wasmimport lines, from the package's source"},
	"varLinkname":     {"neutral: //go:linkname of variables, from the sources", "neutral: //go:linkname of variables, from the sources"},
	"globalLink":      {"neutral: //go:linkname targets of variables, from the package's source", "neutral: //go:linkname targets of variables, from the package's source"},
	"dylibs":          {"neutral: libraries of //go:cgo_import_dynamic, for the link only", "neutral: libraries of //go:cgo_import_dynamic, for the link only"},
	"fmaBlocked":      {"neutral: positions in the package's own source", "neutral: positions in the package's own source"},
	"mainPath":        {"neutral: not read in separate builds", "neutral: a root of the reachability that makes usedMethods (usedMethodsHash)"},

	// Whole-program facts.
	"hasReflect":      {"key: hr", "key: usedMethodsHash"},
	"keepExported":    {"key: ke", "key: usedMethodsHash"},
	"reflectCall":     {"key: rc", "key: usedMethodsHash"},
	"sigOps":          {"neutral: not computed in separate builds", "key: usedMethodsHash"},
	"usedMethods":     {"neutral: not computed in separate builds (keepExported instead)", "key: usedMethodsHash"},
	"usedMethodsHash": {"neutral: not computed in separate builds", "key: PackageKey"},
	"pruneFacts":      {"neutral: MARMOT_PRUNE_METHODS (key base)", "neutral: false in whole-program builds"},
	"droppedPushes":   {"neutral: separate builds keep every push", "key: PackageKey"},
	"ifaceTypes":      {"neutral: not computed in separate builds", "key: usedMethodsHash"},
	"ifaceTypeList":   {"neutral: not computed in separate builds", "neutral: the types of ifaceTypes"},
	"implCache":       {"neutral: not computed in separate builds", "neutral: a memo over ifaceTypeList"},
	"methodTypes":     {"neutral: not computed in separate builds", "neutral: an index of ifaceTypeList"},
	"methodTypesOnce": {"neutral: not computed in separate builds", "neutral: the lock of methodTypes"},
	"punned":          {"neutral: not computed in separate builds (punAll)", "key: usedMethodsHash"},
	"punAll":          {"neutral: always true in separate builds", "key: usedMethodsHash"},
	"localPun":        {"neutral: not computed in separate builds", "neutral: conversions in the function's own code"},
	"snapMut":         {"neutral: init snapshot builds are not incremental (driver incremental)", "neutral: the code of the start packages, which a reader of their variables imports (source key)"},
	"globalRead":      {"neutral: not computed in separate builds", "key: PackageKey"},
	"liveFuncs":       {"neutral: not computed in separate builds", "neutral: input of the MARMOT_PASSCHECK dead initializer check, which changes no output"},
	"deadInitUses":    {"neutral: not computed in separate builds", "neutral: input of the MARMOT_PASSCHECK dead initializer check, which changes no output"},
	"allUses":         {"neutral: input of the MARMOT_PASSCHECK static load check; a reject leaves no module in the cache (driver spillParts)", "neutral: input of the MARMOT_PASSCHECK static load check; a reject leaves no module in the cache (driver spillParts)"},

	// Escape, region and slot analyses: summaries of code the module may
	// look into (sameUnit), with the switches in the key base.
	"esc":       {"neutral: summaries of code in the module's unit and of dependencies' tags", "neutral: summaries over the program's code, which the source keys cover"},
	"regions":   {"neutral: summaries of code the module may look into", "neutral: summaries over the program's code, which the source keys cover"},
	"deep":      {"neutral: summaries of code the module may look into", "neutral: summaries over the program's code, which the source keys cover"},
	"byValue":   {"neutral: from the closure's own code", "neutral: from the closure's own code"},
	"ctorSlots": {"neutral: from code the module may look into", "neutral: from the program's code, which the source keys cover"},
	"slotPlans": {"neutral: from code the module may look into", "neutral: from the program's code, which the source keys cover"},

	// Kernel funcs of -gpu builds (gpukernel.go).
	"gpuKernels": {"neutral: kernel funcs of the package's own source, marked only with -gpu (key base)", "neutral: kernel funcs of the package's own source, marked only with -gpu (key base)"},
	"noFuse":     {"neutral: kernel funcs of the package's own source and their callees in it, on arm64 (key base)", "neutral: kernel funcs of the program's source and their callees (source key)"},
	"gpuDevice":  {"neutral: functions of package gpu that a kernel calls; gpu exposes generic code, so its source is in ModBase (genapi)", "neutral: functions of package gpu that a kernel calls, from its source (source key)"},
}
