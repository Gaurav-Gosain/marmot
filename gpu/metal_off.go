//go:build !(darwin && marmot_metal)

package gpu

// Metal reports whether the build runs kernels on the GPU with Metal
// (marmot on darwin, unless MARMOT_GPU_METAL=0). marmot gen then writes each kernel's MSL. The
// constant has no marmot term in its tag: the .mgo type pass runs the
// stock go command without that tag and must see it too.
const Metal = false
