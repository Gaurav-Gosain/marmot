// preempt.c: asynchronous preemption of goroutines that run without
// reaching a scheduling point (a loop with no calls, or calls that never
// yield). Opt-in: MARMOT_ASYNCPREEMPT=1.
//
// sysmon finds a P whose schedtick has not moved for 10 ms while other work
// waits, and sends SIGURG to its M (at most once per 10 ms per P). The
// handler checks that the interrupted pc is safe to stop at: Go code in the
// pc table (not runtime code, not C code inlined into it, not translated
// assembly) on the goroutine's own stack, with no runtime lock held. It then
// rewrites the signal context: the thread returns into rt_async_preempt
// (arch_*.S) on the goroutine stack, below the interrupted sp and its red
// zone, with a 32-byte header:
//
//   S+0   the interrupted frame pointer   (a frame record, for stack walks)
//   S+8   the interrupted pc
//   S+16  the interrupted sp
//
// The stub saves every register and the vector state below S, calls
// rt_preempt_park (a gosched), restores them, and resumes the interrupted pc
// with the interrupted sp: iretq on amd64, a brk that the SIGTRAP handler
// here turns into the jump on arm64.
//
// Stacks never move and are scanned conservatively from the park point
// (frames at call sites with stack maps excepted), so the saved registers
// and the interrupted frame are roots while the goroutine is parked. The
// write barrier's card skipping assumes the GC phase changes only at a call:
// a concurrent cycle that finds a goroutine parked here marks with the world
// stopped (sched_any_async_parked, gc.c), as for a thread stopped by signal.

#include "internal.h"

#if RT_ARCH_WASM32 || !(RT_ARCH_AMD64 || RT_ARCH_ARM64) || !(RT_OS_LINUX || RT_OS_DARWIN)

bool preempt_on;
_Atomic uint64_t preempt_sent, preempt_done, preempt_refused[8];
void preempt_init(void) {}
void preempt_sysmon(int64_t now) { (void)now; }
bool preempt_signal(rt_m *m, void *ctx) {
  (void)m;
  (void)ctx;
  return false;
}
bool preempt_trap(void *ctx) {
  (void)ctx;
  return false;
}

#else

#include <signal.h>
#if RT_OS_LINUX
#include <ucontext.h>
#endif
#if RT_OS_DARWIN
#include <mach-o/getsect.h>
#include <mach-o/ldsyms.h>
#endif

bool preempt_on;

#define PREEMPT_SLICE 10000000  // ns a goroutine runs before sysmon preempts it

// Counters (relaxed): signals sent, stops made, and stops refused by reason.
_Atomic uint64_t preempt_sent, preempt_done, preempt_refused[8];
enum { RF_STATE, RF_STACK, RF_NOTABLE, RF_CCODE, RF_RUNTIME, RF_ASM, RF_ROOM, RF_WRAPPER };

// ---- the pc table, read in a signal handler (no allocation, no locks) ----

static const uint8_t *pt;
static uintptr_t pt_len, pt_base;
static uint32_t pt_nfuncs, pt_nfiles, pt_ndirs, pt_npkgs, pt_quantum, pt_text_end;
static uint32_t pt_func_off, pt_file_off, pt_dir_off, pt_pkg_off, pt_line_off, pt_str_off;
static uint32_t pt_ninl, pt_inl_idx, pt_inl_off;

static uintptr_t asm_lo, asm_hi;  // translated Go assembly (section marmot_asm)

#if RT_OS_LINUX
extern char __start_marmot_asm[] __attribute__((weak, visibility("hidden")));
extern char __stop_marmot_asm[] __attribute__((weak, visibility("hidden")));
#endif

static uint32_t u32(uint32_t off) {
  const uint8_t *p = pt + off;
  return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}

static uint32_t uvar(uint32_t *off) {
  uint32_t v = 0;
  for (unsigned s = 0; s < 35; s += 7) {
    uint8_t c = pt[(*off)++];
    v |= (uint32_t)(c & 0x7f) << s;
    if (c < 0x80) break;
  }
  return v;
}

static bool table_init(void) {
  const uint8_t *t;
  intptr_t len;
  uintptr_t base;
  if (!rt_pcln(&t, &len, &base) || len < 72 || __builtin_memcmp(t, "MRMTPCLN", 8) != 0) return false;
  pt = t, pt_len = (uintptr_t)len, pt_base = base;
  uint32_t version = u32(8);
  if (version < 2 || version > 5) return false;
  pt_nfuncs = u32(12), pt_nfiles = u32(16), pt_ndirs = u32(20), pt_npkgs = u32(24);
  pt_quantum = u32(28), pt_text_end = u32(32), pt_func_off = u32(36), pt_file_off = u32(40);
  pt_dir_off = u32(44), pt_pkg_off = u32(48), pt_line_off = u32(52), pt_str_off = u32(56);
  if (version >= 3) pt_ninl = u32(60), pt_inl_idx = u32(64), pt_inl_off = u32(68);
  if (!pt_quantum) pt_quantum = 1;
  return (uintptr_t)pt_func_off + (uintptr_t)pt_nfuncs * 12 <= pt_len && pt_str_off <= pt_len && pt_nfuncs;
}

