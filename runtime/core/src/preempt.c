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
#include "pctab.h"

#if RT_ARCH_WASM32 || !(RT_ARCH_AMD64 || RT_ARCH_ARM64) || !(RT_OS_LINUX || RT_OS_DARWIN)

RT_DATA bool preempt_on;
RT_DATA _Atomic uint64_t preempt_sent, preempt_done, preempt_refused[8];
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
void preempt_report(void) {}
void preempt_resume(void *ctx) { (void)ctx; }
void preempt_kept(uintptr_t ra) { (void)ra; }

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

static uintptr_t asm_lo, asm_hi;  // translated Go assembly (section marmot_asm)
static bool preempt_stats;        // MARMOT_PREEMPT_STATS=1: preempt_report at exit

#if RT_OS_LINUX
extern char __start_marmot_asm[] __attribute__((weak, visibility("hidden")));
extern char __stop_marmot_asm[] __attribute__((weak, visibility("hidden")));
#endif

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

// Why the pc may not be stopped at (RF_*), or -1 when it may. *entry: the
// entry of the function the pc is in, when the pc table knows it.
static int pc_unsafe_at(uintptr_t pc, uintptr_t *entry) {
  *entry = 0;
  if (pc >= asm_lo && pc < asm_hi) return RF_ASM;
  if (!pt || pc < pt_base || pc - pt_base >= pt_text_end) return RF_NOTABLE;
  uint32_t off = (uint32_t)(pc - pt_base);
  if (off < pt_u32(pt_func_off)) return RF_NOTABLE;
  uint32_t lo = 0, hi = pt_nfuncs;
  while (hi - lo > 1) {
    uint32_t mid = lo + (hi - lo) / 2;
    if (pt_u32(pt_func_off + 12 * mid) <= off) lo = mid;
    else hi = mid;
  }
  uint32_t k = lo, start = pt_u32(pt_func_off + 12 * k);
  *entry = pt_base + start;
  const char *pre, *name;
  pt_record(pt_u32(pt_func_off + 12 * k + 4), pt_pkg_off, pt_npkgs, &pre, &name);
  if (runtime_pkg(pre)) return RF_RUNTIME;
  // The line row at off: line 0 is a function without lines (C code).
  uint32_t i = pt_line_off + pt_u32(pt_func_off + 12 * k + 8);
  uint32_t n = pt_uvar(&i), line = pt_uvar(&i), file = pt_uvar(&i);
  uint32_t at = start, l = line, f = file;
  for (; n > 0; n--) {
    uint32_t d = pt_uvar(&i), z = pt_uvar(&i);
    int32_t v = (int32_t)(z >> 1) ^ -(int32_t)(z & 1);
    int32_t changed = v & 1;
    at += d * pt_quantum;
    l = (uint32_t)((int32_t)l + (v - changed) / 2);
    if (changed) f = pt_uvar(&i);
    if (at > off) break;
    line = l, file = f;
  }
  if (line == 0) return RF_CCODE;
  if (file < pt_nfiles) {
    const char *dir, *fname;
    pt_record(pt_u32(pt_file_off + 4 * file), pt_dir_off, pt_ndirs, &dir, &fname);
    if (c_file(fname)) return RF_CCODE;
    if (fname[0] == '<') return RF_WRAPPER;  // <autogenerated>
  }
  // Calls inlined at off: none may be runtime code.
  if (pt_ninl) {
    uint32_t a = 0, b = pt_ninl, tree = 0;
    bool found = false;
    while (a < b) {
      uint32_t mid = a + (b - a) / 2, fk = pt_u32(pt_inl_idx + 8 * mid);
      if (fk == k) {
        tree = pt_inl_off + pt_u32(pt_inl_idx + 8 * mid + 4);
        found = true;
        break;
      }
      if (fk < k) a = mid + 1;
      else b = mid;
    }
    if (found) {
      uint32_t j = tree, nn = pt_uvar(&j), nodes = j;
      for (uint32_t x = 0; x < nn; x++)
        for (int q = 0; q < 4; q++) pt_uvar(&j);
      uint32_t nr = pt_uvar(&j), pos = start, node = 0;
      for (uint32_t x = 0; x < nr; x++) {
        uint32_t gap = pt_uvar(&j), len = pt_uvar(&j), nd = pt_uvar(&j);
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
          parent = pt_uvar(&c), rec = pt_uvar(&c);
          pt_uvar(&c), pt_uvar(&c);
        }
        pt_record(rec, pt_pkg_off, pt_npkgs, &pre, &name);
        if (runtime_pkg(pre) || !pre[0]) return RF_RUNTIME;  // no package: C code inlined by LTO
        node = parent;
      }
    }
  }
  return -1;
}

