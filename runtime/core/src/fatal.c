// fatal.c: the report of a fatal signal, in gc's shape: what happened, the
// signal line, then the faulting goroutine's frames, walked from the signal
// context, and exit status 2.
//
//   unexpected fault address 0x20
//   fatal error: fault
//   [signal SIGSEGV: segmentation violation code=0x2 addr=0x20 pc=0x4b6e28]
//
//   goroutine 7 [running]:
//   runtime.timerHeapRemove(...)
//   	/src/runtime/core/src/timer.c:0 +0x18
//   ...
//
// The walk starts at the faulting pc and follows the frame-pointer chain
// from the context's frame pointer. A frame pointer is used only when it is
// aligned, on the stack the thread runs on (the goroutine's, the M's
// scheduler stack or its signal stack) and above the previous one; at most
// 100 frames. The faulting function may be a leaf without a frame record:
// its caller is then the link register (arm64) or the word at sp (amd64,
// only when it is a pc right after a call instruction), shown when it is not
// already the first frame of the chain. Frames are named from the pc table
// (pctab.c); runtime frames are shown, since a fault there is a runtime bug
// and its frames are the report. C code built without frame pointers (libc's
// abort) breaks the chain before any Go frame; in a C call of a cgo package
// the walk then goes on from the Go caller's frame record and pc, which
// cgo.c records at every C call, as gc goes on from the goroutine's
// syscall sp and pc.
//
// Everything here is async-signal-safe: write(2) through rt_print, no locks,
// no allocation. A fault inside the report ends the process at once
// ("fatal: fault in signal handler"). GOTRACEBACK=crash restores the
// default action and raises the signal again, so a core file is written.
//
// Other goroutines are not printed yet (GOTRACEBACK=all): that needs every
// other M stopped first.

#include "internal.h"
#include "pctab.h"

#if !RT_ARCH_WASM32 && (RT_ARCH_AMD64 || RT_ARCH_ARM64) && (RT_OS_LINUX || RT_OS_DARWIN)

#include <pthread.h>
#include <signal.h>
#include <time.h>
#include <unistd.h>
#if RT_OS_LINUX
#include <ucontext.h>
#endif

#if RT_OS_LINUX && RT_ARCH_AMD64
#define F_PC(uc) ((uintptr_t)(uc)->uc_mcontext.gregs[REG_RIP])
#define F_SP(uc) ((uintptr_t)(uc)->uc_mcontext.gregs[REG_RSP])
#define F_FP(uc) ((uintptr_t)(uc)->uc_mcontext.gregs[REG_RBP])
#elif RT_OS_LINUX && RT_ARCH_ARM64
#define F_PC(uc) ((uintptr_t)(uc)->uc_mcontext.pc)
#define F_SP(uc) ((uintptr_t)(uc)->uc_mcontext.sp)
#define F_FP(uc) ((uintptr_t)(uc)->uc_mcontext.regs[29])
#define F_LR(uc) ((uintptr_t)(uc)->uc_mcontext.regs[30])
#elif RT_OS_DARWIN && RT_ARCH_AMD64
#define F_PC(uc) ((uintptr_t)(uc)->uc_mcontext->__ss.__rip)
#define F_SP(uc) ((uintptr_t)(uc)->uc_mcontext->__ss.__rsp)
#define F_FP(uc) ((uintptr_t)(uc)->uc_mcontext->__ss.__rbp)
#elif RT_OS_DARWIN && RT_ARCH_ARM64
#define F_PC(uc) ((uintptr_t)(uc)->uc_mcontext->__ss.__pc)
#define F_SP(uc) ((uintptr_t)(uc)->uc_mcontext->__ss.__sp)
#define F_FP(uc) ((uintptr_t)(uc)->uc_mcontext->__ss.__fp)
#define F_LR(uc) ((uintptr_t)(uc)->uc_mcontext->__ss.__lr)
#endif

#define FATAL_MAX_FRAMES 100
#define SIGSTACK_SIZE (64 << 10)  // signal_init_thread

RT_DATA int fatal_traceback;  // GOTRACEBACK: 0 none, 1 single (default), 2 all, 3 system, 4 crash
static _Atomic int fatal_busy;

