// signal.c: signal handling.
//
// SIGURG stops a running M for stop-the-world when it does not reach a
// safepoint by itself (tight loops). SIGSEGV and SIGBUS detect stack overflow
// (guard page) and turn faults in goroutine code into calls to the sigpanic
// hook set by the Go runtime, or a fatal error if none is set. SIGPIPE is
// ignored; rt_write raises it for fds 1 and 2 like the gc runtime.

#include "internal.h"

#if !RT_OS_WASI  // WASI: no signals (stubs in os_wasi.c)
#include "malloc.h"

#include <errno.h>
#include <signal.h>
#include <pthread.h>
#if RT_OS_LINUX
#include <sys/syscall.h>
#include <ucontext.h>
#include <unistd.h>
#endif

static void (*sigpanic_fn)(uintptr_t addr, int32_t kind);

RT_API void rt_set_sigpanic(void (*fn)(uintptr_t addr, int32_t kind)) { sigpanic_fn = fn; }

// ---- signals for the Go side (os/signal) ----

static _Atomic uint64_t sig_pending;  // bit n: signal n arrived
static _Atomic uint64_t sig_enabled;  // bit n: queue signal n for Go
static uint64_t sig_ignored;          // bit n: ignored (inherited or rt_signal_ignore)
static uint64_t sig_startignored;     // bit n: ignored when the program started
static rt_spin sig_lock;
static rt_g *sig_waiter;
static _Atomic int32_t sig_nwaiting;
static _Atomic int32_t sig_delivering;  // handlers between their start and the pending bit (rt_signal_idle)

// Signals whose default action ends the process. When the Go side asked
// for one (signal.Notify) but no goroutine takes it, the process must still
// end: a second arrival after the first has been pending for a second, or
// the first pending for 3 seconds (sysmon checks, signal_check_stuck),
// restores the default action and raises it. A healthy program takes a
// signal within milliseconds.
#define SIG_TERMINATING ((1ull << SIGTERM) | (1ull << SIGINT) | (1ull << SIGHUP) | (1ull << SIGQUIT))
static _Atomic int64_t sig_since[64];  // monotonic time a terminating signal became pending

static void sig_die(int sig) {
  signal(sig, SIG_DFL);
  sigset_t set;
  sigemptyset(&set);
  sigaddset(&set, sig);
  pthread_sigmask(SIG_UNBLOCK, &set, NULL);
  raise(sig);
  os_exit(128 + sig);  // not reached for a terminating signal
}

static void sig_queue(int sig, siginfo_t *info, void *ctx) {
  int saved = errno;
  atomic_fetch_add(&sig_delivering, 1);
  uint64_t bit = 1ull << sig;
  uint64_t old = atomic_fetch_or(&sig_pending, bit);
  if (bit & SIG_TERMINATING) {
    // A second one while the first has waited a second or more: give up on
    // the Go side. A second one that comes at once (a repeated kill, two
    // key presses) is merged with the first, as in gc.
    int64_t now = os_nanotime();
    if (!(old & bit))
      atomic_store(&sig_since[sig], now);
    else if (now - atomic_load(&sig_since[sig]) >= 1000000000LL)
      sig_die(sig);
  }
  atomic_fetch_sub(&sig_delivering, 1);
  sysmon_kick();
  errno = saved;
}

// os/signal's signalWaitUntilIdle, which signal.Stop calls after it took
// the channel off the list: true once no handler is mid-delivery and the
// receiving goroutine is parked in rt_signal_recv with nothing pending, so
// every signal that arrived before has gone through os/signal's process.
// As in gc. Without it Stop returned while a signal that arrived before was
// still on its way to the channel.
RT_API int32_t rt_signal_idle(void) {
  if (atomic_load(&sig_delivering) != 0) return 0;
  return atomic_load(&sig_pending) == 0 && atomic_load(&sig_nwaiting) > 0;
}

// sysmon, every round: terminating signals nobody took for 3 seconds.
void signal_check_stuck(void) {
  uint64_t p = atomic_load(&sig_pending) & SIG_TERMINATING;
  if (!p) return;
  int64_t now = os_nanotime();
  while (p) {
    int sig = __builtin_ctzll(p);
    p &= p - 1;
    int64_t t = atomic_load(&sig_since[sig]);
    if (t && now - t > 3000000000LL && (atomic_load(&sig_pending) & (1ull << sig))) {
      rt_print("marmot: signal ");
      rt_printi(sig);
      rt_print(" not received by the program for 3 s (scheduler stuck?): default action\n");
      sig_die(sig);
    }
  }
}

