// sched.c: goroutines and the M:N scheduler.
//
// Model (after the gc runtime): G is a goroutine, M an OS thread, P a
// processor slot (GOMAXPROCS of them). An M needs a P to run goroutines.
// Each P has a local run queue (single producer, stealable) and a runnext
// slot; there is a global run queue under sched.lock. Each M runs its
// scheduler loop on g0, its thread stack; goroutines switch to g0 to park,
// yield or exit, and g0 switches to the next goroutine.
//
// Blocking system calls: rt_entersyscall marks the P as P_SYSCALL without
// giving it up. If the call returns quickly the M takes it back with one CAS.
// sysmon, a background thread, retakes Ps that stay in a syscall for more
// than 20us and hands them to other Ms.
//
// Stop the world: the stopping M sets sched.gcwaiting and waits until every
// P is stopped. Ms ack at safepoints (scheduler, allocation slow path, park,
// gosched, syscall entry) or, for tight loops, from a SIGURG handler. An M
// keeps its P across the stop. Before acking, an M records the stack pointer
// below which nothing is live, after spilling callee-saved registers, so the
// GC can scan the stack conservatively.

#include "internal.h"

#if RT_OS_WASI
#define THREAD_SELF() ((void *)0)  // one thread
#else
#include <pthread.h>
#define THREAD_SELF() ((void *)pthread_self())
#endif


RT_ROOT schedt sched;
RT_ROOT rt_g *rt_main_g;

RT_ROOT static rt_m m0;
// Goroutine stacks are address space reserved with mmap and committed page
// by page as they are touched, so a large reservation costs no memory: 64
// MiB lets deep recursion (std's depth-limit tests recurse 10^4-10^5
// levels) run in any goroutine, as gc's growable stacks do. 10^6 goroutines
// reserve 64 TiB, inside the 47-bit address space; if mmap still fails a
// stack falls back to 1 MiB (stack_alloc).
#if RT_ARCH_WASM32
// wasm: linear memory is committed as it grows and never returns, and the
// address space is 4 GiB: small stacks, half of each the Asyncify buffer
// (arch_wasm32.c).
RT_NOTPTR static uintptr_t g_stacksize = (uintptr_t)64 << 10;
RT_NOTPTR static uintptr_t main_stacksize = (uintptr_t)8 << 20;
#else
static uintptr_t g_stacksize = (uintptr_t)64 << 20;  // default goroutine stack reservation
static uintptr_t main_stacksize = 1ull << 30;  // main goroutine
#endif
static bool sysmon_started;
static rt_spin sysmon_lock;
RT_ROOT static fixalloc g_alloc, m_alloc, p_alloc;
RT_DATA static rt_mutex worldsema;

static void schedule_loop(rt_m *m) NORETURN;
void sysmon_start(void);

RT_DATA int64_t (*hook_timers_check)(int64_t now);
RT_DATA void (*hook_timers_scan)(void (*scan)(uintptr_t lo, uintptr_t hi));
RT_DATA int32_t (*hook_netpoll)(int64_t ns);
RT_DATA void (*hook_netpoll_break)(void);
RT_DATA void (*hook_sysmon_start)(void);

INLINE void *hook_get(void *pp) { return __atomic_load_n((void **)pp, __ATOMIC_ACQUIRE); }

static void timers_check_h(int64_t now) {
  int64_t (*f)(int64_t) = hook_get(&hook_timers_check);
  if (f) f(now);
}

static int32_t netpoll_h(int64_t ns) {
  int32_t (*f)(int64_t) = hook_get(&hook_netpoll);
  return f ? f(ns) : 0;
}

static void sysmon_start_h(void) {
  void (*f)(void) = hook_get(&hook_sysmon_start);
  if (f) f();
}

// ---- stacks and goroutine structures ----

static bool stack_alloc(rt_g *g, uintptr_t size) {
  uintptr_t ps = rt_pagesize;
  size = (size + ps - 1) & ~(ps - 1);
  uint8_t *p = os_map(size + ps);
  if (!p && size > ((uintptr_t)1 << 20)) {
    // Out of address space (or a map count limit): a small stack, never
    // cached (gfput only caches g_stacksize stacks).
    size = (uintptr_t)1 << 20;
    p = os_map(size + ps);
  }
  if (!p) return false;
  os_nohuge(p, size + ps);
  os_protect_none(p, ps);
  g->map_base = (uintptr_t)p;
  g->map_size = size + ps;
  g->stack_lo = (uintptr_t)p + ps;
  g->stack_hi = (uintptr_t)p + ps + size;
  return true;
}

// Goroutine table: chunks of pointers that never move, with a bitmap of
// goroutines that may be alive, so the GC skips dead ones a word at a time.
#define GCHUNK 4096
typedef struct gchunk {
  rt_g *g[GCHUNK];
  _Atomic uint64_t live[GCHUNK / 64];
} gchunk;
#define MAX_GCHUNKS 16384  // 64M goroutines
RT_ROOT static gchunk **gchunks;  // MAX_GCHUNKS entries, allocated on first use
RT_DATA static uint32_t nallg;

static void gtable_add(rt_g *g) {
  spin_lock(&sched.glock);
  uint32_t i = nallg;
  if (i / GCHUNK >= MAX_GCHUNKS) rt_throw("too many goroutines");
  if (!gchunks) gchunks = os_map(MAX_GCHUNKS * sizeof(gchunk *));
  if (i % GCHUNK == 0) gchunks[i / GCHUNK] = persistent_alloc(sizeof(gchunk), 64);
  gchunks[i / GCHUNK]->g[i % GCHUNK] = g;
  g->gidx = i;
  __atomic_store_n(&nallg, i + 1, __ATOMIC_RELEASE);
  spin_unlock(&sched.glock);
}

// Goroutine ids come in blocks of 16 per P, and the count of live user
// goroutines is kept per P (exits may happen on another P than the start,
// so single P counts can go negative; the sum is exact). No shared counter
// is written on spawn or exit.
static int64_t new_goid(rt_p *p) {
  if (!p) return atomic_fetch_add(&sched.goidgen, 1) + 1;
  if (p->goidnext == p->goidend) {
    p->goidnext = atomic_fetch_add(&sched.goidgen, 16) + 1;
    p->goidend = p->goidnext + 16;
  }
  return p->goidnext++;
}

static void ngo_add(rt_p *p, int64_t d) {
  if (p)
    atomic_store_explicit(&p->ngo, atomic_load_explicit(&p->ngo, memory_order_relaxed) + d,
                          memory_order_relaxed);
  else
    atomic_fetch_add(&sched.ngoroutines, d);
}

static int64_t count_goroutines(void) {
  int64_t n = atomic_load(&sched.ngoroutines);
  int32_t na = atomic_load(&sched.nallp);
  for (int32_t i = 0; i < na; i++) n += atomic_load_explicit(&sched.allp[i]->ngo, memory_order_relaxed);
  return n;
}

// A goroutine structure keeps its slot (rt_gslot: the Go runtime's g, with
// its sudog cache) for the next goroutine that reuses it, and the GC scans
// the slots of set bits only (scan_g, sched_each_slot): a bit is not cleared
// while the slot is set. A C thread's goroutine is reused by the thread's next
// callback; cgo_dropm cleared its bit, a collection between two callbacks
// freed the g and its cached sudogs, and the next callback queued a freed
// sudog on a semaphore (a sync.Mutex waiter that nothing woke).
static void glive_set(rt_g *g, bool live) {
  if (!live && g->slot) return;
  gchunk *c = gchunks[g->gidx / GCHUNK];
  uint64_t bit = 1ull << (g->gidx % 64);
  if (live)
    atomic_fetch_or(&c->live[(g->gidx % GCHUNK) / 64], bit);
  else
    atomic_fetch_and(&c->live[(g->gidx % GCHUNK) / 64], ~bit);
}

// Allocate a goroutine structure. stacksize 0: the stack is mapped when the
// goroutine first runs (execute), so goroutines created faster than they
// run cost only this structure.
static rt_g *galloc(uintptr_t stacksize) {
  spin_lock(&sched.glock);
  rt_g *g = fixalloc_alloc(&g_alloc);
  spin_unlock(&sched.glock);
  if (stacksize && !stack_alloc(g, stacksize))
    rt_throw("out of memory allocating goroutine stack");
  gtable_add(g);
  return g;
}

// Stacks of size g_stacksize are cached apart from goroutine structures: a
// goroutine gives its stack back when it exits and takes one when it first
// runs. Per-P cache of 32, global cache of up to MAX_FREE_STACKS (linked
// through a word near the top of each stack, which is already resident),
// the rest are unmapped.
#define MAX_FREE_STACKS 1024
RT_DATA static rt_spin stack_lock;
RT_NOTPTR static uintptr_t gstack_free;  // global list head: mapping base
RT_DATA static int32_t ngstack_free;

INLINE uintptr_t *stack_link(uintptr_t base) {
  return (uintptr_t *)(base + rt_pagesize + g_stacksize - 16);
}

static void stack_unlimit(rt_g *g);

// A stack goes back to the system: on wasm its context's unwind buffer
// goes back to the free lists (arch_wasm32.c). The calls sit under #if,
// so native code is the same as without them (scripts/rtident.sh).
#if RT_ARCH_WASM32 && !RT_WASM_JSPI
void rt_ctx_release_wasm(uintptr_t lo, uintptr_t hi);
#endif

static void stack_give(rt_p *p, rt_g *g) {
  stack_unlimit(g);
  uintptr_t base = g->map_base;
  g->map_base = g->map_size = g->stack_lo = g->stack_hi = 0;
  if (p->nstackcache < 32) {
    p->stackcache[p->nstackcache++] = base;
    return;
  }
  // Local cache full: move half of it to the global cache, keep this one.
  spin_lock(&stack_lock);
  while (p->nstackcache > 16) {
    uintptr_t b = p->stackcache[--p->nstackcache];
    if (ngstack_free >= MAX_FREE_STACKS) {
#if RT_ARCH_WASM32 && !RT_WASM_JSPI
      rt_ctx_release_wasm(b + rt_pagesize, b + rt_pagesize + g_stacksize);
#endif
      os_unmap((void *)b, g_stacksize + rt_pagesize);
      continue;
    }
    *stack_link(b) = gstack_free;
    gstack_free = b;
    __atomic_store_n(&ngstack_free, ngstack_free + 1, __ATOMIC_RELAXED);
  }
  spin_unlock(&stack_lock);
  p->stackcache[p->nstackcache++] = base;
}

// runtime/debug.SetMaxStack: a goroutine started after the call faults on
// a guard page at the limit, when the limit is below the reservation
// (stack_limit). Goroutines already running keep their stacks.
RT_NOTPTR static _Atomic uintptr_t max_stack;  // 0: the reservation is the limit

RT_API uintptr_t rt_set_max_stack(uintptr_t n) {
  uintptr_t old = atomic_exchange(&max_stack, n);
  return old ? old : (uintptr_t)1000000000;  // gc's default on 64-bit
}

static void stack_limit(rt_g *g) {
  uintptr_t lim = atomic_load_explicit(&max_stack, memory_order_relaxed), ps = rt_pagesize;
  if (!lim || lim + ps >= g->stack_hi - g->stack_lo) return;
  uintptr_t lo = (g->stack_hi - lim) & ~(ps - 1);
  os_protect_none((void *)(lo - ps), ps);
  g->stack_lo = lo;
}

// Undo stack_limit before the stack is cached for another goroutine.
static void stack_unlimit(rt_g *g) {
  uintptr_t ps = rt_pagesize;
  if (g->stack_lo != g->map_base + ps) os_protect_rw((void *)(g->stack_lo - ps), ps);
}

static void stack_take(rt_p *p, rt_g *g) {
  uintptr_t base = 0;
  if (p && p->nstackcache == 0 && __atomic_load_n(&ngstack_free, __ATOMIC_RELAXED) > 0) {
    spin_lock(&stack_lock);
    while (p->nstackcache < 16 && gstack_free) {
      uintptr_t b = gstack_free;
      gstack_free = *stack_link(b);
      __atomic_store_n(&ngstack_free, ngstack_free - 1, __ATOMIC_RELAXED);
      p->stackcache[p->nstackcache++] = b;
    }
    spin_unlock(&stack_lock);
  }
  if (p && p->nstackcache > 0) base = p->stackcache[--p->nstackcache];
  if (base) {
    uintptr_t ps = rt_pagesize;
    g->map_base = base;
    g->map_size = g_stacksize + ps;
    g->stack_lo = base + ps;
    g->stack_hi = base + ps + g_stacksize;
    stack_limit(g);
    return;
  }
  if (!stack_alloc(g, g_stacksize)) rt_throw("out of memory allocating goroutine stack");
  stack_limit(g);
}

// Free goroutine structures: per P, overflow to global.
static void gfput(rt_p *p, rt_g *g) {
  if (g == rt_main_g) return;  // never reused
  if (g->stack_hi && g->map_size != g_stacksize + rt_pagesize) {  // stack_lo may be raised (stack_limit)
    // A fallback stack (stack_alloc): not cached; the next start takes a
    // standard one.
#if RT_ARCH_WASM32 && !RT_WASM_JSPI
    rt_ctx_release_wasm(g->stack_lo, g->stack_hi);
#endif
    os_unmap((void *)g->map_base, g->map_size);
    g->stack_hi = g->stack_lo = g->map_base = g->map_size = 0;
  }
  if (g->stack_hi) stack_give(p, g);
  atomic_store_explicit(&g->status, G_IDLE, memory_order_relaxed);
  g->schedlink = p->gfree;
  p->gfree = g;
  p->ngfree++;
  if (p->ngfree >= 64) {
    spin_lock(&sched.lock);
    while (p->ngfree > 32) {
      rt_g *x = p->gfree;
      p->gfree = x->schedlink;
      p->ngfree--;
      x->schedlink = sched.gfree;
      __atomic_store_n(&sched.gfree, x, __ATOMIC_RELAXED);
      sched.ngfree++;
    }
    spin_unlock(&sched.lock);
  }
}

static rt_g *gfget(rt_p *p) {
  // Unlocked peek at the global list (rechecked under the lock).
  if (!p->gfree && __atomic_load_n(&sched.gfree, __ATOMIC_RELAXED)) {
    spin_lock(&sched.lock);
    while (p->ngfree < 32 && sched.gfree) {
      rt_g *x = sched.gfree;
      __atomic_store_n(&sched.gfree, x->schedlink, __ATOMIC_RELAXED);
      sched.ngfree--;
      x->schedlink = p->gfree;
      p->gfree = x;
      p->ngfree++;
    }
    spin_unlock(&sched.lock);
  }
  rt_g *g = p->gfree;
  if (g) {
    p->gfree = g->schedlink;
    p->ngfree--;
  }
  return g;
}

// ---- run queues ----

static bool runqempty(rt_p *p) {
  for (;;) {
    uint32_t h = atomic_load(&p->runqhead);
    uint32_t t = atomic_load(&p->runqtail);
    rt_g *next = atomic_load(&p->runnext);
    if (t == atomic_load(&p->runqtail)) return h == t && next == NULL;
  }
}

bool sched_others_busy(void) {
  if (atomic_load(&sched.runqsize) > 0) return true;
  rt_m *m = getm();
  if (m && m->p && !runqempty(m->p)) return true;
  return atomic_load(&sched.npidle) < atomic_load(&sched.nprocs) - 1;
}

// Called with sched.lock held.
static void globrunqput(rt_g *g) {
  g->schedlink = NULL;
  if (sched.runqtail)
    sched.runqtail->schedlink = g;
  else
    sched.runqhead = g;
  sched.runqtail = g;
  sched.runqsize++;
}

static void globrunqputbatch(rt_g *head, rt_g *tail, int32_t n) {
  tail->schedlink = NULL;
  if (sched.runqtail)
    sched.runqtail->schedlink = head;
  else
    sched.runqhead = head;
  sched.runqtail = tail;
  sched.runqsize += n;
}

// Move half of the local queue plus g to the global queue (queue full).
static bool runqputslow(rt_p *p, rt_g *g, uint32_t h, uint32_t t) {
  rt_g *batch[RUNQ_SIZE / 2 + 1];
  uint32_t n = (t - h) / 2;
  if (n != RUNQ_SIZE / 2) rt_throw("runqputslow: queue is not full");
  for (uint32_t i = 0; i < n; i++)
    batch[i] = atomic_load_explicit(&p->runq[(h + i) % RUNQ_SIZE], memory_order_relaxed);
  if (!atomic_compare_exchange_strong_explicit(&p->runqhead, &h, h + n, memory_order_release,
                                               memory_order_relaxed))
    return false;
  batch[n] = g;
  for (uint32_t i = 0; i < n; i++) batch[i]->schedlink = batch[i + 1];
  spin_lock(&sched.lock);
  globrunqputbatch(batch[0], batch[n], (int32_t)n + 1);
  spin_unlock(&sched.lock);
  return true;
}

// Put g on p's local queue. next: put it in runnext (runs next).
static void runqput(rt_p *p, rt_g *g, bool next) {
  if (next) {
    rt_g *old = atomic_exchange(&p->runnext, g);
    if (!old) return;
    g = old;
  }
  for (;;) {
    uint32_t h = atomic_load_explicit(&p->runqhead, memory_order_acquire);
    uint32_t t = atomic_load_explicit(&p->runqtail, memory_order_relaxed);
    if (t - h < RUNQ_SIZE) {
      atomic_store_explicit(&p->runq[t % RUNQ_SIZE], g, memory_order_relaxed);
      atomic_store_explicit(&p->runqtail, t + 1, memory_order_release);
      return;
    }
    if (runqputslow(p, g, h, t)) return;
  }
}

// runnext runs first. Two goroutines that wake each other (a channel
// ping-pong) then keep the queue from running: at GOMAXPROCS=1 the timer
// goroutine waited there forever and no timer fired (testify's
// EventuallyWithT tests hung). As in gc, a chain of runnext picks shares one
// time slice: once the queue holds others, the chain may go on for
// RUNNEXT_SLICE, then the queue head runs. gc ends the chain by preempting it
// after 10 ms; a time bound here also holds without async preemption and
// when a preemption signal lands in the runtime's channel code, where a
// ping-pong spends its time. The clock is read only for a runnext pick while
// others wait. Only the P's owner takes from runnext and the queue head
// (stealers use runqsteal), so chain_since needs no atomics.
#define RUNNEXT_SLICE 10000000  // ns
static rt_g *runqget(rt_p *p) {
  rt_g *next = atomic_load(&p->runnext);
  if (next) {
    bool others = atomic_load_explicit(&p->runqtail, memory_order_relaxed) !=
                  atomic_load_explicit(&p->runqhead, memory_order_acquire);
    bool take = true;
    if (others) {
      int64_t now = os_nanotime();
      if (!p->chain_since) p->chain_since = now;
      else if (now - p->chain_since >= RUNNEXT_SLICE) take = false;
    } else {
      p->chain_since = 0;
    }
    if (take && atomic_compare_exchange_strong(&p->runnext, &next, NULL)) return next;
  }
  p->chain_since = 0;
  for (;;) {
    uint32_t h = atomic_load_explicit(&p->runqhead, memory_order_acquire);
    uint32_t t = atomic_load_explicit(&p->runqtail, memory_order_relaxed);
    if (t == h) {
      // The queue emptied (a stealer took it): runnext after all.
      next = atomic_load(&p->runnext);
      if (next && atomic_compare_exchange_strong(&p->runnext, &next, NULL)) return next;
      return NULL;
    }
    rt_g *g = atomic_load_explicit(&p->runq[h % RUNQ_SIZE], memory_order_relaxed);
    if (atomic_compare_exchange_strong_explicit(&p->runqhead, &h, h + 1, memory_order_release,
                                                memory_order_relaxed))
      return g;
  }
}

