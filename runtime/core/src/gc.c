// gc.c: stop-the-world, non-moving mark-sweep collector.
//
// Roots: writable data segments of the executable (conservative), ranges
// from rt_gc_add_roots, goroutine stacks from their stop point up
// (conservative, registers spilled), per-goroutine slot, param and start
// argument, pending timers and queued finalizers. Heap objects are scanned
// by kind: noscan objects are not scanned, conservative ones word by word,
// precise ones through rt_heapbits (small) or their span's ptrmap (large).
// Any pointer into an object marks it.
//
// Finalizers: after marking from roots, each unmarked object with a
// finalizer has its referents marked (not itself), then those still
// unmarked are marked, queued, and lose their finalizer. They are freed by
// the next cycle if still unreachable.

#include "malloc.h"

RT_DATA static rt_mutex gc_mu;
uint32_t gc_mu_state(void) { return __atomic_load_n((uint32_t *)&gc_mu.state, __ATOMIC_RELAXED); }
RT_DATA static int gc_trace;  // MARMOT_GCTRACE: 1 a line per cycle, 2 also the heap by size class
RT_DATA static bool gc_trace_marmot;  // MARMOT_GCTRACE set (gc_trace is also 1 for GODEBUG gctrace)
RT_DATA static _Atomic uint64_t num_gc;
// gc_done: bumped after each cycle has released gc_mu, a futex word for the
// allocations that wait for a cycle (gc_wait_mu).
RT_DATA static _Atomic uint32_t gc_done;
RT_DATA static uint64_t pause_total_ns;

// gc_wait_mu takes gc_mu for an allocation that wants a cycle, or returns
// false once a cycle ended while it waited (gc_done moved from seq): that
// cycle met the allocation's trigger, as gc's gcStart drops a trigger that a
// finished cycle met. A plain lock let a goroutine that collects in a loop
// (runtime.GC) release gc_mu and take it again before a woken waiter did,
// so the allocations waited through many cycles with their Ps asleep
// (pinned_lock_gc took over 120 s on a busy host, findings 39b). A release
// without a cycle wakes no one here: the waiter tries again after 1 ms.
static bool gc_wait_mu(uint32_t seq) {
  _Atomic uint32_t *v = (_Atomic uint32_t *)&gc_mu.state;
  for (;;) {
    uint32_t s = 0;
    if (atomic_compare_exchange_strong_explicit(v, &s, 1, memory_order_acquire, memory_order_relaxed)) return true;
    if (atomic_load(&gc_done) != seq) return false;
    os_futex_wait(&gc_done, seq, 1000000);
  }
}

// Set while marking runs beside the program (MARMOT_GC_CONC=1), from the
// first stop of a cycle to the second: pointer stores call rt_wb and new
// objects are allocated black.
RT_DATA volatile uint8_t rt_gc_marking;  // hidden (rt.h)
// Weak: package main of a program with a barrier defines it (rt.h).
__attribute__((weak)) const uint8_t rt_wb_kind = RT_WB_NONE;
static int gc_conc;              // MARMOT_GC_CONC=1
static _Atomic int32_t gc_cycle; // a concurrent cycle is between its two stops
RT_DATA uint64_t gc_conc_cycles;         // cycles that marked beside the program (tests)
// Pacer state (set_goal).
static uint64_t pace_mark_alloc;  // average bytes allocated during a concurrent mark
static uint64_t pace_last_alloc;  // bytes allocated during the last concurrent mark
static int32_t pace_idle, pace_procs;  // idle Ps and GOMAXPROCS before the last first stop
static int64_t pace_last_end;     // end of the last cycle
static int64_t last_pause_ns;     // the world stopped this long in the last forced cycle
static bool pace_adapt = true;
static int32_t pace_percent;      // the percent the last goal used
RT_DATA uint64_t gc_pace_waits;           // allocations that reached the goal during a mark (tests, trace)
RT_DATA uint64_t gc_lock_skips;  // allocations that did not wait for a concurrent cycle: their M held an rt_mutex

// ---- registered roots ----

typedef struct {
  uintptr_t lo, hi;
} range;
RT_ROOT static range *roots;
RT_DATA static int32_t nroots, caproots;
RT_DATA static rt_spin roots_lock;

RT_API void rt_gc_add_roots(void *start, void *end) {
  spin_lock(&roots_lock);
  if (nroots == caproots) {
    int32_t ncap = caproots ? caproots * 2 : 64;
    range *n = persistent_alloc(rt_mulsize(ncap, sizeof *n), 8);
    if (nroots) __builtin_memcpy(n, roots, (uintptr_t)nroots * sizeof *n);
    roots = n;
    caproots = ncap;
  }
  roots[nroots].lo = (uintptr_t)start;
  roots[nroots].hi = (uintptr_t)end;
  nroots++;
  spin_unlock(&roots_lock);
}

// ---- finalizers ----

typedef struct {
  uintptr_t obj;
  void (*fn)(void *);
  // A cleanup (runtime.AddCleanup) rather than a finalizer: its object's
  // referents are not kept alive while the object waits to be found
  // unreachable, so cleanups on objects in a cycle run (gc semantics).
  uintptr_t cleanup;
} finrec;

RT_DATA static rt_spin fin_lock;
RT_ROOT static finrec *fintab;      // open addressing, obj 0 = empty, 1 = deleted
RT_NOTPTR static uintptr_t fincap, finlen, finused;
RT_ROOT static finrec *finq;        // queued to run, GC roots
RT_NOTPTR static uintptr_t finqlen, finqcap;
RT_ROOT static rt_g *fing;
RT_DATA static bool fing_parked;
RT_DATA static _Atomic bool fin_running;  // the finalizer goroutine runs a finalizer

static uintptr_t fin_hash(uintptr_t obj, uintptr_t cap) {
  return (uintptr_t)((obj >> 3) * 0x9E3779B97F4A7C15ull) & (cap - 1);
}

static void fintab_insert(uintptr_t obj, void (*fn)(void *), uintptr_t cleanup);

static void fintab_grow(void) {
  finrec *old = fintab;
  uintptr_t oldcap = fincap;
  fincap = fincap ? fincap * 2 : 64;
  fintab = os_map(rt_mulsize(fincap, sizeof(finrec)));
  if (!fintab) rt_throw("out of memory (finalizers)");
  finlen = finused = 0;
  for (uintptr_t i = 0; i < oldcap; i++)
    if (old[i].obj > 1) fintab_insert(old[i].obj, old[i].fn, old[i].cleanup);
  if (old) os_unmap(old, oldcap * sizeof(finrec));
}

static void fintab_insert(uintptr_t obj, void (*fn)(void *), uintptr_t cleanup) {
  if ((finused + 1) * 4 >= fincap * 3) fintab_grow();
  uintptr_t i = fin_hash(obj, fincap);
  intptr_t tomb = -1;
  for (;; i = (i + 1) & (fincap - 1)) {
    if (fintab[i].obj == obj) {
      fintab[i].fn = fn;
      fintab[i].cleanup = cleanup;
      return;
    }
    if (fintab[i].obj == 1 && tomb < 0) tomb = (intptr_t)i;
    if (fintab[i].obj == 0) break;
  }
  if (tomb >= 0) {
    i = (uintptr_t)tomb;
  } else {
    finused++;
  }
  fintab[i].obj = obj;
  fintab[i].fn = fn;
  fintab[i].cleanup = cleanup;
  finlen++;
}

static void fintab_remove(uintptr_t obj) {
  if (!fincap) return;
  for (uintptr_t i = fin_hash(obj, fincap);; i = (i + 1) & (fincap - 1)) {
    if (fintab[i].obj == 0) return;
    if (fintab[i].obj == obj) {
      fintab[i].obj = 1;
      fintab[i].fn = NULL;
      fintab[i].cleanup = 0;
      finlen--;
      return;
    }
  }
}

static void finq_push(uintptr_t obj, void (*fn)(void *), uintptr_t cleanup) {
  if (finqlen == finqcap) {
    uintptr_t ncap = finqcap ? finqcap * 2 : 64;
    finrec *n = os_map(rt_mulsize(ncap, sizeof *n));
    if (!n) rt_throw("out of memory (finalizer queue)");
    if (finqlen) __builtin_memcpy(n, finq, finqlen * sizeof *n);
    if (finq) os_unmap(finq, finqcap * sizeof *n);
    finq = n;
    finqcap = ncap;
  }
  finq[finqlen].obj = obj;
  finq[finqlen].fn = fn;
  finq[finqlen].cleanup = cleanup;
  finqlen++;
}

static void fin_unlock(void *unused) { spin_unlock(&fin_lock); }

static void finproc(void *unused) {
  for (;;) {
    spin_lock(&fin_lock);
    while (finqlen == 0) {
      fing_parked = true;
      rt_park(fin_unlock, NULL);
      spin_lock(&fin_lock);
    }
    finrec r = finq[--finqlen];
    finq[finqlen].obj = 0;
    atomic_store(&fin_running, true);
    spin_unlock(&fin_lock);
    r.fn((void *)r.obj);
    r.obj = 0;
    atomic_store(&fin_running, false);
  }
}

// runtime.GC returns after the finalizer goroutine ran what the collection
// queued, as gc's does in practice: its caller parks while it waits for the
// mark, and the finalizer goroutine runs meanwhile. Test suites check the
// effects of finalizers right after runtime.GC(). The wait ends when the
// finalizer goroutine waits on something else (a finalizer that blocks),
// and the finalizer goroutine itself does not wait.
static void fin_wait(void) {
  rt_g *f = fing;
  rt_m *m = getm();
  if (!f || !m || !m->curg || m->curg == f || m->locks) return;
  for (int i = 0; i < 10000; i++) {
    spin_lock(&fin_lock);
    bool busy = finqlen > 0 || atomic_load(&fin_running);
    spin_unlock(&fin_lock);
    if (!busy) return;
    uint32_t st = atomic_load(&f->status);
    if (st != G_RUNNABLE && st != G_RUNNING && st != G_SYSCALL) return;
    rt_gosched();
  }
}

bool gc_has_finalizers(void) { return finlen > 0; }

// ---- the idle collection ----
//
// A program that goes idle after allocating keeps its heap until it
// allocates again, which an idle program does not. Once every P has been
// idle for a while (sysmon decides), a system goroutine collects once and
// returns every free span to the OS: one wakeup after a burst, none while
// the program stays idle (nothing allocated since that collection).

RT_DATA static _Atomic uint64_t gc_alloc_mark;  // stat_total_alloc at the last collection
RT_ROOT static rt_g *idle_gc_g;
RT_DATA static _Atomic uint32_t idle_gc_parked;  // 1 while idle_gc_g waits to be readied

// Bytes allocated since the last collection, past which an idle program
// is worth one collection.
#define IDLE_GC_MIN (1u << 20)
#define GAP_GC_NS 2000000

// The gap collection. A program that answers events (a key, a frame, a
// request) allocates only while it works, so a collection that starts at the
// goal always stops it in the middle of an answer. Once seven eighths of the
// growth to the goal are used and every P has been idle for GAP_GC_NS, the
// collection that is due soon runs in that gap instead. The wait keeps it
// out of short gaps, such as a client that waits for its server.
// MARMOT_GC_GAP=0 turns it off.
RT_DATA static bool gap_gc;
RT_DATA static _Atomic bool idle_gc_gap;  // idle_gc_g was readied for a gap collection
RT_DATA static _Atomic uint64_t last_live;        // heap_live after the previous collection

static bool gc_gap_wanted(void) {
  uint64_t goal = atomic_load_explicit(&next_gc, memory_order_relaxed);
  uint64_t last = atomic_load_explicit(&last_live, memory_order_relaxed);
  if (!gap_gc || goal == UINT64_MAX || goal <= last) return false;
  return atomic_load(&heap_live) >= goal - (goal - last) / 8;
}

static void idle_gc_park_done(void *arg) { atomic_store(&idle_gc_parked, 1); }

RT_DATA static _Atomic bool idle_done;  // the idle collection ran since the last other collection

static void idle_gc_proc(void *arg) {
  for (;;) {
    rt_park(idle_gc_park_done, NULL);
    if (atomic_load(&idle_gc_gap)) {
      // The program goes on, so it keeps its free memory for the goal. No
      // collection if another one ran since sysmon looked.
      if (gc_gap_wanted()) gc_collect(true);
      continue;
    }
    gc_collect(true);
    spin_lock(&heap_lock);
    heap_scavenge_min(0, rt_pagesize);
    heap_scavenge_partial();
    spin_unlock(&heap_lock);
    atomic_store(&idle_done, true);
  }
}

// Also when little was allocated since the last collection but it kept
// free memory for the goal (a burst that ended just after a collection):
// once, until another collection runs. Allocation in cached spans counts
// only when the span goes back, so the first test alone can miss a burst.
bool gc_idle_wanted(void) {
  if (gc_percent < 0 || atomic_load(&idle_done)) return false;
  if (atomic_load(&stat_total_alloc) - atomic_load(&gc_alloc_mark) >= IDLE_GC_MIN) return true;
  uint64_t held = heap_sys - heap_released, live = atomic_load(&heap_live);
  return held > live && held - live >= IDLE_GC_MIN;
}

// How long every P must have been idle before the collection that
// gc_idle_wanted asks for.
int64_t gc_idle_delay(void) { return gc_gap_wanted() ? GAP_GC_NS : 1000000000; }

// Tests: a collection's partial scavenge, under the heap lock.
uintptr_t gc_scavenge_partial_test(void) {
  spin_lock(&heap_lock);
  uintptr_t n = heap_scavenge_partial();
  spin_unlock(&heap_lock);
  return n;
}

// From sysmon: start the idle collection (no P needed).
void gc_idle_start(void) {
  uint32_t one = 1;
  if (!idle_gc_g || !atomic_compare_exchange_strong(&idle_gc_parked, &one, 0)) return;
  atomic_store(&idle_gc_gap, gc_gap_wanted());
  rt_ready(idle_gc_g);
}

