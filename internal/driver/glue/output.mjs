// output.mjs turns what a WASI program writes to fds 1 and 2 into whole
// lines, for glue that logs through console.log (one call per line). The
// -target workers and -target web glue both import it, and a build puts
// this file, without "export", in place of that import (glue.go).
//
// Each fd has its own decoder in stream mode and its own partial line, so
// a rune that spans two writes decodes whole, and writes to fd 1 and fd 2
// that interleave do not mix.
export function outputLines(emit) {
  const dec = [null, new TextDecoder(), new TextDecoder()];
  const part = ["", "", ""];
  // write takes the bytes of one write to fd (1 or 2) and calls emit(fd,
  // line) for each line it completes, without the newline.
  return function write(fd, bytes) {
    let s = part[fd] + dec[fd].decode(bytes, { stream: true });
    let k;
    while ((k = s.indexOf("\n")) >= 0) {
      emit(fd, s.slice(0, k));
      s = s.slice(k + 1);
    }
    part[fd] = s;
  };
}