// Grab about half of victim's queue into p's queue starting at p's tail.
static uint32_t runqgrab(rt_p *victim, rt_p *p, uint32_t tail, bool stealnext) {
  for (;;) {
    uint32_t h = atomic_load_explicit(&victim->runqhead, memory_order_acquire);
    uint32_t t = atomic_load_explicit(&victim->runqtail, memory_order_acquire);
    uint32_t n = t - h;
    n = n - n / 2;
    if (n == 0) {
      if (stealnext) {
        rt_g *next = atomic_load(&victim->runnext);
        if (next) {
          // As gc: a running P is usually about to switch to its run-next
          // goroutine (a channel handoff readies the partner there just
          // before the sender blocks). Wait 3 us before taking it, so a
          // ping-pong pair stays on one thread; meanwhile this M still
          // counts as spinning, so rt_ready skips its futex wakeups.
          if (atomic_load_explicit(&victim->status, memory_order_relaxed) == P_RUNNING) {
            os_usleep(3);
            if (atomic_load(&victim->runnext) != next) continue;
          }
          if (!atomic_compare_exchange_strong(&victim->runnext, &next, NULL)) continue;
          atomic_store_explicit(&p->runq[tail % RUNQ_SIZE], next, memory_order_relaxed);
          return 1;
        }
      }
      return 0;
    }
    if (n > RUNQ_SIZE / 2) continue;  // inconsistent snapshot
    for (uint32_t i = 0; i < n; i++)
      atomic_store_explicit(&p->runq[(tail + i) % RUNQ_SIZE],
                            atomic_load_explicit(&victim->runq[(h + i) % RUNQ_SIZE], memory_order_relaxed),
                            memory_order_relaxed);
    if (atomic_compare_exchange_strong_explicit(&victim->runqhead, &h, h + n,
                                                memory_order_release, memory_order_relaxed))
      return n;
  }
}

static rt_g *runqsteal(rt_p *p, rt_p *victim, bool stealnext) {
  uint32_t t = atomic_load_explicit(&p->runqtail, memory_order_relaxed);
  uint32_t n = runqgrab(victim, p, t, stealnext);
  if (n == 0) return NULL;
  n--;
  rt_g *g = atomic_load_explicit(&p->runq[(t + n) % RUNQ_SIZE], memory_order_relaxed);
  if (n > 0) atomic_store_explicit(&p->runqtail, t + n, memory_order_release);
  return g;
}

// Called with sched.lock held. Takes up to max goroutines (0: no limit).
static rt_g *globrunqget(rt_p *p, int32_t max) {
  if (sched.runqsize == 0) return NULL;
  int32_t np = atomic_load(&sched.nprocs);
  int32_t n = sched.runqsize / np + 1;
  if (n > sched.runqsize) n = sched.runqsize;
  if (max > 0 && n > max) n = max;
  if (n > RUNQ_SIZE / 2) n = RUNQ_SIZE / 2;
  sched.runqsize -= n;
  rt_g *g = sched.runqhead;
  sched.runqhead = g->schedlink;
  n--;
  while (n-- > 0) {
    rt_g *x = sched.runqhead;
    sched.runqhead = x->schedlink;
    runqput(p, x, false);
  }
  if (!sched.runqhead) sched.runqtail = NULL;
  return g;
}

// ---- P and M lists (sched.lock held) ----

static void pidleput(rt_p *p) {
  atomic_store(&p->status, P_IDLE);
  p->m = NULL;
  p->link = sched.pidle;
  sched.pidle = p;
  atomic_fetch_add(&sched.npidle, 1);
}

static rt_p *pidleget(void) {
  rt_p *p = sched.pidle;
  if (p) {
    sched.pidle = p->link;
    atomic_fetch_sub(&sched.npidle, 1);
  }
  return p;
}

static void mput(rt_m *m) {
  m->idlelink = sched.midle;
  sched.midle = m;
  m->idle = true;
  sched.nmidle++;
}

static void mremove(rt_m *m) {
  rt_m **pp = &sched.midle;
  while (*pp != m) pp = &(*pp)->idlelink;
  *pp = m->idlelink;
  m->idle = false;
  sched.nmidle--;
  if (sched.timer_m == m) sched.timer_m = NULL;
}

static rt_m *mget(void) {
  rt_m *m = sched.midle;
  if (m) mremove(m);
  return m;
}

static void sysmon_resume(void);
static void stop_count(rt_p *p, int site);

static void acquirep(rt_m *m, rt_p *p) {
  m->p = p;
  m->mcache = p->mcache;
  __atomic_store_n(&p->m, m, __ATOMIC_RELAXED);  // stop_the_world reads it without sched.lock
  atomic_store(&p->status, P_RUNNING);
#if RT_TRACE
  if (tv2_active()) tv2_ev(m, TV2_EV_PROC_START, 2, (uint64_t)p->id, ++p->tv2_seq, 0, 0);
#endif
}

static rt_p *releasep(rt_m *m) {
  rt_p *p = m->p;
#if RT_TRACE
  if (tv2_active()) tv2_ev(m, TV2_EV_PROC_STOP, 0, 0, 0, 0, 0);
#endif
  m->p = NULL;
  m->mcache = NULL;
  __atomic_store_n(&p->m, NULL, __ATOMIC_RELAXED);
  return p;
}

// ---- deadlock detection ----

RT_DATA _Atomic bool cgo_called;  // a C call was made (cgo.c)

// A locked M goes to sleep (v = 1) or is handed its goroutine (v = -1, by
// the waker, before the waker itself can go idle), as gc's incidlelocked.
static void checkdead(void);
static void incidlelocked(int32_t v) {
  spin_lock(&sched.lock);
  sched.nmidlelocked += v;
  if (v > 0) checkdead();
  spin_unlock(&sched.lock);
}

// Called with sched.lock held when an M is about to go idle.
static void checkdead(void) {
  // A program that made a C call may get callbacks from C threads
  // it started: gc never reports a deadlock in a cgo program (its extra M
  // counts as running), so neither does marmot once a C call was made.
  if (atomic_load_explicit(&cgo_called, memory_order_relaxed)) return;
  // An M asleep until its locked goroutine runs is idle too (gc:
  // nmidlelocked): runtime.LockOSThread(); select {} is a deadlock.
  int32_t run = sched.mcount - sched.nmidle - sched.nmidlelocked;
  if (run > 0) return;
  if (run < 0) rt_throw("checkdead: inconsistent M counts");
  if (atomic_load(&timer_next_when) != INT64_MAX) return;
  if (sched.runqsize > 0) return;
  if (signal_waiting()) return;  // a signal may still arrive
  if (atomic_load(&netpoll_waiters) > 0) return;  // I/O may still arrive
  if (sched.main_exited && count_goroutines() == 0)
    rt_throw("no goroutines (main called runtime.Goexit) - deadlock!");
  rt_throw("all goroutines are asleep - deadlock!");
}

// ---- Ms ----

// ---- data independent timing (arm64 PSTATE.DIT), as in gc: a goroutine
// in crypto/subtle.WithDataIndependentTiming, and the goroutines it starts,
// run with DIT set; the scheduler sets the bit of the thread to match the
// goroutine it runs. GODEBUG=dataindependenttiming=1 sets it on every
// thread for the whole run. ----

RT_DATA static bool dit_ok;   // the CPU has FEAT_DIT
RT_DATA static bool dit_all;  // GODEBUG=dataindependenttiming=1

static bool dit_read(void) {
#if defined(__aarch64__)
  uint64_t v;
  __asm__ volatile("mrs %0, s3_3_c4_c2_5" : "=r"(v));  // DIT
  return (v >> 24) & 1;
#else
  return false;
#endif
}

static void dit_write(bool on) {
#if defined(__aarch64__)
  uint64_t v = on ? (uint64_t)1 << 24 : 0;
  __asm__ volatile("msr s3_3_c4_c2_5, %0" ::"r"(v) : "memory");
#if RT_OS_DARWIN
  // Apple asks for barriers after a write of PSTATE.DIT (gc: go.dev/issue/77776).
  if (on) __asm__ volatile("dsb nsh\n\tisb" ::: "memory");
#endif
#else
  (void)on;
#endif
}

static inline void dit_switch(rt_m *m, rt_g *g) {
  bool want = g->dit_wanted | dit_all;
  if (UNLIKELY(want != m->dit_on)) {
    dit_write(want);
    m->dit_on = want;
  }
}

// From the runtime package's init: whether the CPU has DIT, and GODEBUG.
RT_API void rt_dit_config(int32_t all) {
  dit_ok = os_has_dit();
  dit_all = dit_ok && all;
  rt_m *m = getm();
  if (dit_all && m) {
    dit_write(true);
    m->dit_on = true;
  }
}

RT_API int32_t rt_has_dit(void) { return os_has_dit(); }

// crypto/subtle's setDITEnabled (on 1) and setDITDisabled (on 0): sets the
// wish of the current goroutine and the bit of its thread; returns whether
// the bit was set before.
RT_API int32_t rt_dit_set(int32_t on) {
  rt_m *m = getm();
  if (!dit_ok || !m || !m->curg) return false;
  bool was = dit_read();
  m->curg->dit_wanted = on != 0;
  m->dit_on = on != 0 || dit_all;
  dit_write(m->dit_on);
  return was;
}

#if !RT_OS_WASI  // one thread on WASI
static void mstart(void *arg) {
  rt_m *m = arg;
  // Of the 256 KB, the C library takes some for its own data. The addresses
  // go in before setm, after which a signal may read them.
  m->sched_hi = (uintptr_t)__builtin_frame_address(0);
  m->sched_lo = m->sched_hi - (128 << 10);
  setm(m);
#ifdef RT_TSAN
  m->g0.tsan_fiber = __tsan_get_current_fiber();
#endif
  __atomic_store_n(&m->thread, (void *)THREAD_SELF(), __ATOMIC_RELEASE);
  signal_init_thread(m);
  if (dit_all) {
    dit_write(true);
    m->dit_on = true;
  }
  rt_p *p = m->nextp;
  m->nextp = NULL;
  acquirep(m, p);
  schedule_loop(m);
}

// runtime/debug.SetMaxThreads: more Ms than this is fatal, as in gc.
static int32_t max_threads = 10000;

RT_API int32_t rt_set_max_threads(int32_t n) { return __atomic_exchange_n(&max_threads, n, __ATOMIC_RELAXED); }

static void newm(rt_p *p, bool spinning) {
  spin_lock(&sched.lock);
  int32_t lim = __atomic_load_n(&max_threads, __ATOMIC_RELAXED);
  if (sched.mcount + 1 > lim) {
    spin_unlock(&sched.lock);
    rt_crash_begin();
    rt_print("runtime: program exceeds ");
    rt_printi(lim);
    rt_print("-thread limit\n");
    rt_throw("thread exhaustion");
  }
  rt_m *m = fixalloc_alloc(&m_alloc);
  m->id = sched.mcount++;
  m->alllink = sched.allm;
  sched.allm = m;
  m->fastrand = rt_fastrand() | 1;
  m->nextp = p;
  m->spinning = spinning;
  spin_unlock(&sched.lock);
  rt_m *me = getm();
  if (me) me->locks++;
  bool ok = os_thread_create(mstart, m, 256 << 10);
  if (me) me->locks--;
  if (!ok) rt_throw("newm: cannot create thread");
  sysmon_start_h();
}
#endif

// Run some M with p (or an idle P if p is NULL). spinning: the caller
// already incremented nmspinning for it.
static void startm(rt_p *p, bool spinning) {
  spin_lock(&sched.lock);
  if (!p) {
    p = pidleget();
    if (!p) {
      spin_unlock(&sched.lock);
      if (spinning) atomic_fetch_sub(&sched.nmspinning, 1);
      return;
    }
  }
  rt_m *m = mget();
  if (m) {
    m->spinning = spinning;
    m->nextp = p;
    if (trace_on()) {
      rt_m *me = getm();
      if (me && me->wake_next.cause) {
        m->wake = me->wake_next;
      } else {
        m->wake = (trace_why){.cause = WAKE_SCHED, .aux = 2};  // 2: an M started by the scheduler
        trace_frames(__builtin_frame_address(0), m->wake.pc);
      }
    }
    spin_unlock(&sched.lock);
    notewakeup(&m->park);
    return;
  }
  spin_unlock(&sched.lock);
#if RT_OS_WASI
  // One thread: the P waits idle for this M (back from a system call).
  spin_lock(&sched.lock);
  pidleput(p);
  spin_unlock(&sched.lock);
  if (spinning) atomic_fetch_sub(&sched.nmspinning, 1);
#else
  newm(p, spinning);
#endif
}

void wakep(void) {
  if (atomic_load(&sched.npidle) == 0) return;
  int32_t zero = 0;
  if (atomic_load(&sched.nmspinning) != 0 ||
      !atomic_compare_exchange_strong(&sched.nmspinning, &zero, 1))
    return;
  startm(NULL, true);
}

// Hand off a P whose M is blocked or gone.
static void handoffp(rt_p *p) {
  if (!runqempty(p) || sched.runqsize > 0) {
    startm(p, false);
    return;
  }
  int32_t zero = 0;
  if (atomic_load(&sched.nmspinning) + atomic_load(&sched.npidle) == 0 &&
      atomic_compare_exchange_strong(&sched.nmspinning, &zero, 1)) {
    startm(p, true);
    return;
  }
  spin_lock(&sched.lock);
  if (atomic_load(&sched.gcwaiting)) {
    atomic_store(&p->status, P_GCSTOP);
    p->m = NULL;
    stop_count(p, 7);
    spin_unlock(&sched.lock);
    return;
  }
  if (sched.runqsize > 0 ||
      (atomic_load(&timer_next_when) != INT64_MAX && sched.timer_m == NULL)) {
    spin_unlock(&sched.lock);
    startm(p, false);
    return;
  }
  if (p->id >= atomic_load(&sched.nprocs)) {
    atomic_store(&p->status, P_DEAD);
    p->m = NULL;
  } else {
    pidleput(p);
  }
  spin_unlock(&sched.lock);
}

void sched_timer_added(int64_t when) {
  void (*brk)(void) = hook_get(&hook_netpoll_break);
  if (brk && atomic_load(&netpoll_blocked)) brk();
  spin_lock(&sched.lock);
  rt_m *tm = sched.timer_m;
  if (tm && when < sched.timer_until) {
    mremove(tm);
    tm->nextp = NULL;
    spin_unlock(&sched.lock);
    notewakeup(&tm->park);
    return;
  }
  // No M waits for timers. When this M is parking its goroutine with
  // nothing else to run, it goes idle next and waits for this timer
  // itself: starting another M for it would cost a wakeup per timer.
  // The same for a timer the timer goroutine re-arms (a ticker), due 1 ms
  // or more from now: this M runs what the timer readied, then waits.
  rt_m *me = getm();
  bool self = me && me->p &&
              ((me->in_park && runqempty(me->p) && sched.runqsize == 0) ||
               (timer_goroutine(me->curg) && when - os_nanotime() >= 1000000));
  bool none = tm == NULL && !self;
  spin_unlock(&sched.lock);
  if (none) wakep();
}

// ---- stop the world ----

// The stop the world in progress counts p stopped (sched.lock held). Each
// P is counted once per stop: a second count would wake the stopper with
// another P still running, so it throws here with both places.
static void stop_count(rt_p *p, int site) {
  uint32_t gen = atomic_load(&sched.worldgen) + 1;
  if (p->stop_gen == gen) {
    rt_print("stop the world counted P ");
    rt_printi(p->id);
    rt_print(" twice: at ");
    rt_printi(p->stop_site);
    rt_print(" and ");
    rt_printi(site);
    rt_print(" (1 own P, 2 first syscall pass, 3 idle list, 4 waiting pass, 5 stop self, 6 syscall entry, 7 handoff, 8 retired P)\n");
    rt_throw("stop the world: a P counted twice");
  }
  p->stop_gen = gen;
  p->stop_site = (uint8_t)site;
  if (--sched.stopwait == 0) notewakeup(&sched.stopnote);
}

void sched_stop_self(void *sp, uintptr_t hi, void *fp) {
  rt_m *m = getm();
  rt_p *p = m->p;
  m->stop_sp = sp;
  m->stop_hi = hi;
  m->stop_fp = fp;
  spin_lock(&sched.lock);
  if (!atomic_load(&sched.gcwaiting) || !p || atomic_load(&p->status) != P_RUNNING) {
    spin_unlock(&sched.lock);
    return;
  }
  atomic_store(&p->status, P_GCSTOP);
  uint32_t gen = atomic_load(&sched.worldgen);
#if RT_TRACE
  // Before the count: once it is done the stopper may switch generations.
  m->locks++;
  if (tv2_active()) tv2_ev(m, TV2_EV_PROC_STOP, 0, 0, 0, 0, 0);
#endif
  stop_count(p, 5);
  spin_unlock(&sched.lock);
  while (atomic_load(&sched.worldgen) == gen) os_futex_wait(&sched.worldgen, gen, -1);
#if RT_TRACE
  if (tv2_active()) tv2_ev(m, TV2_EV_PROC_START, 2, (uint64_t)p->id, ++p->tv2_seq, 0, 0);
  m->locks--;
#endif
}

NOINLINE void rt_safepoint(void) {
#if RT_OS_WASI
  // One thread: the goroutine that stops the world is the only one that
  // runs, and no other ever reaches this point while it waits. Wasm has no
  // preemption either (signal_preempt is empty), as in gc's wasm port. So
  // nothing stops here, and allocation does not reach rt_spill_regs, which
  // would make Asyncify instrument every function that can allocate.
#else
  if (!atomic_load_explicit(&sched.gcwaiting, memory_order_acquire)) return;
  rt_m *m = getm();
  if (!m || !m->curg || m->locks > 0 || m->rtlocks > 0) return;
  void *regs[24] = {0};  // see gc_collect: the scan covers the whole array
  void *sp = rt_spill_regs(regs);
  sched_stop_self(sp, m->curg->stack_hi, __builtin_frame_address(0));
  __asm__ volatile("" ::"r"(regs) : "memory");
#endif
}