// Made at startup, before the main goroutine (its stack is reserved only
// when it first runs).
void gc_idle_init(void) { idle_gc_g = new_system_g(idle_gc_proc, NULL); }

// sync.Pool's cleanup, set when package sync registers it. Each cycle calls
// it once, with the world stopped and before marking starts, as gc's
// clearpool in gcStart: pools drop their victim caches and move their
// contents there, so pooled objects survive one collection.
RT_DATA static void (*_Atomic poolcleanup_fn)(void);

RT_API void rt_gc_set_poolcleanup(void (*fn)(void)) { atomic_store(&poolcleanup_fn, fn); }

static void pool_cleanup(void) {
  void (*fn)(void) = atomic_load(&poolcleanup_fn);
  if (fn) fn();
}

// rt_gc_set_finalizer registers fn to run once obj is unreachable, with
// what obj points to kept alive until then (a finalizer).
// rt_gc_set_cleanup registers fn the same way without keeping obj's
// referents alive (cleanups: objects in a cycle are found unreachable). A
// nil fn removes either registration.
static void gc_set_fin(void *obj, void (*fn)(void *), uintptr_t cleanup);

RT_API void rt_gc_set_finalizer(void *obj, void (*fn)(void *)) { gc_set_fin(obj, fn, 0); }

RT_API void rt_gc_set_cleanup(void *obj, void (*fn)(void *)) { gc_set_fin(obj, fn, 1); }

static void gc_set_fin(void *obj, void (*fn)(void *), uintptr_t cleanup) {
  SNAP_TAINT("a finalizer");
  uintptr_t p = (uintptr_t)obj;
  if (p - rt_arena_start >= rt_arena_used - rt_arena_start) return;  // not a heap object
  if (fn && !fing) {
    rt_g *g = new_system_g(finproc, NULL);
    spin_lock(&fin_lock);
    if (!fing)
      fing = g;
    else
      rt_throw("rt_gc_set_finalizer: finalizer goroutine created twice");
    spin_unlock(&fin_lock);
  }
  spin_lock(&fin_lock);
  if (fn)
    fintab_insert(p, fn, cleanup);
  else
    fintab_remove(p);
  spin_unlock(&fin_lock);
}

// ---- marking ----
//
// Parallel mark: the collecting thread scans the roots into its own work
// stack, then it and up to gc_nhelpers helper threads drain the heap graph.
// A worker with a deep stack shares half of it through the global list of
// full work buffers when another worker is idle. Mark bits are set with an
// atomic or. Marking ends when every worker is idle and no buffer is left.

#define WBUF_N 1022
typedef struct wbuf {
  struct wbuf *next;
  uintptr_t n;
  uintptr_t obj[WBUF_N];
} wbuf;

// Each worker writes its gcw on every object: one cache line each (128
// bytes on Apple silicon) so workers do not falsely share.
typedef struct gcw {
  uintptr_t *stk;
  uintptr_t len, cap;
  uint64_t nscan;  // objects scanned this cycle (trace)
  uint64_t marked_bytes;  // bytes of objects this worker marked (MARMOT_GCTRACE=3)
} __attribute__((aligned(128))) gcw;

#define MAX_GCWORKERS 16
// Mapped by gc_init, outside the image: the collector scans the image's
// writable data as roots, and the counters here change while it marks. On
// wasm32, where the heap starts at a low address, a counter such as
// marked_bytes read as a pointer into the heap and kept objects alive.
RT_ROOT static gcw *workers;
RT_DATA static rt_spin wlock;
RT_ROOT static wbuf *_Atomic wfull;
RT_ROOT static wbuf *wempty;
RT_DATA static _Atomic int32_t wnidle;
// Workers that joined this mark phase. Only grows during a phase: the
// collector starts alone and helpers join if they get a CPU while the phase
// is open, so a busy machine never makes the collector wait for them.
RT_DATA static _Atomic int32_t wactive;
RT_DATA static int32_t gc_nhelpers = -1;     // helper threads (not counting the collector)
RT_DATA static _Atomic uint32_t helper_gen;  // bumped to start a phase
RT_DATA static _Atomic int32_t phase_open;   // helpers may join
RT_DATA static _Atomic int32_t phase_joined; // helpers inside the current phase

static void gcw_grow(gcw *w) {
  uintptr_t ncap = w->cap ? w->cap * 2 : 65536;
  uintptr_t *n = os_map(rt_mulsize(ncap, sizeof *n));
  if (!n) rt_throw("out of memory (mark stack)");
  if (w->len) __builtin_memcpy(n, w->stk, w->len * sizeof *n);
  if (w->stk) os_unmap(w->stk, w->cap * sizeof *n);
  w->stk = n;
  w->cap = ncap;
}

INLINE void gcw_push(gcw *w, uintptr_t obj) {
  if (UNLIKELY(w->len == w->cap)) gcw_grow(w);
  w->stk[w->len++] = obj;
}

static wbuf *wbuf_get_empty(void) {
  spin_lock(&wlock);
  wbuf *b = wempty;
  if (b) wempty = b->next;
  spin_unlock(&wlock);
  if (!b) {
    b = os_map(sizeof(wbuf));
    if (!b) rt_throw("out of memory (mark buffers)");
  }
  b->n = 0;
  b->next = NULL;
  return b;
}

RT_DATA static _Atomic uint32_t wwork_gen;  // bumped when work is shared or marking ends
RT_DATA static _Atomic int32_t wdone;
RT_DATA static _Atomic int32_t wsleeping;   // idle workers blocked in the kernel
RT_DATA static uint32_t gc_spin = 4000;    // idle spins before sleeping (MARMOT_GCSPIN)

static void wbuf_put_full(wbuf *b) {
  spin_lock(&wlock);
  b->next = atomic_load(&wfull);
  atomic_store(&wfull, b);
  spin_unlock(&wlock);
  atomic_fetch_add(&wwork_gen, 1);
  if (atomic_load(&wsleeping) > 0) os_futex_wake(&wwork_gen, false);
}

static wbuf *wbuf_get_full(void) {
  if (!atomic_load(&wfull)) return NULL;
  spin_lock(&wlock);
  wbuf *b = atomic_load(&wfull);
  if (b) atomic_store(&wfull, b->next);
  spin_unlock(&wlock);
  return b;
}

static void wbuf_put_empty(wbuf *b) {
  spin_lock(&wlock);
  b->next = wempty;
  wempty = b;
  spin_unlock(&wlock);
}

// Find the object containing p. Returns its span and index, or NULL.
// The state is read with acquire: a span published while marking runs
// beside the program has its fields and bits set before it.
NO_SANITIZE INLINE mspan *find_object(uintptr_t p, uintptr_t *idxp) {
  if (p - rt_arena_start >= rt_arena_used - rt_arena_start) return NULL;
  mspan *s = rt_pagemap[(p - rt_arena_start) >> PAGE_SHIFT];
  if (!s || __atomic_load_n(&s->state, __ATOMIC_ACQUIRE) != SPAN_INUSE || p < s->base ||
      p >= s->limit)
    return NULL;
  uintptr_t idx = s->cls ? (uintptr_t)(((uint64_t)(p - s->base) * s->divmul) >> 32) : 0;
  if (idx >= s->nelems) return NULL;
  if (!((s->allocbits[idx / 64] >> (idx % 64)) & 1)) return NULL;  // free slot
  *idxp = idx;
  return s;
}

NO_SANITIZE INLINE void mark_ptr(gcw *w, uintptr_t p) {
  uintptr_t idx;
  mspan *s = find_object(p, &idx);
  if (!s) return;
  uint64_t bit = 1ull << (idx % 64);
  uint64_t *mw = &s->markbits[idx / 64];
  if (__atomic_load_n(mw, __ATOMIC_RELAXED) & bit) return;
  if (__atomic_fetch_or(mw, bit, __ATOMIC_RELAXED) & bit) return;
  w->marked_bytes += s->elemsize;
  if (s->kind != RT_ALLOC_NOSCAN) gcw_push(w, s->base + idx * s->elemsize);
}

// ---- write barrier ----

// Mark p's object gray from a goroutine: into the M's queue, which goes to
// the shared list when full and at the second stop.
NO_SANITIZE static void shade(uintptr_t p) {
  uintptr_t idx;
  mspan *s = find_object(p, &idx);
  if (!s) return;
  uint64_t bit = 1ull << (idx % 64);
  uint64_t *mw = &s->markbits[idx / 64];
  if (__atomic_load_n(mw, __ATOMIC_RELAXED) & bit) return;
  if (__atomic_fetch_or(mw, bit, __ATOMIC_RELAXED) & bit) return;
  if (s->kind == RT_ALLOC_NOSCAN) return;
  rt_m *m = getm();
  m->locks++;  // the queue belongs to the M: no switch while it is updated
  wbuf *b = m->wbq;
  if (!b) {
    b = wbuf_get_empty();
    m->wbq = b;
  }
  b->obj[b->n++] = s->base + idx * s->elemsize;
  if (b->n == WBUF_N) {
    m->wbq = NULL;
    wbuf_put_full(b);
  }
  m->locks--;
}

// Shades both the value overwritten and the one stored (the hybrid
// barrier): neither can hide from a mark that runs beside the program.
RT_API RT_PRESERVE_ALL void rt_wb(void **slot, void *new_value) {
  if (!rt_gc_marking) return;
  shade(*(uintptr_t *)slot);
  shade((uintptr_t)new_value);
}

// gc's runtime.atomicwb for pullers outside the standard library
// (runtime/linkname_compat.go), with the default calling convention: rt_wb
// is preserve_all, and a Go declaration of it would give compiled barrier
// calls another convention in one LTO module. Called before a pointer store
// that the caller makes itself, atomically and without a barrier. While a
// concurrent cycle marks, the old and the new pointer are shaded, so a card
// rescan between this call and the store finds new marked already; the
// slot's card is dirtied as a compiled store dirties it.
RT_API void rt_atomicwb(void **slot, void *new_value) {
  if (rt_gc_marking) {
    shade(*(uintptr_t *)slot);
    shade((uintptr_t)new_value);
  }
  rt_card_range(slot, sizeof(void *));
}

// Before a copy of n bytes of pointer words from src over dst. Every word
// is shaded; words that are not pointers find no object.
RT_API RT_PRESERVE_ALL void rt_wb_range(void *dst, const void *src, uintptr_t n) {
  if (!rt_gc_marking) return;
  const uintptr_t *d = dst, *q = src;
  for (uintptr_t i = 0; i < n / WORDSZ; i++) {
    shade(d[i]);
    if (q) shade(q[i]);
  }
}

// A memmove marks no card. A value with pointers moved by one into an object
// the mark has scanned, or into one allocated during the mark (marked, not
// scanned), was left unmarked when its source was overwritten before the
// second stop. No stop comes between the copy and its cards, as between a
// compiled store and its card (a thread stopped there by signal is retried,
// gc_collect_body).
// The program's barrier kind (rt_wb_kind), for the Go runtime's fast paths.
RT_API int32_t rt_wb_kind_get(void) { return *(const volatile uint8_t *)&rt_wb_kind; }

RT_API void rt_wbmove(void *dst, const void *src, uintptr_t n) {
  if (!n) return;
  if (*(const volatile uint8_t *)&rt_wb_kind == RT_WB_NONE) {
    __builtin_memmove(dst, src, n);
    return;
  }
  if (rt_gc_marking) rt_wb_range(dst, src, n);
  __builtin_memmove(dst, src, n);
  rt_card_range(dst, n);
}

void gc_mark_new(void *p) {
  uintptr_t idx;
  mspan *s = find_object((uintptr_t)p, &idx);
  if (s) __atomic_fetch_or(&s->markbits[idx / 64], 1ull << (idx % 64), __ATOMIC_RELAXED);
}

// World stopped: hand every M's queue to the shared list.
static void wb_flush_all(void) {
  for (rt_m *m = sched.allm; m; m = m->alllink) {
    wbuf *b = m->wbq;
    if (!b) continue;
    m->wbq = NULL;
    if (b->n) {
      wbuf_put_full(b);
    } else {
      wbuf_put_empty(b);
    }
  }
}

NO_SANITIZE static void scan_range_w(gcw *w, uintptr_t lo, uintptr_t hi) {
  lo = (lo + WORDSZ - 1) & ~(WORDSZ - 1);
  for (uintptr_t p = lo; p + WORDSZ <= hi; p += WORDSZ) mark_ptr(w, *(uintptr_t *)p);
}

// MARMOT_GCTRACE=3: the roots that keep the most bytes alive. Each root
// word that marks a new object is drained at once (serially) and charged
// what that marked.
typedef struct {
  uintptr_t addr;   // the root word
  uint64_t bytes;
  int64_t goid;     // 0: not a goroutine stack
  uintptr_t pc;     // the frame owning the word (a stack root), 0: unknown
  uintptr_t off;    // from the stack's top
  intptr_t spoff;   // from the saved sp of a stopped goroutine, -1: none
  uintptr_t fpoff;  // below the owning frame's fp, 0: unknown
} root_rec;
RT_NOTPTR static root_rec top_roots[20];
#if RT_ARCH_ARM64
#define CTX_BYTES 160  // the saved context: x19-x28, fp, lr, d8-d15
#else
#define CTX_BYTES 56   // rbp, rbx, r12-r15, return address
#endif
RT_ROOT static rt_g *root_g;  // the goroutine whose stack is being scanned
static void drain_serial(gcw *w);

void gc_root_goroutine(rt_g *g) { root_g = g; }