// The prefix of the string record at off (its table entry tab[idx-1]), and
// the rest of the record.
static void record(uint32_t off, uint32_t tab, uint32_t ntab, const char **prefix, const char **rest) {
  uint32_t i = pt_str_off + off;
  uint32_t idx = uvar(&i);
  *rest = (const char *)pt + i;
  *prefix = "";
  if (idx >= 1 && idx <= ntab) *prefix = (const char *)pt + pt_str_off + u32(tab + 4 * (idx - 1));
}

static bool has_prefix(const char *s, const char *p) {
  while (*p)
    if (*s++ != *p++) return false;
  return true;
}

// A package whose code keeps M or P state, or must not let other goroutines
// run in the middle of it.
// Atomics are not: an atomic load or store keeps no M or P state, and
// spinning on one is the common case to preempt.
static bool runtime_pkg(const char *prefix) {
  if (has_prefix(prefix, "internal/runtime/atomic.") || has_prefix(prefix, "runtime/internal/atomic."))
    return false;
  return has_prefix(prefix, "runtime.") || has_prefix(prefix, "internal/runtime/") ||
         has_prefix(prefix, "runtime/internal/");
}

static bool c_file(const char *name) {
  const char *e = name;
  while (*e) e++;
  if (e - name >= 2 && e[-2] == '.' && (e[-1] == 'c' || e[-1] == 'h' || e[-1] == 'S' || e[-1] == 's'))
    return true;
  return false;
}

// Why the pc may not be stopped at (RF_*), or -1 when it may.
static int pc_unsafe(uintptr_t pc) {
  if (pc >= asm_lo && pc < asm_hi) return RF_ASM;
  if (!pt || pc < pt_base || pc - pt_base >= pt_text_end) return RF_NOTABLE;
  uint32_t off = (uint32_t)(pc - pt_base);
  if (off < u32(pt_func_off)) return RF_NOTABLE;
  uint32_t lo = 0, hi = pt_nfuncs;
  while (hi - lo > 1) {
    uint32_t mid = lo + (hi - lo) / 2;
    if (u32(pt_func_off + 12 * mid) <= off) lo = mid;
    else hi = mid;
  }
  uint32_t k = lo, start = u32(pt_func_off + 12 * k);
  const char *pre, *name;
  record(u32(pt_func_off + 12 * k + 4), pt_pkg_off, pt_npkgs, &pre, &name);
  if (runtime_pkg(pre)) return RF_RUNTIME;
  // The line row at off: line 0 is a function without lines (C code).
  uint32_t i = pt_line_off + u32(pt_func_off + 12 * k + 8);
  uint32_t n = uvar(&i), line = uvar(&i), file = uvar(&i);
  uint32_t at = start, l = line, f = file;
  for (; n > 0; n--) {
    uint32_t d = uvar(&i), z = uvar(&i);
    int32_t v = (int32_t)(z >> 1) ^ -(int32_t)(z & 1);
    int32_t changed = v & 1;
    at += d * pt_quantum;
    l = (uint32_t)((int32_t)l + (v - changed) / 2);
    if (changed) f = uvar(&i);
    if (at > off) break;
    line = l, file = f;
  }
  if (line == 0) return RF_CCODE;
  if (file < pt_nfiles) {
    const char *dir, *fname;
    record(u32(pt_file_off + 4 * file), pt_dir_off, pt_ndirs, &dir, &fname);
    if (c_file(fname)) return RF_CCODE;
    if (fname[0] == '<') return RF_WRAPPER;  // <autogenerated>
  }
  // Calls inlined at off: none may be runtime code.
  if (pt_ninl) {
    uint32_t a = 0, b = pt_ninl, tree = 0;
    bool found = false;
    while (a < b) {
      uint32_t mid = a + (b - a) / 2, fk = u32(pt_inl_idx + 8 * mid);
      if (fk == k) {
        tree = pt_inl_off + u32(pt_inl_idx + 8 * mid + 4);
        found = true;
        break;
      }
      if (fk < k) a = mid + 1;
      else b = mid;
    }
    if (found) {
      uint32_t j = tree, nn = uvar(&j), nodes = j;
      for (uint32_t x = 0; x < nn; x++)
        for (int q = 0; q < 4; q++) uvar(&j);
      uint32_t nr = uvar(&j), pos = start, node = 0;
      for (uint32_t x = 0; x < nr; x++) {
        uint32_t gap = uvar(&j), len = uvar(&j), nd = uvar(&j);
        uint32_t rlo = pos + gap * pt_quantum;
        pos = rlo + len * pt_quantum;
        if (off < rlo) break;
        if (off < pos) {
          node = nd;
          break;
        }
      }
      for (uint32_t depth = 0; node != 0 && depth < 64; depth++) {
        uint32_t c = nodes, parent = 0, rec = 0;
        for (uint32_t x = 0; x < node; x++) {
          parent = uvar(&c), rec = uvar(&c);
          uvar(&c), uvar(&c);
        }
        record(rec, pt_pkg_off, pt_npkgs, &pre, &name);
        if (runtime_pkg(pre) || !pre[0]) return RF_RUNTIME;  // no package: C code inlined by LTO
        node = parent;
      }
    }
  }
  return -1;
}