void stop_the_world(void) {
  rt_lock_nocount(&worldsema);
  rt_m *m = getm();
  m->locks++;
#if RT_TRACE
  // After worldsema: no generation switch until start_the_world.
  if (m->curg) {
    rt_g *tg = m->curg;
    tg->tv2_stw = false;
    if (tg->tv2_stwk != TV2_STW_SKIP && tv2_active() && m->p &&
        atomic_load(&m->p->status) == P_RUNNING) {
      tv2_ev(m, TV2_EV_STW_BEGIN, 2, tg->tv2_stwk ? tg->tv2_stwk : TV2_STR_STW_OTHER,
             tv2_stack_here(tg, __builtin_frame_address(0)), 0, 0);
      tg->tv2_stw = true;
    }
    tg->tv2_stwk = 0;
  }
#endif
  spin_lock(&sched.lock);
  noteclear(&sched.stopnote);
  int32_t n = atomic_load(&sched.nallp);
  int32_t wait = 0;
  for (int32_t i = 0; i < n; i++)
    if (atomic_load(&sched.allp[i]->status) != P_DEAD) wait++;
  sched.stopwait = wait;
  atomic_store(&sched.gcwaiting, 1);
  atomic_store(&m->p->status, P_GCSTOP);
  stop_count(m->p, 1);
  for (int32_t i = 0; i < n; i++) {
    rt_p *p = sched.allp[i];
    uint32_t s = P_SYSCALL;
    if (atomic_compare_exchange_strong(&p->status, &s, P_GCSTOP)) {
      p->m = NULL;
      atomic_fetch_add(&p->syscalltick, 1);
#if RT_TRACE
      if (tv2_active()) tv2_ev(m, TV2_EV_PROC_STEAL, 3, (uint64_t)p->id, ++p->tv2_seq, p->tv2_sysm, 0);
#endif
      stop_count(p, 2);
    }
  }
  rt_p *p;
  while ((p = pidleget()) != NULL) {
    atomic_store(&p->status, P_GCSTOP);
    stop_count(p, 3);
  }
  bool waiting = sched.stopwait > 0;
  spin_unlock(&sched.lock);
  while (waiting) {
    if (notetsleep(&sched.stopnote, 50000)) break;
    spin_lock(&sched.lock);
    for (int32_t i = 0; i < n; i++) {
      rt_p *q = sched.allp[i];
      uint32_t s = P_SYSCALL;
      if (atomic_compare_exchange_strong(&q->status, &s, P_GCSTOP)) {
        q->m = NULL;
        atomic_fetch_add(&q->syscalltick, 1);
#if RT_TRACE
        if (tv2_active()) tv2_ev(m, TV2_EV_PROC_STEAL, 3, (uint64_t)q->id, ++q->tv2_seq, q->tv2_sysm, 0);
#endif
        stop_count(q, 4);
      } else if (s == P_RUNNING) {
        // q->m is written by an M leaving a syscall without sched.lock; a
        // stale value only delays the signal to the next round.
        rt_m *qm = __atomic_load_n(&q->m, __ATOMIC_RELAXED);
        if (qm && qm != m) signal_preempt(qm);
      }
    }
    waiting = sched.stopwait > 0;
    spin_unlock(&sched.lock);
  }
  if (sched.stopwait != 0) {
    // The state, for the report: what the count says and each P.
    rt_print("stop_the_world: stopwait ");
    rt_printi(sched.stopwait);
    rt_print(" (waited for ");
    rt_printi(n);
    rt_print(" Ps), statuses:");
    for (int32_t i = 0; i < n; i++) {
      rt_print(" ");
      rt_printu(atomic_load(&sched.allp[i]->status));
    }
    rt_print("\n");
    rt_throw("stop_the_world: stopwait != 0");
  }
  m->locks--;
}

void start_the_world(void) {
  rt_m *m = getm();
  m->locks++;
  spin_lock(&sched.lock);
  int32_t n = atomic_load(&sched.nallp);
  int32_t np = atomic_load(&sched.nprocs);
  for (int32_t i = 0; i < n; i++) {
    rt_p *p = sched.allp[i];
    if (atomic_load(&p->status) != P_GCSTOP) continue;
    if (p->m) {
      atomic_store(&p->status, P_RUNNING);
    } else if (p->id < np) {
      pidleput(p);
    } else {
      // A P that GOMAXPROCS retired and no M holds (it was idle, or taken
      // from a system call by the stop): its goroutines go to the global
      // queue, as gc's procresize moves them when it destroys a P. No M
      // steals from a dead P, so left in its queue they never ran.
      rt_g *g;
      while ((g = runqget(p)) != NULL) globrunqput(g);
      atomic_store(&p->status, P_DEAD);
    }
  }
  atomic_store(&sched.gcwaiting, 0);
  atomic_fetch_add(&sched.worldgen, 1);
  os_futex_wake(&sched.worldgen, true);
  bool work = sched.runqsize > 0 || atomic_load(&timer_next_when) <= os_nanotime();
  for (int32_t i = 0; i < n && !work; i++)
    if (atomic_load(&sched.allp[i]->status) != P_DEAD && sched.allp[i] != m->p &&
        !runqempty(sched.allp[i]))
      work = true;
  spin_unlock(&sched.lock);
#if RT_TRACE
  if (m->curg && m->curg->tv2_stw) {
    m->curg->tv2_stw = false;
    if (tv2_active()) tv2_ev(m, TV2_EV_STW_END, 0, 0, 0, 0, 0);
  }
#endif
  m->locks--;
  rt_unlock_nocount(&worldsema);
  // Wake a thread only for queued work: a spinning thread holds a P, and on
  // a loaded machine the next stop the world would wait for it to run.
  if (work) wakep();
}

// ---- switching ----

// Switch from the current goroutine to g0 with a request. Returns when the
// goroutine is resumed, possibly on another M.
static void mcall(int32_t req) {
  rt_m *m = getm();
  rt_g *g = m->curg;
  m->locks++;
  m->req = req;
#ifdef RT_TSAN
  __tsan_switch_to_fiber(m->g0.tsan_fiber, 0);
#endif
  rt_ctx_switch(&g->sp, m->g0.sp);
  getm()->locks--;
}

static void goexit_final(rt_g *g);

// A context on g's stack that calls fn(g) when switched to.
static void *ctx_init_g(rt_g *g, void (*fn)(void *)) {
#if RT_ARCH_WASM32
  return rt_ctx_init_wasm(g->stack_lo, g->stack_hi, fn, g);
#else
  return rt_ctx_init((void *)g->stack_hi, fn, g);
#endif
}

static void gstart(void *arg) {
  rt_g *g = arg;
  getm()->locks--;  // taken by execute
  void (*fn)(void *) = g->fn;
  void *a = g->arg;
  g->arg = NULL;
  fn(a);
  if (g == rt_main_g) rt_exit(0);
#if RT_RACE
  race_go_end(g);
#endif
  mcall(REQ_EXIT);
  __builtin_unreachable();
}

static void execute(rt_m *m, rt_g *g) {
  if (UNLIKELY(!g->sp)) {
    // First run: take a stack now.
    if (!g->stack_hi) stack_take(m->p, g);
    g->sp = ctx_init_g(g, gstart);
  }
  m->curg = g;
  g->m = m;
  g->waitreason = WAIT_NONE;  // a park that names no reason must not show the last one
  dit_switch(m, g);
#if RT_TRACE
  if (tv2_active()) tv2_ev(m, TV2_EV_GO_START, 2, (uint64_t)g->id, ++g->tv2_seq, 0, 0);
#endif
  atomic_store_explicit(&g->status, G_RUNNING, memory_order_relaxed);
  atomic_fetch_add_explicit(&m->p->schedtick, 1, memory_order_relaxed);
  m->locks++;
#ifdef RT_TSAN
  if (!g->tsan_fiber) g->tsan_fiber = __tsan_create_fiber(0);
  __tsan_switch_to_fiber(g->tsan_fiber, 0);
#endif
  rt_ctx_switch(&m->g0.sp, g->sp);
  m->locks--;
}

static void goexit_final(rt_g *g) {
  if (!g->system) ngo_add(getm()->p, -1);
  if (g == rt_main_g) {
    spin_lock(&sched.lock);
    sched.main_exited = true;
    spin_unlock(&sched.lock);
  }
  g->fn = NULL;
  g->arg = NULL;
  g->param = NULL;
  atomic_store(&g->status, G_DEAD);
  // slot survives for the next goroutine that reuses this structure (the Go
  // runtime recycles its per-goroutine data); glive_set keeps the bit, so the
  // GC keeps scanning it.
  glive_set(g, false);
}

INLINE void cpu_relax_sched(void) {
#if RT_ARCH_ARM64
  __asm__ volatile("yield");
#elif RT_ARCH_AMD64
  __asm__ volatile("pause");
#endif  // wasm: one thread, nothing to wait for
}

RT_DATA _Atomic int64_t pfor_last;  // monotonic time of the last rt_parallel_for

static void resetspinning(rt_m *m) {
  m->spinning = false;
  if (atomic_fetch_sub(&sched.nmspinning, 1) == 1) wakep();
}

static rt_g *stealwork(rt_m *m) {
  int32_t n = atomic_load(&sched.nallp);
  for (int iter = 0; iter < 4; iter++) {
    uint32_t start = (uint32_t)rt_fastrand();
    for (int32_t i = 0; i < n; i++) {
      if (atomic_load(&sched.gcwaiting)) return NULL;
      rt_p *v = sched.allp[(start + (uint32_t)i) % (uint32_t)n];
      if (v == m->p || atomic_load(&v->status) == P_DEAD) continue;
      rt_g *g = runqsteal(m->p, v, iter == 3);
      if (g) return g;
    }
  }
  return NULL;
}

// Find a runnable goroutine. Blocks. Returns with m->p held.
static rt_g *findrunnable(rt_m *m) {
  rt_g *g;
  if (!m->p) goto stop;
  if (m->handoff_g && !atomic_load(&sched.gcwaiting)) {
    g = m->handoff_g;
    m->handoff_g = NULL;
    goto found;
  }
top:
  if (m->handoff_g) {
    // A stop the world is pending: queue the handoff target normally.
    g = m->handoff_g;
    m->handoff_g = NULL;
    runqput(m->p, g, true);
  }
  if (atomic_load(&sched.gcwaiting)) {
    sched_stop_self(NULL, 0, NULL);
    goto top;
  }
  {
    rt_p *p = m->p;
    if (p->id >= atomic_load(&sched.nprocs)) {
      // GOMAXPROCS shrank: drain this P and retire it.
      spin_lock(&sched.lock);
      while ((g = runqget(p)) != NULL) globrunqput(g);
      releasep(m);
      atomic_store(&p->status, P_DEAD);
      // A stop the world that began after our gcwaiting check counted
      // this P as running.
      if (atomic_load(&sched.gcwaiting)) stop_count(p, 8);
      spin_unlock(&sched.lock);
      if (m->spinning) {
        m->spinning = false;
        atomic_fetch_sub(&sched.nmspinning, 1);
      }
      // This P's goroutines, and one that yielded on it (rt_gosched, which
      // queues globally and wakes no one), are on the global queue: wake a
      // live P for them. Without it, a goroutine that called GOMAXPROCS(1)
      // on a retired P waited while P0 slept (AllocsPerRun hung).
      if (atomic_load(&sched.runqsize) > 0) wakep();
      goto stop;
    }
    int64_t now = 0;
    if (atomic_load_explicit(&timer_next_when, memory_order_relaxed) != INT64_MAX) {
      now = os_nanotime();
      if (now >= atomic_load(&timer_next_when)) timers_check_h(now);
    }
    if (p->schedtick % 61 == 0 && sched.runqsize > 0) {
      spin_lock(&sched.lock);
      g = globrunqget(p, 1);
      spin_unlock(&sched.lock);
      if (g) goto found;
    }
    if ((g = runqget(p)) != NULL) goto found;
    if (sched.runqsize > 0) {
      spin_lock(&sched.lock);
      g = globrunqget(p, 0);
      spin_unlock(&sched.lock);
      if (g) goto found;
    }
    if (atomic_load(&netpoll_waiters) > 0 && !atomic_load(&netpoll_blocked) && netpoll_h(0) > 0 &&
        (g = runqget(p)) != NULL)
      goto found;
    int32_t np = atomic_load(&sched.nprocs);
    if (np > 1 && (m->spinning ||
                   2 * atomic_load(&sched.nmspinning) < np - atomic_load(&sched.npidle))) {
      if (!m->spinning) {
        m->spinning = true;
        atomic_fetch_add(&sched.nmspinning, 1);
      }
      if ((g = stealwork(m)) != NULL) goto found;
    }
    // Fork-join loops (rt_parallel_for) run in quick succession: right
    // after one, keep looking for work for a short while instead of parking,
    // so the next loop's helpers start without a thread wakeup.
    if (np > 1 && os_nanotime() - atomic_load_explicit(&pfor_last, memory_order_relaxed) < 500000) {
      if (!m->spinning) {
        m->spinning = true;
        atomic_fetch_add(&sched.nmspinning, 1);
      }
      int64_t until = os_nanotime() + 100000;
      while (os_nanotime() < until) {
        if (atomic_load(&sched.gcwaiting)) goto top;
        if ((g = runqget(p)) != NULL) goto found;
        if (sched.runqsize > 0) {
          spin_lock(&sched.lock);
          g = globrunqget(p, 0);
          spin_unlock(&sched.lock);
          if (g) goto found;
        }
        if ((g = stealwork(m)) != NULL) goto found;
        for (int k = 0; k < 32; k++) cpu_relax_sched();
      }
    }
    // Nothing to do: release the P.
    spin_lock(&sched.lock);
    if (atomic_load(&sched.gcwaiting)) {
      spin_unlock(&sched.lock);
      goto top;
    }
    if (sched.runqsize > 0) {
      g = globrunqget(p, 0);
      spin_unlock(&sched.lock);
      goto found;
    }
    releasep(m);
    pidleput(p);
    spin_unlock(&sched.lock);
    bool was_spinning = m->spinning;
    if (m->spinning) {
      m->spinning = false;
      atomic_fetch_sub(&sched.nmspinning, 1);
    }
    // Recheck all queues: a goroutine may have been queued after the
    // check above while nobody saw our P as idle, or while we were still
    // counted as spinning (rt_ready then skips wakep). The global queue
    // first: Ms without a P (syscall exit, sysmon, timers) queue there.
    if (atomic_load(&sched.runqsize) > 0) {
      spin_lock(&sched.lock);
      rt_p *q = sched.runqsize > 0 && !atomic_load(&sched.gcwaiting) ? pidleget() : NULL;
      spin_unlock(&sched.lock);
      if (q) {
        acquirep(m, q);
        goto top;
      }
    }
    int32_t n = atomic_load(&sched.nallp);
    for (int32_t i = 0; i < n; i++) {
      rt_p *v = sched.allp[i];
      if (atomic_load(&v->status) != P_DEAD && !runqempty(v)) {
        spin_lock(&sched.lock);
        rt_p *q = pidleget();
        spin_unlock(&sched.lock);
        if (q) {
          acquirep(m, q);
          if (was_spinning) {
            m->spinning = true;
            atomic_fetch_add(&sched.nmspinning, 1);
          }
          goto top;
        }
        break;
      }
    }
  }
stop:
  for (;;) {
    // Goroutines wait for I/O and nobody polls: block in the poller, with a
    // timeout for the next timer.
    int32_t zero = 0;
    if (atomic_load(&netpoll_waiters) > 0 &&
        atomic_compare_exchange_strong(&netpoll_blocked, &zero, 1)) {
      int64_t next = atomic_load(&timer_next_when);
      int64_t now = os_nanotime();
      // A due timer runs on an M with a P (findrunnable's top), where stop
      // the world waits for it; here the poller only waits for I/O.
      int64_t timeout = next == INT64_MAX || next <= now ? -1 : next - now;
      if (next <= now) {
        spin_lock(&sched.lock);
        rt_p *p = atomic_load(&sched.gcwaiting) ? NULL : pidleget();
        spin_unlock(&sched.lock);
        if (p) {
          atomic_store(&netpoll_blocked, 0);
          acquirep(m, p);
          goto top;
        }
      }
      if (atomic_load(&netpoll_waiters) > 0 && !atomic_load(&sched.gcwaiting)) {
        int32_t n = netpoll_h(timeout);
        if (trace_on()) {
          trace_why w = {.cause = WAKE_NETPOLL, .aux = (uint64_t)n};
          if (n <= 0 && timeout >= 0) timers_due_why(&w);  // the timeout: the next timer
          trace_wake_record(&w);
        }
      }
      atomic_store(&netpoll_blocked, 0);
      spin_lock(&sched.lock);
      rt_p *p = NULL;
      if (!atomic_load(&sched.gcwaiting)) p = pidleget();
      spin_unlock(&sched.lock);
      if (p) {
        acquirep(m, p);
        goto top;
      }
      continue;
    }
    spin_lock(&sched.lock);
    int64_t timeout = -1;
    int64_t next = atomic_load(&timer_next_when);
    if (next != INT64_MAX && next <= os_nanotime() && !atomic_load(&sched.gcwaiting)) {
      // Due now: run it with a P (an M without one must not touch the
      // timers: a collection could be scanning them, and a fired timer it
      // holds is on no root). With no idle P, the Ps check timers when
      // they next schedule.
      rt_p *p = pidleget();
      if (p) {
        spin_unlock(&sched.lock);
        acquirep(m, p);
        goto top;
      }
    } else if (next != INT64_MAX && sched.timer_m == NULL) {
      timeout = next - os_nanotime();
      if (timeout < 0) timeout = 0;
      sched.timer_m = m;
      sched.timer_until = next;
    }
    m->nextp = NULL;
    noteclear(&m->park);
    mput(m);
    checkdead();
    spin_unlock(&sched.lock);
    bool timedout = false;
    if (!notetsleep(&m->park, timeout)) {
      spin_lock(&sched.lock);
      bool pending = !m->idle;  // a waker already took us off the list
      if (m->idle) mremove(m);
      spin_unlock(&sched.lock);
      if (pending)
        notesleep(&m->park);
      else
        timedout = true;
    }
    if (trace_on()) {
      trace_why w = m->wake;
      if (timedout) timers_due_why(&w);
      else if (!w.cause) w.cause = WAKE_OTHER;
      trace_wake_record(&w);
      m->wake.cause = 0;
    }
    if (m->nextp) {
      rt_p *p = m->nextp;
      m->nextp = NULL;
      acquirep(m, p);
      goto top;
    }
    // Woken for timers, without a P: take one and check them at the top.
    spin_lock(&sched.lock);
    rt_p *p = NULL;
    if (!atomic_load(&sched.gcwaiting)) p = pidleget();
    spin_unlock(&sched.lock);
    if (p) {
      acquirep(m, p);
      goto top;
    }
  }
found:
  if (m->spinning) resetspinning(m);
  return g;
}

// Goroutine group (testing/synctest bubble); see rt_group_new.
struct rt_group {
  _Atomic int64_t running;
  _Atomic int64_t alive;
  void (*on_idle)(void *);
  void *arg;
};

// A member stops counting as running (durable park or exit).
static void group_leave_running(rt_group *grp) {
  if (atomic_fetch_sub(&grp->running, 1) == 1 && grp->on_idle) grp->on_idle(grp->arg);
}

static void startlockedm(rt_m *m, rt_g *g);
static rt_g *lockedm_wait(rt_m *m);
static void sched_req(rt_m *m, rt_g *g);
static inline bool locked_exit_wanted(bool locked);
NORETURN static void locked_exit(rt_m *m);

static void schedule_loop(rt_m *m) {
  for (;;) {
    rt_g *g;
    if (m->lockedg) {
      g = lockedm_wait(m);
    } else {
      g = findrunnable(m);
      if (g->lockedm && g->lockedm != m) {
        startlockedm(m, g);
        continue;
      }
    }
    execute(m, g);
    // Back on g0: handle the goroutine's request.
    m->curg = NULL;
    g->m = NULL;
    sched_req(m, g);
  }
}

