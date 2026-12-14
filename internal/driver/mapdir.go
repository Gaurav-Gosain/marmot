package driver

import (
	"os"
	"slices"
)

// The directory map is a build-time switch: with MARMOT_MAPDIR=1 in the
// environment of marmot build, the runtime package gets the marmot_mapdir
// tag and builds lib/src/runtime/map_dir.go (a directory of swiss tables of
// at most 1024 slots, as gc's maps) instead of map.go (one flat table).
// Pure Go: every target, no runtime core change. (MARMOT_* variables are in
// the cache key.) It turns the init snapshot off: snap.c reads and writes
// map.go's hmap fields at fixed offsets.

const mapdirTag = "marmot_mapdir"

// mapdir reports whether the build uses the directory map.
func (b *build) mapdir() bool { return os.Getenv("MARMOT_MAPDIR") == "1" }

// mapdirTags adds the tag to tags under MARMOT_MAPDIR=1.
func (b *build) mapdirTags(tags []string) []string {
	if !b.mapdir() || slices.Contains(tags, mapdirTag) {
		return tags
	}
	return append(slices.Clip(tags), mapdirTag)
}