bool signal_waiting(void) { return atomic_load(&sig_nwaiting) > 0; }

bool signal_deliver(void) {
  if (!atomic_load(&sig_pending) || !atomic_load(&sig_nwaiting)) return false;
  spin_lock(&sig_lock);
  rt_g *g = sig_waiter;
  sig_waiter = NULL;
  spin_unlock(&sig_lock);
  if (g) rt_ready(g);
  return g != NULL;
}

// SIGTRAP on arm64 with asynchronous preemption: the preemption stub ends in
// a brk, so the runtime handler must stay installed. A trap sent by kill goes
// to the Go side through that handler (sigtrap). Before, signal.Notify put
// the queueing handler in its place (the brk then trapped again forever),
// and signal.Stop or Ignore put SIG_DFL or SIG_IGN there (the next
// preemption killed the process with SIGTRAP).
static bool sig_trap_owned(int sig) {
#if RT_ARCH_ARM64
  return sig == SIGTRAP && preempt_on;
#else
  (void)sig;
  return false;
#endif
}

static bool sig_runtime_owned(int sig) {
  return sig == SIGURG || sig == SIGSEGV || sig == SIGBUS || sig == SIGPIPE || sig_trap_owned(sig);
}

// What the owned SIGTRAP handler does with a sent trap, in one word that
// Notify, Ignore and Stop each set with a single store and the handler reads
// once: between two bit updates (Notify to Ignore) a trap saw neither and
// killed the process. Stop goes back to the startup disposition, so a trap
// ignored when the program started stays ignored.
enum { TRAP_DEFAULT, TRAP_NOTIFY, TRAP_IGNORE };
RT_DATA static _Atomic int trap_disp;

static void trap_default(void) {
  atomic_store(&trap_disp, sig_startignored & (1ull << SIGTRAP) ? TRAP_IGNORE : TRAP_DEFAULT);
}

static void install(int sig, void (*fn)(int, siginfo_t *, void *), int flags);
static void sigurg(int sig, siginfo_t *info, void *ctx);

RT_API int32_t rt_signal_enable(int32_t sig) {
  if (sig <= 0 || sig >= 64 || sig == SIGKILL || sig == SIGSTOP) return -EINVAL;
  sysmon_start();
  atomic_fetch_or(&sig_enabled, 1ull << sig);
  sig_ignored &= ~(1ull << sig);
  if (sig_trap_owned(sig)) atomic_store(&trap_disp, TRAP_NOTIFY);
  if (sig == SIGURG || sig == SIGSEGV || sig == SIGBUS || sig_trap_owned(sig)) return 0;  // runtime handler forwards
  install(sig, sig_queue, SA_ONSTACK);
  return 0;
}

// SIGPIPE: a handler that does nothing, as gc: writes get EPIPE (rt_write
// and rt_sigpipe turn EPIPE on fd 1 and 2 into a real SIGPIPE), and unlike
// SIG_IGN a handler is reset to the default by exec, so child processes
// still die from SIGPIPE. Ignored at startup (nohup): stays ignored.
static void sigpipe_noop(int sig, siginfo_t *info, void *ctx) {
  (void)sig;
  (void)info;
  (void)ctx;
}

static void sigpipe_default(void) {
  if (sig_ignored & (1ull << SIGPIPE))
    signal(SIGPIPE, SIG_IGN);
  else
    install(SIGPIPE, sigpipe_noop, SA_ONSTACK);
}

static void sig_default(int sig) {
  if (sig == SIGURG) return;
  if (sig == SIGPIPE) {
    sigpipe_default();
    return;
  }
  if (sig_trap_owned(sig)) {
    trap_default();
    return;
  }
  if (sig == SIGSEGV || sig == SIGBUS) return;
  // Back to the action before Notify, as gc's sigdisable: the runtime's
  // SIGQUIT dump, or the SIG_IGN the program started with (nohup). SIG_DFL
  // here made a nohup program die from SIGHUP after signal.Stop, and a
  // SIGQUIT after signal.Reset dumped core with no goroutine dump.
  if (sig == SIGQUIT) {
    fatal_install_quit();
    return;
  }
  if (sig_startignored & (1ull << sig)) {
    signal(sig, SIG_IGN);
    return;
  }
  signal(sig, SIG_DFL);
}