// The frame owning stack word a of g: the function whose frame pointer is
// the first above a; its pc is the return address saved in the record
// below it (the callee's), found from the saved context's frame chain.
static NOINLINE uintptr_t owner_pc(rt_g *g, uintptr_t a, uintptr_t *ofp) {
  *ofp = 0;
  if (!g) return 0;
  rt_m *me = getm();
  uintptr_t fp, pc;
  if (me && me->curg == g) {
    // The collecting goroutine: its frames are below, from here.
    fp = (uintptr_t)__builtin_frame_address(0);
    pc = 0;
    goto walk;
  }
  if (!g->sp || atomic_load(&g->status) == G_RUNNING) return 0;
#if RT_ARCH_ARM64
  fp = ((uintptr_t *)g->sp)[10], pc = ((uintptr_t *)g->sp)[11];
#elif RT_ARCH_AMD64
  fp = ((uintptr_t *)g->sp)[5], pc = ((uintptr_t *)g->sp)[6];
#else
  fp = 0, pc = 0;
#endif
walk:
  for (int i = 0; i < 256 && fp >= g->stack_lo && fp + 16 <= g->stack_hi; i++) {
    if (a < fp) {
      *ofp = fp;
      return pc;
    }
    pc = ((uintptr_t *)fp)[1];
    uintptr_t up = ((uintptr_t *)fp)[0];
    if (up <= fp) break;
    fp = up;
  }
  return pc;
}

NO_SANITIZE static void scan_range_roots(gcw *w, uintptr_t lo, uintptr_t hi) {
  lo = (lo + WORDSZ - 1) & ~(WORDSZ - 1);
  for (uintptr_t p = lo; p + WORDSZ <= hi; p += WORDSZ) {
    uint64_t before = w->marked_bytes;
    mark_ptr(w, *(uintptr_t *)p);
    if (w->marked_bytes == before) continue;
    drain_serial(w);
    uint64_t got = w->marked_bytes - before;
    int k = 0;
    for (int i = 1; i < 20; i++)
      if (top_roots[i].bytes < top_roots[k].bytes) k = i;
    if (got > top_roots[k].bytes) {
      root_rec r = {p, got, root_g ? root_g->id : 0, 0, 0, -1, 0};
      if (root_g) {
        uintptr_t ofp;
        r.pc = owner_pc(root_g, p, &ofp);
        if (ofp) r.fpoff = ofp - p;
        r.off = root_g->stack_hi - p;
        uintptr_t sp = (uintptr_t)root_g->sp;
        if (sp && p >= sp && atomic_load(&root_g->status) != G_RUNNING) r.spoff = (intptr_t)(p - sp);
      }
      top_roots[k] = r;
    }
  }
}

static void print_roots(void) {
  rt_print("  top roots (bytes marked first from each");
  const uint8_t *tab;
  int64_t tlen;
  uintptr_t base;
  if (rt_pcln(&tab, &tlen, &base)) {
    rt_print("; image base ");  // for atos -l / addr2line on the pcs
    rt_printx(base);
  }
  rt_print("):\n");
  for (int n = 0; n < 20; n++) {
    int k = -1;
    for (int i = 0; i < 20; i++)
      if (top_roots[i].bytes && (k < 0 || top_roots[i].bytes > top_roots[k].bytes)) k = i;
    if (k < 0) break;
    root_rec r = top_roots[k];
    top_roots[k].bytes = 0;
    rt_print("    ");
    rt_printu(r.bytes >> 10);
    rt_print(" KiB from ");
    rt_printx(r.addr);
    if (r.goid) {
      rt_print(" goroutine ");
      rt_printi(r.goid);
      rt_print(" stack top-");
      rt_printu(r.off);
      rt_print(" frame pc ");
      rt_printx(r.pc);
      if (r.fpoff) {
        rt_print(" fp-");
        rt_printu(r.fpoff);
      }
      if (r.spoff >= 0 && r.spoff < CTX_BYTES) {
        rt_print(" (saved context +");  // callee-saved registers at the switch
        rt_printu((uint64_t)r.spoff);
        rt_print(")");
      }
    } else {
      rt_print(" (data segment or registered root)");
    }
    rt_print("\n");
  }
}

// Root scanning runs on the collecting thread, into worker 0.
NO_SANITIZE void gc_scan_range(uintptr_t lo, uintptr_t hi) {
  if (UNLIKELY(gc_trace >= 3)) {
    scan_range_roots(&workers[0], lo, hi);
    return;
  }
  scan_range_w(&workers[0], lo, hi);
}

NO_SANITIZE static void scan_object(gcw *w, uintptr_t obj) {
  mspan *s = rt_pagemap[(obj - rt_arena_start) >> PAGE_SHIFT];
  if (s->kind == RT_ALLOC_CONSERVATIVE) {
    scan_range_w(w, obj, obj + s->elemsize);
  } else if (s->cls) {
    // Small precise object: heap bits.
    uintptr_t w0 = (obj - rt_arena_start) / WORDSZ;
    uintptr_t nw = s->elemsize / WORDSZ;
    const uintptr_t *o = (const uintptr_t *)obj;
    for (uintptr_t i = 0; i < nw;) {
      uintptr_t wd = w0 + i;
      uint64_t bits = rt_heapbits[wd / 64] >> (wd % 64);
      uintptr_t n = 64 - wd % 64;
      if (n > nw - i) {
        n = nw - i;
        bits &= (1ull << n) - 1;
      }
      while (bits) {
        uintptr_t b = (uintptr_t)__builtin_ctzll(bits);
        bits &= bits - 1;
        mark_ptr(w, o[i + b]);
      }
      i += n;
    }
  } else {
    // Large precise object: repeat the element ptrmap.
    uintptr_t ew = s->ptrelem / WORDSZ;
    const uint8_t *pm = s->ptrmap;
    for (uintptr_t e = 0; e < s->ptrcount; e++) {
      const uintptr_t *elem = (const uintptr_t *)(obj + e * s->ptrelem);
      for (uintptr_t i = 0; i < ew; i++)
        if ((pm[i / 8] >> (i % 8)) & 1) mark_ptr(w, elem[i]);
    }
  }
}

// Move the oldest half (at most one buffer) of w's stack to the shared list.
static void share(gcw *w) {
  uintptr_t n = w->len / 2;
  if (n > WBUF_N) n = WBUF_N;
  wbuf *b = wbuf_get_empty();
  __builtin_memcpy(b->obj, w->stk, n * sizeof(uintptr_t));
  b->n = n;
  __builtin_memmove(w->stk, w->stk + n, (w->len - n) * sizeof(uintptr_t));
  w->len -= n;
  wbuf_put_full(b);
}

INLINE void cpu_relax(void) {
#if RT_ARCH_ARM64
  __asm__ volatile("yield");
#elif RT_ARCH_AMD64
  __asm__ volatile("pause");
#endif  // wasm: one thread, nothing to wait for
}

// Drain until global termination. Single-worker phases just drain.
static void drain_parallel(gcw *w) {
  for (;;) {
    uint32_t k = 0;
    // Objects popped from the stack pass through a small FIFO and are
    // prefetched on entry, so their cache misses overlap.
    uintptr_t pf[8];
    uint32_t ph = 0, pn = 0;
    while (w->len > 0 || pn > 0) {
      if (w->len > 0 && pn < 8) {
        uintptr_t o = w->stk[--w->len];
        __builtin_prefetch((const void *)o);
        pf[(ph + pn) & 7] = o;
        pn++;
        continue;
      }
      uintptr_t o = pf[ph];
      ph = (ph + 1) & 7;
      pn--;
      scan_object(w, o);
      w->nscan++;
      // Share half the stack when someone is idle and nothing is queued.
      if ((++k & 31) == 0 && w->len > 4 && atomic_load_explicit(&wnidle, memory_order_relaxed) > 0 &&
          !atomic_load_explicit(&wfull, memory_order_relaxed))
        share(w);
    }
    wbuf *b = wbuf_get_full();
    if (b) {
      while (w->cap < w->len + b->n) gcw_grow(w);
      __builtin_memcpy(w->stk + w->len, b->obj, b->n * sizeof(uintptr_t));
      w->len += b->n;
      wbuf_put_empty(b);
      continue;
    }
    if (atomic_load(&wactive) == 1 && !atomic_load(&wfull)) return;  // alone: nobody holds work
    if (atomic_load(&wdone)) return;
    if (atomic_fetch_add(&wnidle, 1) + 1 == atomic_load(&wactive) && !atomic_load(&wfull)) {
      // Last worker to go idle with nothing queued: marking is done.
      atomic_store(&wdone, 1);
      atomic_fetch_add(&wwork_gen, 1);
      os_futex_wake(&wwork_gen, true);
      return;
    }
    for (uint32_t spins = 0;; spins++) {
      if (atomic_load(&wdone)) return;
      if (atomic_load(&wfull)) {
        atomic_fetch_sub(&wnidle, 1);
        break;
      }
      if (atomic_load(&wnidle) == atomic_load(&wactive) && !atomic_load(&wfull)) {
        atomic_store(&wdone, 1);
        atomic_fetch_add(&wwork_gen, 1);
        os_futex_wake(&wwork_gen, true);
        return;
      }
      if (spins < gc_spin) {
        cpu_relax();
      } else {
        uint32_t g = atomic_load(&wwork_gen);
        atomic_fetch_add(&wsleeping, 1);
        if (!atomic_load(&wfull) && !atomic_load(&wdone)) os_futex_wait(&wwork_gen, g, 200000);
        atomic_fetch_sub(&wsleeping, 1);
        spins = gc_spin / 2;
      }
    }
  }
}

// One worker, no helpers: the stack loop of drain_parallel without sharing
// or termination detection.
static void drain_serial(gcw *w) {
  uintptr_t pf[8];
  uint32_t ph = 0, pn = 0;
  for (;;) {
  while (w->len > 0 || pn > 0) {
    if (w->len > 0 && pn < 8) {
      uintptr_t o = w->stk[--w->len];
      __builtin_prefetch((const void *)o);
      pf[(ph + pn) & 7] = o;
      pn++;
      continue;
    }
    uintptr_t o = pf[ph];
    ph = (ph + 1) & 7;
    pn--;
    scan_object(w, o);
    w->nscan++;
  }
  // Barrier queues handed over while marking ran beside the program.
  wbuf *b = wbuf_get_full();
  if (!b) return;
  while (w->cap < w->len + b->n) gcw_grow(w);
  __builtin_memcpy(w->stk + w->len, b->obj, b->n * sizeof(uintptr_t));
  w->len += b->n;
  wbuf_put_empty(b);
  }
}

// Parallel marking and sweeping (helper threads, work sharing) are linked
// only into programs that call gc_parallel_enable: rt_go does (a program
// with one goroutine collects serially), and so does
// rt_gc_parallel_enable, which a driver can force with -u. Until then the
// collector drains alone and gc_nhelpers stays 0.
RT_DATA static void (*drain_fn)(gcw *) = drain_serial;
RT_DATA static void (*helpers_init_fn)(void);

// Single-threaded drain (finalizer marking); no phase is open.
static void drain(void) {
  atomic_store(&wactive, 1);
  atomic_store(&wdone, 0);
  drain_fn(&workers[0]);
}

enum { PHASE_MARK = 0, PHASE_SWEEP = 1 };
RT_DATA static _Atomic int32_t gc_phase;
static void sweep_worker(void);

static void gc_helper(void *arg) {
  gcw *w = arg;
  uint32_t seen = 0;
  for (;;) {
    uint32_t g;
    while ((g = atomic_load(&helper_gen)) == seen) os_futex_wait(&helper_gen, seen, -1);
    if (trace_on()) trace_wake_record(&(trace_why){.cause = WAKE_GC});
    seen = g;
    atomic_fetch_add(&phase_joined, 1);
    if (atomic_load(&phase_open)) {
      if (atomic_load(&gc_phase) == PHASE_SWEEP) {
        sweep_worker();
      } else {
        atomic_fetch_add(&wactive, 1);
        if (!atomic_load(&wdone)) drain_parallel(w);
      }
    }
    atomic_fetch_sub(&phase_joined, 1);
  }
}

static void helpers_init(void) {
  RT_DATA static bool started;  // gc_nhelpers may be 0 from serial collections before
  if (started) return;
  started = true;
  bool ok;
  int64_t n = rt_atoi(rt_getenv("MARMOT_GCPROCS"), &ok);
  if (!ok || n < 1) {
    // Half the processors, at most 4 workers: most of the speedup for a
    // modest CPU cost on a shared machine.
    n = atomic_load(&sched.nprocs);
    int32_t c = os_ncpu();
    if (n > c) n = c;
    n = n / 2;
    if (n < 1) n = 1;
    if (n > 4) n = 4;
  }
  if (n > MAX_GCWORKERS) n = MAX_GCWORKERS;
  int64_t sp = rt_atoi(rt_getenv("MARMOT_GCSPIN"), &ok);
  if (ok && sp >= 0) gc_spin = (uint32_t)sp;
  gc_nhelpers = 0;
  for (int32_t i = 1; i < n; i++) {
    if (!os_thread_create(gc_helper, &workers[i], 256 << 10)) break;
    gc_nhelpers++;
  }
}

// Open a phase and wake the helpers; they join if they arrive in time.
static void helpers_start(int32_t phase, int32_t nh) {
  atomic_store(&gc_phase, phase);
  atomic_store(&phase_open, 1);
  atomic_fetch_add(&helper_gen, 1);
  os_futex_wake(&helper_gen, true);
}

// Close the phase: helpers that joined finish quickly (the work is done);
// helpers that arrive later see it closed and go back to sleep.
static void helpers_wait(void) {
  atomic_store(&phase_open, 0);
  while (atomic_load(&phase_joined) > 0) cpu_relax();
}

// Drain the heap graph from worker 0's stack with all helpers.
static void mark_parallel(void) {
  int32_t nh = gc_nhelpers;
  // Small heaps are not worth waking the helpers for. Marking work follows
  // the live data, so the size that survived the last collection decides,
  // not heap_live (which counts the garbage of this cycle too).
  if (last_live < (2u << 20) || workers[0].len == 0) nh = 0;
  atomic_store(&wactive, 1);
  atomic_store(&wnidle, 0);
  atomic_store(&wdone, 0);
  if (nh > 0) helpers_start(PHASE_MARK, nh);
  drain_fn(&workers[0]);
  // The collector may return without wdone when it finished alone; helpers
  // that joined after that must see marking as done, or they wait for work
  // forever while helpers_wait waits for them.
  atomic_store(&wdone, 1);
  if (nh > 0) {
    atomic_fetch_add(&wwork_gen, 1);
    os_futex_wake(&wwork_gen, true);
    helpers_wait();
  }
}