// ---- setup ----

#if RT_ARCH_AMD64
uint64_t rt_preempt_cs, rt_preempt_ss;  // the user code and stack selectors, for iretq
uint64_t rt_preempt_xsize = 512;        // bytes of the save area (xsave, or fxsave without it)
uint64_t rt_preempt_xsave;              // 1: xsave, 0: fxsave
#endif

void preempt_init(void) {
  const char *e = rt_getenv("MARMOT_ASYNCPREEMPT");
  if (!(e && e[0] == '1' && e[1] == 0)) return;
  const char *gd = rt_getenv("GODEBUG");
  for (const char *s = gd; s && *s;) {
    if (has_prefix(s, "asyncpreemptoff=1") && (s[17] == 0 || s[17] == ',')) return;
    while (*s && *s != ',') s++;
    if (*s == ',') s++;
  }
  if (!table_init()) return;
#if RT_OS_LINUX
  if (__start_marmot_asm && __stop_marmot_asm) {
    asm_lo = (uintptr_t)__start_marmot_asm;
    asm_hi = (uintptr_t)__stop_marmot_asm;
  }
#else
  unsigned long size = 0;
  uint8_t *p = getsectiondata(&_mh_execute_header, "__TEXT", "__marmot_asm", &size);
  if (p && size) asm_lo = (uintptr_t)p, asm_hi = (uintptr_t)p + size;
#endif
#if RT_ARCH_AMD64
  uint16_t cs, ss;
  __asm__ volatile("mov %%cs, %0" : "=r"(cs));
  __asm__ volatile("mov %%ss, %0" : "=r"(ss));
  rt_preempt_cs = cs, rt_preempt_ss = ss;
  uint32_t a, b, c, d;
  __asm__ volatile("cpuid" : "=a"(a), "=b"(b), "=c"(c), "=d"(d) : "a"(1), "c"(0));
  if (c >> 27 & 1) {  // OSXSAVE
    __asm__ volatile("cpuid" : "=a"(a), "=b"(b), "=c"(c), "=d"(d) : "a"(0xd), "c"(0));
    rt_preempt_xsize = b;  // the size for the features enabled in XCR0
    rt_preempt_xsave = 1;
  }
#endif
  preempt_on = true;
}

// ---- sysmon ----

// Work that the running goroutine keeps waiting: runnable goroutines, or a
// due timer (a timer fires only when a P runs the timer check, so with every
// P held by a spinning goroutine a sleeper or ticker would never wake: testify's
// Eventually at GOMAXPROCS=1).
static bool work_waiting(rt_p *p, int64_t now) {
  return atomic_load(&sched.runqsize) > 0 || atomic_load(&p->runqhead) != atomic_load(&p->runqtail) ||
         atomic_load(&p->runnext) != NULL || atomic_load(&timer_next_when) <= now;
}

void preempt_sysmon(int64_t now) {
  if (!preempt_on || atomic_load(&sched.gcwaiting)) return;
  int32_t n = atomic_load(&sched.nallp);
  for (int32_t i = 0; i < n; i++) {
    rt_p *p = sched.allp[i];
    if (atomic_load(&p->status) != P_RUNNING) continue;
    uint32_t t = atomic_load_explicit(&p->schedtick, memory_order_relaxed);
    if (p->sysmon_schedtick != t) {
      p->sysmon_schedtick = t;
      p->sysmon_schedwhen = now;
      continue;
    }
    if (now - p->sysmon_schedwhen < PREEMPT_SLICE || now - p->preempt_sent < PREEMPT_SLICE) continue;
    if (!work_waiting(p, now)) continue;
    rt_m *m = __atomic_load_n(&p->m, __ATOMIC_RELAXED);
    if (!m || m->incgo > 0 || !m->thread) continue;
    p->preempt_sent = now;
    atomic_store_explicit(&m->preempt_req, 1, memory_order_release);
    atomic_fetch_add_explicit(&preempt_sent, 1, memory_order_relaxed);
    signal_preempt(m);
  }
}

