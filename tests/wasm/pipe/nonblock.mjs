// nonblock.mjs: preloaded with node --import, it opens process.stdout,
// which makes libuv put the stdout pipe in non-blocking mode, as a host
// that also writes to its stdout does. The program's fd_write then meets
// EAGAIN when the pipe is full.
process.stdout;