static bool is_marked(uintptr_t p) {
  uintptr_t idx;
  mspan *s = find_object(p, &idx);
  return !s || ((s->markbits[idx / 64] >> (idx % 64)) & 1);
}

static void set_marked(uintptr_t p) {
  uintptr_t idx;
  mspan *s = find_object(p, &idx);
  if (s) s->markbits[idx / 64] |= 1ull << (idx % 64);
}

// ---- weak pointers ----
//
// Registered slots hold object addresses that do not keep the object alive.
// After marking, including what objects with pending finalizers point to,
// and before those objects are queued (gc order: a weak pointer to an object
// that is only alive for its own finalizer reads nil, one to an object its
// finalizer can reach stays valid), every slot whose object is unmarked is
// zeroed and dropped. A slot in heap memory
// that is itself unreachable is dropped without a write. Open addressing on
// the slot address; deleted entries are tombstones (1).

RT_DATA static rt_spin weak_lock;
RT_ROOT static uintptr_t *weak_tab;
RT_NOTPTR static uintptr_t weak_cap, weak_used, weak_live;

static uintptr_t weak_hash(uintptr_t a) { return (uintptr_t)rt_hash_u64(a, 0x77656b); }

static void weak_insert_raw(uintptr_t slot) {
  uintptr_t i = weak_hash(slot) & (weak_cap - 1);
  while (weak_tab[i] > 1) i = (i + 1) & (weak_cap - 1);
  if (weak_tab[i] == 0) weak_used++;
  weak_tab[i] = slot;
  weak_live++;
}

static void weak_grow(void) {
  uintptr_t ocap = weak_cap, *otab = weak_tab;
  weak_cap = weak_live * 4 > 1024 ? weak_live * 4 : 1024;
  uintptr_t c = 1;
  while (c < weak_cap) c <<= 1;
  weak_cap = c;
  weak_tab = os_map(rt_mulsize(weak_cap, sizeof *weak_tab));
  if (!weak_tab) rt_throw("out of memory (weak pointer table)");
  weak_used = weak_live = 0;
  for (uintptr_t i = 0; i < ocap; i++)
    if (otab[i] > 1) weak_insert_raw(otab[i]);
  if (otab) os_unmap(otab, ocap * sizeof *otab);
}

RT_API void rt_gc_weak_register(uintptr_t *slot) {
  SNAP_TAINT("a weak pointer");
  spin_lock(&weak_lock);
  if ((weak_used + 1) * 2 > weak_cap) weak_grow();
  uintptr_t a = (uintptr_t)slot, i = weak_hash(a) & (weak_cap - 1);
  for (;;) {
    if (weak_tab[i] == a) break;  // already registered
    if (weak_tab[i] == 0) {
      weak_insert_raw(a);
      break;
    }
    i = (i + 1) & (weak_cap - 1);
  }
  spin_unlock(&weak_lock);
}

RT_API void rt_gc_weak_unregister(uintptr_t *slot) {
  spin_lock(&weak_lock);
  if (weak_cap) {
    uintptr_t a = (uintptr_t)slot, i = weak_hash(a) & (weak_cap - 1);
    while (weak_tab[i] != 0) {
      if (weak_tab[i] == a) {
        weak_tab[i] = 1;
        weak_live--;
        break;
      }
      i = (i + 1) & (weak_cap - 1);
    }
  }
  spin_unlock(&weak_lock);
}

// The collector stops the world, so a load outside a collection is safe as
// is: the value then sits in a register or on the stack, which the next
// collection scans.
// While marking runs beside the program the object is shaded: a strong
// pointer made from a weak one must keep the object alive this cycle.
RT_API void *rt_gc_weak_load(uintptr_t *slot) {
  uintptr_t p = __atomic_load_n(slot, __ATOMIC_ACQUIRE);
  if (UNLIKELY(rt_gc_marking) && p) shade(p);
  return (void *)p;
}

static bool is_marked(uintptr_t p);

// World stopped, marking done (finalizer referents too), finalizers not yet
// queued.
static void weak_clear(void) {
  for (uintptr_t i = 0; i < weak_cap; i++) {
    uintptr_t a = weak_tab[i];
    if (a <= 1) continue;
    if (!is_marked(a)) {  // the slot's own memory is garbage
      weak_tab[i] = 1;
      weak_live--;
      continue;
    }
    uintptr_t obj = *(uintptr_t *)a;
    if (obj && !is_marked(obj)) {
      *(uintptr_t *)a = 0;
      weak_tab[i] = 1;
      weak_live--;
    }
  }
}

// ---- package variable maps (MARMOT_GCVARS=1 builds) ----
//
// The compiler emits a record for each pointerful package variable of 8 to
// 4096 words (not all pointers): bit i of bits (LSB first, as type gcdata)
// is set when word i may hold a pointer. The records come in any order;
// the first collection sorts them by address. Data outside every record is
// scanned conservatively, as before.
typedef struct {
  uintptr_t addr;
  uint64_t nwords;
  const uint8_t *bits;
} gcvar;
RT_ROOT static gcvar *gv;
RT_NOTPTR static uintptr_t ngv;
RT_DATA static bool gv_ready;

static void gcvars_sift(gcvar *a, uintptr_t i, uintptr_t n) {
  for (;;) {
    uintptr_t c = 2 * i + 1;
    if (c >= n) return;
    if (c + 1 < n && a[c + 1].addr > a[c].addr) c++;
    if (a[c].addr <= a[i].addr) return;
    gcvar t = a[i];
    a[i] = a[c];
    a[c] = t;
    i = c;
  }
}

// Sorted in place (heapsort: no allocation, the world is stopped); records
// of dead variables (address 0) and any overlapping a previous one are
// dropped, so their memory stays conservative.
static void gcvars_init(void) {
  gv_ready = true;
  uintptr_t bytes = 0;
  gv = (gcvar *)os_gcvars(&bytes);
  ngv = gv ? bytes / sizeof(gcvar) : 0;
  for (uintptr_t i = ngv / 2; i-- > 0;) gcvars_sift(gv, i, ngv);
  for (uintptr_t n = ngv; n > 1; n--) {
    gcvar t = gv[0];
    gv[0] = gv[n - 1];
    gv[n - 1] = t;
    gcvars_sift(gv, 0, n - 1);
  }
  uintptr_t k = 0, end = 0;
  for (uintptr_t i = 0; i < ngv; i++) {
    if (!gv[i].addr || !gv[i].bits || (gv[i].addr & (WORDSZ - 1)) || gv[i].addr < end) continue;
    gv[k++] = gv[i];
    end = gv[i].addr + gv[i].nwords * WORDSZ;
  }
  ngv = k;
}

// [lo, hi): records precisely by their bits, the rest conservatively.
NO_SANITIZE static void scan_data_segment(void *vlo, void *vhi) {
  uintptr_t lo = (uintptr_t)vlo, hi = (uintptr_t)vhi;
  if (UNLIKELY(!gv_ready)) gcvars_init();
  // The first record that ends after lo.
  uintptr_t a = 0, b = ngv;
  while (a < b) {
    uintptr_t m = (a + b) / 2;
    if (gv[m].addr + gv[m].nwords * WORDSZ <= lo)
      a = m + 1;
    else
      b = m;
  }
  for (uintptr_t i = a; i < ngv && lo < hi; i++) {
    uintptr_t s = gv[i].addr, e = s + gv[i].nwords * WORDSZ;
    if (s >= hi) break;
    if (s > lo) gc_scan_range(lo, s);
    uintptr_t from = s > lo ? s : lo, to = e < hi ? e : hi;
    for (uintptr_t p = (from + WORDSZ - 1) & ~(uintptr_t)(WORDSZ - 1); p + WORDSZ <= to; p += WORDSZ) {
      uintptr_t k = (p - s) / WORDSZ;
      if ((gv[i].bits[k / 8] >> (k % 8)) & 1) gc_scan_range(p, p + WORDSZ);
    }
    lo = to;
  }
  if (lo < hi) gc_scan_range(lo, hi);
}

// ---- cards ----

// The heap's cards, cleared at the first stop of a concurrent cycle; every
// pointer store into the heap after that dirties its card.
static void cards_clear(void) {
  if (!rt_card_table) return;
  uintptr_t a = rt_arena_start >> RT_CARD_SHIFT, b = (rt_arena_used + (1u << RT_CARD_SHIFT) - 1) >> RT_CARD_SHIFT;
  if (b - a > RT_CARD_MASK) {  // a heap over 64 GiB covers the whole table
    __builtin_memset(rt_card_table, 0xff, RT_CARD_MASK + 1);
    return;
  }
  uintptr_t lo = a & RT_CARD_MASK, hi = b & RT_CARD_MASK;
  if (lo <= hi) {
    __builtin_memset(rt_card_table + lo, 0xff, hi - lo);
  } else {
    __builtin_memset(rt_card_table + lo, 0xff, RT_CARD_MASK + 1 - lo);
    __builtin_memset(rt_card_table, 0xff, hi);
  }
}

// The marked objects a store changed while marking ran beside the program,
// into the mark: every small object that overlaps [lo, hi) whole (so the
// compiler may mark the card of any word of a small object it stores into),
// and the pointer words in [lo, hi) of a large one. *last is the small
// object scanned last: consecutive dirty cards scan an object once.
NO_SANITIZE static void scan_card(gcw *w, uintptr_t lo, uintptr_t hi, uintptr_t *last) {
  uintptr_t p = lo;
  while (p < hi) {
    mspan *s = rt_pagemap[(p - rt_arena_start) >> PAGE_SHIFT];
    if (!s || s->state != SPAN_INUSE || s->kind == RT_ALLOC_NOSCAN || p < s->base || p >= s->limit) {
      p = (p & ~(PAGE_SIZE - 1)) + PAGE_SIZE;
      continue;
    }
    uintptr_t idx = s->cls ? (uintptr_t)(((uint64_t)(p - s->base) * s->divmul) >> 32) : 0;
    if (idx >= s->nelems) {
      p = s->limit;
      continue;
    }
    uintptr_t obj = s->base + idx * s->elemsize, end = obj + s->elemsize;
    bool live = ((s->allocbits[idx / 64] >> (idx % 64)) & 1) && ((s->markbits[idx / 64] >> (idx % 64)) & 1);
    if (s->cls) {
      if (live && obj != *last) {
        scan_object(w, obj);
        *last = obj;
      }
      p = end;
      continue;
    }
    if (end > hi) end = hi;
    if (live) {
      for (uintptr_t q = p; q + WORDSZ <= end; q += WORDSZ) {
        bool ptr;
        if (s->kind == RT_ALLOC_CONSERVATIVE) {
          ptr = true;
        } else {
          uintptr_t e = (q - obj) / s->ptrelem, i = ((q - obj) % s->ptrelem) / WORDSZ;
          ptr = e < s->ptrcount && ((s->ptrmap[i / 8] >> (i % 8)) & 1);
        }
        if (ptr) mark_ptr(w, *(uintptr_t *)q);
      }
    }
    p = end;
  }
}

static uint64_t cards_scanned;  // dirty heap cards found at the last second stop (trace)

static void scan_dirty_cards(void) {
  cards_scanned = 0;
  if (!rt_card_table) return;
  gcw *w = &workers[0];
  uintptr_t last = 0;
  uintptr_t a = rt_arena_start >> RT_CARD_SHIFT, b = (rt_arena_used + (1u << RT_CARD_SHIFT) - 1) >> RT_CARD_SHIFT;
  for (uintptr_t i = a; i < b; i++) {
    if (rt_card_table[i & RT_CARD_MASK]) continue;
    cards_scanned++;
    uintptr_t lo = i << RT_CARD_SHIFT, hi = lo + ((uintptr_t)1 << RT_CARD_SHIFT);
    if (lo < rt_arena_start) lo = rt_arena_start;
    if (hi > rt_arena_used) hi = rt_arena_used;
    scan_card(w, lo, hi, &last);
  }
}

// Every root into worker 0's stack; mark_parallel drains it.
static void scan_roots(void) {
  gcw *w = &workers[0];
  os_data_segments(scan_data_segment);
  for (int32_t i = 0; i < nroots; i++) gc_scan_range(roots[i].lo, roots[i].hi);
  sched_scan_roots(gc_scan_range);
  void (*ts)(void (*)(uintptr_t, uintptr_t)) = __atomic_load_n(&hook_timers_scan, __ATOMIC_ACQUIRE);
  if (ts) ts(gc_scan_range);
  regions_scan_roots(gc_scan_range);
  for (uintptr_t i = 0; i < finqlen; i++) mark_ptr(w, finq[i].obj);
  if (UNLIKELY(rt_poison)) poison_gc(set_marked);
}

static void mark_roots(void) {
  scan_roots();
  mark_parallel();
}

// Marks what unreachable objects with a finalizer point to (not the objects
// themselves). Before weak_clear, as gc marks them during the mark: a weak
// pointer to an object kept alive by a pending finalizer stays valid.
static void mark_finalizer_referents(void) {
  if (!finlen) return;
  gcw *w = &workers[0];
  for (uintptr_t i = 0; i < fincap; i++) {
    uintptr_t obj = fintab[i].obj;
    if (obj <= 1 || fintab[i].cleanup || is_marked(obj)) continue;
    uintptr_t idx;
    mspan *s = find_object(obj, &idx);
    if (s && s->kind != RT_ALLOC_NOSCAN) {
      scan_object(w, s->base + idx * s->elemsize);
      drain();
    }
  }
}