// ---- the signal handler side ----

static void refuse(int why) { atomic_fetch_add_explicit(&preempt_refused[why], 1, memory_order_relaxed); }

#if RT_OS_LINUX && RT_ARCH_AMD64
#define CTX_PC(uc) ((uc)->uc_mcontext.gregs[REG_RIP])
#define CTX_SP(uc) ((uc)->uc_mcontext.gregs[REG_RSP])
#define CTX_FP(uc) ((uc)->uc_mcontext.gregs[REG_RBP])
#elif RT_OS_LINUX && RT_ARCH_ARM64
#define CTX_PC(uc) ((uc)->uc_mcontext.pc)
#define CTX_SP(uc) ((uc)->uc_mcontext.sp)
#define CTX_FP(uc) ((uc)->uc_mcontext.regs[29])
#elif RT_OS_DARWIN && RT_ARCH_AMD64
#define CTX_PC(uc) ((uc)->uc_mcontext->__ss.__rip)
#define CTX_SP(uc) ((uc)->uc_mcontext->__ss.__rsp)
#define CTX_FP(uc) ((uc)->uc_mcontext->__ss.__rbp)
#elif RT_OS_DARWIN && RT_ARCH_ARM64
#define CTX_PC(uc) ((uc)->uc_mcontext->__ss.__pc)
#define CTX_SP(uc) ((uc)->uc_mcontext->__ss.__sp)
#define CTX_FP(uc) ((uc)->uc_mcontext->__ss.__fp)
#endif

extern void rt_async_preempt(void);
#if RT_ARCH_ARM64
extern char rt_async_preempt_brk[];
#endif

// The room the stub needs below S: registers and vector state, the park
// call's frames, and a margin.
#define STUB_ROOM (16384 + 4096)

// Called from sigurg when no stop of the world waits. Returns true when the
// context now resumes into the stub.
bool preempt_signal(rt_m *m, void *ctx) {
  if (!preempt_on || !atomic_exchange_explicit(&m->preempt_req, 0, memory_order_acq_rel)) return false;
  ucontext_t *uc = ctx;
  rt_g *g = m->curg;
  rt_p *p = m->p;
  if (!g || !p || m->locks != 0 || m->incgo > 0 || atomic_load(&p->status) != P_RUNNING || p->m != m ||
      atomic_load(&g->status) != G_RUNNING || g->system) {
    refuse(RF_STATE);
    return false;
  }
  uintptr_t pc = (uintptr_t)CTX_PC(uc), sp = (uintptr_t)CTX_SP(uc);
  if (sp <= g->stack_lo || sp > g->stack_hi) {
    refuse(RF_STACK);
    return false;
  }
  int why = pc_unsafe(pc);
  if (why >= 0) {
    refuse(why);
    return false;
  }
  // S below the interrupted sp, its red zone, and this handler's frame when
  // the handler runs on the goroutine stack (the header must not overwrite
  // the live signal frame).
  uintptr_t s = sp - 128 - 32;
  uintptr_t here = (uintptr_t)__builtin_frame_address(0);
  if (here > g->stack_lo && here < sp && here - 512 < s) s = here - 512;
  s &= ~(uintptr_t)15;
  if (s < g->stack_lo + STUB_ROOM) {
    refuse(RF_ROOM);
    return false;
  }
  uintptr_t *hdr = (uintptr_t *)s;
  hdr[0] = (uintptr_t)CTX_FP(uc);
  hdr[1] = pc;
  hdr[2] = sp;
  hdr[3] = 0;
  CTX_SP(uc) = s;
  CTX_PC(uc) = (uintptr_t)rt_async_preempt;
  atomic_fetch_add_explicit(&preempt_done, 1, memory_order_relaxed);
  return true;
}

// arm64: the SIGTRAP of the stub's brk, with every register restored but
// pc and sp: S is sp. Returns false for any other trap.
bool preempt_trap(void *ctx) {
#if RT_ARCH_ARM64
  ucontext_t *uc = ctx;
  if ((uintptr_t)CTX_PC(uc) != (uintptr_t)rt_async_preempt_brk) return false;
  uintptr_t *hdr = (uintptr_t *)(uintptr_t)CTX_SP(uc);
  CTX_PC(uc) = hdr[1];
  CTX_SP(uc) = hdr[2];
  return true;
#else
  (void)ctx;
  return false;
#endif
}

// The stub's call, on the goroutine stack with every register saved: a
// gosched. The goroutine may resume on another M.
void rt_preempt_park(void) {
  rt_m *m = getm();
  rt_g *g = m->curg;
  g->preempt = false;
  g->async_parked = true;
  rt_gosched();
  g->async_parked = false;
}

#endif
