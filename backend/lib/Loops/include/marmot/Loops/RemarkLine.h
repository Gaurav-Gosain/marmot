// RemarkLine.h: one remark line, written to stderr in one piece.
//
// The backend optimizes modules on a thread pool, and every thread writes
// its remarks to llvm::errs(), which is unbuffered: each << is a write of
// its own, so the pieces of two threads' lines interleave. The driver keeps
// only lines that start with "loops: " or "gpu: ", so an interleaved line is
// lost or garbled (backend/test/loops/gpu-rtsign.mlir lost its main.mmul
// remark about one build in two at the default job count). A RemarkLine
// collects the line in a string and writes it with one call under a lock
// when the statement ends:
//
//   RemarkLine() << "loops: " << F.getName() << ": ...\n";
//
// backend/test/driver/remark-lines.mlir fails on a remark written to errs()
// piece by piece.
#ifndef MARMOT_LOOPS_REMARKLINE_H
#define MARMOT_LOOPS_REMARKLINE_H

#include "llvm/Support/raw_ostream.h"

#include <mutex>
#include <string>

namespace marmot {

class RemarkLine {
public:
  RemarkLine() = default;
  RemarkLine(const RemarkLine &) = delete;
  RemarkLine &operator=(const RemarkLine &) = delete;
  ~RemarkLine() {
    os.flush();
    std::lock_guard<std::mutex> lock(mutex());
    llvm::errs() << buf;
    llvm::errs().flush();
  }
  template <class T> llvm::raw_ostream &operator<<(const T &v) {
    return os << v;
  }
  // stream is the line's stream, for print(raw_ostream &) calls.
  llvm::raw_ostream &stream() { return os; }

private:
  static std::mutex &mutex() {
    static std::mutex m;
    return m;
  }
  std::string buf;
  llvm::raw_string_ostream os{buf};
};

} // namespace marmot

#endif
