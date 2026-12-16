// WasmSret.h: big results through a caller slot on wasm32.
#pragma once

namespace llvm {
class Module;
}

namespace marmot {

// sretBigResults rewrites, on a wasm32 module, every function and every call
// whose result is a struct or array of more than 256 bytes (codegen's big
// value size) so that the caller passes a slot for the result as a new first
// parameter (sret, as clang returns C aggregates there) and the function
// returns void. Without it, instruction selection gives each such call site
// its own return slot in the caller's frame (wasm has no multivalue in
// marmot's output), and at -O0 no two call sites share one: 22 calls of a
// function that returns two [256]byte arrays took 11 KiB of a 7 KiB frame
// budget (tests/run/core/overlap_copy.go). Here one slot per function and
// result type serves every call: each call loads the result right after it
// returns, so no two uses of the slot overlap. The rule depends only on the
// function type, so separately compiled modules agree, also on indirect
// calls. Other targets keep their output: the caller checks the triple.
void sretBigResults(llvm::Module &m);

} // namespace marmot
