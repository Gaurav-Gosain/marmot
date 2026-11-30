# threads-dialects.mlir: a module over 1 MB whose function bodies hold
# {go.unsafe} loads, so the tier0 reader reads the bodies on several threads
# and each thread parses the Go attribute through the MLIR parser (which
# loads the Go dialect when no one has yet). Usage: threads_dialects_gen.py OUT
import sys
out = open(sys.argv[1], "w")
out.write("module {\n")
n = 0
size = 0
while size < 1300000:
    s = ("  llvm.func @f%d(%%arg0: !llvm.ptr) -> i64 {\n"
         "    %%0 = llvm.load %%arg0 {go.unsafe} : !llvm.ptr -> i64\n"
         "    llvm.return %%0 : i64\n"
         "  }\n") % n
    out.write(s)
    size += len(s)
    n += 1
out.write("}\n")