// After weak_clear: objects with a finalizer or cleanup that are still
// unmarked are unreachable. Queue them; the queue keeps them alive until
// their function ran. A cleanup's object has its referents marked only
// now, after all of them were queued, so cleanups on a cycle all run.
static bool queue_finalizers(void) {
  bool queued = false;
  if (!finlen) return false;
  uintptr_t first = finqlen;
  for (uintptr_t i = 0; i < fincap; i++) {
    uintptr_t obj = fintab[i].obj;
    if (obj <= 1 || is_marked(obj)) continue;
    finq_push(obj, fintab[i].fn, fintab[i].cleanup);
    set_marked(obj);
    fintab[i].obj = 1;
    fintab[i].fn = NULL;
    fintab[i].cleanup = 0;
    finlen--;
    queued = true;
  }
  gcw *w = &workers[0];
  for (uintptr_t i = first; i < finqlen; i++) {
    if (!finq[i].cleanup) continue;
    uintptr_t idx;
    mspan *s = find_object(finq[i].obj, &idx);
    if (s && s->kind != RT_ALLOC_NOSCAN) {
      scan_object(w, s->base + idx * s->elemsize);
      drain();
    }
  }
  return queued;
}

// ---- goroutine data without cards ----
//
// Compiled code stores a *runtime.g or *runtime.sudog without a card
// (rt_gc_sudogs). A g stays in its goroutine's slot for the life of the
// process, and a sudog is reachable from a heap object only while its
// goroutine holds it on its stack, its free list (g.sudogcache, chained by
// next) or its select list (g.waiting, chained by waitlink). The second
// stop scans slots and stacks again with the roots; here it walks the two
// lists, marking every entry whether or not the entry before it was
// already marked (a marked entry's link may have changed without a card).
static uintptr_t sg_gcache, sg_gwait, sg_next, sg_link;

// First stops of a concurrent cycle retried because a thread was stopped by
// signal between calls, and cycles that marked with the world stopped for it.
RT_DATA uint64_t gc_sigstop_retries, gc_sigstop_fallbacks;
// Cycles that marked with the world stopped for a goroutine parked by
// asynchronous preemption (preempt.c).
RT_DATA uint64_t gc_async_fallbacks;
static bool sg_set;

RT_API void rt_gc_sudogs(uintptr_t gcache, uintptr_t gwaiting, uintptr_t snext, uintptr_t swaitlink) {
  sg_gcache = gcache;
  sg_gwait = gwaiting;
  sg_next = snext;
  sg_link = swaitlink;
  sg_set = true;
}

NO_SANITIZE static void sg_chain(uintptr_t p, uintptr_t off) {
  for (uint32_t n = 0; p && n < (1u << 24); n++) {
    if (!rt_heap_object((void *)p)) return;
    mark_ptr(&workers[0], p);
    p = *(uintptr_t *)(p + off);
  }
}

NO_SANITIZE static void sg_walk(void *v) {
  uintptr_t g = (uintptr_t)v;
  if (!rt_heap_object(v)) return;
  mark_ptr(&workers[0], g);
  sg_chain(*(uintptr_t *)(g + sg_gcache), sg_next);
  sg_chain(*(uintptr_t *)(g + sg_gwait), sg_link);
}

// ---- stack map check (MARMOT_STACKMAPS_CHECK=1) ----

// After the mark: each word a stack map rule left out whose object is still
// unmarked (nothing else keeps it) is reported (the first 16 per cycle) and
// marked, so the program goes on as with conservative frames.
static void stackmap_check(void) {
  gcw *w = &workers[0];
  uint32_t shown = 0, kept = 0;
  const uint8_t *tab;
  int64_t tlen;
  uintptr_t base = 0;
  rt_pcln(&tab, &tlen, &base);
  for (uint32_t i = 0; i < sm_nex; i++) {
    sm_excl *e = &sm_ex[i];
    uintptr_t idx;
    mspan *s = find_object(e->val, &idx);
    if (!s || ((s->markbits[idx / 64] >> (idx % 64)) & 1)) continue;
    kept++;
    if (shown++ < 16) {
      rt_print("stackmaps check: ");
      rt_print(e->rule == 1   ? "a word outside the frame's map"
           : e->rule == 3 ? "a word of a stack object no kept word reached"
                          : "a word in a save area the caller's map skips");
      rt_print(" keeps an object nothing else does: pc ");
      rt_printx(e->pc);
      rt_print(" (offset ");
      rt_printx(e->pc - base);
      rt_print(" from image base ");
      rt_printx(base);
      rt_print("), word at fp-");
      rt_printu(e->fpoff);
      rt_print(", object ");
      rt_printx(s->base + idx * s->elemsize);
      rt_print(" size ");
      rt_printu(s->elemsize);
      rt_print("\n");
    }
    mark_ptr(w, e->val);
  }
  if (kept) {
    drain();
    rt_print("stackmaps check: ");
    rt_printu(kept);
    rt_print(" objects kept only by words the maps leave out\n");
  }
  sm_nex = 0;
}

// ---- verify mode (MARMOT_GC_VERIFY=1) ----
//
// After the mark and before weak pointers and finalizers, the mark bits are
// saved and the heap is marked again from the roots with the world stopped.
// An object marked now but not before was reachable and would have been
// freed: with concurrent marking that is a store the write barrier missed.
// Each such object is printed with a heap word that points into it, then
// the collector stops the program. The two marks are merged either way.
RT_DATA static int gc_verify;
RT_NOTPTR static uintptr_t verify_drop;    // tests: unmark this object after the mark
RT_DATA static bool verify_expect_miss;  // tests: report misses without stopping
RT_DATA uint64_t gc_verify_missed;       // objects found unmarked, over all cycles

void gc_verify_drop(void *p, bool expect_miss) {
  verify_drop = (uintptr_t)p;
  verify_expect_miss = expect_miss;
}

// A marked heap object with a word pointing into [obj, obj+size), or 0.
NO_SANITIZE static uintptr_t verify_referrer(uintptr_t obj, uintptr_t size, uintptr_t *at) {
  for (int32_t i = 0; i < nallspans; i++) {
    mspan *s = allspans[i];
    if (s->kind == RT_ALLOC_NOSCAN) continue;
    for (uint32_t k = 0; k < s->nelems; k++) {
      if (!((s->markbits[k / 64] >> (k % 64)) & 1)) continue;
      uintptr_t o = s->base + (uintptr_t)k * s->elemsize;
      for (uintptr_t w = o; w + WORDSZ <= o + s->elemsize; w += WORDSZ) {
        uintptr_t v = *(uintptr_t *)w;
        if (v - obj < size && o != obj) {
          *at = w;
          return o;
        }
      }
    }
  }
  return 0;
}

// The first root word pointing into [obj, obj + size), from the same root
// ranges as scan_roots, for a report. The object is kept as its complement,
// so the search does not find this copy.
RT_NOTPTR static uintptr_t vr_nobj, vr_size, vr_at;
RT_ROOT static rt_g *vr_g;
NO_SANITIZE static void vr_range(uintptr_t lo, uintptr_t hi) {
  lo = (lo + WORDSZ - 1) & ~(uintptr_t)(WORDSZ - 1);
  for (uintptr_t p = lo; p + WORDSZ <= hi && !vr_at; p += WORDSZ) {
    if (*(uintptr_t *)p - ~vr_nobj < vr_size) {
      vr_at = p;
      vr_g = root_g;
    }
  }
}
static void vr_segment(void *lo, void *hi) { vr_range((uintptr_t)lo, (uintptr_t)hi); }

static void verify_root(uintptr_t obj, uintptr_t size) {
  vr_nobj = ~obj;
  vr_size = size;
  vr_at = 0;
  const char *what = "data";
  os_data_segments(vr_segment);
  if (!vr_at) {
    what = "root range";
    for (int32_t i = 0; i < nroots; i++) vr_range(roots[i].lo, roots[i].hi);
  }
  if (!vr_at) {
    what = "goroutine";
    sched_scan_roots(vr_range);
  }
  if (!vr_at) {
    what = "timers or regions";
    void (*ts)(void (*)(uintptr_t, uintptr_t)) = __atomic_load_n(&hook_timers_scan, __ATOMIC_ACQUIRE);
    if (ts) ts(vr_range);
    regions_scan_roots(vr_range);
  }
  if (!vr_at) {
    rt_print(" from a root not found again");
    return;
  }
  rt_print(" from a root: ");
  rt_print(what);
  rt_print(" word ");
  rt_printx(vr_at);
  if (vr_g) {
    rt_print(" of goroutine ");
    rt_printu(vr_g->id);
  }
}

static void verify_report(mspan *s, uint32_t k) {
  uintptr_t obj = s->base + (uintptr_t)k * s->elemsize;
  rt_print("gc verify: missed object ");
  rt_printx(obj);
  rt_print(" size=");
  rt_printu(s->elemsize);
  rt_print(" kind=");
  rt_printu(s->kind);
  rt_print(" span=");
  rt_printx(s->base);
  uintptr_t at = 0, ref = verify_referrer(obj, s->elemsize, &at);
  if (ref) {
    mspan *rs = rt_pagemap[(ref - rt_arena_start) >> PAGE_SHIFT];
    rt_print(" from object ");
    rt_printx(ref);
    rt_print(" (size=");
    rt_printu(rs->elemsize);
    rt_print(" kind=");
    rt_printu(rs->kind);
    rt_print(") word +");
    rt_printu(at - ref);
  } else {
    verify_root(obj, s->elemsize);
  }
  rt_print("\n");
}

static void verify_mark(void) {
  if (verify_drop) {
    uintptr_t idx;
    mspan *s = find_object(verify_drop, &idx);
    if (s) s->markbits[idx / 64] &= ~(1ull << (idx % 64));
    verify_drop = 0;
  }
  uintptr_t nw = 0;
  for (int32_t i = 0; i < nallspans; i++) nw += (allspans[i]->nelems + 63) / 64;
  if (!nw) return;
  uint64_t *saved = os_map(rt_mulsize(nw, 8));
  uint64_t *q = saved;
  for (int32_t i = 0; i < nallspans; i++) {
    mspan *s = allspans[i];
    uint32_t n = (s->nelems + 63) / 64;
    __builtin_memcpy(q, s->markbits, n * 8);
    __builtin_memset(s->markbits, 0, n * 8);
    q += n;
  }
  mark_roots();
  uint64_t missed = 0;
  q = saved;
  for (int32_t i = 0; i < nallspans; i++) {
    mspan *s = allspans[i];
    uint32_t n = (s->nelems + 63) / 64;
    for (uint32_t w = 0; w < n; w++) {
      uint64_t miss = s->markbits[w] & ~q[w];
      while (miss) {
        uint32_t b = (uint32_t)__builtin_ctzll(miss);
        miss &= miss - 1;
        if (missed++ < 8) verify_report(s, w * 64 + b);
      }
    }
    q += n;
  }
  // Merged after all reports, so the referrer search reads the fresh mark.
  q = saved;
  for (int32_t i = 0; i < nallspans; i++) {
    mspan *s = allspans[i];
    uint32_t n = (s->nelems + 63) / 64;
    for (uint32_t w = 0; w < n; w++) s->markbits[w] |= q[w];
    q += n;
  }
  os_unmap(saved, nw * 8);
  gc_verify_missed += missed;
  if (missed && !verify_expect_miss) rt_throw("gc verify: reachable objects were left unmarked");
}

// ---- sweeping ----

// Sweeping runs in two passes. The parallel pass turns mark bits into
// allocation bits span by span (spans are independent). The serial pass
// frees empty spans and rebuilds the central lists, which is cheap.
#define SWEEP_BATCH 128
RT_DATA static _Atomic int32_t sweep_next;
RT_DATA static _Atomic uint64_t sweep_freed_bytes, sweep_freed_objs;

static void sweep_span(mspan *s, uint64_t *fb, uint64_t *fo) {
  uint32_t nw = (s->nelems + 63) / 64;
  uintptr_t freed = 0, live = 0;
  for (uint32_t w = 0; w < nw; w++) {
    freed += popcount64(s->allocbits[w] & ~s->markbits[w]);
    live += popcount64(s->markbits[w]);
  }
  *fb += freed * s->elemsize;
  *fo += freed;
#if RT_RACE
  // The race runtime forgets the accesses to each freed object, so the
  // next object at that address does not race with the old one.
  for (uint32_t w = 0; freed && w < nw; w++) {
    for (uint64_t f = s->allocbits[w] & ~s->markbits[w]; f; f &= f - 1) {
      uintptr_t i = (uintptr_t)w * 64 + (uintptr_t)__builtin_ctzll(f);
      race_free((void *)(s->base + i * s->elemsize), s->elemsize);
    }
  }
#endif
  uint64_t *t = s->allocbits;
  s->allocbits = s->markbits;
  s->markbits = t;
  __builtin_memset(t, 0, nw * 8);
  s->freeindex = 0;
  s->alloc_cache = 0;
  s->swept_live = (uint32_t)live;
}

static void sweep_worker(void) {
  uint64_t fb = 0, fo = 0;
  for (;;) {
    int32_t i = atomic_fetch_add(&sweep_next, SWEEP_BATCH);
    if (i >= nallspans) break;
    int32_t end = i + SWEEP_BATCH < nallspans ? i + SWEEP_BATCH : nallspans;
    for (int32_t j = i; j < end; j++) sweep_span(allspans[j], &fb, &fo);
  }
  atomic_fetch_add(&sweep_freed_bytes, fb);
  atomic_fetch_add(&sweep_freed_objs, fo);
}

// ---- deferred sweep (MARMOT_GC_CONC, cycles the program did not force) ----
//
// The second stop of such a cycle sweeps nothing: it links every span into
// the unswept list of its class (sweep_defer), and the cycle's goroutine
// sweeps them after the world starts, off its P (sweep_background). An
// allocation that finds no free span of its class sweeps unswept spans of
// that class first (mcache_refill), and one that would grow the heap sweeps
// everything left (page_alloc): the heap does not grow while garbage waits.
// gc_mu stays held until the sweep ends, so no cycle starts with spans
// unswept (marking needs clear mark bits), and runtime.GC, ReadMemStats and
// SetMemoryLimit see the swept heap.
RT_ROOT mspan *unswept[NUM_SPANCLASS + 1];
RT_DATA _Atomic bool sweep_deferred;
static int64_t bgsweep_ns;  // the last background sweep (trace)
RT_DATA _Atomic int32_t gc_sweep_hold;  // tests: the background sweep waits while set