static void sched_req(rt_m *m, rt_g *g) {
  {
    switch (m->req) {
      case REQ_GOSCHED:
#if RT_TRACE
        if (tv2_active()) tv2_ev(m, TV2_EV_GO_STOP, 2, TV2_STR_GOSCHED, tv2_stack_parked(g), 0, 0);
#endif
        atomic_store(&g->status, G_RUNNABLE);
        spin_lock(&sched.lock);
        globrunqput(g);
        spin_unlock(&sched.lock);
        break;
      case REQ_PARK: {
        void (*f)(void *) = m->unlockf;
        void *arg = m->unlockarg;
        bool durable = m->park_durable;
        m->unlockf = NULL;
        m->unlockarg = NULL;
        m->park_durable = false;
        rt_group *grp = g->group;
        // The flag is set before the goroutine can be readied (the unlock),
        // the count drops after: a wakeup in between adds first, so the
        // count never reaches 0 for a goroutine that is already runnable.
        if (grp && durable) atomic_store_explicit(&g->durable, true, memory_order_release);
#if RT_TRACE
        // Before the unlock: after it another M may ready g.
        if (tv2_active())
          tv2_ev(m, TV2_EV_GO_BLOCK, 2, TV2_STR_WAIT + (g->waitreason < 60 ? g->waitreason : 0), tv2_stack_parked(g), 0, 0);
#endif
        atomic_store_explicit(&g->status, G_WAITING, memory_order_release);
        m->in_park = true;
        if (f) f(arg);
        m->in_park = false;
        if (grp && durable) group_leave_running(grp);
        break;
      }
      case REQ_EXIT: {
        bool locked_ext = false;
        if (g->lockedm) {
          if (m->lockedn > 0) rt_throw("goroutine exited during a cgo callback");
          locked_ext = true;  // runtime.LockOSThread without UnlockOSThread
          g->lock_ext = 0;
          m->lockedg = NULL;
          g->lockedm = NULL;
        }
        if (g->group) {
          rt_group *grp = g->group;
          g->group = NULL;
          atomic_fetch_sub(&grp->alive, 1);
          group_leave_running(grp);
        }
#if RT_TRACE
        if (tv2_active() && m->p) tv2_ev(m, TV2_EV_GO_DESTROY, 0, 0, 0, 0, 0);
#endif
        goexit_final(g);
        if (m->p) gfput(m->p, g);
        if (locked_exit_wanted(locked_ext)) locked_exit(m);
        break;
      }
      case REQ_YIELD:
#if RT_TRACE
        if (tv2_active() && m->p) tv2_ev(m, TV2_EV_GO_STOP, 2, TV2_STR_YIELD, tv2_stack_parked(g), 0, 0);
#endif
        atomic_store(&g->status, G_RUNNABLE);
        if (m->p)
          runqput(m->p, g, false);
        else {
          spin_lock(&sched.lock);
          globrunqput(g);
          spin_unlock(&sched.lock);
        }
        break;
      case REQ_HANDOFF: {
        void (*f)(void *) = m->unlockf;
        void *arg = m->unlockarg;
        m->unlockf = NULL;
        m->unlockarg = NULL;
#if RT_TRACE
        if (tv2_active())
          tv2_ev(m, TV2_EV_GO_BLOCK, 2, TV2_STR_WAIT + (g->waitreason < 60 ? g->waitreason : 0), tv2_stack_parked(g), 0, 0);
#endif
        atomic_store_explicit(&g->status, G_WAITING, memory_order_release);
        if (f) f(arg);
        // m->handoff_g runs next (findrunnable takes it first).
        break;
      }
      case REQ_EXITSYSCALL: {
        // Back from a syscall without a P. Take an idle P or queue g in the
        // same critical section: a P that sysmon hands off (handoffp) after
        // an earlier failed pidleget would otherwise go idle while g sits in
        // the global queue and every M sleeps (lost wakeup).
#if RT_TRACE
        // Without a P, beside a generation switch: tv2_plock covers the
        // status change and its event (tracev2.c).
        spin_lock(&tv2_plock);
        if (tv2_active()) tv2_ev(m, TV2_EV_GO_SYSCALL_END_BLOCKED, 0, 0, 0, 0, 0);
#endif
        atomic_store(&g->status, G_RUNNABLE);
        spin_lock(&sched.lock);
        rt_p *p = atomic_load(&sched.gcwaiting) ? NULL : pidleget();
        if (!p) globrunqput(g);
        spin_unlock(&sched.lock);
#if RT_TRACE
        if (p) acquirep(m, p);
        spin_unlock(&tv2_plock);
        if (p) {
#else
        if (p) {
          acquirep(m, p);
#endif
          if (m->lockedg == g)
            m->locked_ready = true;  // runs next, here
          else
            runqput(p, g, true);
        }
        break;
      }
      default:
        rt_throw("schedule: bad request");
    }
    m->req = REQ_NONE;
  }
}

// ---- goroutine groups (testing/synctest bubbles) ----
//
// A group counts its members that are not durably parked (running) and all
// members alive. When running drops to 0 (a member parked durably or
// exited), on_idle runs on the scheduler thread, under the rules of park
// unlock callbacks.


RT_DATA static rt_spin group_lock;
RT_ROOT static fixalloc group_alloc;
RT_DATA static bool group_inited;

RT_API rt_group *rt_group_new(void (*on_idle)(void *arg), void *arg) {
  spin_lock(&group_lock);
  if (!group_inited) {
    fixalloc_init(&group_alloc, sizeof(rt_group));
    group_inited = true;
  }
  rt_group *grp = fixalloc_alloc(&group_alloc);
  spin_unlock(&group_lock);
  atomic_store(&grp->running, 0);
  atomic_store(&grp->alive, 0);
  grp->on_idle = on_idle;
  grp->arg = arg;
  return grp;
}

RT_API void rt_group_free(rt_group *grp) {
  spin_lock(&group_lock);
  fixalloc_free(&group_alloc, grp);
  spin_unlock(&group_lock);
}

RT_API void rt_group_join(rt_group *grp) {
  rt_g *g = getm()->curg;
  if (g->group) rt_throw("rt_group_join: goroutine already in a group");
  atomic_fetch_add(&grp->alive, 1);
  atomic_fetch_add(&grp->running, 1);
  g->group = grp;
}

RT_API void rt_group_counts(rt_group *grp, int64_t *running, int64_t *alive) {
  if (running) *running = atomic_load(&grp->running);
  if (alive) *alive = atomic_load(&grp->alive);
}


RT_API void rt_park_durable(void (*unlock)(void *), void *lock) {
  rt_m *m = getm();
  m->unlockf = unlock;
  m->unlockarg = lock;
  m->park_durable = true;
  mcall(REQ_PARK);
  rt_safepoint();
}

// rt_ready and rt_handoff: a durably parked member runs again.
INLINE void group_wake(rt_g *g) {
  if (UNLIKELY(g->group != NULL) &&
      atomic_exchange_explicit(&g->durable, false, memory_order_acq_rel))
    atomic_fetch_add(&g->group->running, 1);
}

// ---- public goroutine API ----

#if RT_RACE
// The go statement's pc, for the goroutine's creation stack (set by rt_go).
static _Thread_local void *race_gopc;
#endif

static rt_g *newproc(void (*fn)(void *), void *arg, bool system, void *gopc) {
  rt_m *m = getm();
  m->locks++;
  rt_p *p = m->p;
  rt_g *g = p ? gfget(p) : NULL;
  if (!g) g = galloc(0);
  g->fn = fn;
  g->arg = arg;
  g->param = NULL;  // slot is kept from the previous user of this structure
  // Goroutines started by a group member join its group.
  rt_g *parent = m->curg;
  g->group = !system && parent && parent->group ? parent->group : NULL;
  atomic_store_explicit(&g->durable, false, memory_order_relaxed);
  if (g->group) {
    atomic_fetch_add(&g->group->alive, 1);
    atomic_fetch_add(&g->group->running, 1);
  }
  g->system = system;
  g->dit_wanted = !system && parent && parent->dit_wanted;
  g->lock_ext = 0;
  g->preempt = false;
  g->id = new_goid(p);
  g->gopc = gopc;
  g->parent_id = parent ? parent->id : 0;
  g->sp = NULL;  // context built by execute
#if RT_TRACE
  if (tv2_active() && p && atomic_load(&p->status) == P_RUNNING) {
    g->tv2_seq = 0;
    tv2_ev(m, TV2_EV_GO_CREATE, 3, (uint64_t)g->id, tv2_stack_start(g),
           tv2_stack_here(parent, __builtin_frame_address(0)), 0);
  }
#endif
  if (!g->slot) glive_set(g, true);  // a kept slot kept the bit set
  if (!system) ngo_add(p, 1);
#if RT_RACE
  race_go_start(g, race_gopc);
#endif
  atomic_store_explicit(&g->status, G_RUNNABLE, memory_order_release);
  if (p && atomic_load(&p->status) == P_RUNNING) {
    runqput(p, g, true);
  } else {
    spin_lock(&sched.lock);
    globrunqput(g);
    spin_unlock(&sched.lock);
  }
  m->locks--;
  sysmon_start_h();
  wakep();
  return g;
}

// A second goroutine: the program needs sysmon (syscall retake) and gets
// the parallel collector. Also called by rt_parallel_for, whose helpers are
// system goroutines.
void sched_multi(void) {
  if (UNLIKELY(!hook_get(&hook_sysmon_start))) {
    __atomic_store_n(&hook_sysmon_start, sysmon_start, __ATOMIC_RELEASE);
    gc_parallel_enable();
  }
}

RT_API void rt_go(void (*fn)(void *), void *arg) {
  SNAP_TAINT("a goroutine start");
#if RT_RACE
  race_gopc = __builtin_return_address(0);
#endif
  sched_multi();
  newproc(fn, arg, false, NULL);
}

// rt_go with the go statement's pc (gopc, a return address in the creating
// function), which runtime.Stack prints as "created by".
RT_API void rt_go_at(void (*fn)(void *), void *arg, void *gopc) {
#if RT_RACE
  race_gopc = gopc;
#endif
  sched_multi();
  newproc(fn, arg, false, gopc);
}

// The running goroutine's creator: the go statement's pc (NULL if unknown)
// and the creating goroutine's id.
RT_API void *rt_gcreator(int64_t *parent) {
  rt_g *g = getm()->curg;
  *parent = g->parent_id;
  return g->gopc;
}

rt_g *new_system_g(void (*fn)(void *), void *arg) { return newproc(fn, arg, true, NULL); }

RT_API rt_g *rt_current(void) { return getm()->curg; }

RT_API int64_t rt_goid(void) { return getm()->curg->id; }

RT_API void rt_gosched(void) {
  rt_safepoint();
  mcall(REQ_GOSCHED);
}

// Active spinning for sync.Mutex, as gc's sync_runtime_canSpin: only a few
// rounds, only with several CPUs, only if another P is running (so the
// holder can make progress) and this P has nothing else to run.
RT_DATA static int32_t ncpu_cached;

RT_API int32_t rt_can_spin(int32_t iter) {
  if (iter >= 4) return 0;
  if (!ncpu_cached) ncpu_cached = os_ncpu();
  if (ncpu_cached <= 1) return 0;
  if (atomic_load(&sched.nprocs) <= atomic_load(&sched.npidle) + atomic_load(&sched.nmspinning) + 1)
    return 0;
  rt_m *m = getm();
  if (!m || !m->p || !runqempty(m->p)) return 0;
  return 1;
}

RT_API int32_t rt_procpin(void) {
  rt_m *m = getm();
  // A P that GOMAXPROCS retired runs its goroutine on until the next
  // scheduling point, and its id is at or above GOMAXPROCS: sync.Pool sizes
  // its per-P array by GOMAXPROCS and indexes it by this id (TestPoolGC:
  // index out of range [15] with length 1). Yield until the P is live. A
  // stop of the world waits for a pinned M, so GOMAXPROCS cannot shrink
  // under a pin, and a nested pin needs no check. WASI has one P from the
  // start (procs_set changes nothing there), so no P is retired, and the
  // loop stays out: its rt_gosched made Asyncify instrument every caller of
  // procPin (sync.Pool, so fmt and most of a program).
#if !RT_OS_WASI
  while (m->locks == 0 && m->p && m->p->id >= atomic_load(&sched.nprocs)) {
    rt_gosched();
    m = getm();
  }
#endif
  m->locks++;
  return m->p ? m->p->id : 0;
}

RT_API void rt_procunpin(void) {
  rt_m *m = getm();
  // A pin is taken and released on one M. An unpin on an M that holds none
  // means the goroutine moved while pinned, and the counts of both Ms are
  // wrong from then on: an M with m->locks != 0 refuses every stop signal.
  if (UNLIKELY(m->locks <= 0)) rt_throw("procUnpin: this M holds no pin (the goroutine moved to another M while pinned)");
  m->locks--;
}

RT_API void rt_procyield(int32_t n) {
  for (int32_t i = 0; i < n; i++) cpu_relax_sched();
}

RT_API void rt_yield(void) {
  // A pinned M (procPin) or one that counts an rt_mutex does not yield, as
  // gc's semrelease1 yields only when m.locks == 0. sync.Pool's pinSlow
  // unlocks a Mutex while pinned; a handoff yield there resumed the
  // goroutine on another M, which then released a pin it never took.
  rt_m *m = getm();
  if (m && (m->locks > 0 || m->rtlocks > 0)) return;
  rt_safepoint();
  mcall(REQ_YIELD);
}

RT_API void rt_park(void (*unlock)(void *), void *lock) {
  rt_m *m = getm();
  m->unlockf = unlock;
  m->unlockarg = lock;
  mcall(REQ_PARK);
  rt_safepoint();
}

RT_API void rt_handoff(rt_g *target, void (*unlock)(void *), void *lock) {
#if RT_TRACE
  rt_m *m = getm();
  m->locks++;
#endif
  uint32_t s = G_WAITING;
  if (!atomic_compare_exchange_strong(&target->status, &s, G_RUNNABLE))
    rt_throw("rt_handoff: goroutine is not waiting");
#if RT_TRACE
  if (tv2_active())
    tv2_ev(m, TV2_EV_GO_UNBLOCK, 3, (uint64_t)target->id, ++target->tv2_seq,
           tv2_stack_here(m->curg, __builtin_frame_address(0)), 0);
  m->locks--;
  group_wake(target);
#else
  group_wake(target);
  rt_m *m = getm();
#endif
  m->handoff_g = target;
  m->unlockf = unlock;
  m->unlockarg = lock;
  mcall(REQ_HANDOFF);
  rt_safepoint();
}

RT_API void rt_ready(rt_g *g) {
#if RT_TRACE
  rt_m *m = getm();
  // An M without a P runs beside a generation switch: tv2_plock covers the
  // status change and its event. With a P, m->locks keeps a stop out.
  bool pless = !m || !m->p;
  if (m) m->locks++;
  if (pless) spin_lock(&tv2_plock);
#endif
  uint32_t s = G_WAITING;
  if (!atomic_compare_exchange_strong(&g->status, &s, G_RUNNABLE))
    rt_throw("rt_ready: goroutine is not waiting");
#if RT_TRACE
  if (tv2_active())
    tv2_ev(m, TV2_EV_GO_UNBLOCK, 3, (uint64_t)g->id, ++g->tv2_seq,
           m ? tv2_stack_here(m->curg, __builtin_frame_address(0)) : 0, 0);
  if (pless) spin_unlock(&tv2_plock);
  if (m) m->locks--;
  group_wake(g);
#else
  group_wake(g);
  rt_m *m = getm();
#endif
  bool why = m && trace_on() && m->wake_next.cause == 0;  // a timer may have set it
  if (why) {
    const uint64_t *tf = timer_firing_frames();
    m->wake_next = (trace_why){.cause = tf ? WAKE_TIMER : WAKE_READY, .goid = (uint32_t)g->id};
    if (tf)
      __builtin_memcpy(m->wake_next.pc, tf, sizeof m->wake_next.pc);
    else
      trace_frames(__builtin_frame_address(0), m->wake_next.pc);
  }
  if (m) m->locks++;
  rt_p *p = m ? m->p : NULL;
  if (p && atomic_load(&p->status) == P_RUNNING && p->m == m) {
    runqput(p, g, true);
  } else {
    spin_lock(&sched.lock);
    globrunqput(g);
    spin_unlock(&sched.lock);
  }
  if (m) m->locks--;
  // The first goroutine readied by the timers this M runs from the
  // scheduler, or by the timer goroutine's last queued firing, runs next on
  // this M: another M started for it would find nothing. Any other wakes an
  // idle P, as gc's ready does; skipping all of them left goroutines due at
  // the same time queued behind one another while Ps idled.
  bool nowake = false;
  if (m && m->ready_nowake) {
    m->ready_nowake = false;
    nowake = true;
  } else if (m) {
    nowake = timer_ready_nowake(m->curg);
  }
  if (!nowake) wakep();
  if (why) m->wake_next.cause = 0;
}

RT_API void rt_goexit(void) {
#if RT_RACE
  race_go_end(getm()->curg);
#endif
  mcall(REQ_EXIT);
  __builtin_unreachable();
}

RT_API void **rt_gslot(void) { return &getm()->curg->slot; }

// runtime.getg's fast path in one call: the Go runtime's goroutine data in
// the slot when it belongs to the running goroutine (its first word,
// g.handle, is this rt_g), else NULL, and getg sets it up.
RT_API void *rt_getg_cached(void) {
  rt_g *g = getm()->curg;
  void *gp = g->slot;
  return gp && *(rt_g **)gp == g ? gp : NULL;
}

RT_API void **rt_gparam(rt_g *g) { return &g->param; }

RT_API intptr_t rt_numgoroutine(void) { return (intptr_t)count_goroutines(); }

// Counts of live user goroutines by state for panic and fatal error reports:
// out[0] running, out[1] runnable, out[2] waiting. The table is read without
// the lock; at report time an approximate count is enough.
RT_API void rt_gstates(int64_t out[3]) {
  out[0] = out[1] = out[2] = 0;
  uint32_t n = __atomic_load_n(&nallg, __ATOMIC_ACQUIRE);
  for (uint32_t i = 0; i < n && gchunks; i++) {
    gchunk *c = gchunks[i / GCHUNK];
    if (!c) break;
    uint64_t live = atomic_load_explicit(&c->live[(i % GCHUNK) / 64], memory_order_relaxed);
    if (!(live >> (i % 64) & 1)) continue;
    rt_g *g = c->g[i % GCHUNK];
    if (!g || g->system) continue;
    switch (atomic_load_explicit(&g->status, memory_order_relaxed)) {
    case G_RUNNING: out[0]++; break;
    case G_RUNNABLE: out[1]++; break;
    case G_WAITING: out[2]++; break;
    default: break;
    }
  }
}

// ---- stacks of every goroutine (runtime.Stack(buf, true)) ----

// gstackRec in lib/src/runtime/extern.go.
typedef struct {
  int64_t id;
  int32_t status;  // G_*
  int32_t n;       // return addresses in pc
  void *slot;      // the goroutine's rt_gslot (the Go runtime's *g), for pprof labels
  rt_gouintptr pc[64];
#if UINTPTR_MAX == UINT64_MAX
  void *gopc;  // the go statement's pc in its creator, or NULL
#else
  rt_gouintptr gopc;
#endif
  int64_t parent;  // the creating goroutine's id
} rt_gstack;
_Static_assert(sizeof(rt_gstack) == 552, "rt_gstack must have the layout of gstackRec (extern.go)");

// The return addresses from frame pointer fp up, while fp stays in g's
// stack; first is a return address known apart (0: none).
static int32_t gstack_walk(rt_g *g, uintptr_t first, uintptr_t fp, uintptr_t *pc, int32_t max) {
  int32_t n = 0;
  if (first) pc[n++] = first;
  while (n < max && fp >= g->stack_lo && fp + 16 <= g->stack_hi && !(fp & 7)) {
    uintptr_t up = ((uintptr_t *)fp)[0], ret = ((uintptr_t *)fp)[1];
    if (!ret) break;
    pc[n++] = ret;
    if (up <= fp) break;
    fp = up;
  }
  return n;
}

// The return addresses of a goroutine that is not running: from the frame
// rt_ctx_switch saved (arch_*.S), or the one rt_entersyscall saved.
static int32_t g_frames(rt_g *g, uint32_t st, uintptr_t *pc, int32_t max) {
#if !RT_OS_WASI
  if ((st == G_WAITING || st == G_RUNNABLE) && g->sp) {
    uintptr_t *f = g->sp;
#if RT_ARCH_ARM64
    return gstack_walk(g, f[11], f[10], pc, max);
#else
    return gstack_walk(g, f[6], f[5], pc, max);
#endif
  }
  if (st == G_SYSCALL && g->syscallsp) {
#if RT_ARCH_ARM64
    return gstack_walk(g, ((uintptr_t *)g->syscallregs)[11], ((uintptr_t *)g->syscallregs)[10], pc, max);
#else
    return gstack_walk(g, 0, ((uintptr_t *)g->syscallregs)[1], pc, max);
#endif
  }
#endif
  (void)g, (void)st, (void)pc, (void)max;
  return 0;
}

// For the SIGQUIT dump (fatal.c): each goroutine but self, read without
// locks and without stopping the world (a hung program may never stop).
// fn gets the goroutine, its status and its frames; a goroutine that
// starts running while it is read can give stale frames, which the walk's
// bounds keep inside its stack.
// The bytes in use on goroutine stacks (from the saved stack pointer to the
// top), for GODEBUG=gctrace: gc prints the stack bytes it scanned. A
// running goroutine counts from its last saved stack pointer.
uint64_t sched_stack_bytes(void) {
  uint64_t sum = 0;
  uint32_t total = __atomic_load_n(&nallg, __ATOMIC_ACQUIRE);
  for (uint32_t i = 0; i < total && gchunks; i++) {
    gchunk *c = gchunks[i / GCHUNK];
    if (!c) break;
    uint64_t live = atomic_load_explicit(&c->live[(i % GCHUNK) / 64], memory_order_relaxed);
    if (!(live >> (i % 64) & 1)) continue;
    rt_g *g = c->g[i % GCHUNK];
    if (!g || !g->sp || !g->stack_hi) continue;
    uintptr_t sp = (uintptr_t)g->sp;
    if (sp >= g->stack_lo && sp < g->stack_hi) sum += g->stack_hi - sp;
  }
  return sum;
}

void sched_each_g(rt_g *self, bool system, void (*fn)(rt_g *g, uint32_t st, const uintptr_t *pc, int32_t n)) {
  uint32_t total = __atomic_load_n(&nallg, __ATOMIC_ACQUIRE);
  uintptr_t pc[FATAL_DUMP_FRAMES];
  for (uint32_t i = 0; i < total && gchunks; i++) {
    gchunk *c = gchunks[i / GCHUNK];
    if (!c) break;
    uint64_t live = atomic_load_explicit(&c->live[(i % GCHUNK) / 64], memory_order_relaxed);
    if (!(live >> (i % 64) & 1)) continue;
    rt_g *g = c->g[i % GCHUNK];
    if (!g || g == self || (g->system && !system)) continue;
    uint32_t st = atomic_load(&g->status);
    if (st == G_IDLE || st == G_DEAD) continue;
    int32_t n = st == G_RUNNING ? 0 : g_frames(g, st, pc, FATAL_DUMP_FRAMES);
    fn(g, st, pc, n);
  }
}

// For the SIGQUIT dump: each M other than self that runs a goroutine (a
// system one only with system), read without locks.
void sched_each_running_m(rt_m *self, bool system, void (*fn)(rt_m *m, rt_g *g)) {
  for (rt_m *m = __atomic_load_n(&sched.allm, __ATOMIC_ACQUIRE); m; m = m->alllink) {
    rt_g *g = __atomic_load_n(&m->curg, __ATOMIC_ACQUIRE);
    if (m == self || !g || !m_thread(m) || (g->system && !system)) continue;
    if (atomic_load(&g->status) != G_RUNNING) continue;
    fn(m, g);
  }
}

// With the world stopped, the stacks of the program's goroutines other
// than the caller's, up to n into out; returns how many there are. A
// goroutine running on another M (stopped at a safepoint) is listed without
// frames.
RT_API intptr_t rt_gstacks(rt_gstack *out, intptr_t n) {
  rt_g *self = getm()->curg;
  TV2_STW_KIND(TV2_STR_STW_STACKS);
  stop_the_world();
  intptr_t k = 0;
  uint32_t total = __atomic_load_n(&nallg, __ATOMIC_ACQUIRE);
  for (uint32_t i = 0; i < total && gchunks; i++) {
    gchunk *c = gchunks[i / GCHUNK];
    if (!c) break;
    uint64_t live = atomic_load_explicit(&c->live[(i % GCHUNK) / 64], memory_order_relaxed);
    if (!(live >> (i % 64) & 1)) continue;
    rt_g *g = c->g[i % GCHUNK];
    if (!g || g->system || g == self) continue;
    uint32_t st = atomic_load(&g->status);
    if (st == G_IDLE || st == G_DEAD) continue;
    if (k < n) {
      rt_gstack *r = &out[k];
      r->id = g->id;
      r->status = (int32_t)(st | (st == G_WAITING ? (uint32_t)g->waitreason << 8 : 0));  // reason in bits 8-15
      // The slot can still hold the g of an ended goroutine that ran on
      // this rt_g (getgSlow replaces it on first use): its first word,
      // handle, names the rt_g it belongs to.
      r->slot = (g->slot && *(void **)g->slot == (void *)g) ? g->slot : NULL;
#if UINTPTR_MAX == UINT64_MAX
      r->n = g_frames(g, st, r->pc, 64);
      r->gopc = g->gopc;
#else
      uintptr_t pcs[64];
      r->n = g_frames(g, st, pcs, 64);
      for (int32_t j = 0; j < r->n; j++) r->pc[j] = pcs[j];
      r->gopc = (uintptr_t)g->gopc;
#endif
      r->parent = g->parent_id;
    }
    k++;
  }
  start_the_world();
  return k;
}

// The number of threads the runtime has had (runtime.ThreadCreateProfile,
// as gc counts its allm list): every M, including those whose thread ended.
RT_API int32_t rt_thread_count(void) {
  int32_t n = 0;
  for (rt_m *m = __atomic_load_n(&sched.allm, __ATOMIC_ACQUIRE); m; m = m->alllink) n++;
  return n;
}

// The reason the current goroutine is about to wait (WAIT_*).
RT_API void rt_set_waitreason(uint32_t r) {
  rt_m *m = getm();
  if (m && m->curg) m->curg->waitreason = (uint8_t)r;
}

RT_API int32_t rt_numcpu(void) {
  SNAP_TAINT("the CPU count");
  return os_ncpu();
}

static rt_p *pnew(int32_t id) {
  rt_p *p = fixalloc_alloc(&p_alloc);
  p->id = id;
  p->mcache = mcache_new();
  return p;
}

// ---- GOMAXPROCS default: the CPU count, lowered to the cgroup CPU limit
// (GODEBUG containermaxprocs) and kept up to date with it (updatemaxprocs),
// as in gc 1.25. A GOMAXPROCS variable or runtime.GOMAXPROCS(n) stops both
// until runtime.SetDefaultGOMAXPROCS. ----

RT_DATA static _Atomic bool procs_custom;
RT_DATA static bool procs_container, procs_update;
RT_ROOT static rt_g *procs_g;                  // sets a new default; sysmon readies it
static _Atomic uint32_t procs_parked;  // 1 while procs_g waits
RT_DATA static _Atomic bool procs_started;  // procs_g is created (once, by one caller)
static int64_t procs_checked;          // sysmon's last look at the limit

static int32_t procs_default(void) {
  int32_t n = os_ncpu();
  if (procs_container) {
    int32_t l = os_cgroup_cpu_limit();
    if (l > 0) {
      if (l < 2) l = 2;  // gc: a limit below 2 counts as 2
      if (l < n) n = l;
    }
  }
  return n > 256 ? 256 : n;
}

static int32_t procs_set(int32_t n, bool dflt);

static void procs_park_done(void *arg) { atomic_store(&procs_parked, 1); }

static void procs_proc(void *arg) {
  for (;;) {
    rt_park(procs_park_done, NULL);
    if (!atomic_load(&procs_custom)) procs_set(procs_default(), true);
  }
}

// From sysmon: once a second, a changed default wakes procs_g.
static void procs_poll(int64_t now) {
  rt_g *g = __atomic_load_n(&procs_g, __ATOMIC_ACQUIRE);
  if (!procs_update || !g || atomic_load(&procs_custom) || now - procs_checked < 1000000000) return;
  procs_checked = now;
  if (procs_default() == atomic_load(&sched.nprocs)) return;
  uint32_t one = 1;
  if (atomic_compare_exchange_strong(&procs_parked, &one, 0)) rt_ready(g);
}

// Creates procs_g once. SetDefaultGOMAXPROCS can run on several threads at
// once: only the caller that claims procs_started creates it, so there is
// one procs goroutine and one owner of procs_parked.
static void procs_start(void) {
  bool no = false;
  if (!procs_update || atomic_load(&procs_started) || !atomic_compare_exchange_strong(&procs_started, &no, true))
    return;
  __atomic_store_n(&procs_g, new_system_g(procs_proc, NULL), __ATOMIC_RELEASE);
}

// From the runtime package's init, with the GODEBUG settings (the program's
// default GODEBUG comes from its go.mod, which only Go code reads).
// Whether the cgroup CPU limit gives another default GOMAXPROCS than the
// CPU count: with containermaxprocs=0, the program then runs with a
// non-default behavior, which gc counts in runtime/metrics.
RT_API int32_t rt_cgroup_procs_differ(void) {
  int32_t n = os_ncpu(), l = os_cgroup_cpu_limit();
  if (l <= 0) return 0;
  if (l < 2) l = 2;
  return l < n;
}

RT_API void rt_maxprocs_config(int32_t container, int32_t update) {
  procs_container = container != 0;
  procs_update = update != 0;
  // The first cgroup lookup writes static state: do it here, at startup on
  // one thread, also when GOMAXPROCS is set. Later SetDefaultGOMAXPROCS
  // calls, which can run at once, then only read it.
  if (procs_container) (void)os_cgroup_cpu_limit();
  if (atomic_load(&procs_custom)) return;
  procs_set(procs_default(), true);
  procs_start();
}

RT_API void rt_set_default_gomaxprocs(void) {
  atomic_store(&procs_custom, false);
  procs_set(procs_default(), true);
  procs_start();
}

RT_API int32_t rt_gomaxprocs(int32_t n) {
  if (n >= 1) atomic_store(&procs_custom, true);
  return procs_set(n, false);
}

// dflt: a new default, dropped if a GOMAXPROCS call came first.
static int32_t procs_set(int32_t n, bool dflt) {
  int32_t old = atomic_load(&sched.nprocs);
#if RT_OS_WASI
  return old;  // one thread, one P
#endif
  if (n < 1 || n == old) return old;
  if (n > 256) n = 256;
  TV2_STW_KIND(TV2_STR_STW_GOMAXPROCS);
  stop_the_world();
  if (dflt && atomic_load(&procs_custom)) {
    start_the_world();
    return old;
  }
  spin_lock(&sched.lock);
  int32_t na = atomic_load(&sched.nallp);
  for (int32_t i = na; i < n; i++) {
    rt_p *p = pnew(i);
    atomic_store(&p->status, P_GCSTOP);
    sched.allp[i] = p;
#if RT_TRACE
    if (tv2_active()) tv2_ev(getm(), TV2_EV_PROC_STATUS, 2, (uint64_t)i, TV2_P_IDLE, 0, 0);
#endif
  }
  if (n > na) atomic_store(&sched.nallp, n);
  for (int32_t i = 0; i < na && i < n; i++) {
    rt_p *p = sched.allp[i];
    if (atomic_load(&p->status) == P_DEAD) atomic_store(&p->status, P_GCSTOP);
  }
  atomic_store(&sched.nprocs, n);
  // The caller goes on running on a live P, as gc's procresize moves it to
  // allp[0]. A caller left on a retired P gave it up and waited for a live
  // one, and goroutines in loops without calls (no preemption by default)
  // held every live P for good: the caller never ran again. Its P trades
  // id and slot with a live one, the one no M holds or else allp[0]; the
  // M stopped on that one now holds a retired P. All per-P state is in the
  // P, and the trace sequence goes with the id.
  rt_m *me = getm();
  rt_p *mine = me ? me->p : NULL;
  if (mine && mine->id >= n) {
    rt_p *q = sched.allp[0];
    for (int32_t i = 0; i < n; i++) {
      if (!__atomic_load_n(&sched.allp[i]->m, __ATOMIC_RELAXED)) {
        q = sched.allp[i];
        break;
      }
    }
#if RT_TRACE
    // The trace names a P by its id: the caller stops on its old id and
    // starts again on the new one, as gc's procresize does when it moves
    // the caller to allp[0]. Without the pair the trace left the caller's M
    // on the old id, and its next event with a P sequence number
    // (GoSyscallBegin) carried the sequence of the other id.
    bool tv2_move = tv2_active() && me->curg;
    if (tv2_move) {
      tv2_ev(me, TV2_EV_GO_STOP, 2, TV2_STR_GOSCHED, tv2_stack_here(me->curg, __builtin_frame_address(0)), 0, 0);
      tv2_ev(me, TV2_EV_PROC_STOP, 0, 0, 0, 0, 0);
    }
#endif
    int32_t a = mine->id, b = q->id;
    sched.allp[a] = q;
    sched.allp[b] = mine;
    q->id = a;
    mine->id = b;
#if RT_TRACE
    uint64_t seq = q->tv2_seq;
    q->tv2_seq = mine->tv2_seq;
    mine->tv2_seq = seq;
    if (tv2_move) {
      tv2_ev(me, TV2_EV_PROC_START, 2, (uint64_t)mine->id, ++mine->tv2_seq, 0, 0);
      tv2_ev(me, TV2_EV_GO_START, 2, (uint64_t)me->curg->id, ++me->curg->tv2_seq, 0, 0);
    }
#endif
  }
  spin_unlock(&sched.lock);
  // Other Ms may now hold a retired P; each gives it up at its next
  // scheduling point.
  start_the_world();
  if (n > 1) sysmon_start();
  // The caller returns on a live P, as gc's procresize moves it to P0, so
  // the P id it pins next is below the new GOMAXPROCS.
  rt_m *m = getm();
  if (m && m->curg && m->locks == 0 && m->p && m->p->id >= n) rt_gosched();
  return old;
}

// ---- system calls ----

RT_API void rt_entersyscall(void) {
  rt_m *m = getm();
  if (!m || !m->curg || !m->p) return;
  rt_g *g = m->curg;
  // Nested: only the outermost pair changes state. Entering again would
  // store P_SYSCALL over a P_GCSTOP that a stop the world set meanwhile,
  // and the stop would count the P a second time (stopwait -1).
  if (atomic_load_explicit(&g->status, memory_order_relaxed) == G_SYSCALL) {
    g->sysnest++;
    return;
  }
  g->syscallsp = rt_spill_regs(g->syscallregs);
#if RT_TRACE
  // From here to the P_SYSCALL store no stop may land: the event and the
  // state change go together (tracev2.c).
  m->locks++;
  if (tv2_active()) {
    rt_p *tp = m->p;
    tp->tv2_sysm = tv2_mid(m);
    tv2_ev(m, TV2_EV_GO_SYSCALL_BEGIN, 2, ++tp->tv2_seq, tv2_stack_here(g, __builtin_frame_address(0)), 0, 0);
  }
  g->tv2_sm = m;
#endif
  // Release stores, not seq_cst (each a locked instruction on x86): the
  // collector reads syscallsp after it sees G_SYSCALL, and whoever takes
  // the P (acquire CAS on P_SYSCALL) sees this goroutine's state. Only the
  // owning M changes syscalltick while the P runs, so a plain increment.
  atomic_store_explicit(&g->status, G_SYSCALL, memory_order_release);
  rt_p *p = m->p;
  atomic_store_explicit(&p->syscalltick, atomic_load_explicit(&p->syscalltick, memory_order_relaxed) + 1,
                        memory_order_relaxed);
  // A P in a syscall belongs to no M (as in gc): sysmon or stop the world
  // may take it, another M may run it and enter a syscall itself, and
  // whoever leaves its syscall first and wins the CAS in rt_exitsyscall
  // owns it. With p->m left set, an M returning to a P that another M had
  // since taken into its own syscall won the CAS while p->m still named the
  // other M: two Ms ran on one P, and stop the world signalled the wrong M
  // and waited forever (seen as a hang with one M blocked on gc_mu).
  __atomic_store_n(&p->m, NULL, __ATOMIC_RELAXED);
  // The gcwaiting load may pass this store on x86. A stop the world that
  // starts meanwhile still sees P_RUNNING at first, finds P_SYSCALL on its
  // next round (every 50 us) and takes the P then; nothing waits on us.
  atomic_store_explicit(&p->status, P_SYSCALL, memory_order_release);
  sysmon_resume();  // a sleeping sysmon hands this P off if the call blocks
  if (atomic_load_explicit(&sched.gcwaiting, memory_order_relaxed)) {
    spin_lock(&sched.lock);
    uint32_t s = P_SYSCALL;
    if (atomic_load(&sched.gcwaiting) &&
        atomic_compare_exchange_strong(&p->status, &s, P_GCSTOP)) {
      p->m = NULL;
#if RT_TRACE
      // Before the count, which lets the stopper switch generations.
      if (tv2_active()) tv2_ev(m, TV2_EV_PROC_STEAL, 3, (uint64_t)p->id, ++p->tv2_seq, tv2_mid(m), 0);
#endif
      stop_count(p, 6);
    }
    spin_unlock(&sched.lock);
  }
#if RT_TRACE
  m->locks--;
#endif
}

RT_API void rt_exitsyscall(void) {
  rt_m *m = getm();
  if (!m || !m->curg) return;
  rt_g *g = m->curg;
  if (atomic_load_explicit(&g->status, memory_order_relaxed) != G_SYSCALL) return;
  if (g->sysnest) {
    g->sysnest--;
    return;
  }
  rt_p *p = m->p;
  uint32_t s = P_SYSCALL;
#if RT_TRACE
  m->locks++;  // no stop between the P coming back and its event
#endif
  if (p && atomic_compare_exchange_strong_explicit(&p->status, &s, P_RUNNING, memory_order_acquire,
                                                    memory_order_relaxed)) {
    __atomic_store_n(&p->m, m, __ATOMIC_RELAXED);  // ours again (m->p, m->mcache still point at it)
#if RT_TRACE
    if (tv2_active()) {
      uint64_t self = tv2_mid(m);
      if (p->tv2_sysm != self) {
        // The P left this M in the syscall (sysmon took it) and another M
        // took it into its own syscall; this M won it back first. In the
        // trace it steals the P from that M, starts it, and its goroutine
        // leaves the syscall without its old P.
        tv2_ev(m, TV2_EV_PROC_STEAL, 3, (uint64_t)p->id, ++p->tv2_seq, p->tv2_sysm, 0);
        tv2_ev(m, TV2_EV_PROC_START, 2, (uint64_t)p->id, ++p->tv2_seq, 0, 0);
        tv2_ev(m, TV2_EV_GO_SYSCALL_END_BLOCKED, 0, 0, 0, 0, 0);
        tv2_ev(m, TV2_EV_GO_START, 2, (uint64_t)g->id, ++g->tv2_seq, 0, 0);
        p->tv2_sysm = self;
      } else {
        tv2_ev(m, TV2_EV_GO_SYSCALL_END, 0, 0, 0, 0, 0);
      }
    }
#endif
    atomic_store_explicit(&g->status, G_RUNNING, memory_order_release);
#if RT_TRACE
    m->locks--;
#endif
    return;
  }
  // The P was retaken. Try an idle one, else queue this goroutine. Without
  // a P this M runs beside a generation switch: tv2_plock covers the state
  // changes and their events.
  m->p = NULL;
  m->mcache = NULL;
#if RT_TRACE
  spin_lock(&tv2_plock);
#endif
  spin_lock(&sched.lock);
  p = atomic_load(&sched.gcwaiting) ? NULL : pidleget();
  spin_unlock(&sched.lock);
  if (p) {
    acquirep(m, p);
#if RT_TRACE
    if (tv2_active()) {
      tv2_ev(m, TV2_EV_GO_SYSCALL_END_BLOCKED, 0, 0, 0, 0, 0);
      tv2_ev(m, TV2_EV_GO_START, 2, (uint64_t)g->id, ++g->tv2_seq, 0, 0);
    }
#endif
    atomic_store(&g->status, G_RUNNING);
#if RT_TRACE
    spin_unlock(&tv2_plock);
    m->locks--;
#endif
    return;
  }
#if RT_TRACE
  spin_unlock(&tv2_plock);
  m->locks--;
#endif
  mcall(REQ_EXITSYSCALL);
}

// ---- cgo callbacks (C calling exported Go functions) ----
//
// While a goroutine runs a Go function called from C it is locked to its M
// (g->lockedm, m->lockedg): the C frames below it and the C thread state
// (errno, thread locals, locks C holds) belong to this thread, so the
// goroutine resumes only here and the M runs nothing else. When it blocks,
// the M hands its P off and sleeps; whichever M later picks the goroutine
// from a run queue hands its P to the locked M instead (startlockedm), as
// in gc.

// Goroutine 1 is locked to m0 during package initialization
// (sched_start_main, rt_main_init_done), apart from the counts of
// runtime.LockOSThread and cgo callbacks.
// WASI has one thread and takes no such lock.
#if RT_OS_WASI
#define main_init_locked(g) false
#else
static bool main_init_lock;
static inline bool main_init_locked(rt_g *g) { return main_init_lock && g == rt_main_g; }
#endif

// m found g, which is locked to another M: give that M this P and g.
static void startlockedm(rt_m *m, rt_g *g) {
  rt_m *lm = g->lockedm;
  rt_p *p = releasep(m);
  incidlelocked(-1);
  lm->nextp = p;
  notewakeup(&lm->park);
}

// The next run of m->lockedg: at once if it is runnable on the P m holds,
// else after another M hands over its P with the goroutine.
static rt_g *lockedm_wait(rt_m *m) {
  rt_g *g = m->lockedg;
  if (m->locked_ready) {
    m->locked_ready = false;
    return g;
  }
  if (m->p) {
    if (m->handoff_g) {  // rt_handoff target: this M cannot run it
      runqput(m->p, m->handoff_g, true);
      m->handoff_g = NULL;
    }
    handoffp(releasep(m));
  }
  incidlelocked(1);
  // Exactly one wakeup per handoff, after nextp is set (only startlockedm
  // wakes a locked M: it is never on the idle list).
  notesleep(&m->park);
  noteclear(&m->park);
  rt_p *p = m->nextp;
  if (!p) rt_throw("lockedm_wait: woken without a P");
  m->nextp = NULL;
  acquirep(m, p);
  return g;
}

static void lock_to_m(rt_m *m, rt_g *g) {
  if (m->lockedn++ == 0 && m->lockedg != g) {  // not already locked by runtime.LockOSThread
    noteclear(&m->park);
    m->lockedg = g;
    g->lockedm = m;
  }
}

static void unlock_from_m(rt_m *m, rt_g *g) {
  if (--m->lockedn == 0 && g->lock_ext == 0 && !main_init_locked(g)) {
    m->lockedg = NULL;
    g->lockedm = NULL;
  }
}

// ---- runtime.LockOSThread and UnlockOSThread, as in gc: the calls nest,
// and while any is not undone the goroutine runs only on this thread and
// the thread runs nothing else (the same lock as a cgo callback, counted
// apart: lockedn also indexes the callback frames). A goroutine that exits
// locked takes its thread with it (locked_exit). ----

RT_API void rt_lock_os_thread(void) {
  rt_m *m = getm();
  rt_g *g = m ? m->curg : NULL;
  if (!g) return;
  m->locks++;
  if (g->lock_ext == UINT32_MAX) rt_throw("LockOSThread nesting overflow");
  // WASI has one thread: every goroutine already runs on it, and a locked
  // M could not hand its P to another thread while the goroutine blocks
  // (locked_exit_wanted is false there).
  if (g->lock_ext++ == 0 && m->lockedg != g && locked_exit_wanted(true)) {
    noteclear(&m->park);
    m->lockedg = g;
    g->lockedm = m;
  }
  m->locks--;
}

RT_API void rt_unlock_os_thread(void) {
  rt_m *m = getm();
  rt_g *g = m ? m->curg : NULL;
  if (!g || g->lock_ext == 0) return;
  m->locks++;
  if (--g->lock_ext == 0 && m->lockedn == 0 && m->lockedg == g && !main_init_locked(g)) {
    m->lockedg = NULL;
    g->lockedm = NULL;
  }
  m->locks--;
}

#if !RT_OS_WASI
// Called by marmot_main after the main package's init: goroutine 1 leaves
// the main thread unless a LockOSThread of an init function is in force.
RT_API void rt_main_init_done(void) {
  rt_m *m = getm();
  rt_g *g = m ? m->curg : NULL;
  if (!g || !main_init_locked(g)) return;
  m->locks++;
  main_init_lock = false;
  if (g->lock_ext == 0 && m->lockedn == 0 && m->lockedg == g) {
    m->lockedg = NULL;
    g->lockedm = NULL;
  }
  m->locks--;
}
#endif

// A goroutine exited with LockOSThread in force, so the thread may hold
// state the program changed (setns, a signal mask, thread locals): end it,
// as gc does. The main thread (m0) is parked for good instead, as in gc.
// GODEBUG has no switch for this in gc; WASI has one thread and keeps it.
static inline bool locked_exit_wanted(bool locked) {
#if defined(RT_OS_WASI) && RT_OS_WASI
  return false;
#else
  return locked;
#endif
}

NORETURN static void locked_exit(rt_m *m) {
  if (m != &m0) __atomic_store_n(&m->thread, 0, __ATOMIC_RELEASE);  // no more signals to it (preempt, SIGQUIT)
  rt_p *p = m->p ? releasep(m) : NULL;
  if (p) handoffp(p);
  spin_lock(&sched.lock);
  sched.mcount--;
  spin_unlock(&sched.lock);
  if (m == &m0) {
    for (;;) {
      notesleep(&m->park);
      noteclear(&m->park);
    }
  }
#if RT_OS_LINUX
  prof_thread_exit(m);
#endif
  m->exited = true;
  os_thread_exit();
}

static void thread_stack(uintptr_t *lo, uintptr_t *hi) {
#if RT_OS_WASI
  rt_throw("cgo callback on wasm");
#elif RT_OS_DARWIN
  pthread_t t = pthread_self();
  *hi = (uintptr_t)pthread_get_stackaddr_np(t);
  *lo = *hi - pthread_get_stacksize_np(t);
#else
  pthread_attr_t a;
  void *addr = NULL;
  size_t size = 0;
  if (pthread_getattr_np(pthread_self(), &a) != 0) rt_throw("cgo callback: no thread stack bounds");
  pthread_attr_getstack(&a, &addr, &size);
  pthread_attr_destroy(&a);
  *lo = (uintptr_t)addr;
  *hi = *lo + size;
#endif
}

// First switch to a foreign M's scheduler stack: finish the request of the
// goroutine (as execute would on return), then schedule (only that
// goroutine, as it is locked).
static void foreign_g0(void *arg) {
  rt_m *m = arg;
  rt_g *g = m->curg;
  m->locks--;  // as after execute's switch
  m->curg = NULL;
  g->m = NULL;
  sched_req(m, g);
  schedule_loop(m);
}

#define G0_STACK ((uintptr_t)256 << 10)

// A C thread unknown to the runtime calls Go: attach an M (kept for the
// thread's later callbacks) and a goroutine that runs on the thread stack,
// then take a P like a goroutine leaving a system call.
static void cgo_needm(rt_m *m) {
  if (!rt_main_g) rt_throw("cgo callback before the Go runtime started");
  if (!m) {
    spin_lock(&sched.lock);
    m = fixalloc_alloc(&m_alloc);
    m->id = sched.mcount + 1000000;  // apart from runtime Ms
    m->alllink = sched.allm;
    sched.allm = m;
    spin_unlock(&sched.lock);
    m->foreign = true;
    m->fastrand = rt_fastrand() | 1;
    setm(m);
    __atomic_store_n(&m->thread, (void *)THREAD_SELF(), __ATOMIC_RELEASE);
    signal_init_thread(m);
    void *st = os_map(G0_STACK);
    if (!st) rt_throw("cgo callback: cannot allocate a scheduler stack");
    os_nohuge(st, G0_STACK);
    m->g0stack = (uintptr_t)st + G0_STACK;
    m->sched_lo = (uintptr_t)st;
    __atomic_store_n(&m->sched_hi, m->g0stack, __ATOMIC_RELEASE);  // last: sigprof may run now
    m->foreign_g = galloc(0);
#ifdef RT_TSAN
    m->g0.tsan_fiber = __tsan_create_fiber(0);
    m->foreign_g->tsan_fiber = __tsan_get_current_fiber();
#endif
  }
  rt_g *g = m->foreign_g;
  uintptr_t lo, hi;
  thread_stack(&lo, &hi);
  g->stack_lo = g->map_base = lo;
  __atomic_store_n(&g->stack_hi, hi, __ATOMIC_RELEASE);  // last, as sched_hi
  g->system = true;
  g->id = atomic_fetch_add(&sched.goidgen, 1) + 1;
  g->sp = NULL;
  spin_lock(&sched.lock);
  sched.mcount++;
  spin_unlock(&sched.lock);
  m->g0.sp = rt_ctx_init((void *)m->g0stack, foreign_g0, m);
  m->curg = g;
  g->m = m;
  lock_to_m(m, g);
  m->p = NULL;
  g->syscallsp = rt_spill_regs(g->syscallregs);
#if RT_TRACE
  g->tv2_sm = m;
  spin_lock(&tv2_plock);  // a new goroutine in a syscall, beside a generation switch
  if (tv2_active()) {
    g->tv2_seq = 0;
    tv2_ev(m, TV2_EV_GO_CREATE_SYSCALL, 1, (uint64_t)g->id, 0, 0, 0);
  }
#endif
  atomic_store(&g->status, G_SYSCALL);
  glive_set(g, true);
#if RT_TRACE
  spin_unlock(&tv2_plock);
#endif
  rt_exitsyscall();
}

// The foreign thread's callback returned: give up the P and the goroutine.
static void cgo_dropm(rt_m *m) {
  rt_g *g = m->curg;
  m->locks++;
  // With the P still held the world cannot be stopped, so no collection
  // sees the goroutine half gone.
#if RT_TRACE
  if (tv2_active()) tv2_ev(m, TV2_EV_GO_DESTROY, 0, 0, 0, 0, 0);
#endif
  atomic_store(&g->status, G_DEAD);
  glive_set(g, false);
  g->lock_ext = 0;  // a LockOSThread in the callback ends with it
  unlock_from_m(m, g);
  m->curg = NULL;
  g->m = NULL;
  handoffp(releasep(m));
  spin_lock(&sched.lock);
  sched.mcount--;
  spin_unlock(&sched.lock);
  m->locks--;
}

// The generated C wrapper of an exported Go function brackets the call:
// tok = rt_cgo_callback_enter(); f(args); rt_cgo_callback_exit(tok).
// tok 0: a foreign thread (attached here, detached at exit); 1: a goroutine
// in a quick C call; 2: a goroutine in a bracketed C call (in a system
// call: it takes a P back, and gives it up again at exit), with the syscall
// nesting depth in bits 8 and up.
// Room for one more nested callback's frame address (m->cb_sp): 16 in the
// M, then doubled in mapped memory (callbacks nest as deep as the C and Go
// code recurse through each other).
static void cb_grow(rt_m *m) {
  int32_t cap = m->cb_cap ? m->cb_cap * 2 : 16;
  uintptr_t *n = cap <= 16 ? m->cb_inline : os_map(rt_mulsize(cap, sizeof(uintptr_t)));
  if (!n) rt_throw("cgo callback: out of memory");
  if (m->cb_sp && m->cb_sp != n) __builtin_memcpy(n, m->cb_sp, (size_t)m->cb_cap * sizeof(uintptr_t));
  if (m->cb_sp && m->cb_sp != m->cb_inline) os_unmap(m->cb_sp, (uintptr_t)m->cb_cap * sizeof(uintptr_t));
  m->cb_sp = n;
  m->cb_cap = cap;
}

RT_API int32_t rt_cgo_callback_enter(void) {
  rt_m *m = getm();
  if (!m || (m->foreign && !m->curg)) {
    cgo_needm(m);
    return 0;
  }
  rt_g *g = m->curg;
  if (m->incgo <= 0 || !g) rt_throw("cgo callback on a thread that is not in a C call");
  m->incgo--;
  lock_to_m(m, g);
  if (m->lockedn > m->cb_cap) cb_grow(m);
  m->cb_sp[m->lockedn - 1] = (uintptr_t)__builtin_frame_address(0);
  if (atomic_load(&g->status) != G_SYSCALL) return 1;
  int32_t nest = g->sysnest;  // left whole; entered again at exit
  g->sysnest = 0;
  rt_exitsyscall();
  return 2 | nest << 8;
}

RT_API void rt_cgo_callback_exit(int32_t tok) {
  rt_m *m = getm();
  if (tok == 0) {
    cgo_dropm(m);
    return;
  }
  rt_g *g = m->curg;
  if ((tok & 0xff) == 2) {
    rt_entersyscall();
    g->sysnest = (uint8_t)(tok >> 8);
  }
  unlock_from_m(m, g);
  m->incgo++;
}

// A recovered panic resumes Go code at target (a frame address of the
// goroutine's stack) with rt_longjmp, over any C frames between: the
// callbacks whose brackets lie below target never reach
// rt_cgo_callback_exit, nor do the C calls that led to them reach their
// exits. Undo the callbacks as gc's unwindm does: the goroutine stays locked
// to the M only for the callbacks still above. The rest needs nothing: each
// callback's entry took back the P and the incgo count its C call had given
// up, which is the state of the Go code that runs on. Without this the
// goroutine stayed locked, and its exit threw "goroutine exited during a
// cgo callback" (go-sqlite3).
RT_API void rt_cgo_unwind_to(void *target) {
  rt_m *m = getm();
  if (!m || !m->curg || m->lockedg != m->curg) return;
  while (m->lockedn > 0 && m->cb_sp[m->lockedn - 1] < (uintptr_t)target) unlock_from_m(m, m->curg);
}

// ---- sysmon ----

static int retake(int64_t now) {
  int n = 0;
  int32_t na = atomic_load(&sched.nallp);
  for (int32_t i = 0; i < na; i++) {
    rt_p *p = sched.allp[i];
    if (atomic_load(&p->status) != P_SYSCALL) continue;
    uint32_t t = atomic_load(&p->syscalltick);
    if (p->sysmon_tick != t) {
      p->sysmon_tick = t;
      p->sysmon_when = now;
      continue;
    }
    if (runqempty(p) && atomic_load(&sched.nmspinning) + atomic_load(&sched.npidle) > 0 &&
        now - p->sysmon_when < 10000000)
      continue;
    if (now - p->sysmon_when < 20000) continue;
    uint32_t s = P_SYSCALL;
#if RT_TRACE
    spin_lock(&tv2_plock);  // sysmon has no P: see tracev2.c
#endif
    if (atomic_compare_exchange_strong(&p->status, &s, P_IDLE)) {
      p->m = NULL;
      atomic_fetch_add(&p->syscalltick, 1);
#if RT_TRACE
      if (tv2_active()) tv2_ev(getm(), TV2_EV_PROC_STEAL, 3, (uint64_t)p->id, ++p->tv2_seq, p->tv2_sysm, 0);
      spin_unlock(&tv2_plock);
#endif
      n++;
      handoffp(p);
    }
#if RT_TRACE
    else {
      spin_unlock(&tv2_plock);
    }
#endif
  }
  return n;
}

// runtime.entersyscallblock: a system call bracket whose P is handed off here,
// as retake does for a call that turned out to block. rt_exitsyscall then
// finds the P gone, as after a retake. In a nested bracket the outer call
// keeps its P.
RT_API void rt_entersyscallblock(void) {
  rt_m *m = getm();
  rt_entersyscall();
  rt_p *p = m ? m->p : NULL;
  if (!p || !m->curg || m->curg->sysnest) return;
  uint32_t s = P_SYSCALL;
#if RT_TRACE
  spin_lock(&tv2_plock);
#endif
  bool got = atomic_compare_exchange_strong(&p->status, &s, P_IDLE);
  if (got) {
    p->m = NULL;
    atomic_fetch_add(&p->syscalltick, 1);
#if RT_TRACE
    if (tv2_active()) tv2_ev(m, TV2_EV_PROC_STEAL, 3, (uint64_t)p->id, ++p->tv2_seq, p->tv2_sysm, 0);
#endif
  }
#if RT_TRACE
  spin_unlock(&tv2_plock);
#endif
  if (got) handoffp(p);
}

static rt_m sysmon_m;

// Signal handlers bump this to wake sysmon early.
RT_DATA _Atomic uint32_t sysmon_wake;

void sysmon_kick(void) {
  atomic_fetch_add(&sysmon_wake, 1);
  os_futex_wake(&sysmon_wake, false);
}

// Set while sysmon sleeps with nothing to watch; the first system call
// wakes it (rt_entersyscall): handing off a P stuck in a call is its job.
// Running goroutines check timers and the poller when they schedule.
static _Atomic uint32_t sysmon_sleeping;

static void sysmon_resume(void) {
  if (UNLIKELY(atomic_load(&sysmon_sleeping))) {
    atomic_store(&sysmon_sleeping, 0);
    sysmon_kick();
  }
}

// Nothing for sysmon to do: every P idle (none running, none in a system
// call), and no network poller or timer that waits for it.
static bool sysmon_nothing(void) {
  if (atomic_load(&sched.npidle) < atomic_load(&sched.nprocs)) return false;
  if (atomic_load(&netpoll_waiters) > 0 && !atomic_load(&netpoll_blocked)) return false;
  return true;
}

// Tests replace it to watch the idle collection (runtime/core/test/idle_gc_*.c),
// on the sysmon thread. where 0: the top of the loop, before sysmon reads
// sysmon_wake (a test may kick sysmon there). 1: before a wait that ends in
// the idle collection, with the word w it waits on and the time at which
// the collection may start. 2: the idle collection starts now (at).
__attribute__((weak)) void sysmon_test_point(int where, uint32_t w, int64_t at) {
  (void)where, (void)w, (void)at;
}

static void sysmon(void *arg) {
  setm(&sysmon_m);
  uint32_t delay = 20;
  int idle = 0;
  int64_t idle_gc_at = 0;  // when the idle collection may start (0: no such sleep yet)
  uint32_t last_w = atomic_load(&sysmon_wake);  // the word at the previous look
  // Sleep as soon as there is nothing to watch, as gc's sysmon does, rather
  // than after 50 idle rounds. A goroutine that wakes and makes a system call
  // kicks sysmon; without this each kick costs 50 more polls (a futex wait
  // each) before sysmon sleeps again. On by default on Linux, where the key
  // latency of tuios did not change; MARMOT_SYSMON_EAGER=0 turns it off, =1
  // turns it on elsewhere.
  const char *ev = rt_getenv("MARMOT_SYSMON_EAGER");
#if RT_OS_LINUX
  bool eager = !(ev && ev[0] == '0' && ev[1] == 0);
#else
  bool eager = ev && ev[0] == '1' && ev[1] == 0;
#endif
  for (;;) {
    sysmon_test_point(0, 0, 0);
    uint32_t w = atomic_load(&sysmon_wake);
    // Every kick adds one to the word. A change since the previous look
    // means a kick (a P ran): the idle second starts again. This also
    // covers a kick after the check below and before this look.
    if (w != last_w) idle_gc_at = 0;
    last_w = w;
    int64_t ns = (int64_t)delay * 1000;
    // Idle for a while and nothing to watch: sleep until a system call
    // starts or a signal arrives. sysmon_sleeping is
    // set before the check, and acquirep reads it after it took its P.
    bool idle_gc = false;  // sleeping to start the idle collection
    if ((idle > 50 || eager) && sysmon_nothing()) {
      atomic_store(&sysmon_sleeping, 1);
      if (sysmon_nothing()) {
        // No timer deadline: with every P idle, an idle M always waits for
        // the next timer (the timer M, or the poller's timeout).
        ns = -1;
        // Allocated since the last collection: collect once after a second
        // of idleness, and return the memory. A heap near its goal collects
        // after 2 ms (gc_idle_delay).
        // The time counts from the first such sleep: a wait that a
        // signal handler ends (EINTR, the word unchanged) neither ends it
        // early nor starts it again.
        if (gc_idle_wanted() && (ns < 0 || ns > 1000000000)) {
          int64_t now = os_nanotime();
          if (!idle_gc_at) idle_gc_at = now + gc_idle_delay();
          ns = idle_gc_at > now ? idle_gc_at - now : 0;
          idle_gc = true;
        }
      } else {
        atomic_store(&sysmon_sleeping, 0);
      }
    }
    if (!idle_gc) idle_gc_at = 0;
    if (idle_gc) sysmon_test_point(1, w, idle_gc_at);
    os_futex_wait(&sysmon_wake, w, ns);
    if (trace_on() && (ns < 0 || ns >= 1000000))
      trace_wake_record(&(trace_why){.cause = WAKE_SCHED, .aux = (uint64_t)(atomic_load(&sysmon_wake) != w)});
    if (idle_gc && atomic_load(&sysmon_wake) == w && sysmon_nothing() && os_nanotime() >= idle_gc_at) {
      idle_gc_at = 0;
      atomic_store(&sysmon_sleeping, 0);
      sysmon_test_point(2, w, os_nanotime());
      gc_idle_start();
      continue;
    }
    atomic_store(&sysmon_sleeping, 0);
    if (atomic_load(&sysmon_wake) != w) idle = 0;  // kicked: a P runs again, or a signal
    if (signal_deliver()) idle = 0;
    signal_check_stuck();
    if (idle > 50) {
      delay *= 2;
      if (delay > 10000) delay = 10000;
    } else {
      delay = 20;
    }
    if (atomic_load(&sched.gcwaiting)) continue;
    int64_t now = os_nanotime();
    int got = retake(now);
    preempt_sysmon(now);
    procs_poll(now);
    if (atomic_load(&netpoll_waiters) > 0 && !atomic_load(&netpoll_blocked) &&
        now - atomic_load(&netpoll_last) > 10000000 && netpoll_h(0) > 0)
      got++;
    // Timers overdue while no M is waiting for them.
    int64_t next = atomic_load(&timer_next_when);
    if (next != INT64_MAX && next <= now && sched.timer_m == NULL) {
      wakep();
      got++;
    }
    idle = got ? 0 : idle + 1;
  }
}

void sysmon_start(void) {
#if RT_OS_WASI
  return;  // one thread: the scheduler checks timers itself
#endif
  if (__atomic_load_n(&sysmon_started, __ATOMIC_ACQUIRE)) return;
  spin_lock(&sysmon_lock);
  if (!sysmon_started) {
    if (!os_thread_create(sysmon, NULL, 64 << 10)) rt_throw("cannot create sysmon thread");
    __atomic_store_n(&sysmon_started, true, __ATOMIC_RELEASE);
  }
  spin_unlock(&sysmon_lock);
}

// ---- execution trace generations (tracev2.c) ----

#if RT_TRACE

// The statuses that open a generation, with the world stopped: every P not
// dead (only the caller's runs; the others stopped with a ProcStop or a
// ProcSteal, or were idle) and every live goroutine. A running or
// syscalling goroutine's status goes in the batch of its M, which binds it.
static void tv2_statuses(rt_m *self) {
  const uint64_t nom = ~(uint64_t)0;
  int32_t na = atomic_load(&sched.nallp);
  for (int32_t i = 0; i < na; i++) {
    rt_p *p = sched.allp[i];
    p->tv2_seq = 0;
    // A dead P (GOMAXPROCS lowered) is idle in the trace: GOMAXPROCS may
    // bring it back in this generation, and its ProcStart needs a status.
    tv2_ev(self, TV2_EV_PROC_STATUS, 2, (uint64_t)p->id, p == self->p ? TV2_P_RUNNING : TV2_P_IDLE, 0, 0);
  }
  uint32_t total = __atomic_load_n(&nallg, __ATOMIC_ACQUIRE);
  for (uint32_t i = 0; i < total && gchunks; i++) {
    gchunk *c = gchunks[i / GCHUNK];
    if (!c) break;
    uint64_t live = atomic_load_explicit(&c->live[(i % GCHUNK) / 64], memory_order_relaxed);
    if (!(live >> (i % 64) & 1)) continue;
    rt_g *g = c->g[i % GCHUNK];
    if (!g) continue;
    g->tv2_seq = 0;
    uint64_t id = (uint64_t)g->id;
    switch (atomic_load(&g->status)) {
      case G_RUNNING:
        if (!g->m) rt_throw("tracev2: a running goroutine without an M");
        tv2_ev(g->m, TV2_EV_GO_STATUS, 3, id, tv2_mid(g->m), TV2_G_RUNNING, 0);
        break;
      case G_SYSCALL: {
        rt_m *sm = g->m ? g->m : g->tv2_sm;
        if (!sm) rt_throw("tracev2: a goroutine in a syscall without an M");
        tv2_ev(sm, TV2_EV_GO_STATUS, 3, id, tv2_mid(sm), TV2_G_SYSCALL, 0);
        break;
      }
      case G_RUNNABLE:
        tv2_ev(self, TV2_EV_GO_STATUS, 3, id, nom, TV2_G_RUNNABLE, 0);
        break;
      case G_WAITING:
        tv2_ev(self, TV2_EV_GO_STATUS_STACK, 4, id, nom, TV2_G_WAITING, tv2_stack_parked(g));
        break;
      default:
        break;
    }
  }
}

// Starts tracing (mode 0), ends a generation and starts the next (1), or
// ends the last one (2), with the world stopped. out gets the batches of
// the generation that ended, oldest first, its number and its clock
// snapshot. Returns -1 if tracing is already on (mode 0) or off (1, 2).
RT_API int32_t rt_tv2_switch(int32_t mode, rt_tv2_out *out) {
  out->bufs = NULL;
  out->gen = 0;
  rt_m *self = getm();
  TV2_STW_KIND(TV2_STW_SKIP);
  stop_the_world();
  spin_lock(&tv2_plock);
  int32_t r = 0;
  bool on = atomic_load(&tv2_on) != 0;
  if ((mode == 0) == on) {
    r = -1;
  } else {
    if (on) {
      // Ms not on allm write too: sysmon, and threads without an rt_m.
      for (rt_m *m = sched.allm; m; m = m->alllink) tv2_close_m(m);
      tv2_close_m(&sysmon_m);
      tv2_close_m(NULL);
      out->gen = atomic_load(&tv2_gen);
      out->clock = tv2_clock();
      out->bufs = tv2_take_full();
    }
    if (mode == 2) {
      atomic_store(&tv2_on, 0);
    } else {
      uint64_t gen = atomic_load(&tv2_gen) + 1;
      tv2_table_reset(gen);
      atomic_store(&tv2_gen, gen);
      tv2_clock_snapshot();
      atomic_store(&tv2_on, 1);
      tv2_statuses(self);
      tv2_gc_active(self);
      tv2_heap_stw(self);
    }
  }
  spin_unlock(&tv2_plock);
  start_the_world();
  return r;
}
#endif  // RT_TRACE

// ---- MARMOT_DEADLOCK_DEBUG ----

static const char *pstatus_name(uint32_t s) {
  static const char *names[] = {"idle", "running", "syscall", "gcstop", "dead"};
  return s < 5 ? names[s] : "?";
}

static const char *gstatus_name(uint32_t s) {
  switch (s) {
    case G_IDLE: return "idle";
    case G_RUNNABLE: return "runnable";
    case G_RUNNING: return "running";
    case G_SYSCALL: return "syscall";
    case G_WAITING: return "waiting";
    case G_DEAD: return "dead";
  }
  return "?";
}

static void kv(const char *k, int64_t v) {
  rt_print(" ");
  rt_print(k);
  rt_print("=");
  rt_printi(v);
}

// Racy snapshot from a thread outside the scheduler: no locks, so it works
// while the scheduler is stuck holding one.
void sched_dump(void) {
  rt_print("== marmot scheduler state\nsched:");
  kv("gcwaiting", atomic_load(&sched.gcwaiting));
  kv("stopwait", sched.stopwait);
  kv("stopnote", atomic_load(&sched.stopnote.key));
  kv("worldgen", atomic_load(&sched.worldgen));
  kv("worldsema", __atomic_load_n((uint32_t *)&worldsema.state, __ATOMIC_RELAXED));
  kv("gc_mu", gc_mu_state());
  kv("lock", atomic_load(&sched.lock.v));
  kv("runqsize", atomic_load(&sched.runqsize));
  kv("npidle", atomic_load(&sched.npidle));
  kv("nmspinning", atomic_load(&sched.nmspinning));
  kv("nmidle", sched.nmidle);
  kv("mcount", sched.mcount);
  kv("nprocs", atomic_load(&sched.nprocs));
  kv("ngoroutines", atomic_load(&sched.ngoroutines));
  kv("timer_m", sched.timer_m ? sched.timer_m->id : -1);
  kv("timer_next_ms", atomic_load(&timer_next_when) == INT64_MAX
                          ? -1
                          : (atomic_load(&timer_next_when) - os_nanotime()) / 1000000);
  kv("netpoll_waiters", atomic_load(&netpoll_waiters));
  kv("netpoll_blocked", atomic_load(&netpoll_blocked));
  if (preempt_on) {
    // Async preemption (preempt.c): signals sent, stops made, refusals by
    // reason (state, stack, no table, C code, runtime, asm, room, wrapper).
    kv("preempt_sent", atomic_load(&preempt_sent));
    kv("preempt_done", atomic_load(&preempt_done));
    rt_print(" preempt_refused=");
    for (int i = 0; i < 8; i++) {
      if (i) rt_print(",");
      rt_printu(atomic_load(&preempt_refused[i]));
    }
  }
  rt_print("\n");
  int32_t np = atomic_load(&sched.nallp);
  for (int32_t i = 0; i < np; i++) {
    rt_p *p = sched.allp[i];
    rt_print("P");
    rt_printi(i);
    rt_print(": ");
    rt_print(pstatus_name(atomic_load(&p->status)));
    rt_m *pm = p->m;
    kv("m", pm ? pm->id : -1);
    kv("runq", (int64_t)(atomic_load(&p->runqtail) - atomic_load(&p->runqhead)));
    rt_g *rn = atomic_load(&p->runnext);
    kv("runnext", rn ? rn->id : -1);
    kv("schedtick", atomic_load(&p->schedtick));
    kv("syscalltick", atomic_load(&p->syscalltick));
    rt_print("\n");
  }
  for (rt_m *m = sched.allm; m; m = m->alllink) {
    rt_print("M");
    rt_printi(m->id);
    rt_print(":");
    kv("p", m->p ? m->p->id : -1);
    kv("curg", m->curg ? m->curg->id : -1);
    kv("locks", m->locks);
    kv("rtlocks", m->rtlocks);
    kv("spinning", m->spinning);
    kv("idle", m->idle);
    kv("nextp", m->nextp ? m->nextp->id : -1);
    kv("req", m->req);
    kv("park", atomic_load(&m->park.key));
    kv("sigurg", atomic_load(&m->nsigurg));
    kv("sigstop", atomic_load(&m->nsigstop));
    kv("sigurg_why", atomic_load(&m->sigurg_why));
    rt_print("\n");
  }
  uint32_t n = __atomic_load_n(&nallg, __ATOMIC_ACQUIRE), shown = 0;
  for (uint32_t i = 0; i < n && shown < 200; i++) {
    rt_g *g = gchunks[i / GCHUNK]->g[i % GCHUNK];
    uint32_t st = atomic_load(&g->status);
    if ((st == G_DEAD || st == G_IDLE) && !g->stack_hi) continue;
    shown++;
    rt_print("G");
    rt_printi(g->id);
    rt_print(": ");
    rt_print(gstatus_name(st));
    rt_m *gm = g->m;
    kv("m", gm ? gm->id : -1);
    if (g->system) rt_print(" system");
    if (g == rt_main_g) rt_print(" main");
    rt_print(" stack=");
    rt_printx(g->stack_lo);
    rt_print("-");
    rt_printx(g->stack_hi);
    rt_print(" sp=");
    rt_printx((uintptr_t)g->sp);
    rt_print("\n");
  }
  rt_print("== end\n");
}

// Sum of scheduling events: unchanged while nothing is scheduled.
uint64_t sched_progress(void) {
  uint64_t t = atomic_load(&sched.worldgen);
  int32_t np = atomic_load(&sched.nallp);
  for (int32_t i = 0; i < np; i++)
    t += atomic_load(&sched.allp[i]->schedtick) + atomic_load(&sched.allp[i]->syscalltick);
  return t;
}

// ---- GC support ----

// Scan the stack [lo, hi) whose frame chain starts at fp (the frame of the
// function suspended at return address pc, 0 when not known): a frame
// suspended at a call with a stack map has only its map's words scanned;
// the rest of the stack (runtime C frames, frames without a map, words a
// map does not cover) is scanned conservatively. The chain is followed only
// while it climbs within [lo, hi).
// MARMOT_STACKMAPS_CHECK=1: every word a stack map or the save-area rule
// leaves out of the scan, when it points into a heap object, is recorded;
// after the mark the collector reports those whose object nobody else kept
// (gc.c, stackmap_check) and keeps them alive.
RT_DATA bool sm_check;
// MARMOT_STACKMAPS_CHECK=poison: each word a stack map leaves out is
// overwritten with a value that faults as an address (no report: a report
// names words that may well be dead). A map only
// leaves out words whose values the code no longer reads, so a word it
// leaves out wrongly turns into a crash (or a wrong result) at its next use
// instead of a heap object freed under a live pointer, which stays silent
// until the memory is reused. Save slots skipped by the save-area rule keep
// their values: they can hold a live non-pointer of the owner.
RT_DATA bool sm_poison;
#define SM_POISON ((uintptr_t)0xbad0bad0bad0bad0ull)
RT_ROOT sm_excl *sm_ex;
RT_DATA uint32_t sm_nex;
#define SM_EXCL_MAX 65536

static void sm_record(uintptr_t a, uintptr_t pc, uintptr_t fp, uint8_t rule) {
  uintptr_t v = *(uintptr_t *)a;
  if (!rt_heap_object((void *)v)) return;
  if (!sm_ex) sm_ex = os_map(SM_EXCL_MAX * sizeof *sm_ex);
  if (!sm_ex || sm_nex >= SM_EXCL_MAX) return;
  sm_ex[sm_nex++] = (sm_excl){v, pc, fp - a, rule};
}

// The frames of one stack walk, innermost first (scanning runs with the
// world stopped, on one thread).
#define SF_MAX 256
#define SF_REGS 64
typedef struct {
  uintptr_t fp, pc;
  const uint8_t *bits;  // the map at pc, n words
  const uint8_t *cbits; // the candidate map at pc, cn words (version 6)
  uint32_t n, cn, nsaved;  // nsaved: RT_SAVED_UNKNOWN when not recorded
  uint32_t skip;        // bit j: saved[j]'s slot is not a root
  rt_saved_reg saved[16];
} sframe;
RT_ROOT static sframe sf[SF_MAX];

// Candidates (pc table version 6): stack objects that a frame's code reaches
// after its call only through a pointer. The walk collects their word ranges,
// sorted by address, and scans one only when a word the walk scans points
// into it (reach rule): every scanned word whose value lies in [cand_lo,
// cand_hi) is looked up, and a hit is scanned the same way, once. Each word of
// the stack is so scanned at most once, with one binary search per word that
// points into a candidate: O(W log C) for W words and C candidates. On
// overflow of the array, or when the goroutine has records the rule does not
// cover (scan_g), every candidate is scanned (the scan before version 6).
#define SC_MAX 1024
typedef struct {
  uintptr_t lo, hi;
  uintptr_t fp, pc;  // its frame, for MARMOT_STACKMAPS_CHECK
  bool kept;
} scand;
RT_NOTPTR static scand sc[SC_MAX];  // stack addresses, no heap pointers
RT_DATA static uint32_t sc_max = SC_MAX;  // lowered by tests (sched_test_cand_max)
RT_DATA static uint32_t nsc;
RT_NOTPTR static uintptr_t cand_lo, cand_hi;
RT_DATA static uint32_t sc_work[SC_MAX], nwork;
RT_DATA static void (*sc_inner)(uintptr_t lo, uintptr_t hi);

static bool in_cand(const sframe *f, uintptr_t a) {
  if (!f->cn || a >= f->fp) return false;
  uintptr_t w = (f->fp - a) / 8 - 1;
  return w < f->cn && (f->cbits[w / 8] >> (w % 8) & 1);
}

// The words of [lo, hi) that point into a candidate not yet kept: keep it.
static void cand_reach(uintptr_t lo, uintptr_t hi) {
  for (uintptr_t a = (lo + 7) & ~(uintptr_t)7; a + 8 <= hi; a += 8) {
    uintptr_t v = *(uintptr_t *)a;
    if (v < cand_lo || v >= cand_hi) continue;
    uint32_t l = 0, h = nsc;  // sc[l].lo <= v < sc[h].lo
    while (h - l > 1) {
      uint32_t m = l + (h - l) / 2;
      if (sc[m].lo <= v) l = m;
      else h = m;
    }
    if (v >= sc[l].lo && v < sc[l].hi && !sc[l].kept) {
      sc[l].kept = true;
      sc_work[nwork++] = l;
    }
  }
}

static void scan_reach(uintptr_t lo, uintptr_t hi) {
  sc_inner(lo, hi);
  cand_reach(lo, hi);
}

static bool skipped(const sframe *f, uintptr_t a) {
  for (uint32_t j = 0; f->skip >> j; j++)
    if ((f->skip >> j & 1) && a == f->fp - 8 * ((uintptr_t)f->saved[j].word + 1)) return true;
  return false;
}

// The words of [lo, hi) that are not skipped save slots of f.
static void scan_unskipped(uintptr_t lo, uintptr_t hi, const sframe *f,
                           void (*scan)(uintptr_t lo, uintptr_t hi)) {
  if (!f->skip) {
    if (hi > lo) scan(lo, hi);
    return;
  }
  uintptr_t run = lo;
  for (uintptr_t a = (lo + 7) & ~(uintptr_t)7; a + 8 <= hi; a += 8) {
    if (!skipped(f, a)) continue;
    if (UNLIKELY(sm_check)) sm_record(a, f->pc, f->fp, 2);
    if (a > run) scan(run, a);
    run = a + 8;
  }
  if (hi > run) scan(run, hi);
}

// A frame with a map at its call site is scanned by the map; the rest of
// the stack conservatively. A register value in a frame's save slot
// belongs to the nearest frame further up that saves that register itself
// (frames in between pass it through): the slot is not a root when that
// owner is at a call site with a map (it keeps no GC pointer in a
// callee-saved register across the call). Frames without save information
// may save any register, so they own all of them as unmapped frames.
// keepcand: scan every candidate (the goroutine has records that may point
// into its stack that the reach rule does not follow).
static void scan_frames(uintptr_t lo, uintptr_t hi, uintptr_t fp, uintptr_t pc, bool keepcand,
                        void (*scan)(uintptr_t lo, uintptr_t hi)) {
  uint32_t k = 0;
  bool deep = false;
  nsc = 0;
  for (int i = 0; i < 100000 && !(fp & 7) && fp + 16 <= hi; i++) {
    if (k == SF_MAX) {
      deep = true;
      break;
    }
    sframe *f = &sf[k++];
    f->fp = fp, f->pc = pc, f->skip = 0, f->nsaved = RT_SAVED_UNKNOWN, f->cn = 0;
    rt_saved_reg sv[RT_MAX_SAVED];
    uint32_t ns = RT_SAVED_UNKNOWN;
    f->n = pc ? pcln_frameinfo(pc, &f->bits, sv, &ns, &f->cbits, &f->cn) : 0;
    if (!f->n || fp - lo < 8 * (uintptr_t)f->cn) f->cn = 0;  // candidates only inside the scanned stack
    if (ns != RT_SAVED_UNKNOWN && ns <= 16) {
      f->nsaved = ns;
      for (uint32_t j = 0; j < ns; j++) f->saved[j] = sv[j];
    }
    uintptr_t up = ((uintptr_t *)fp)[0];
    pc = ((uintptr_t *)fp)[1];
    if (up <= fp) break;
    fp = up;
  }
  // Owners from the outermost frame in. A stack deeper than SF_MAX frames
  // keeps every save slot (the owners of the inner frames are not known).
  if (!deep) {
    uint8_t owner[SF_REGS] = {0};  // 1: the owner is at a call site with a map
    for (uint32_t i = k; i-- > 0;) {
      sframe *f = &sf[i];
      if (f->nsaved == RT_SAVED_UNKNOWN) {
        __builtin_memset(owner, 0, sizeof owner);
        continue;
      }
      for (uint32_t j = 0; j < f->nsaved; j++) {
        uint32_t r = f->saved[j].reg;
        if (r < SF_REGS && owner[r] && f->saved[j].word < 4096) f->skip |= 1u << j;
      }
      for (uint32_t j = 0; j < f->nsaved; j++) {
        uint32_t r = f->saved[j].reg;
        if (r < SF_REGS) owner[r] = f->n > 0;
      }
    }
  }
  // Candidate ranges: runs of set bits, from the lowest address up (frames
  // innermost first, words of a frame from the highest index down).
  bool overflow = false;
  for (uint32_t i = 0; i < k && !overflow; i++) {
    sframe *f = &sf[i];
    for (uint32_t w = f->cn; w-- > 0;) {
      if (!(f->cbits[w / 8] >> (w % 8) & 1)) continue;
      uint32_t top = w;
      while (w > 0 && (f->cbits[(w - 1) / 8] >> ((w - 1) % 8) & 1)) w--;
      uintptr_t rlo = f->fp - 8 * ((uintptr_t)top + 1), rhi = f->fp - 8 * (uintptr_t)w;
      if (nsc && rlo < sc[nsc - 1].hi) {  // out of order: not a chain this rule knows
        overflow = true;
        break;
      }
      if (nsc == sc_max) {
        overflow = true;
        break;
      }
      sc[nsc++] = (scand){rlo, rhi, f->fp, f->pc, false};
    }
  }
  bool rule = nsc > 0 && !overflow && !keepcand;  // else candidate words are scanned with their frame
  if (rule) {
    cand_lo = sc[0].lo, cand_hi = sc[nsc - 1].hi;
    nwork = 0;
    sc_inner = scan;
    scan = scan_reach;
  }
  uintptr_t cur = lo;
  for (uint32_t i = 0; i < k; i++) {
    sframe *f = &sf[i];
    uintptr_t ffp = f->fp;
    if (ffp < cur) continue;
    if (f->n) {
      uintptr_t start = f->n * 8 > ffp - cur ? cur : ffp - (uintptr_t)f->n * 8;
      scan_unskipped(cur, start, f, scan);
      for (uint32_t w = 0; w < f->n; w++) {
        uintptr_t a = ffp - 8 * ((uintptr_t)w + 1);
        if (a < cur) continue;
        bool sk = f->skip && skipped(f, a);
        if (!sk && (f->bits[w / 8] >> (w % 8) & 1)) {
          scan(a, a + 8);
        } else if (!sk && in_cand(f, a)) {
          if (!rule) scan(a, a + 8);  // else scanned below when reached
        } else if (UNLIKELY(sm_check | sm_poison)) {
          if (sm_check) sm_record(a, f->pc, ffp, sk ? 2 : 1);
          if (sm_poison && !sk) *(uintptr_t *)a = SM_POISON;
        }
      }
      cur = ffp;  // the frame record (saved fp and return address) holds no heap pointer
    } else if (f->skip) {
      scan_unskipped(cur, ffp, f, scan);
      cur = ffp;
    }
  }
  scan(cur, hi);
  if (rule) {
    // Kept candidates, and those their words reach, once each.
    while (nwork) {
      scand *c = &sc[sc_work[--nwork]];
      scan(c->lo, c->hi);
    }
    for (uint32_t i = 0; i < nsc; i++) {
      if (sc[i].kept) continue;
      for (uintptr_t a = sc[i].lo; a < sc[i].hi; a += 8) {
        if (UNLIKELY(sm_check)) sm_record(a, sc[i].pc, sc[i].fp, 3);
        if (UNLIKELY(sm_poison)) *(uintptr_t *)a = SM_POISON;
      }
    }
  }
}

// Tests: scan_frames on a frame chain the test built.
void sched_test_scan_frames(uintptr_t lo, uintptr_t hi, uintptr_t fp, uintptr_t pc,
                            void (*scan)(uintptr_t lo, uintptr_t hi)) {
  scan_frames(lo, hi, fp, pc, false, scan);
}
void sched_test_scan_frames_keep(uintptr_t lo, uintptr_t hi, uintptr_t fp, uintptr_t pc,
                                 void (*scan)(uintptr_t lo, uintptr_t hi)) {
  scan_frames(lo, hi, fp, pc, true, scan);
}
// Tests: the size of the candidate array (0: the default).
void sched_test_cand_max(uint32_t n) { sc_max = n && n <= SC_MAX ? n : SC_MAX; }

// The Go runtime's g layout (rt_gc_glayout): where its defer and panic
// records start. Unknown until the Go runtime registers it.
RT_DATA static bool g_layout;
RT_DATA static uintptr_t g_off_defer, g_off_panic;
RT_API void rt_gc_glayout(uintptr_t off_defer, uintptr_t off_panic) {
  g_off_defer = off_defer, g_off_panic = off_panic;
  __atomic_store_n(&g_layout, true, __ATOMIC_RELEASE);
}

// Whether goroutine g (status s) may have pointers into its stack that the
// reach rule does not follow, so every candidate of its stack is scanned:
// defer and panic records (the Go g points at them, and they may sit in a
// frame); a channel operation or a select in progress (its sudog points at
// the value in the stack: a receiver copies from a parked sender's, a sender
// writes into a parked receiver's); a cgo call or callback in progress (C code
// may hold pointers). Each record leaves this list with a test that fails
// without the rule that covers it.
static bool keep_candidates(rt_g *g, uint32_t s) {
  if (!__atomic_load_n(&g_layout, __ATOMIC_ACQUIRE)) return true;
  if (g->slot) {
    uintptr_t gg = (uintptr_t)g->slot;
    if (*(void **)(gg + g_off_defer) || *(void **)(gg + g_off_panic)) return true;
  }
  if (s == G_WAITING && (g->waitreason == WAIT_CHAN_RECV || g->waitreason == WAIT_CHAN_SEND ||
                         g->waitreason == WAIT_SELECT))
    return true;
  if (s == G_SYSCALL || g->lockedm || (g->m && g->m->incgo)) return true;
  return false;
}

static void scan_g(rt_g *g, void (*scan)(uintptr_t lo, uintptr_t hi)) {
  uint32_t s = atomic_load(&g->status);
  if (s == G_IDLE || s == G_DEAD) {
    scan((uintptr_t)&g->slot, (uintptr_t)(&g->slot + 1));  // kept for reuse
    return;
  }
  scan((uintptr_t)&g->arg, (uintptr_t)(&g->arg + 1));
  scan((uintptr_t)&g->slot, (uintptr_t)(&g->slot + 1));
  scan((uintptr_t)&g->param, (uintptr_t)(&g->param + 1));
  if (s == G_RUNNABLE && !g->sp) return;  // not started: no stack yet
  uintptr_t lo;
  if (s == G_RUNNING) {
    rt_m *m = g->m;
    if (!m || !m->stop_sp) rt_throw("gc: running goroutine has no stop point");
    lo = (uintptr_t)m->stop_sp;
  } else if (s == G_SYSCALL) {
    scan((uintptr_t)g->syscallregs, (uintptr_t)(g->syscallregs + 24));
    lo = (uintptr_t)g->syscallsp;
  } else {
    lo = (uintptr_t)g->sp;
  }
  if (lo < g->stack_lo || lo > g->stack_hi) rt_throw("gc: goroutine sp outside its stack");
  uintptr_t fp = 0, pc = 0;  // the innermost frame of the chain, and its pc (0: unknown)
  // wasm frames are not in memory: no chain to walk, even when the host
  // gave the runtime a pc table (tracebacks).
#if !RT_ARCH_WASM32
  if (pcln_has_stackmaps()) {
    if (s == G_RUNNING) {
      fp = (uintptr_t)g->m->stop_fp;
    } else if (s == G_SYSCALL) {
#if RT_ARCH_ARM64
      fp = (uintptr_t)g->syscallregs[10];
#elif RT_ARCH_AMD64
      fp = (uintptr_t)g->syscallregs[1];
#endif
    } else {
#if RT_ARCH_ARM64
      fp = ((uintptr_t *)g->sp)[10], pc = ((uintptr_t *)g->sp)[11];
#elif RT_ARCH_AMD64
      fp = ((uintptr_t *)g->sp)[5], pc = ((uintptr_t *)g->sp)[6];
#endif
    }
  }
#endif
  if (fp) scan_frames(lo, g->stack_hi, fp, pc, keep_candidates(g, s), scan);
#if RT_ARCH_WASM32
  else rt_ctx_scan_wasm(lo, g->stack_lo, g->stack_hi, scan);
#else
  else scan(lo, g->stack_hi);
#endif
}

#if RT_ARCH_WASM32
// A frame passed the stack limit (arch_wasm32.c rt_stack_overflow, on a
// stack of its own): gc's report, as for a fault in a guard page.
NOINLINE NORETURN void rt_stack_overflow_report(uintptr_t sp) {
  rt_m *m = getm();
  rt_g *g = m ? m->curg : NULL;
  rt_crash_begin();
  if (!rt_output_json()) {
    rt_print("runtime: goroutine stack exceeds ");
    rt_printu(g ? g->stack_hi - g->stack_lo : 0);
    rt_print("-byte limit\n");
    rt_print("runtime: sp=");
    rt_printx(sp);
    if (g) {
      rt_print(" stack=[");
      rt_printx(g->stack_lo);
      rt_print(", ");
      rt_printx(g->stack_hi);
      rt_print("]");
    }
    rt_print("\n");
  }
  rt_throw("stack overflow");
}
#endif

// World stopped.
void sched_scan_roots(void (*scan)(uintptr_t lo, uintptr_t hi)) {
  uint32_t n = __atomic_load_n(&nallg, __ATOMIC_ACQUIRE);
  for (uint32_t c = 0; c * GCHUNK < n; c++) {
    gchunk *ch = gchunks[c];
    for (uint32_t w = 0; w < GCHUNK / 64; w++) {
      uint64_t bits = atomic_load_explicit(&ch->live[w], memory_order_relaxed);
      while (bits) {
        uint32_t b = (uint32_t)__builtin_ctzll(bits);
        bits &= bits - 1;
        gc_root_goroutine(ch->g[w * 64 + b]);
        scan_g(ch->g[w * 64 + b], scan);
      }
    }
  }
  gc_root_goroutine(NULL);
}

// World stopped: a goroutine parked by asynchronous preemption, between two
// calls of its code (preempt.c). Like a thread stopped by signal there, it
// may hold the GC flag or skipped cards in registers.
bool sched_any_async_parked(void) {
  uint32_t n = __atomic_load_n(&nallg, __ATOMIC_ACQUIRE);
  for (uint32_t c = 0; c * GCHUNK < n; c++) {
    gchunk *ch = gchunks[c];
    for (uint32_t w = 0; w < GCHUNK / 64; w++) {
      uint64_t bits = atomic_load_explicit(&ch->live[w], memory_order_relaxed);
      while (bits) {
        uint32_t b = (uint32_t)__builtin_ctzll(bits);
        bits &= bits - 1;
        rt_g *g = ch->g[w * 64 + b];
        if (g && g->async_parked) return true;
      }
    }
  }
  return false;
}

bool sched_any_sigstop(void) {
  rt_m *self = getm();
  int32_t n = atomic_load(&sched.nallp);
  for (int32_t i = 0; i < n; i++) {
    rt_p *p = sched.allp[i];
    if (atomic_load(&p->status) != P_GCSTOP) continue;
    rt_m *pm = __atomic_load_n(&p->m, __ATOMIC_RELAXED);
    if (pm && pm != self && pm->stop_sig) return true;
  }
  return false;
}

void sched_each_slot(void (*f)(void *v)) {
  uint32_t n = __atomic_load_n(&nallg, __ATOMIC_ACQUIRE);
  for (uint32_t c = 0; c * GCHUNK < n; c++) {
    gchunk *ch = gchunks[c];
    for (uint32_t w = 0; w < GCHUNK / 64; w++) {
      uint64_t bits = atomic_load_explicit(&ch->live[w], memory_order_relaxed);
      while (bits) {
        uint32_t b = (uint32_t)__builtin_ctzll(bits);
        bits &= bits - 1;
        void *v = ch->g[w * 64 + b]->slot;
        if (v) f(v);
      }
    }
  }
}

// ---- init ----

static uintptr_t parse_size(const char *s, uintptr_t def) {
  if (!s || !*s) return def;
  uintptr_t v = 0;
  for (; *s >= '0' && *s <= '9'; s++) v = v * 10 + (uintptr_t)(*s - '0');
  if (*s == 'k' || *s == 'K') v <<= 10;
  if (*s == 'm' || *s == 'M') v <<= 20;
  if (*s == 'g' || *s == 'G') v <<= 30;
  return v >= (16 << 10) ? v : def;
}

void sched_init(void) {
  fixalloc_init(&g_alloc, sizeof(rt_g));
  fixalloc_init(&m_alloc, sizeof(rt_m));
  fixalloc_init(&p_alloc, sizeof(rt_p));
  g_stacksize = parse_size(rt_getenv("MARMOT_STACKSIZE"), g_stacksize);
  main_stacksize = parse_size(rt_getenv("MARMOT_MAINSTACKSIZE"), main_stacksize);
  rt_m *m = &m0;
  setm(m);
#ifdef RT_TSAN
  m->g0.tsan_fiber = __tsan_get_current_fiber();
#endif
  __atomic_store_n(&m->thread, (void *)THREAD_SELF(), __ATOMIC_RELEASE);
  m->fastrand = rt_fastrand() | 1;
  sched.mcount = 1;
  sched.allm = m;
  int32_t n = os_ncpu();
  bool ok;
  int64_t env = rt_atoi(rt_getenv("GOMAXPROCS"), &ok);
  if (ok && env > 0) {
    n = (int32_t)env;
    atomic_store(&procs_custom, true);
  }
  if (n > 256) n = 256;
#if RT_OS_WASI
  n = 1;  // one thread
#endif
  for (int32_t i = 0; i < n; i++) sched.allp[i] = pnew(i);
  atomic_store(&sched.nallp, n);
  atomic_store(&sched.nprocs, n);
  for (int32_t i = n - 1; i > 0; i--) pidleput(sched.allp[i]);
  acquirep(m, sched.allp[0]);
  signal_init();
  signal_init_thread(m);
  const char *dd = rt_getenv("MARMOT_DEADLOCK_DEBUG");
  if (dd && dd[0] && dd[0] != '0') watchdog_start();
}

// Set by the Go runtime's init: runs the exit hooks (internal/runtime/
// exithook) after main.main returns, as gc's runtime.main does.
RT_DATA static void (*main_exit_fn)(void);
RT_API void rt_set_main_exit(void (*fn)(void)) { main_exit_fn = fn; }

static void main_entry(void *arg) {
  marmot_main();
  if (main_exit_fn) main_exit_fn();
}

void sched_start_main(void) {
  rt_m *m = getm();
  rt_g *g = galloc(main_stacksize);
  g->fn = main_entry;
  g->id = atomic_fetch_add(&sched.goidgen, 1) + 1;
  g->sp = ctx_init_g(g, gstart);
  glive_set(g, true);
  atomic_fetch_add(&sched.ngoroutines, 1);
  atomic_store(&g->status, G_RUNNABLE);
#if RT_RACE
  race_go_start(g, (void *)main_entry);  // goroutine 1, from the initial context, as gc
#endif
  rt_main_g = g;
#if !RT_OS_WASI
  // Package initialization runs on the main thread, as in gc's runtime.main:
  // goroutine 1 is locked to m0 until rt_main_init_done. It runs first,
  // here, as a locked goroutine readied on its own M (no run queue, so no
  // other M takes it and hands it back).
  main_init_lock = true;
  noteclear(&m->park);
  m->lockedg = g;
  g->lockedm = m;
  m->locked_ready = true;
#else
  runqput(m->p, g, true);
#endif
#if !RT_OS_WASI
  gc_idle_init();  // after main (goroutine 1); started by sysmon, which WASI does not have
#endif
  m->sched_lo = (uintptr_t)__builtin_frame_address(0) - (1 << 20);
  __atomic_store_n(&m->sched_hi, (uintptr_t)__builtin_frame_address(0), __ATOMIC_RELEASE);
  schedule_loop(m);
}
