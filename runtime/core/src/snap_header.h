// Code generated from snapHeader in internal/driver/snapheader.go; DO NOT EDIT.
// Regenerate: MARMOT_UPDATE_SNAPHDR=1 go test -run TestSnapHeaderGenerated ./internal/driver
// snap.c includes it after snap_gent and struct snap_input.

enum { SNAP_NFEAT = 6 };

// The header of the snapshot table (driver snap.s, .Lsnap_tab).
typedef struct {
  uint64_t magic;  // SNAP_MAGIC
  uint64_t nglobs;
  const snap_gent *globs;
  uint64_t nmaps;
  void *const *maps;
  uintptr_t lo;  // the snapshot objects: first
  uintptr_t hi;  // the snapshot objects: end
  uint64_t feat[SNAP_NFEAT];  // CPU features of the build machine
  uint64_t hashkey;  // runtime.hashkey of the runner
  uint64_t ninputs;
  const struct snap_input *inputs;  // the environment the inits read
  uint64_t nargv0;
  uintptr_t *const *argv0;  // string headers that hold os.Args[0] (patch slots)
} snap_data;