// sweep_span for a span swept while the program runs: the new allocation
// bits are written over the old ones in place, a word at a time, so a
// lock-free reader (rt_heap_object) finds a live object's bit set in
// whichever word it reads. Swapping the arrays and clearing the old one, as
// sweep_span does with the world stopped, could show it a cleared word.
static void sweep_span_running(mspan *s, uint64_t *fb, uint64_t *fo) {
  uint32_t nw = (s->nelems + 63) / 64;
  uintptr_t freed = 0, live = 0;
  for (uint32_t w = 0; w < nw; w++) {
    uint64_t a = s->allocbits[w], mk = s->markbits[w];
    freed += popcount64(a & ~mk);
    live += popcount64(mk);
#if RT_RACE
    for (uint64_t f = a & ~mk; f; f &= f - 1) {
      uintptr_t i = (uintptr_t)w * 64 + (uintptr_t)__builtin_ctzll(f);
      race_free((void *)(s->base + i * s->elemsize), s->elemsize);
    }
#endif
    __atomic_store_n(&s->allocbits[w], mk, __ATOMIC_RELAXED);
    s->markbits[w] = 0;
  }
  *fb += freed * s->elemsize;
  *fo += freed;
  s->freeindex = 0;
  s->alloc_cache = 0;
  s->swept_live = (uint32_t)live;
}

void sweep_unswept(mspan *s) {
  uint64_t fb = 0, fo = 0;
  sweep_span_running(s, &fb, &fo);
  s->unswept = 0;
  if (s->swept_live == 0) {
    span_free(s);
  } else if (s->cls) {
    s->needzero = 1;
    central_put(s);
  }
  if (fb) atomic_fetch_sub(&heap_live, fb);
  if (fo) atomic_fetch_add(&stat_frees, fo);
}

// Sweep up to n unswept spans; true if some are left.
static bool sweep_unswept_some(int32_t n) {
  for (int32_t k = 0; k <= NUM_SPANCLASS; k++) {
    mspan *s;
    while ((s = unswept[k]) != NULL) {
      if (n-- == 0) return true;
      unswept[k] = s->next;
      s->next = NULL;
      sweep_unswept(s);
    }
  }
  return false;
}

bool sweep_unswept_all(void) {
  bool any = false;
  for (int32_t k = 0; k <= NUM_SPANCLASS && !any; k++) any = unswept[k] != NULL;
  if (any) sweep_unswept_some(INT32_MAX);
  return any;
}

// World stopped: every span goes on its unswept list.
static void sweep_defer(void) {
  spin_lock(&heap_lock);
  central_reset();
  for (int32_t k = 0; k <= NUM_SPANCLASS; k++) unswept[k] = NULL;
  for (int32_t i = 0; i < nallspans; i++) {
    mspan *s = allspans[i];
    int32_t k = s->cls ? s->cls * NUM_KINDS + s->kind : NUM_SPANCLASS;
    s->unswept = 1;
    s->next = unswept[k];
    unswept[k] = s;
  }
  atomic_store(&sweep_deferred, true);
  spin_unlock(&heap_lock);
}

// The cycle's goroutine, off its P, gc_mu held: sweep what allocations
// have not, in batches that leave the heap lock to them in between, then
// return memory as sweep_all does (against the goal the cycle started with).
static void sweep_background(void) {
  while (UNLIKELY(atomic_load(&gc_sweep_hold))) os_usleep(200);
  int64_t t = os_nanotime();
  for (;;) {
    spin_lock(&heap_lock);
    bool more = sweep_unswept_some(SWEEP_BATCH);
    if (!more) {
      atomic_store(&sweep_deferred, false);
      heap_scavenge(next_gc == UINT64_MAX ? atomic_load(&heap_live) : next_gc);
    }
    spin_unlock(&heap_lock);
    if (!more) break;
  }
  bgsweep_ns = os_nanotime() - t;
}

static void sweep_all(void) {
  spin_lock(&heap_lock);
  central_reset();
  atomic_store(&sweep_next, 0);
  atomic_store(&sweep_freed_bytes, 0);
  atomic_store(&sweep_freed_objs, 0);
  int32_t nh = nallspans >= 4 * SWEEP_BATCH ? gc_nhelpers : 0;
  if (nh > 0) helpers_start(PHASE_SWEEP, nh);
  sweep_worker();
  if (nh > 0) helpers_wait();
  for (int32_t i = nallspans - 1; i >= 0; i--) {
    mspan *s = allspans[i];
    if (s->swept_live == 0) {
      span_free(s);
    } else if (s->cls) {
      s->needzero = 1;
      central_put(s);
    }
  }
  atomic_fetch_sub(&heap_live, atomic_load(&sweep_freed_bytes));
  atomic_fetch_add(&stat_frees, atomic_load(&sweep_freed_objs));
  heap_scavenge(next_gc == UINT64_MAX ? atomic_load(&heap_live) : next_gc);
  spin_unlock(&heap_lock);
}

// ---- collection ----

// MARMOT_GCTRACE=2: span bytes against live bytes by size class (after the
// sweep), the classes that waste the most first, and large objects.
NOINLINE static void gc_print_classes(void) {
  uint64_t span[NUM_CLASSES] = {0}, used[NUM_CLASSES] = {0}, nspans[NUM_CLASSES] = {0};
  spin_lock(&heap_lock);
  for (int32_t i = 0; i < nallspans; i++) {
    mspan *s = allspans[i];
    if (s->cls >= NUM_CLASSES) continue;
    span[s->cls] += s->npages * PAGE_SIZE;
    used[s->cls] += (uint64_t)s->swept_live * s->elemsize;
    nspans[s->cls]++;
  }
  spin_unlock(&heap_lock);
  uint64_t ts = 0, tu = 0;
  for (int c = 0; c < NUM_CLASSES; c++) ts += span[c], tu += used[c];
  rt_print("  heap by class: spans ");
  rt_printu(ts >> 10);
  rt_print(" KiB, live ");
  rt_printu(tu >> 10);
  rt_print(" KiB; large objects ");
  rt_printu(span[0] >> 10);
  rt_print(" KiB in ");
  rt_printu(nspans[0]);
  rt_print(" spans\n");
  bool shown[NUM_CLASSES] = {false};
  for (int k = 0; k < 10; k++) {
    int best = -1;
    for (int c = 1; c < NUM_CLASSES; c++)
      if (!shown[c] && (best < 0 || span[c] - used[c] > span[best] - used[best])) best = c;
    if (best < 0 || span[best] == used[best]) break;
    shown[best] = true;
    rt_print("    class ");
    rt_printu((uint64_t)best);
    rt_print(" (");
    rt_printu(rt_class_size[best]);
    rt_print(" B): ");
    rt_printu(nspans[best]);
    rt_print(" spans, ");
    rt_printu(span[best] >> 10);
    rt_print(" KiB, live ");
    rt_printu(used[best] >> 10);
    rt_print(" KiB\n");
  }
}

// ---- GODEBUG=gctrace=1: a line per cycle in gc's format ----
//   gc N @Ts U%: A+B+C ms clock, D+E/F/G+H ms cpu, X->Y->Z MB, G MB goal, S MB stacks, V MB globals, P P
// A is the first stop of a concurrent cycle (0 for a cycle that stops the
// world from the start), B its concurrent mark, C the stop that ends the
// cycle. The CPU times take every P for a stop and one worker per helper
// for the concurrent mark; marmot has no assists or idle workers (0). X is
// the heap at the start, Y at the end of marking, Z the marked heap.

RT_DATA static bool gc_trace_go;          // GODEBUG gctrace >= 1
RT_DATA static int64_t gc_trace_start;    // gc_init, for @Ts
RT_DATA static uint64_t gc_trace_busy;    // CPU ns of all cycles, for U%
RT_DATA static uint64_t gc_trace_forced;  // num_forced_gc at the last line
RT_DATA static _Atomic uint64_t num_forced_gc;

// gc's fmtNSAsMS: whole milliseconds from 10 ms, else two digits with at
// most three decimals.
static void print_ms(uint64_t ns) {
  if (ns >= 10000000) {
    rt_printu(ns / 1000000);
    return;
  }
  uint64_t x = ns / 1000;
  if (x == 0) {
    rt_print("0");
    return;
  }
  int dec = 3;
  while (x >= 100) {
    x /= 10;
    dec--;
  }
  uint64_t p = 1;
  for (int i = 0; i < dec; i++) p *= 10;
  rt_printu(x / p);
  if (dec > 0) {
    rt_print(".");
    char d[4] = {0};
    uint64_t f = x % p;
    for (int i = dec - 1; i >= 0; i--, f /= 10) d[i] = (char)('0' + f % 10);
    rt_print(d);
  }
}

static void gcvars_init(void);

// The bytes of globals with pointers (the precise records), for
// GODEBUG=gctrace: gc prints the global bytes it scanned.
static uint64_t gc_globals_bytes(void) {
  if (!gv_ready) gcvars_init();
  uint64_t sum = 0;
  for (uintptr_t i = 0; i < ngv; i++) sum += gv[i].nwords * WORDSZ;
  return sum;
}

static void gc_print_trace_go(uint64_t before, uint64_t live, int64_t t0, int64_t t4, int64_t pause1,
                              int64_t tconc) {
  uint64_t procs = (uint64_t)rt_gomaxprocs(0);
  uint64_t workers = (uint64_t)gc_nhelpers + 1;
  uint64_t a = tconc ? (uint64_t)pause1 : 0, b = (uint64_t)tconc, c = (uint64_t)(t4 - t0);
  gc_trace_busy += (a + c) * procs + b * workers;
  int64_t now = os_nanotime(), up = now - gc_trace_start;
  uint64_t start_ms = (uint64_t)(now - (int64_t)(a + b + c) - gc_trace_start) / 1000000;
  uint64_t util = up > 0 ? gc_trace_busy * 100 / ((uint64_t)up * procs) : 0;
  uint64_t forced = atomic_load(&num_forced_gc);
  rt_print("gc ");
  rt_printu(atomic_load(&num_gc));
  rt_print(" @");
  rt_printu(start_ms / 1000);
  rt_print(".");
  char d[4] = {(char)('0' + start_ms / 100 % 10), (char)('0' + start_ms / 10 % 10), (char)('0' + start_ms % 10), 0};
  rt_print(d);
  rt_print("s ");
  rt_printu(util);
  rt_print("%: ");
  print_ms(a);
  rt_print("+");
  print_ms(b);
  rt_print("+");
  print_ms(c);
  rt_print(" ms clock, ");
  print_ms(a * procs);
  rt_print("+0/");
  print_ms(b * workers);
  rt_print("/0+");
  print_ms(c * procs);
  rt_print(" ms cpu, ");
  rt_printu(before >> 20);
  rt_print("->");
  rt_printu((before + (tconc ? pace_last_alloc : 0)) >> 20);
  rt_print("->");
  rt_printu(live >> 20);
  rt_print(" MB, ");
  rt_printu(next_gc >> 20);
  rt_print(" MB goal, ");
  rt_printu(sched_stack_bytes() >> 20);
  rt_print(" MB stacks, ");
  rt_printu(gc_globals_bytes() >> 20);
  rt_print(" MB globals, ");
  rt_printu(procs);
  rt_print(" P");
  if (forced != gc_trace_forced) rt_print(" (forced)");
  gc_trace_forced = forced;
  rt_print("\n");
}

NOINLINE static void gc_print_trace(uint64_t before, uint64_t live, int64_t t0, int64_t t1,
                                  int64_t t2, int64_t t3, int64_t t4, int64_t pause1,
                                  int64_t tconc) {
  if (gc_trace_go) gc_print_trace_go(before, live, t0, t4, pause1, tconc);
  if (!gc_trace_marmot) return;
  rt_print("gc ");
  rt_printu(atomic_load(&num_gc));
  rt_print(": ");
  rt_printu(before >> 10);
  rt_print(" -> ");
  rt_printu(live >> 10);
  rt_print(" KiB, goal ");
  rt_printu(next_gc >> 10);
  if (tconc) {
    rt_print(" KiB (GOGC ");
    rt_printu((uint64_t)pace_percent);
    rt_print("), trigger ");
    rt_printu(gc_trigger >> 10);
    rt_print(" KiB, dirty cards ");
    rt_printu(cards_scanned);
    rt_print(", allocated during mark ");
    rt_printu(pace_last_alloc >> 10);
    rt_print(" KiB, waits ");
    rt_printu(__atomic_load_n(&gc_pace_waits, __ATOMIC_RELAXED));
  }
  rt_print(" KiB, ");
  if (tconc) {
    rt_print("first stop ");
    rt_printu((uint64_t)pause1 / 1000);
    rt_print(" us, concurrent mark ");
    rt_printu((uint64_t)tconc / 1000);
    rt_print(" us, ");
  }
  rt_print("stw ");
  rt_printu((uint64_t)(t1 - t0) / 1000);
  rt_print(" us, mark ");
  rt_printu((uint64_t)(t2 - t1) / 1000);
  rt_print(" us, sweep ");
  rt_printu((uint64_t)(t3 - t2) / 1000);
  rt_print(" us, total ");
  rt_printu((uint64_t)(t4 - t0) / 1000);
  if (bgsweep_ns) {  // after the stop (sweep_background)
    rt_print(" us, background sweep ");
    rt_printu((uint64_t)bgsweep_ns / 1000);
  }
  rt_print(" us, ");
  rt_printu((uint64_t)gc_nhelpers + 1);
  rt_print(" workers, scanned");
  for (int32_t i = 0; i <= gc_nhelpers; i++) {
    rt_print(" ");
    rt_printu(workers[i].nscan);
    workers[i].nscan = 0;
  }
  rt_print(", heap ");
  rt_printu(heap_sys >> 10);
  rt_print(" KiB, released ");
  rt_printu(heap_released >> 10);
  rt_print(" KiB\n");
  }

