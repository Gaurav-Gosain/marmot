// Checks of wasi.js (and memfs.js under it), run by TestWasiHost with node: every call of
// WASI preview 1 is there and none answers ENOSYS, and a program with no file system of its
// own gets an empty one with / preopened, so a missing file is ENOENT.
import { runWasi } from './wasi.js';

const PREVIEW1 = `args_get args_sizes_get environ_get environ_sizes_get clock_res_get clock_time_get
fd_advise fd_allocate fd_close fd_datasync fd_fdstat_get fd_fdstat_set_flags fd_fdstat_set_rights
fd_filestat_get fd_filestat_set_size fd_filestat_set_times fd_pread fd_prestat_get
fd_prestat_dir_name fd_pwrite fd_read fd_readdir fd_renumber fd_seek fd_sync fd_tell fd_write
path_create_directory path_filestat_get path_filestat_set_times path_link path_open path_readlink
path_remove_directory path_rename path_symlink path_unlink_file poll_oneoff proc_exit proc_raise
sched_yield random_get sock_accept sock_recv sock_send sock_shutdown`.split(/\s+/);
const ENOSYS = 52, ENOENT = 44;

// the smallest program: a memory and an empty _start
const wasm = new Uint8Array([0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
  0x01, 0x04, 0x01, 0x60, 0x00, 0x00, 0x03, 0x02, 0x01, 0x00, 0x05, 0x03, 0x01, 0x00, 0x01,
  0x07, 0x13, 0x02, 0x06, ...new TextEncoder().encode('memory'), 0x02, 0x00, 0x06, ...new TextEncoder().encode('_start'), 0x00, 0x00,
  0x0a, 0x04, 0x01, 0x02, 0x00, 0x0b]);

let failed = 0;
const fail = (m) => { failed++; console.log('FAIL ' + m); };
for (const files of [undefined, false]) {
  let wasi, memory;
  const instantiate = WebAssembly.instantiate;
  WebAssembly.instantiate = async (mod, imports) => {
    wasi = imports.wasi_snapshot_preview1;
    const inst = await instantiate.call(WebAssembly, mod, imports);
    memory = (inst.instance ?? inst).exports.memory;
    return inst;
  };
  const code = await runWasi(wasm, { fs: files });
  WebAssembly.instantiate = instantiate;
  const tag = files === false ? 'no fs' : 'default fs';
  if (code !== 0) fail(tag + ': exit ' + code);
  for (const name of PREVIEW1) {
    if (name === 'proc_exit') continue;
    const r = wasi[name](0, 0, 0, 0, 0, 0n, 0n, 0, 0);
    if (r === ENOSYS) fail(tag + ': ' + name + ' answers ENOSYS');
  }
  if (files === false) continue;
  // os.Open("missing.conf"): fd 3 is / ; the path at 1024, the new fd at 2048
  const m = new Uint8Array(memory.buffer);
  const put = (s) => { const b = new TextEncoder().encode(s); m.set(b, 1024); return b.length; };
  const v = new DataView(memory.buffer);
  if (wasi.fd_prestat_get(3, 2048) !== 0 || v.getUint32(2052, true) !== 1) fail('fd 3 is not the preopened /');
  let r = wasi.path_open(3, 0, 1024, put('missing.conf'), 0, 0n, 0n, 0, 2048);
  if (r !== ENOENT) fail('open of a missing file: errno ' + r + ', want ENOENT (44)');
  r = wasi.path_open(3, 0, 1024, put('tmp/x'), 1, 0n, 0n, 0, 2048);
  if (r !== 0) fail('create /tmp/x: errno ' + r);
  r = wasi.path_filestat_get(3, 0, 1024, put('tmp'), 2048);
  if (r !== 0 || v.getUint8(2048 + 16) !== 3) fail('/tmp is not a directory: errno ' + r);
}
console.log(failed ? 'FAIL' : 'ok');
process.exit(failed ? 1 : 0);