static void stat_add(uintptr_t key, uintptr_t pc, int why);

// pc_unsafe_at, counted per function for MARMOT_PREEMPT_STATS.
static int pc_unsafe(uintptr_t pc) {
  uintptr_t entry;
  int why = pc_unsafe_at(pc, &entry);
  if (why >= 0 && preempt_stats) stat_add(entry ? entry : pc & ~(uintptr_t)63, pc, why);
  return why;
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
  // The rest waits for the first preemption sysmon wants to send
  // (preempt_setup): a program that never needs one pays nothing at startup.
  preempt_on = true;
  const char *st = rt_getenv("MARMOT_PREEMPT_STATS");
  preempt_stats = st && st[0] == '1' && st[1] == 0;
}

// The pc table, the assembly bounds and the save area size, read once on
// sysmon's thread before its first preemption signal (the signal orders
// these stores before the handler's loads). false: no table, preemption off.
static bool preempt_ready;
static bool preempt_setup(void) {
  if (preempt_ready) return true;
  if (!pt_init()) {
    preempt_on = false;
    return false;
  }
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
  preempt_ready = true;
  return true;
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
    if (!m || m->incgo > 0 || !m_thread(m)) continue;
    if (!preempt_setup()) return;
    p->preempt_sent = now;
    atomic_store_explicit(&m->preempt_req, 1, memory_order_release);
    atomic_fetch_add_explicit(&preempt_sent, 1, memory_order_relaxed);
    signal_preempt(m);
  }
}

// ---- the signal handler side ----

// With MARMOT_PREEMPT_STATS=1, a state refusal also counts which condition
// of preempt_signal held. It reads the state again after the check, so a
// condition that changed in between counts as "gone".
static _Atomic uint64_t preempt_state_why[9];
static const char *const state_names[] = {"nog", "nop", "locks", "incgo", "pstatus", "pm", "gstatus", "system", "gone"};

// A refused request stays on the goroutine as g->preempt (as gc's releasem
// keeps gp.preempt for the next safe point), and preempt_kept honors it.
static void refuse(int why) {
  atomic_fetch_add_explicit(&preempt_refused[why], 1, memory_order_relaxed);
  rt_m *m = getm();
  rt_g *g = m ? m->curg : NULL;
  if (g && !g->system) g->preempt = true;
  if (why != RF_STATE || !preempt_stats) return;
  rt_p *p = m ? m->p : NULL;
  int s = !g                                       ? 0
          : !p                                     ? 1
          : m->locks != 0 || m->rtlocks != 0      ? 2
          : m->incgo > 0                           ? 3
          : atomic_load(&p->status) != P_RUNNING   ? 4
          : p->m != m                              ? 5
          : atomic_load(&g->status) != G_RUNNING   ? 6
          : g->system                              ? 7
                                                   : 8;
  atomic_fetch_add_explicit(&preempt_state_why[s], 1, memory_order_relaxed);
}

// MARMOT_PREEMPT_STATS=1 (with the opt-in): at exit, the counters and the
// functions whose pcs were refused most, to find the loops that preemption
// cannot stop. The table is filled from the signal handler without locks:
// a key (the function entry, or the pc's 64-byte block without one) is
// claimed by compare and swap, and a full table drops new keys.
#define PSTAT_N 512
static _Atomic uintptr_t pstat_key[PSTAT_N];
static uintptr_t pstat_pc[PSTAT_N];  // a refused pc in the function, for its name
static _Atomic uint32_t pstat_cnt[PSTAT_N];
static uint8_t pstat_why[PSTAT_N];

static void stat_add(uintptr_t key, uintptr_t pc, int why) {
  uint32_t h = (uint32_t)((key >> 4) * 0x9E3779B1u) % PSTAT_N;
  for (int i = 0; i < 32; i++, h = (h + 1) % PSTAT_N) {
    uintptr_t k = atomic_load_explicit(&pstat_key[h], memory_order_acquire);
    if (k == 0) {
      uintptr_t zero = 0;
      if (atomic_compare_exchange_strong(&pstat_key[h], &zero, key)) {
        pstat_pc[h] = pc;
        pstat_why[h] = (uint8_t)why;
        k = key;
      } else {
        k = zero;
      }
    }
    if (k == key) {
      atomic_fetch_add_explicit(&pstat_cnt[h], 1, memory_order_relaxed);
      return;
    }
  }
}