// The heap goal from the live heap. A concurrent cycle starts when a
// quarter of the growth to the goal is left, so marking can finish before
// allocation reaches the goal and waits.
//
// Pacer (concurrent cycles): the trigger leaves room for twice what the
// program allocated during recent marks (the larger of the last mark and a
// moving average), between a quarter and seven eighths of the growth. The
// goal adapts under load: when cycles come close together (under 100 ms
// apart) and the last cycle found at least a quarter of the Ps idle, the
// mark costs the program little, so the goal comes down to half the
// growth, but not under GOGC=50 (MARMOT_GC_ADAPT=0 turns this off).

// runtime/debug.SetMemoryLimit and GOMEMLIMIT: a soft limit on the heap.
// The goal never passes 95% of the limit (the rest for stacks and runtime
// structures), also with GOGC=off, so the heap stays near the limit as in
// gc. Above the limit the goal stays a sixteenth over the live heap, so
// the program keeps running (gc caps the GC CPU at 50% instead).
RT_DATA static uint64_t mem_limit = UINT64_MAX;

// GOMEMLIMIT: a byte count with an optional unit (B, KiB, MiB, GiB, TiB),
// or "off". A value gc rejects (gc stops at startup) is ignored here.
static uint64_t parse_memlimit(const char *s) {
  if (!s || !*s || !__builtin_strcmp(s, "off")) return UINT64_MAX;
  uint64_t n = 0;
  const char *p = s;
  for (; *p >= '0' && *p <= '9'; p++) {
    if (n > UINT64_MAX / 10) return UINT64_MAX;
    n = n * 10 + (uint64_t)(*p - '0');
  }
  if (p == s) return UINT64_MAX;
  static const char *const units[] = {"", "B", "KiB", "MiB", "GiB", "TiB"};
  static const uint8_t shift[] = {0, 0, 10, 20, 30, 40};
  for (int i = 0; i < 6; i++)
    if (!__builtin_strcmp(p, units[i])) {
      if (shift[i] && n > (UINT64_MAX >> shift[i])) return UINT64_MAX;
      n <<= shift[i];
      return n >= (uint64_t)INT64_MAX ? UINT64_MAX : n;
    }
  return UINT64_MAX;
}

static uint64_t limit_goal(uint64_t live) {
  if (mem_limit == UINT64_MAX) return UINT64_MAX;
  uint64_t g = mem_limit - mem_limit / 20, floor = live + live / 16 + (1 << 20);
  return g > floor ? g : floor;
}

static void set_goal(uint64_t live) {
  uint64_t lg = limit_goal(live);
  if (gc_percent < 0 && lg == UINT64_MAX) {
    next_gc = gc_trigger = UINT64_MAX;
    return;
  }
  if (gc_percent < 0) {
    next_gc = lg;
    gc_trigger = gc_conc ? live + (lg - live) / 2 : lg;
    return;
  }
  int32_t pct = gc_percent;
  if (gc_conc && pace_adapt && pct > 50 && pace_procs > 0 && pace_idle * 4 >= pace_procs &&
      pace_last_end && os_nanotime() - pace_last_end < 100000000) {
    pct /= 2;
    if (pct < 50) pct = 50;
  }
  pace_percent = pct;
  uint64_t goal = live + live * (uint64_t)pct / 100;
  // The floor of the goal scales with GOGC, as gc's heapMinimum (4 MiB x
  // GOGC/100): with a fixed 4 MiB, GOGC changed nothing on a small heap.
  uint64_t floor = (uint64_t)(4 << 20) * (uint64_t)gc_percent / 100;
  // Sysmon reads the goal while a background sweep finishes. Publish
  // it once, after applying both limits.
  if (goal < floor) goal = floor;
  next_gc = goal > lg ? lg : goal;
  if (!gc_conc) {
    gc_trigger = next_gc;
    return;
  }
  uint64_t growth = next_gc - live, room = 2 * (pace_mark_alloc > pace_last_alloc ? pace_mark_alloc : pace_last_alloc);
  uint64_t lo = growth / 4, hi = growth - growth / 8;
  uint64_t at = growth > room ? growth - room : 0;
  if (at < lo) at = lo;
  if (at > hi) at = hi;
  gc_trigger = live + at;
}

#if RT_OS_WASI
// Collections held by rt_gc_hold: a call from the wasm host made inside a
// //go:wasmimport (wasmhost.c) runs while frames of the calling goroutine
// are on the engine's stack, where no scan sees their locals, and a
// collection there must not unwind that goroutine either. A collection that
// would start while held is skipped and noted; the release that drops the
// count to 0 lowers the trigger, so the next allocation, after the code
// that called the host has its frames back, collects. A cycle already under
// way is neither blocked nor waited on. wasm only: native frames are in
// memory, and native output stays as it was.
RT_DATA static _Atomic int32_t gc_holds;
RT_DATA static _Atomic bool gc_held_due;  // a collection was due while held

RT_API void rt_gc_hold(void) { atomic_fetch_add(&gc_holds, 1); }

RT_API void rt_gc_release(void) {
  if (atomic_fetch_sub(&gc_holds, 1) != 1 || !atomic_exchange(&gc_held_due, false)) return;
  rt_lock_nocount(&gc_mu);
  gc_trigger = 0;  // set_goal sets it again when that collection ends
  rt_unlock_nocount(&gc_mu);
}

#endif

// The collector's own goroutine is scanned from the stop point of
// gc_collect, a small frame: the callee-saved registers spilled there and
// everything above. gc_collect_body's frame lies below it, so its slots,
// with the stale words earlier calls left in that stack memory, are not
// roots (a larger body frame kept a dead 4 MiB string alive).
static NOINLINE void gc_collect_body(bool forced, void *sp, void *fp);

#if RT_ARCH_WASM32
typedef struct gc_collect_args {
  bool forced;
  void *sp, *fp;
} gc_collect_args;

RT_ROOT static gc_collect_args gc_collect_args_wasm;

static void gc_collect_on_stack(void *p) {
  gc_collect_args *a = p;
  gc_collect_body(a->forced, a->sp, a->fp);
}
#endif

NOINLINE void gc_collect(bool forced) {
#if RT_OS_WASI
  if (UNLIKELY(atomic_load(&gc_holds) > 0)) {  // rt_gc_hold
    atomic_store(&gc_held_due, true);
    return;
  }
#endif
  // Zeroed: rt_spill_regs fills only the callee-saved registers, and the
  // scan of this goroutine covers the whole array. Stale words left by
  // deeper calls kept dead objects alive (a decoder's whole result).
  void *regs[24] = {0};
  void *sp = rt_spill_regs(regs);
#if RT_ARCH_WASM32
  // The shadow frame of this function is regs: a stop point below it would
  // make the frames the collection runs in roots of this goroutine.
  if (UNLIKELY((uintptr_t)sp < (uintptr_t)regs)) rt_throw("gc: the stop point lies below gc_collect's frame");
  // The collection runs on the collector's own stack (arch_wasm32.c). Its
  // arguments are in a static, so that the frame stays regs alone;
  // collections do not nest (rt_wasm_gc_stack throws).
  gc_collect_args_wasm = (gc_collect_args){forced, sp, __builtin_frame_address(0)};
  rt_wasm_gc_stack(gc_collect_on_stack, &gc_collect_args_wasm);
#else
  gc_collect_body(forced, sp, __builtin_frame_address(0));
#endif
  __asm__ volatile("" ::"r"(regs) : "memory");
}

static NOINLINE void gc_collect_body(bool forced, void *sp, void *fp) {
#if !RT_OS_WASI
  // sysmon starts the idle collection; a program that never starts a
  // second thread has no sysmon otherwise.
  sysmon_start();
#endif
  uint64_t gen = atomic_load(&num_gc);
  uint32_t done = atomic_load(&gc_done);
  // An allocation in a pinned section (procPin: m->locks > 0; sync.Pool's
  // poolChain grows there) does not start a cycle, as gc's gcStart returns
  // when mp.locks > 1: a stop of the world waits for an M with locks held.
  // A later allocation starts it.
  if (!forced) {
    rt_m *pm = getm();
    if (pm && pm->locks > 0) return;
  }
  // An allocation whose M holds an rt_mutex does not start or wait for a
  // cycle: a waiter on that mutex sleeps with its P, and the cycle's
  // goroutine may need that P to come back from its concurrent mark
  // (semacquire1 allocated a sudog under its root lock and the cycle never
  // ended); a stop of the world waits for every M that holds or waits for an
  // rt_mutex (lock.c), so its holder cannot stop the world either. It
  // allocates past the goal; a later allocation starts the cycle.
  if (!forced) {
    rt_m *lm = getm();
    if (lm && lm->rtlocks > 0) {
      __atomic_fetch_add(&gc_lock_skips, 1, __ATOMIC_RELAXED);
      return;
    }
  }
  // A cycle marking beside the program is under way: allocation goes on
  // until the goal, then waits for the cycle on gc_mu.
  if (!forced && atomic_load(&gc_cycle)) {
    if (atomic_load(&heap_live) < next_gc) return;
    __atomic_fetch_add(&gc_pace_waits, 1, __ATOMIC_RELAXED);
  }
  if (gc_conc) {
    // gc_mu blocks the thread: a waiter keeps no P, or the collector could
    // find none free when it comes back from its concurrent mark.
    if (UNLIKELY(gc_verify)) {
      rt_m *vm = getm();
      if (vm && vm->rtlocks > 0) rt_throw("gc: a wait for a concurrent cycle with an rt_mutex held");
    }
    rt_entersyscall();
  }
  bool locked = true;
  if (forced) {
    rt_lock_nocount(&gc_mu);
  } else {
    locked = gc_wait_mu(done);
  }
  if (gc_conc) rt_exitsyscall();
  if (!locked) return;
  if (!forced && (atomic_load(&num_gc) != gen || atomic_load(&heap_live) < gc_trigger)) {
    rt_unlock_nocount(&gc_mu);
    return;
  }
  // Helper threads are created before the world stops: pthread_create
  // takes libc locks (malloc) that a thread stopped by signal may hold.
  void (*hinit)(void) = __atomic_load_n(&helpers_init_fn, __ATOMIC_ACQUIRE);
  if (hinit) {
    hinit();
  } else if (gc_nhelpers < 0) {
    gc_nhelpers = 0;
  }
  // Settled before the world stops: the first look at the pc table may ask
  // the loader, whose lock a thread stopped inside dlopen can hold.
  pcln_has_stackmaps();
  rt_m *m;
  uint64_t before = 0;
  int64_t pause1 = 0, tconc = 0;
  bool conc = gc_conc && !rt_poison && gc_trace < 3;
  uint64_t mark_live0 = 0;
  int64_t c0 = 0;
  bool pools_cleared = false;  // pool_cleanup ran at the first stop
  if (conc) {
    pace_idle = atomic_load(&sched.npidle);
    pace_procs = atomic_load(&sched.nprocs);
    // First stop: roots into the mark stack, the barrier on. Marking then
    // runs beside the program, this goroutine off its P as in a syscall.
    c0 = os_nanotime();
    TV2_STW_KIND(TV2_STR_STW_SWEEPTERM);
    stop_the_world();
    // Compiled code may keep rt_gc_marking in a register between calls, so
    // marking starts only when no thread was stopped by signal between two
    // calls: it would go on with the flag clear, and its stores would mark
    // no card. The world starts again and the stop is retried, and after
    // three tries this cycle marks with the world stopped.
    for (uint32_t tries = 0; sched_any_sigstop(); tries++) {
      start_the_world();
      gc_sigstop_retries++;
      if (tries == 3) {
        gc_sigstop_fallbacks++;
        conc = false;
        break;
      }
      rt_entersyscall();
      os_usleep(20u << (2 * tries));  // 20, 80, 320 us
      rt_exitsyscall();
      c0 = os_nanotime();
      TV2_STW_KIND(TV2_STR_STW_SWEEPTERM);
      stop_the_world();
    }
    // A goroutine parked by asynchronous preemption is stopped between
    // calls too, and stays parked: this cycle marks with the world stopped.
    if (conc && preempt_on && sched_any_async_parked()) {
      start_the_world();
      gc_async_fallbacks++;
      conc = false;
    }
  }
  if (conc) {
    m = getm();
    m->stop_sp = sp;
    m->stop_hi = m->curg->stack_hi;
    m->stop_fp = fp;
    before = atomic_load(&heap_live);
    pool_cleanup();
    pools_cleared = true;
    mcache_flush_all();
    mark_live0 = atomic_load(&heap_live);
    cards_clear();
    __atomic_store_n(&rt_gc_marking, 1, __ATOMIC_SEQ_CST);
    atomic_store(&gc_cycle, 1);
    TV2_GC_BEGIN();
    TV2_HEAP_STW();
    scan_roots();
    start_the_world();
    int64_t c1 = os_nanotime();
    pause1 = c1 - c0;
    rt_entersyscall();
    mark_parallel();
    rt_exitsyscall();
    tconc = os_nanotime() - c1;
    gc_conc_cycles++;
  }
  // The (second) stop: everything marked from all roots again, which
  // finds what changed in root memory while marking ran beside the program.
  int64_t t0 = os_nanotime();
  TV2_STW_KIND(conc ? TV2_STR_STW_MARKTERM : TV2_STR_STW_SWEEPTERM);
  stop_the_world();
  TV2_GC_BEGIN();  // a cycle that marks with the world stopped begins here
  m = getm();
  m->stop_sp = sp;
  m->stop_hi = m->curg->stack_hi;
  m->stop_fp = fp;
  if (!conc) before = atomic_load(&heap_live);
  if (!pools_cleared) pool_cleanup();
  mcache_flush_all();  // while marking is on, objects allocated since the first stop are black
  if (conc) {
    wb_flush_all();
    uint64_t now = atomic_load(&heap_live);
    uint64_t a = now > mark_live0 ? now - mark_live0 : 0;
    pace_mark_alloc = pace_mark_alloc ? (pace_mark_alloc * 3 + a) / 4 : a;
    pace_last_alloc = a;
  }
  int64_t t1 = os_nanotime();
  if (conc) {
    // Roots again, and the marked objects on the cards stores dirtied.
    scan_roots();
    if (sg_set) sched_each_slot(sg_walk);
    scan_dirty_cards();
    mark_parallel();
  } else {
    mark_roots();
  }
  if (UNLIKELY(sm_check)) stackmap_check();
  if (UNLIKELY(gc_verify)) verify_mark();
  mark_finalizer_referents();
  if (weak_live) weak_clear();
  bool queued = queue_finalizers();
  if (conc) {
    __atomic_store_n(&rt_gc_marking, 0, __ATOMIC_SEQ_CST);
    atomic_store(&gc_cycle, 0);
  }
  memprof_sweep(is_marked);
  int64_t t2 = os_nanotime();
  // A concurrent cycle the program did not force sweeps after the world
  // starts (sweep_background); until then heap_live still counts the
  // garbage, and no allocation starts a cycle.
  bool defer = conc && !forced;
  if (defer) {
    sweep_defer();
  } else {
    sweep_all();
    bgsweep_ns = 0;
  }
  regions_trim();
  int64_t t3 = os_nanotime();
  uint64_t live = atomic_load(&heap_live);
  if (defer) {
    gc_trigger = UINT64_MAX;
  } else {
    last_live = live;
    set_goal(live);
  }
  atomic_store(&gc_alloc_mark, atomic_load(&stat_total_alloc));
  atomic_store(&idle_done, false);
  if (!defer) pace_last_end = os_nanotime();  // set_goal reads the previous cycle's end
  for (int32_t i = 0; i <= gc_nhelpers; i++) {
    gcw *w = &workers[i];
    if (w->cap > (1 << 20)) {  // drop a large mark stack
      os_unmap(w->stk, w->cap * sizeof *w->stk);
      w->stk = NULL;
      w->cap = 0;
    }
  }
  TV2_HEAP_STW();  // the live heap and the new goal
  TV2_GC_END();
  atomic_fetch_add(&num_gc, 1);
  int64_t t4 = os_nanotime();
  pause_total_ns += (uint64_t)(t4 - t0 + pause1);
  if (UNLIKELY(gc_trace) && !defer) {
    gc_print_trace(before, live, t0, t1, t2, t3, t4, pause1, tconc);
    if (gc_trace >= 2) gc_print_classes();
  }
  if (UNLIKELY(gc_trace >= 3)) print_roots();
  bool wake = false;
  if (queued) {
    spin_lock(&fin_lock);
    if (fing_parked && finqlen) {
      fing_parked = false;
      wake = true;
    }
    spin_unlock(&fin_lock);
  }
  start_the_world();
  if (defer) {
    // Allocations that waited for this cycle go on (gc_wait_mu sees
    // gc_done move); gc_mu stays held until the sweep ends. It is released
    // before this goroutine takes a P again: a goroutine that blocks on
    // gc_mu with its P (SetMemoryLimit) cannot hold up the sweep's end.
    atomic_fetch_add(&gc_done, 1);
    os_futex_wake(&gc_done, true);
    if (wake) rt_ready(fing);
    rt_entersyscall();
    sweep_background();
    live = atomic_load(&heap_live);
    last_live = live;
    set_goal(live);
    pace_last_end = os_nanotime();
    if (UNLIKELY(gc_trace)) {
      gc_print_trace(before, live, t0, t1, t2, t3, t4, pause1, tconc);
      if (gc_trace >= 2) gc_print_classes();
    }
    rt_unlock_nocount(&gc_mu);
    rt_exitsyscall();
    return;
  }
  rt_unlock_nocount(&gc_mu);
  atomic_fetch_add(&gc_done, 1);
  os_futex_wake(&gc_done, true);
  if (wake) rt_ready(fing);
}

