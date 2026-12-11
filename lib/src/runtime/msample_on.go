// The heap profile of a MARMOT_MSAMPLE=1 build: the runtime core samples
// in the allocation fast paths, and each stack starts at the caller of the
// allocation function.

//go:build marmot_msample

package runtime

const msampleBuild = true