RT_API int32_t rt_signal_disable(int32_t sig) {
  if (sig <= 0 || sig >= 64) return -EINVAL;
  atomic_fetch_and(&sig_enabled, ~(1ull << sig));
  sig_default(sig);
  return 0;
}

RT_API int32_t rt_signal_ignore(int32_t sig) {
  if (sig <= 0 || sig >= 64 || sig == SIGKILL || sig == SIGSTOP) return -EINVAL;
  atomic_fetch_and(&sig_enabled, ~(1ull << sig));
  sig_ignored |= 1ull << sig;
  if (sig_trap_owned(sig)) atomic_store(&trap_disp, TRAP_IGNORE);
  if (!sig_runtime_owned(sig) || sig == SIGPIPE) signal(sig, SIG_IGN);
  return 0;
}

RT_API int32_t rt_signal_ignored(int32_t sig) {
  if (sig <= 0 || sig >= 64) return 0;
  // An owned trap: Stop goes back to an inherited SIG_IGN in trap_disp only.
  if (sig_trap_owned(sig)) return atomic_load(&trap_disp) == TRAP_IGNORE;
  return (sig_ignored >> sig) & 1;
}

static void sig_unlock(void *unused) { spin_unlock(&sig_lock); }

RT_API int32_t rt_signal_recv(void) {
  for (;;) {
    uint64_t p = atomic_load(&sig_pending);
    while (p) {
      int b = __builtin_ctzll(p);
      if (atomic_compare_exchange_weak(&sig_pending, &p, p & ~(1ull << b))) return b;
    }
    spin_lock(&sig_lock);
    if (atomic_load(&sig_pending)) {
      spin_unlock(&sig_lock);
      continue;
    }
    sig_waiter = rt_current();
    atomic_fetch_add(&sig_nwaiting, 1);
    rt_park(sig_unlock, NULL);
    atomic_fetch_sub(&sig_nwaiting, 1);
  }
}

static void sigurg(int sig, siginfo_t *info, void *ctx) {
  int saved = errno;
  if (atomic_load(&sig_enabled) & (1ull << SIGURG)) {
    atomic_fetch_or(&sig_pending, 1ull << SIGURG);
    sysmon_kick();
  }
  rt_m *m = getm();
  if (m) {
    atomic_fetch_add_explicit(&m->nsigurg, 1, memory_order_relaxed);
    int why = !atomic_load(&sched.gcwaiting) ? 1
              : m->locks != 0 || m->rtlocks != 0 ? 2
              : !m->curg                     ? 3
              : !m->p                        ? 4
              : atomic_load(&m->p->status) != P_RUNNING ? 5
              : m->p->m != m                 ? 6
                                             : 0;
    if (why == 0) {
      rt_g *g = m->curg;
      uintptr_t sp = (uintptr_t)__builtin_frame_address(0);
      // Only stop when running on the goroutine stack: the signal frame,
      // with all registers of the interrupted code, is then above sp.
      if (sp > g->stack_lo && sp < g->stack_hi) {
        atomic_fetch_add_explicit(&m->nsigstop, 1, memory_order_relaxed);
        m->stop_sig = true;
        sched_stop_self((void *)sp, g->stack_hi, NULL);
        m->stop_sig = false;
      } else {
        why = 7;
      }
    }
    atomic_store_explicit(&m->sigurg_why, why, memory_order_relaxed);
    // No stop of the world waits: a preemption sysmon asked for (preempt.c).
    if (why == 1 && preempt_on) preempt_signal(m, ctx);
  }
  errno = saved;
}

// SIGURG's handler: on linux/arm64 a preemption resumes through a SIGURG
// at the stub's resume point (preempt_resume), and the usual handling
// follows on the resumed context (a stop of the world may have sent the
// same signal).
static void sigurg_entry(int sig, siginfo_t *info, void *ctx) {
#if RT_OS_LINUX && RT_ARCH_ARM64
  if (preempt_on) preempt_resume(ctx);
#endif
  sigurg(sig, info, ctx);
}

