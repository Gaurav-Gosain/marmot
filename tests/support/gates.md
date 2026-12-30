# Opt-in lifetime and memory transforms

Input of tests/support for docs/support-matrix.md: every transform behind a
switch and whether it is on by default. A transform is on by default only
after a proof review and a full conformance matrix plus fuzz round with it
forced on. Update a row when the switch or the default changes.

| Transform | Switch | Default |
| --- | --- | --- |
| In-place reuse (reuse.go) | MARMOT_REUSE | off |
| Capture by value (escape.go allocSettled) | MARMOT_BYVALUE (=0 turns it off) | on |
| Region inference (region.go) | MARMOT_REGIONS | off |
| Frame regions (frameregion.go) | MARMOT_FRAME_REGIONS | off |
| Allocation sinking (allocsink.go) | MARMOT_ALLOCSINK | off |
| Escape summaries, cross package, extended rules | MARMOT_ESCAPE_SUMMARY, MARMOT_XPKG_ESCAPE, MARMOT_ESCAPE_EXT (=0 turns each off) | on |
| Conversion and make frame buffers (stackconv.go) | MARMOT_STACKCONV (=0 turns it off) | on |
| Intraprocedural escape (default path) | on | on |
| go-strings S3 no-copy (backend) | -no-strings-nocopy | on |
| Defer record elision (panics.go) | MARMOT_DEFERELIDE (=0 turns it off) | on |
| append(s, make([]T, n)...) without the temporary (memory.go) | MARMOT_APPENDMAKE (=0 turns it off) | on |
| Interface calls with one dynamic type use that method's summaries (devirt1.go) | MARMOT_DEVIRT1 (=0 turns it off) | on |
| Constructor results in a slot of the caller's frame (ctorslot.go) | MARMOT_CTORSLOT (=0 turns it off) | on |
| Slots of constructor results with pointers, zeroed where the object is dead (ctorslotptr.go) | MARMOT_CTORSLOT_PTR (=0 turns it off) | on |
| Dead initializer removal (staticinit.go) | MARMOT_DEADINIT (=0 turns it off) | on |
| Package variables that init copies from other static variables become static data, and map literals with constant keys fold every constant entry (staticglobal.go, maplit.go) | MARMOT_MAPLIT_ALL (=0 turns it off) | on |
| Build info for runtime/debug.ReadBuildInfo and go version -m (buildinfo.go) | MARMOT_BUILDINFO (=0 turns it off) | on |
| Up-to-date check reads the commit from the .git files and runs git status alone, beside the input hashing (vcsfast.go) | MARMOT_VCS_FAST (=0 turns it off) | on |
| go env runs once per variable in a build (loader) | MARMOT_FASTSTART (=0 turns it off) | on |
| A value stored into a variable that closures capture escapes only if a load of it or a capturing closure escapes (esccapture.go) | MARMOT_ESC_CAPTURE (=0 turns it off) | on |
| Small scalars in an interface point into a table of the runtime (GoToLLVM.cpp boxScalar) | MARMOT_BOXSCALAR (=0 turns it off) | on |
| Per-site itab caches for assertions to non-empty interfaces (itabcache.go) | MARMOT_ITABCACHE | off |
| Allocation without zeroing (rtcore rt_alloc_nozero, 569d095; poison fill c8e0a15) | callers only | on |
| API module keys of incremental dev builds (driver/stamp.go moduleKey) | MARMOT_API_KEYS=0 turns off | on |

Incremental build changes (module keys, separate compilation, the cache) gate on
tests/incremental plus tests/editfuzz: a sweep of cmd/marmot with a writable copy
of GOROOT (`-prog self -sweep -goroot DIR`), keys on and off, 0 failures.

## Regular gates

A change to the compiler or the runtime lands after these pass at its commit:

- The conformance matrix: `go run ./tests/conform -modes dev,release,Oz`.
- GC stress over every program: `go run ./tests/conform -modes gcstress`, 0 failures
  outside tests/known_failures.txt. `MARMOT_GCSTRESS=1` collects at every slow-path
  allocation; a program whose `NAME.gcstress` golden holds N collects at every Nth
  instead (the slowest programs: tests/goroot/peano, tests/run/gc/tree_alloc), and the
  run timeout is ten times the normal one. A failure here is a GC bug until shown
  otherwise: a timeout must be shown to be progress (collections continuing), not a hang.
- A fuzz round: `go run ./tests/fuzz -n 100 -release`.