void fatal_init(void) {
  fatal_traceback = 1;
  const char *e = rt_getenv("GOTRACEBACK");
  if (!e) return;
  if (!__builtin_strcmp(e, "none") || !__builtin_strcmp(e, "0")) fatal_traceback = 0;
  else if (!__builtin_strcmp(e, "all") || !__builtin_strcmp(e, "2")) fatal_traceback = 2;
  else if (!__builtin_strcmp(e, "system")) fatal_traceback = 3;
  else if (!__builtin_strcmp(e, "crash")) fatal_traceback = 4;
}

static const char *sig_text(int sig) {
  switch (sig) {
  case SIGSEGV: return "SIGSEGV: segmentation violation";
  case SIGBUS: return "SIGBUS: bus error";
  case SIGILL: return "SIGILL: illegal instruction";
  case SIGFPE: return "SIGFPE: floating-point exception";
  case SIGABRT: return "SIGABRT: abort";
  case SIGTRAP: return "SIGTRAP: trace/breakpoint trap";
  default: return "signal";
  }
}

void fatal_signal_line(int sig, int code, uintptr_t addr, uintptr_t pc) {
  rt_print("[signal ");
  rt_print(sig_text(sig));
  rt_print(" code=");
  rt_printx((uint64_t)(uint32_t)code);
  rt_print(" addr=");
  rt_printx(addr);
  rt_print(" pc=");
  rt_printx(pc);
  rt_print("]\n");
}

// One physical frame at pc; exact: pc is the faulting instruction (else a
// return address, looked up one byte back).
static void print_pc(uintptr_t pc, bool exact) {
  pt_frame fr[16];
  int n = pt_frames(exact ? pc : pc - 1, fr, 16);
  if (n == 0) {
    rt_print("?(...)\n\tpc=");
    rt_printx(pc);
    if (pt) {
      rt_print(" (outside the pc table)");
    }
    rt_print("\n");
    return;
  }
  for (int i = 0; i < n; i++) {
    rt_print(fr[i].pkg);
    rt_print(fr[i].name);
    rt_print("(...)\n\t");
    if (fr[i].line) {
      rt_print(fr[i].dir);
      rt_print(fr[i].file);
      rt_print(":");
      rt_printu(fr[i].line);
    } else {
      rt_print("?");
    }
    if (i == n - 1) {
      rt_print(" +");
      rt_printx(pc - fr[i].entry);
    }
    rt_print("\n");
  }
}

typedef struct {
  uintptr_t lo, hi;
} span;

// The stack that a is on, of those the thread may run on.
static bool stack_of(rt_m *m, uintptr_t a, span *s) {
  span c[3] = {{0, 0}, {0, 0}, {0, 0}};
  if (m) {
    if (m->curg) c[0] = (span){m->curg->stack_lo, m->curg->stack_hi};
    c[1] = (span){m->g0.stack_lo, m->g0.stack_hi};
    if (m->sigstack) c[2] = (span){m->sigstack, m->sigstack + SIGSTACK_SIZE};
  }
  for (int i = 0; i < 3; i++)
    if (c[i].lo < c[i].hi && a >= c[i].lo && a < c[i].hi) {
      *s = c[i];
      return true;
    }
  return false;
}

#if RT_ARCH_AMD64
// Whether ret follows a call instruction: call rel32 (e8), or call through a
// register or memory (ff /2, with an optional REX prefix and a modrm, sib
// and displacement of 0 to 5 bytes).
static bool after_call(uintptr_t ret) {
  if (!pt_contains(ret - 1) || !pt_contains(ret - 7)) return false;
  const uint8_t *b = (const uint8_t *)ret;
  if (b[-5] == 0xe8) return true;
  for (int k = 2; k <= 7; k++)
    if (b[-k] == 0xff && ((b[-k + 1] >> 3) & 7) == 2) return true;
  return false;
}
#endif