#if RT_ARCH_ARM64
// A SIGTRAP that kill, sigqueue, tgkill or pthread_kill sent, as opposed to
// one a brk raised.
static bool sig_from_user(const siginfo_t *info, void *ctx) {
#if RT_OS_DARWIN
  // darwin's si_code does not tell the two apart (a brk and a kill both
  // failed an SI_USER test). A brk trap stops at the brk itself, so look at
  // the instruction: brk #imm is 0xd4200000 | imm << 5.
  (void)info;
  uint32_t insn = *(const uint32_t *)(uintptr_t)((ucontext_t *)ctx)->uc_mcontext->__ss.__pc;
  return (insn & 0xffe0001fu) != 0xd4200000u;
#else
  (void)ctx;
  return info->si_code <= 0;  // SI_USER, SI_QUEUE, SI_TKILL
#endif
}

// SIGTRAP: the brk at the end of the preemption stub (preempt.c), or any
// other trap, which keeps the default action. A SIGTRAP that a process sent
// goes to signal.Notify or is dropped after signal.Ignore, as in gc
// (trap_disp). On linux si_code tells a sent trap from a brk, even one sent
// while the pc is at the stub's brk. On darwin the test is the instruction
// at the pc, so a trap sent at that one instruction counts as the brk: the
// stub resumes and the notification is lost.
static void sigtrap(int sig, siginfo_t *info, void *ctx) {
  if (sig_from_user(info, ctx)) {
    int d = atomic_load(&trap_disp);
    if (d == TRAP_NOTIFY) {
      sig_queue(sig, info, ctx);
      return;
    }
    if (d == TRAP_IGNORE) return;
  } else if (preempt_trap(ctx)) {
    return;
  }
  signal(sig, SIG_DFL);
  raise(sig);
}
#endif

void signal_preempt(rt_m *m) {
  void *t = m_thread(m);  // once: the M clears it when its thread exits
  if (t) pthread_kill((pthread_t)t, SIGURG);
}

static void fault_print(const char *what, int sig, int code, uintptr_t addr, uintptr_t pc) {
  rt_print(what);
  rt_print("\n");
  fatal_signal_line(sig, code, addr, pc);
}

