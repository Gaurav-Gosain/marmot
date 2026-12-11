// The heap profile of a build without MARMOT_MSAMPLE: the runtime core
// samples in the allocation slow path (msample_on.go has the other build).

//go:build !marmot_msample

package runtime

const msampleBuild = false
