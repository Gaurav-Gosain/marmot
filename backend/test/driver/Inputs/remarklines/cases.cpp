// Cases for remark_lines.py: lines 4 and 6 write a remark piece by piece.
#include "marmot/Loops/RemarkLine.h"
void f(llvm::StringRef name, llvm::StringRef kerr) {
  llvm::errs() << "loops: " << name << ": loop\n";
  marmot::RemarkLine() << "loops: " << name << ": loop\n";
  llvm::errs()
      << "gpu: " << kerr << "\n";
  llvm::errs() << "exit block " << name << "\n";
}