static void sigfault(int sig, siginfo_t *info, void *ctxp) {
  ucontext_t *uc = ctxp;
  uintptr_t addr = (uintptr_t)info->si_addr;
  uintptr_t pc;
#if RT_OS_DARWIN && RT_ARCH_ARM64
  pc = uc->uc_mcontext->__ss.__pc;
#elif RT_OS_DARWIN && RT_ARCH_AMD64
  pc = uc->uc_mcontext->__ss.__rip;
#elif RT_OS_LINUX && RT_ARCH_ARM64
  pc = uc->uc_mcontext.pc;
#elif RT_OS_LINUX && RT_ARCH_AMD64
  pc = (uintptr_t)uc->uc_mcontext.gregs[REG_RIP];
#endif
  // MARMOT_POISON: an access to freed memory is fatal, never a Go panic.
  if (poison_fault(addr, pc)) os_exit(2);
  rt_m *m = getm();
  rt_g *g = m ? m->curg : NULL;
  // Stack overflow: the address is in a goroutine's guard page.
  if (g && addr >= g->map_base && addr < g->stack_lo) {
    rt_crash_begin();
    if (!rt_output_json()) {
      rt_print("runtime: goroutine stack exceeds ");
      rt_printu(g->stack_hi - g->stack_lo);
      rt_print("-byte limit\n");
    }
    rt_throw("stack overflow");
  }
  // A fault inside a C call of a cgo package is fatal, as in gc: a Go panic
  // must not unwind through C frames.
  if (m && m->incgo) {
    rt_crash_begin();
    // gc's shape for a signal in C code: the signal, then PC= and the code.
    rt_print(sig == SIGBUS ? "SIGBUS: bus error" : "SIGSEGV: segmentation violation");
    rt_print("\nPC=");
    rt_printx(pc);
    rt_print(" m=");
    rt_printi(m->id);
    rt_print(" sigcode=");
    rt_printi(info->si_code);
    rt_print(" addr=");
    rt_printx(addr);
    rt_print("\nsignal arrived during cgo execution\n");
    poison_fault_hint(addr);
    fatal_report(sig, ctxp);
  }
  // A fault in goroutine code (not inside the runtime core) becomes a Go
  // panic through the hook, as if the faulting instruction called it. The
  // return address is one past the start of the faulting instruction (on
  // arm64 its end, pc + 4), so that a frame walk, which looks up a return
  // address minus one, resolves the faulting instruction itself: pc itself
  // minus one is in the instruction before, which at a function start is in
  // the previous function. A return address is never pc + 1 (a faulting
  // instruction is longer than one byte), so no stack map matches it. Nothing
  // returns to that address: the hook panics, and a recovered panic resumes
  // the frame that owns the recovering defer (runDefersForPanic), never the
  // faulting instruction.
  if (g && sigpanic_fn && m->locks == 0) {
    int32_t kind = addr < 0x10000 ? 1 : 2;
#if RT_OS_DARWIN && RT_ARCH_ARM64
    uc->uc_mcontext->__ss.__x[0] = addr;
    uc->uc_mcontext->__ss.__x[1] = (uint64_t)kind;
    uc->uc_mcontext->__ss.__lr = pc + 4;
    uc->uc_mcontext->__ss.__pc = (uint64_t)sigpanic_fn;
#elif RT_OS_DARWIN && RT_ARCH_AMD64
    uc->uc_mcontext->__ss.__rdi = addr;
    uc->uc_mcontext->__ss.__rsi = (uint64_t)kind;
    uc->uc_mcontext->__ss.__rsp -= 8;
    *(uint64_t *)uc->uc_mcontext->__ss.__rsp = pc + 1;
    uc->uc_mcontext->__ss.__rip = (uint64_t)sigpanic_fn;
#elif RT_OS_LINUX && RT_ARCH_ARM64
    uc->uc_mcontext.regs[0] = addr;
    uc->uc_mcontext.regs[1] = (uint64_t)kind;
    uc->uc_mcontext.regs[30] = pc + 4;
    uc->uc_mcontext.pc = (uint64_t)sigpanic_fn;
#elif RT_OS_LINUX && RT_ARCH_AMD64
    uc->uc_mcontext.gregs[REG_RDI] = (greg_t)addr;
    uc->uc_mcontext.gregs[REG_RSI] = kind;
    uc->uc_mcontext.gregs[REG_RSP] -= 8;
    *(uint64_t *)uc->uc_mcontext.gregs[REG_RSP] = pc + 1;
    uc->uc_mcontext.gregs[REG_RIP] = (greg_t)sigpanic_fn;
#endif
    return;
  }
  // A fault in the runtime core, with a runtime lock held, or off a
  // goroutine: fatal, with the frames from the context (fatal.c).
  rt_crash_begin();
  if (addr < 0x10000) {
    fault_print("panic: runtime error: invalid memory address or nil pointer dereference", sig,
                info->si_code, addr, pc);
  } else {
    rt_print("unexpected fault address ");
    rt_printx(addr);
    rt_print("\nfatal error: fault\n");
    fatal_signal_line(sig, info->si_code, addr, pc);
  }
  poison_fault_hint(addr);
  fatal_report(sig, ctxp);
}

static int install_ret(int sig, void (*fn)(int, siginfo_t *, void *), int flags) {
  struct sigaction sa;
  __builtin_memset(&sa, 0, sizeof sa);
  sa.sa_sigaction = fn;
  sa.sa_flags = SA_SIGINFO | SA_RESTART | flags;
  sigfillset(&sa.sa_mask);
  return sigaction(sig, &sa, NULL);
}

static void install(int sig, void (*fn)(int, siginfo_t *, void *), int flags) { (void)install_ret(sig, fn, flags); }

// A handler the runtime cannot work without: preemption (a stop of the
// world waits for it) and faults (nil pointer panics). Stop at startup when
// the system refuses it, before user code runs.
static void install_needed(int sig, void (*fn)(int, siginfo_t *, void *), int flags) {
  if (install_ret(sig, fn, flags) != 0) rt_throw("runtime: cannot install a signal handler");
}