static void walk(rt_m *m, ucontext_t *uc) {
  uintptr_t pc = F_PC(uc), fp = F_FP(uc), sp = F_SP(uc);
  print_pc(pc, true);
  span s;
  bool known = stack_of(m, fp, &s);
  if (!known && fp >= sp && fp - sp < (8u << 20)) {
    // A stack the runtime does not know (a C thread, or the thread stack
    // of a C call): from sp up to 8 MB. A frame pointer outside the
    // mapping faults, and the report ends there.
    s = (span){sp, sp + (8u << 20)};
    known = true;
  }
  bool fp_ok = !(fp & 7) && known && fp + 16 <= s.hi;
  uintptr_t first = fp_ok ? ((uintptr_t *)fp)[1] : 0;
  // The caller of a leaf without a frame record.
#if RT_ARCH_ARM64
  uintptr_t lr = F_LR(uc);
  if (lr && lr != first && pt_contains(lr - 1)) print_pc(lr, false);
#else
  span ss;
  if (!(sp & 7) && stack_of(m, sp, &ss) && sp + 8 <= ss.hi) {
    uintptr_t w = *(uintptr_t *)sp;
    if (w != first && after_call(w)) print_pc(w, false);
  }
#endif
  int i = 0;
  bool go = pt_contains(pc), resumed = false;
  for (;;) {
    while (fp_ok && i < FATAL_MAX_FRAMES) {
      uintptr_t ret = ((uintptr_t *)fp)[1], next = ((uintptr_t *)fp)[0];
      if (!ret) break;
      print_pc(ret, false);
      go = go || pt_contains(ret - 1);
      i++;
      if (next <= fp || (next & 7) || next + 16 > s.hi || next < s.lo) break;
      fp = next;
    }
    // No Go frame yet: C code without frame pointers hid them. In a C call
    // of a cgo package, go on from the Go code that made the call.
    if (go || resumed || i >= FATAL_MAX_FRAMES || !m || m->incgo <= 0 || !m->cgo_fp) break;
    resumed = true;
    fp = m->cgo_fp;
    if (pt_contains(m->cgo_pc - 1)) {
      print_pc(m->cgo_pc, false);
      go = true;
      i++;
    }
    fp_ok = !(fp & 7) && stack_of(m, fp, &s) && fp + 16 <= s.hi;
  }
  if (i == FATAL_MAX_FRAMES) rt_print("...additional frames elided...\n");
}

// fatal_report prints the traceback part of a fatal signal's report (after
// the caller printed what happened and the signal line), then ends the
// process. A fault inside it ends the process at once.
void fatal_report(int sig, void *ctx) {
  if (atomic_fetch_add(&fatal_busy, 1) != 0) {
    rt_print("fatal: fault in signal handler\n");
    os_exit(2);
  }
  ucontext_t *uc = ctx;
  rt_m *m = getm();
  pt_init();  // read here, not at startup: most programs never need it
  if (fatal_traceback > 0) {
    rt_print("\n");
    if (m && m->curg) {
      rt_print("goroutine ");
      rt_printi(m->curg->id);
      rt_print(" [running]:\n");
    } else {
      rt_print("runtime stack:\n");
    }
    if (pt) walk(m, uc);
    else {
      rt_print("pc=");
      rt_printx(F_PC(uc));
      rt_print(" (no pc table)\n");
    }
    if (pt) {
      // A pc above is slid by the loader (ASLR); this base locates it offline.
      rt_print("\npc table base=");
      rt_printx(pt_base);
      rt_print("\n");
    }
  }
  if (fatal_traceback == 4) {
    signal(sig, SIG_DFL);
    sigset_t set;
    sigemptyset(&set);
    sigaddset(&set, sig);
    pthread_sigmask(SIG_UNBLOCK, &set, NULL);
    raise(sig);
  }
  os_exit(2);
}

// ---- SIGILL, SIGFPE, SIGABRT (and SIGTRAP on amd64 is left alone) ----

static struct sigaction fatal_prev[32];

static void fatal_other(int sig, siginfo_t *info, void *ctx) {
  ucontext_t *uc = ctx;
  uintptr_t pc = F_PC(uc);
  pt_init();
  // Not Go code: the handler installed before marmot's (cgo C code may
  // have one), as gc's sigfwd.
  if (!pt_contains(pc) && sig < 32) {
    struct sigaction *p = &fatal_prev[sig];
    if ((p->sa_flags & SA_SIGINFO) && p->sa_sigaction) {
      p->sa_sigaction(sig, info, ctx);
      return;
    }
    if (!(p->sa_flags & SA_SIGINFO) && p->sa_handler != SIG_DFL && p->sa_handler != SIG_IGN && p->sa_handler) {
      p->sa_handler(sig);
      return;
    }
  }
  if (sig == SIGABRT) rt_print("SIGABRT: abort\n");
  else rt_print("fatal error: unexpected signal during runtime execution\n");
  fatal_signal_line(sig, info->si_code, (uintptr_t)info->si_addr, pc);
  rt_m *m = getm();
  if (m && m->incgo > 0) rt_print("signal arrived during cgo execution\n");
  fatal_report(sig, ctx);
}