// rt_alloc_slow, called from Go code at ra: yield once for a request that
// the signal handler refused. A loop that allocates nearly all the time is
// inside the inlined fast path, with m->locks held, when most signals land;
// at GOMAXPROCS=1 the other goroutines did not run for 200 ms (vecspin's
// allocating goroutine). The slow path runs at least once every 64 small
// allocations of a size class. The call site is a safe point for the same
// rules as the signal handler's: user code, no locks, not in C.
// Without inlining (dev builds), the slow path's caller is the runtime's
// allocation entry: new(T) calls runtime.newobject, which calls mallocgc,
// which calls rt_alloc. Those leave nothing in flight before the
// allocation, and an allocation may block in gc too (a GC assist parks), so
// they count as user code here; other runtime code does not. The answer is
// cached per function entry.
static bool streq(const char *a, const char *b) {
  while (*a && *a == *b) a++, b++;
  return *a == *b;
}

static bool alloc_frame(const pt_frame *f) {
  static const char *const names[] = {"newobject", "newarray", "mallocgc", "mallocPrecise", "mallocNoZero",
                                      "makeslice", "makeslicecopy", "mallocConservative", NULL};
  if (!f->pkg[0]) return streq(f->name, "rt_alloc");  // C inlined by LTO
  if (!runtime_pkg(f->pkg)) return true;
  if (!streq(f->pkg, "runtime.")) return false;
  for (int i = 0; names[i]; i++)
    if (streq(f->name, names[i])) return true;
  return false;
}

static bool alloc_entry(uintptr_t ra, uintptr_t entry) {
  enum { N = 16 };
  static _Atomic uintptr_t yes[N], no[N];
  for (int i = 0; i < N; i++) {
    if (atomic_load_explicit(&yes[i], memory_order_relaxed) == entry) return true;
    if (atomic_load_explicit(&no[i], memory_order_relaxed) == entry) return false;
  }
  pt_frame fr[8];
  int n = pt_frames(ra, fr, 8);
  bool ok = n > 0 && n < 8;
  for (int i = 0; ok && i < n; i++) ok = alloc_frame(&fr[i]);
  // Only the containing function is cached: its inlined calls differ by pc,
  // so a function with inlined allocation calls is not cached as yes.
  if (entry && (!ok || n == 1)) {
    _Atomic uintptr_t *t = ok ? yes : no;
    for (int i = 0; i < N; i++) {
      uintptr_t z = 0;
      if (atomic_compare_exchange_strong(&t[i], &z, entry)) break;
    }
  }
  return ok;
}

static _Atomic uint64_t preempt_kept_n, preempt_kept_skip[9];  // skip: by pc_unsafe reason, last = no flag

void preempt_kept(uintptr_t ra) {
  rt_m *m = getm();
  rt_g *g = m ? m->curg : NULL;
  if (!g || !g->preempt || g->system || m->locks != 0 || m->rtlocks != 0 || m->incgo > 0 || !m->p) return;
  uintptr_t entry;
  int why = pc_unsafe_at(ra, &entry);
  if (why == RF_RUNTIME && alloc_entry(ra, entry)) why = -1;
  if (why >= 0) {  // runtime code: kept for a later call
    if (preempt_stats && why < 8) atomic_fetch_add_explicit(&preempt_kept_skip[why], 1, memory_order_relaxed);
    return;
  }
  g->preempt = false;
  atomic_fetch_add_explicit(&preempt_kept_n, 1, memory_order_relaxed);
  rt_gosched();
}

static const char *const why_names[] = {"state", "stack", "notable", "ccode", "runtime", "asm", "room", "wrapper"};