void signal_init(void) {
  // Remember signals ignored at startup (nohup and friends).
  for (int sig = 1; sig < 32; sig++) {
    struct sigaction old;
    if (sigaction(sig, NULL, &old) == 0 && old.sa_handler == SIG_IGN) sig_ignored |= 1ull << sig;
  }
  sig_startignored = sig_ignored;
  install_needed(SIGURG, sigurg_entry, 0);
  preempt_init();
#if RT_ARCH_ARM64
  if (preempt_on) {
    trap_default();
    install_needed(SIGTRAP, sigtrap, 0);
  }
#endif
  install_needed(SIGSEGV, sigfault, SA_ONSTACK);
  install_needed(SIGBUS, sigfault, SA_ONSTACK);
  fatal_init();
  fatal_install();
  sigpipe_default();
}

void signal_init_thread(rt_m *m) {
  uintptr_t size = 64 << 10;
  void *p = os_map(size);
  if (!p) rt_throw("cannot allocate signal stack");
  stack_t ss;
  ss.ss_sp = p;
  ss.ss_size = size;
  ss.ss_flags = 0;
  sigaltstack(&ss, NULL);
  m->sigstack = (uintptr_t)p;
#if RT_OS_LINUX
  m->tid = (int32_t)syscall(SYS_gettid);
#endif
  prof_thread_start(m);
  // Unblock the signals the runtime handles, as gc's minit does (its
  // _SigUnblock signals and the preemption signal). A parent can start the
  // program with them blocked, since the mask survives exec. A blocked
  // SIGURG stalls a stop of the world, and a blocked fault signal kills the
  // process without the runtime's report.
  sigset_t set;
  sigemptyset(&set);
  sigaddset(&set, SIGURG);
  sigaddset(&set, SIGSEGV);
  sigaddset(&set, SIGBUS);
  sigaddset(&set, SIGFPE);
  sigaddset(&set, SIGILL);
  sigaddset(&set, SIGTRAP);
  pthread_sigmask(SIG_UNBLOCK, &set, NULL);
}

// ---- fork, as gc's syscall.runtime_BeforeFork, AfterFork and
// AfterForkInChild. The child of syscall.forkExec runs Go code until
// execve. A signal there would run a runtime handler in the child: the
// signal was lost (a SIGINT to the process group did not stop the child),
// and the handler worked on state copied from another thread. So the
// forking thread blocks every signal, and the child sets the signals that
// have a runtime handler back to the default action and restores the mask
// before it goes on: a signal that arrived meanwhile then acts as it would
// on the new program. Ignored signals stay ignored, as in gc. ----

static __thread sigset_t fork_oldmask;

RT_API void rt_before_fork(void) {
  rt_m *m = getm();
  if (m) m->locks++;  // no preemption request between here and AfterFork
  sigset_t all;
  sigfillset(&all);
  pthread_sigmask(SIG_SETMASK, &all, &fork_oldmask);
}

RT_API void rt_after_fork(void) {
  pthread_sigmask(SIG_SETMASK, &fork_oldmask, NULL);
  rt_m *m = getm();
  if (m) m->locks--;
}

// In the child, before execve: only calls that are safe after fork.
RT_API void rt_after_fork_in_child(void) {
  for (int sig = 1; sig < NSIG; sig++) {
    if (sig == SIGKILL || sig == SIGSTOP) continue;
    struct sigaction old;
    if (sigaction(sig, NULL, &old) != 0) continue;
    if (old.sa_handler == SIG_IGN || old.sa_handler == SIG_DFL) continue;
    struct sigaction sa;
    __builtin_memset(&sa, 0, sizeof sa);
    sa.sa_handler = SIG_DFL;
    sigaction(sig, &sa, NULL);
  }
  pthread_sigmask(SIG_SETMASK, &fork_oldmask, NULL);
}

// Called by rt_write on EPIPE for stdout or stderr: die by SIGPIPE.
RT_API void rt_sigpipe(void) { signal_raise_sigpipe(); }

void signal_raise_sigpipe(void) {
  if (atomic_load(&sig_enabled) & (1ull << SIGPIPE)) {
    atomic_fetch_or(&sig_pending, 1ull << SIGPIPE);
    sysmon_kick();
    return;
  }
  if (sig_ignored & (1ull << SIGPIPE)) return;
  signal(SIGPIPE, SIG_DFL);
  sigset_t set;
  sigemptyset(&set);
  sigaddset(&set, SIGPIPE);
  pthread_sigmask(SIG_UNBLOCK, &set, NULL);
  raise(SIGPIPE);
}

#endif  // !RT_OS_WASI