// Collections the program forced (runtime.GC, debug.FreeOSMemory):
// MemStats.NumForcedGC.
static _Atomic uint64_t num_forced_gc;

// A forced cycle that would stop the world again within this long of the
// end of the last one first waits out the rest, if another goroutine is
// running or runnable: a runtime.GC loop otherwise restarts the stop a few
// microseconds after each cycle ends, and the program around it runs about
// 3% of the time (pinned_lock_gc: 17000 to 26000 cycles a second, 3000 or
// more per round of its workers; gc marks beside the program and leaves it at
// least 75%). The wait is at least the last pause, so a GC loop leaves the
// program at least half the time; a loop with nothing else to run keeps its
// rate. The floor is 200 us so that parked threads have time to wake.
#define FORCED_GC_FLOOR_NS 200000

RT_API void rt_gc_collect(void) {
  atomic_fetch_add(&num_forced_gc, 1);
#if !RT_OS_WASI
  int64_t end = __atomic_load_n(&pace_last_end, __ATOMIC_RELAXED);  // written under gc_mu
  if (end) {
    int64_t p = __atomic_load_n(&last_pause_ns, __ATOMIC_RELAXED);
    int64_t fl = p > FORCED_GC_FLOOR_NS ? p : FORCED_GC_FLOOR_NS;
    int64_t since = os_nanotime() - end;
    rt_m *m = getm();
    if (since < fl && m && m->curg && !m->locks && !m->rtlocks && sched_others_busy()) rt_sleep(fl - since);
  }
#endif
  uint64_t p0 = __atomic_load_n(&pause_total_ns, __ATOMIC_RELAXED);
  gc_collect(true);
  __atomic_store_n(&last_pause_ns, (int64_t)(__atomic_load_n(&pause_total_ns, __ATOMIC_RELAXED) - p0), __ATOMIC_RELAXED);
  fin_wait();
#if RT_OS_WASI
  // One thread and no preemption: a goroutine that calls runtime.GC in a
  // loop would otherwise never let another goroutine run. gc's GC parks the
  // caller until the cycle ends, so other goroutines run there.
  rt_m *m = getm();
  if (m && m->curg && !m->locks && !m->rtlocks) rt_gosched();
#endif
}

// debug.FreeOSMemory: a forced collection, then every free page goes back
// to the OS, as in gc. The collection's own scavenge keeps free pages up to
// the heap goal (with GOGC=off, up to the live heap) and spans under 64 KiB.
RT_API void rt_gc_free_os_memory(void) {
  rt_gc_collect();
  spin_lock(&heap_lock);
  heap_scavenge_min(0, rt_pagesize);
  heap_scavenge_partial();
  spin_unlock(&heap_lock);
}

void gc_parallel_enable(void) {
  if (__atomic_load_n(&helpers_init_fn, __ATOMIC_ACQUIRE)) return;
  __atomic_store_n(&drain_fn, drain_parallel, __ATOMIC_RELEASE);
  __atomic_store_n(&helpers_init_fn, helpers_init, __ATOMIC_RELEASE);
}

static void gc_stats_read(rt_memstats *out, uint64_t pm, uint64_t pb, uint64_t pf);

// Tests (gc_stats_sweep.c): called after rt_gc_stats has checked for a
// background sweep and before it stops the world.
__attribute__((weak)) void gc_stats_test_point(void) {}

// Exact counts: allocations still pending in per-P caches are added in with
// the world stopped (like Go's ReadMemStats).
RT_API void rt_gc_stats(rt_memstats *out) {
  uint64_t pm = 0, pb = 0, pf = 0;
  bool stw = getm() && getm()->p;
  for (;;) {
    if (stw && atomic_load(&sweep_deferred)) {
      // A background sweep is under way (sweep_background): the counts are
      // read once it ends, as gc's ReadMemStats finishes the sweep first.
      rt_entersyscall();
      rt_lock_nocount(&gc_mu);
      rt_unlock_nocount(&gc_mu);
      rt_exitsyscall();
    }
    gc_stats_test_point();
    if (!stw) break;
    TV2_STW_KIND(TV2_STR_STW_MEMSTATS);
    stop_the_world();
    // A cycle can reach its sweep between the check above and this stop:
    // let the world go and wait for that sweep too.
    if (atomic_load(&sweep_deferred)) {
      start_the_world();
      continue;
    }
    mcache_pending(&pm, &pb, &pf);
    gc_stats_read(out, pm, pb, pf);  // one snapshot, with the world stopped
    start_the_world();
    return;
  }
  gc_stats_read(out, pm, pb, pf);
}

static void gc_stats_read(rt_memstats *out, uint64_t pm, uint64_t pb, uint64_t pf) {
  out->heap_alloc = atomic_load(&heap_live);
  out->heap_sys = heap_sys;
  out->total_alloc = atomic_load(&stat_total_alloc) + pb;
  out->mallocs = atomic_load(&stat_mallocs) + pm;
  out->frees = atomic_load(&stat_frees) + pf;
  out->num_gc = atomic_load(&num_gc);
  out->pause_total_ns = pause_total_ns;
  out->last_live = last_live;
  out->heap_released = heap_released;
  out->num_forced_gc = atomic_load(&num_forced_gc);
  out->heap_goal = atomic_load_explicit(&next_gc, memory_order_relaxed);
  out->gc_percent = __atomic_load_n(&gc_percent, __ATOMIC_RELAXED);
  out->heap_inuse = heap_inuse;  // read without the heap lock, as heap_sys
}

RT_API int64_t rt_gc_set_memory_limit(int64_t limit) {
  rt_lock_nocount(&gc_mu);
  int64_t old = mem_limit == UINT64_MAX ? INT64_MAX : (int64_t)mem_limit;
  if (limit >= 0) {
    mem_limit = limit == INT64_MAX ? UINT64_MAX : (uint64_t)limit;
    set_goal(last_live);
  }
  rt_unlock_nocount(&gc_mu);
  return old;
}

RT_API int32_t rt_gc_set_percent(int32_t percent) {
  rt_lock_nocount(&gc_mu);
  int32_t old = gc_percent;
  gc_percent = percent < 0 ? -1 : percent;
  // From the heap the last collection marked, as gc: the current heap
  // holds the garbage made while collection was off, and a goal from it
  // let that much garbage again grow before the next cycle.
  set_goal(last_live);
  rt_unlock_nocount(&gc_mu);
  return old;
}

void gc_init(void) {
  workers = os_map(MAX_GCWORKERS * sizeof(gcw));
  if (!workers) rt_throw("out of memory (collector workers)");
  const char *t = rt_getenv("MARMOT_GCTRACE");
  gc_trace = t && *t >= '1' && *t <= '9' ? *t - '0' : 0;
  gc_trace_marmot = gc_trace > 0;
  gc_trace_start = os_nanotime();
  static const char key[] = "gctrace=";
  for (const char *s = rt_getenv("GODEBUG"); s && *s;) {  // gctrace=N, the last one counts
    int i = 0;
    while (key[i] && s[i] == key[i]) i++;
    if (!key[i]) gc_trace_go = s[i] >= '1' && s[i] <= '9';
    while (*s && *s != ',') s++;
    if (*s == ',') s++;
  }
  if (gc_trace_go && !gc_trace) gc_trace = 1;
  const char *smc = rt_getenv("MARMOT_STACKMAPS_CHECK");
  sm_check = smc && *smc == '1';
  sm_poison = smc && *smc == 'p';  // poison: no report, the words are overwritten
  const char *v = rt_getenv("MARMOT_GC_VERIFY");
  gc_verify = v && *v == '1';
#if !RT_OS_WASI
  const char *c = rt_getenv("MARMOT_GC_CONC");
  gc_conc = c && *c == '1';
  // Read through volatile: the weak 0 seen here may be replaced at link time.
  if (gc_conc && *(const volatile uint8_t *)&rt_wb_kind == RT_WB_NONE) {
    rt_print("marmot: MARMOT_GC_CONC=1 is ignored: the program has no write barrier. Build it with MARMOT_WB=cards.\n");
    gc_conc = 0;
  }
#endif
  const char *gap = rt_getenv("MARMOT_GC_GAP");
  gap_gc = !(gap && *gap == '0');
  const char *a = rt_getenv("MARMOT_GC_ADAPT");
  pace_adapt = !(a && *a == '0');
  mem_limit = parse_memlimit(rt_getenv("GOMEMLIMIT"));
  if (gc_percent < 0) {
    set_goal(0);
  } else if (gc_conc) {
    gc_trigger = next_gc - next_gc / 4;
  }
}

// Debug helper for tests: describe the heap object containing p.
void gc_debug_object(void *ptr) {
  uintptr_t p = (uintptr_t)ptr;
  rt_print("object ");
  rt_printx(p);
  if (p - rt_arena_start >= rt_arena_used - rt_arena_start) {
    rt_print(" not in arena\n");
    return;
  }
  mspan *s = rt_pagemap[(p - rt_arena_start) >> PAGE_SHIFT];
  if (!s) {
    rt_print(" no span\n");
    return;
  }
  rt_print(" span base=");
  rt_printx(s->base);
  rt_print(" npages=");
  rt_printu(s->npages);
  rt_print(" state=");
  rt_printu(s->state);
  rt_print(" cls=");
  rt_printu(s->cls);
  rt_print(" kind=");
  rt_printu(s->kind);
  rt_print(" nelems=");
  rt_printu(s->nelems);
  rt_print(" freeindex=");
  rt_printu(s->freeindex);
  rt_print(" cached=");
  rt_printu(s->cached);
  if (s->state == SPAN_INUSE && s->cls) {
    uintptr_t idx = (p - s->base) / s->elemsize;
    rt_print(" idx=");
    rt_printu(idx);
    rt_print(" alloc=");
    rt_printu((s->allocbits[idx / 64] >> (idx % 64)) & 1);
  }
  rt_print("\n");
}