static const char *const wait_names[] = {
    "waiting",       "chan receive", "chan send", "select",         "select (no cases)", "chan receive (nil chan)",
    "chan send (nil chan)", "sleep", "semacquire", "sync.Cond.Wait", "IO wait",           "coroutine",
    "synctest.Wait", "sync.Mutex.Lock", "sync.RWMutex.RLock", "sync.RWMutex.Lock", "sync.WaitGroup.Wait",
};

// One goroutine of the SIGQUIT dump, as gc prints it: the header with the
// state (the wait reason for a waiting one), then the frames the pc table
// knows (the scheduler's own C frames are left out).
static void dump_g(rt_g *g, uint32_t st, const uintptr_t *pc, int32_t n) {
  if (st == G_RUNNING && g->dumped) return;
  rt_print("\ngoroutine ");
  rt_printi(g->id);
  rt_print(" [");
  if (st == G_RUNNABLE) rt_print("runnable");
  else if (st == G_RUNNING) rt_print("running");
  else if (st == G_SYSCALL) rt_print("syscall");
  else if (st == G_WAITING)
    rt_print(g->waitreason < sizeof wait_names / sizeof wait_names[0] ? wait_names[g->waitreason] : "waiting");
  else rt_print("unknown");
  rt_print("]:\n");
  if (st == G_RUNNING) {
    // Not on an M a moment ago (dump_m printed those): between a switch
    // and its first instruction.
    rt_print("\tgoroutine running on other thread; stack unavailable\n");
    return;
  }
  int shown = 0;
  for (int32_t i = 0; i < n; i++)
    if (pt_contains(pc[i] - 1)) {
      print_pc(pc[i], false);
      shown++;
    }
  if (!shown) rt_print("\t(no Go frames)\n");
}

// The handoff to a running M: the dumping thread sets quit_target and
// signals the M; the M's handler moves quit_state from ASKED to PRINTING,
// prints its own goroutine from its signal context, then sets DONE. A
// dumper that waits 1 s moves ASKED back to IDLE and names the M; an M
// that answers later finds IDLE and prints nothing, so no output mixes.
enum { QUIT_IDLE, QUIT_ASKED, QUIT_PRINTING, QUIT_DONE };
static rt_m *_Atomic quit_target;
static _Atomic int quit_state;

static void quit_answer(rt_m *m, ucontext_t *uc) {
  int want = QUIT_ASKED;
  if (atomic_load(&quit_target) != m || !atomic_compare_exchange_strong(&quit_state, &want, QUIT_PRINTING)) return;
  rt_print("\ngoroutine ");
  rt_printi(m->curg ? m->curg->id : -1);
  rt_print(" [running]:\n");
  if (pt) walk(m, uc);
  atomic_store(&quit_state, QUIT_DONE);
}

static void dump_m(rt_m *m, rt_g *g) {
  g->dumped = 1;
  atomic_store(&quit_target, m);
  atomic_store(&quit_state, QUIT_ASKED);
  void *t = m_thread(m);
  if (t && pthread_kill((pthread_t)t, SIGQUIT) == 0) {
    int64_t end = os_nanotime() + 1000000000LL;
    struct timespec ms = {0, 1000000};
    while (atomic_load(&quit_state) != QUIT_DONE && (atomic_load(&quit_state) == QUIT_PRINTING || os_nanotime() < end))
      nanosleep(&ms, NULL);
  }
  int want = QUIT_ASKED;
  if (atomic_compare_exchange_strong(&quit_state, &want, QUIT_IDLE)) {
    rt_print("\ngoroutine ");
    rt_printi(g->id);
    rt_print(" [running]:\n\tM ");
    rt_printi(m->id);
    rt_print(" did not answer the dump signal in 1 s; stack unavailable\n");
  }
  atomic_store(&quit_target, NULL);
}