void preempt_report(void) {
  if (!preempt_stats) return;
  rt_print("marmot: preempt stats: sent=");
  rt_printu(atomic_load(&preempt_sent));
  rt_print(" done=");
  rt_printu(atomic_load(&preempt_done));
  for (int i = 0; i < 8; i++) {
    rt_print(" ");
    rt_print(why_names[i]);
    rt_print("=");
    rt_printu(atomic_load(&preempt_refused[i]));
  }
  rt_print("\n");
  rt_print("marmot: preempt kept requests honored at an allocation: ");
  rt_printu(atomic_load(&preempt_kept_n));
  rt_print(", skipped for the caller:");
  for (int i = 0; i < 8; i++) {
    if (!atomic_load(&preempt_kept_skip[i])) continue;
    rt_print(" ");
    rt_print(why_names[i]);
    rt_print("=");
    rt_printu(atomic_load(&preempt_kept_skip[i]));
  }
  rt_print("\n");
  if (atomic_load(&preempt_refused[RF_STATE])) {
    rt_print("marmot: preempt state refusals:");
    for (int i = 0; i < 9; i++) {
      if (!atomic_load(&preempt_state_why[i])) continue;
      rt_print(" ");
      rt_print(state_names[i]);
      rt_print("=");
      rt_printu(atomic_load(&preempt_state_why[i]));
    }
    rt_print("\n");
  }
  // The top 15 by count: a selection, the table is small.
  bool shown[PSTAT_N] = {0};
  for (int r = 0; r < 15; r++) {
    int best = -1;
    for (int i = 0; i < PSTAT_N; i++)
      if (!shown[i] && atomic_load(&pstat_cnt[i]) && (best < 0 || atomic_load(&pstat_cnt[i]) > atomic_load(&pstat_cnt[best])))
        best = i;
    if (best < 0) break;
    shown[best] = true;
    rt_print("marmot: preempt refused ");
    rt_printu(atomic_load(&pstat_cnt[best]));
    rt_print(" ");
    rt_print(why_names[pstat_why[best]]);
    rt_print(" ");
    pt_frame fr[16];
    int n = pt_frames(pstat_pc[best], fr, 16);
    if (n > 0) {
      rt_print(fr[0].pkg);
      rt_print(fr[0].name);
      if (n > 1) {
        rt_print(" in ");
        rt_print(fr[n - 1].pkg);
        rt_print(fr[n - 1].name);
      }
    } else {
      rt_print("pc=");
      rt_printx(pstat_pc[best]);
    }
    rt_print("\n");
  }
}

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
  if (!g || !p || m->locks != 0 || m->rtlocks != 0 || m->incgo > 0 || atomic_load(&p->status) != P_RUNNING || p->m != m ||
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

#if RT_OS_LINUX && RT_ARCH_ARM64
#include <pthread.h>
#include <sys/syscall.h>
#include <unistd.h>

extern char rt_async_preempt_resume[];

// The stub's call after rt_preempt_park, on the M the goroutine resumes on:
// block SIGURG and make one pending for this thread. The stub then restores
// the registers and unblocks it with a raw rt_sigprocmask, and the handler
// (preempt_resume) finishes the resume: no brk, so gdb sees a SIGURG, as
// with gc programs. Returns 0 when it could not, and the stub uses the brk.
uintptr_t rt_preempt_resume_arm(void) {
  rt_m *m = getm();
  sigset_t s;
  sigemptyset(&s);
  sigaddset(&s, SIGURG);
  if (!m || pthread_sigmask(SIG_BLOCK, &s, NULL) != 0) return 0;
  if (syscall(SYS_tgkill, getpid(), m->tid, SIGURG) != 0) {
    pthread_sigmask(SIG_UNBLOCK, &s, NULL);
    return 0;
  }
  return 1;
}

// SIGURG at rt_async_preempt_resume: sp is the stub's save area (x0 at +0,
// x8 at +64, nzcv at +248) and S, 784 bytes up, the header. Restores the
// registers the unblocking svc used, then the interrupted pc and sp. The
// caller goes on with the usual SIGURG handling on the result.
void preempt_resume(void *ctx) {
  ucontext_t *uc = ctx;
  if ((uintptr_t)CTX_PC(uc) != (uintptr_t)rt_async_preempt_resume) return;
  uintptr_t *save = (uintptr_t *)(uintptr_t)CTX_SP(uc), *hdr = save + 784 / 8;
  for (int i = 0; i < 4; i++) uc->uc_mcontext.regs[i] = save[i];
  uc->uc_mcontext.regs[8] = save[8];
  uc->uc_mcontext.pstate = (uc->uc_mcontext.pstate & ~(uint64_t)0xF0000000) | (save[248 / 8] & 0xF0000000);
  CTX_PC(uc) = hdr[1];
  CTX_SP(uc) = hdr[2];
}
#else
void preempt_resume(void *ctx) { (void)ctx; }
#endif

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