// SIGQUIT, unless the program asks for it (signal.Notify) or it was ignored
// at startup: print every goroutine and exit 2, as gc does. The handler
// reads the scheduler without its locks and does not stop the world, so it
// works in a hung process: the goroutine the signal interrupted from its
// signal context, every other one from its saved frames (one running on
// another thread without frames, as gc when it cannot get them). At
// GOTRACEBACK=system and above, system goroutines too, and then marmot's
// scheduler state (every M and P).
static void fatal_quit(int sig, siginfo_t *info, void *ctx) {
  ucontext_t *uc = ctx;
  rt_m *m = getm();
  #ifdef SI_TKILL
  bool own = info->si_code == SI_TKILL && info->si_pid == getpid();
#else
  bool own = info->si_pid == getpid();
#endif
  if (m && own && atomic_load(&quit_target) == m) {
    quit_answer(m, uc);
    return;
  }
  // A second SIGQUIT from outside while the dump runs: exit at once.
  if (atomic_fetch_add(&fatal_busy, 1) != 0) os_exit(2);
  rt_crash_begin();
  rt_print("SIGQUIT: quit\nPC=");
  rt_printx(F_PC(uc));
  rt_print(" m=");
  rt_printi(m ? m->id : -1);
  rt_print("\n");
  pt_init();
  rt_g *self = m ? m->curg : NULL;
  if (self && fatal_traceback > 0) {
    rt_print("\ngoroutine ");
    rt_printi(self->id);
    rt_print(" [running]:\n");
    if (pt) walk(m, uc);
  }
  if (fatal_traceback > 0) {
    sched_each_running_m(m, fatal_traceback >= 3, dump_m);
    sched_each_g(self, fatal_traceback >= 3, dump_g);
  }
  if (pt) {
    rt_print("\npc table base=");
    rt_printx(pt_base);
    rt_print("\n");
  }
  if (fatal_traceback >= 3) {
    rt_print("\n");
    sched_dump();
  }
  if (fatal_traceback == 4) {
    signal(sig, SIG_DFL);
    raise(sig);
  }
  os_exit(2);
}

// The SIGQUIT goroutine dump. Also restored by signal.Stop and signal.Reset
// (signal.c, sig_default).
void fatal_install_quit(void) {
  struct sigaction sa;
  __builtin_memset(&sa, 0, sizeof sa);
  sa.sa_sigaction = fatal_quit;
  sa.sa_flags = SA_SIGINFO | SA_ONSTACK;
  sigfillset(&sa.sa_mask);
  // Installed even when SIGQUIT was ignored at startup (a background
  // shell ignores it): gc keeps an inherited SIG_IGN only for SIGHUP and
  // SIGINT.
  sigaction(SIGQUIT, &sa, NULL);
}

void fatal_install(void) {
  fatal_install_quit();
  int sigs[] = {SIGILL, SIGFPE, SIGABRT};
  for (int i = 0; i < 3; i++) {
    int sig = sigs[i];
    struct sigaction sa, old;
    __builtin_memset(&sa, 0, sizeof sa);
    sa.sa_sigaction = fatal_other;
    sa.sa_flags = SA_SIGINFO | SA_ONSTACK;
    sigfillset(&sa.sa_mask);
    if (sigaction(sig, &sa, &old) == 0) {
      // A handler that ignored the signal stays: keep the inherited action.
      if (!(old.sa_flags & SA_SIGINFO) && old.sa_handler == SIG_IGN) sigaction(sig, &old, NULL);
      else fatal_prev[sig] = old;
    }
  }
}

// An unrecovered panic (panicprint.go) at GOTRACEBACK=all and above: every
// other goroutine, as the SIGQUIT dump prints them.
RT_API void rt_dump_others(void) {
  rt_m *m = getm();
  pt_init();
  rt_g *self = m ? m->curg : NULL;
  sched_each_running_m(m, fatal_traceback >= 3, dump_m);
  sched_each_g(self, fatal_traceback >= 3, dump_g);
}

#else

int fatal_traceback = 1;
RT_API void rt_dump_others(void) {}
void fatal_init(void) {}
void fatal_install(void) {}
void fatal_install_quit(void) {}
void fatal_signal_line(int sig, int code, uintptr_t addr, uintptr_t pc) {
  (void)code;
  rt_print("[signal ");
  rt_printi(sig);
  rt_print(" addr=");
  rt_printx(addr);
  rt_print(" pc=");
  rt_printx(pc);
  rt_print("]\n");
}
void fatal_report(int sig, void *ctx) {
  (void)sig;
  (void)ctx;
  os_exit(2);
}

#endif

// runtime/debug.SetTraceback: the level of a fatal report, never below the
// one GOTRACEBACK set at startup (gc ORs the two).
RT_DATA static int traceback_env = -1;

RT_API void rt_set_traceback(int32_t level) {
  if (traceback_env < 0) traceback_env = fatal_traceback;
  fatal_traceback = level > traceback_env ? level : traceback_env;
}

RT_API int32_t rt_traceback_level(void) { return fatal_traceback; }
