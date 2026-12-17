// memprof.c: allocation sampling for runtime.MemProfile (MemProfileRate).
//
// MARMOT_MSAMPLE builds (RT_MSAMPLE) sample in the fast paths: see below.
// Otherwise the allocation fast paths are inlined into compiled code, so sampling is
// done in the slow path: the bytes the program allocates advance
// stat_total_alloc (span refills and large objects), and each time it
// passes the next sample point (MemProfileRate bytes on average, random
// within [0, 2 * rate)) the allocation in hand is recorded with its stack:
// one sample per MemProfileRate bytes, as gc's. Records are buckets by
// (stack, size); a sampled object found unmarked by a collection, or
// returned with rt_free, counts as freed in its bucket.

#include "malloc.h"

#define MP_FRAMES 32

typedef struct mp_bucket {
  struct mp_bucket *next;  // hash chain
  struct mp_bucket *all;   // every bucket
  uint64_t hash;
  uintptr_t size;
  int64_t allocs, frees;
  uint32_t nstk;
  uintptr_t stk[MP_FRAMES];
} mp_bucket;

typedef struct {
  uintptr_t obj;  // 0: empty, 1: deleted
  mp_bucket *b;
} mp_obj;

RT_DATA static rt_spin mp_lock;
RT_ROOT static mp_bucket *mp_tab[4096];
RT_ROOT static mp_bucket *mp_all;
RT_NOTPTR static intptr_t mp_nbuckets;
RT_ROOT static mp_obj *mp_objs;  // open addressing, power of two
RT_NOTPTR uintptr_t memprof_cap;  // sampled object table size (0: nothing sampled yet)
RT_NOTPTR static uintptr_t mp_used;
#define mp_cap memprof_cap
#if !RT_MSAMPLE
RT_DATA static _Atomic uint64_t mp_next;  // stat_total_alloc value of the next sample
#endif
RT_ROOT static int64_t *mp_rate;          // Go's runtime.MemProfileRate (NULL before it registers)

RT_API void rt_memprof_init(int64_t *rate) { mp_rate = rate; }

static int64_t rate_now(void) { return mp_rate ? *(volatile int64_t *)mp_rate : 512 * 1024; }

#if !RT_MSAMPLE
static uint64_t distance(int64_t rate) {
  if (rate <= 1) return 0;
  return rt_fastrand() % (2 * (uint64_t)rate);
}
#endif

static void obj_insert(uintptr_t obj, mp_bucket *b);

#if RT_MSAMPLE
// Record the allocation of size bytes at p with the stack above the frame fp.
static void record(void *p, uintptr_t size, void *fp) {
#else
// The program allocated size bytes at p (alloc_slow, any size): sample it
// if the allocation counter passed the sample point. fp is the frame of the
// runtime function that the program called.
NOINLINE void memprof_maybe(void *p, uintptr_t size, void *fp) {
  int64_t rate = rate_now();
  if (rate <= 0) return;
  uint64_t now = atomic_load_explicit(&stat_total_alloc, memory_order_relaxed);
  uint64_t next = atomic_load_explicit(&mp_next, memory_order_relaxed);
  if (now < next) return;
  if (!atomic_compare_exchange_strong(&mp_next, &next, now + distance(rate))) return;
#endif
  uintptr_t stk[MP_FRAMES];
  uint32_t n = 0;
  uintptr_t f = (uintptr_t)fp;
  // Only frames on the running goroutine's stack: code built without frame
  // pointers (C tests, linked C code) leaves a register value in the chain.
  // On a thread with no goroutine no frame is recorded.
  uintptr_t lo = 0, hi = 0;
  rt_m *m = getm();
  if (m && m->curg) {
    lo = m->curg->stack_lo;
    hi = m->curg->stack_hi;
  }
  while (n < MP_FRAMES && f >= lo && f + 16 <= hi && !(f & 7)) {
    uintptr_t up = ((uintptr_t *)f)[0], pc = ((uintptr_t *)f)[1];
    if (!pc) break;
    stk[n++] = pc;
    if (up <= f) break;
    f = up;
  }
  uint64_t h = 1469598103934665603ull ^ size;
  for (uint32_t i = 0; i < n; i++) h = (h ^ stk[i]) * 1099511628211ull;
  spin_lock(&mp_lock);
  mp_bucket *b = mp_tab[h % 4096];
  for (; b; b = b->next)
    if (b->hash == h && b->size == size && b->nstk == n && !__builtin_memcmp(b->stk, stk, n * sizeof(uintptr_t)))
      break;
  if (!b) {
    b = persistent_alloc(sizeof *b, 8);
    b->hash = h;
    b->size = size;
    b->nstk = n;
    __builtin_memcpy(b->stk, stk, n * sizeof(uintptr_t));
    b->next = mp_tab[h % 4096];
    mp_tab[h % 4096] = b;
    b->all = mp_all;
    mp_all = b;
    mp_nbuckets++;
  }
  b->allocs++;
  obj_insert((uintptr_t)p, b);
  spin_unlock(&mp_lock);
}

#if RT_MSAMPLE
// MARMOT_MSAMPLE builds: every allocation counts down mcache.next_sample by
// its size-class bytes, in the inlined fast paths too (malloc.c), and the
// one that takes it below zero is recorded, with the next distance drawn
// from an exponential distribution of mean MemProfileRate (gc's
// nextSample). Each sampled object is the program's own allocation, and
// its stack starts at the caller of the allocation function. MemProfileRate
// 1 records every allocation through the same hook.

// -ln(u) for u in (0, 1], without libm: u = m * 2^e with m in [1, 2), and
// ln m = 2 atanh(z), z = (m - 1) / (m + 1) <= 1/3, by its series.
static double neg_log(double u) {
  int e = 0;
  while (u < 1.0) {
    u *= 2.0;
    e--;
  }
  double z = (u - 1.0) / (u + 1.0), z2 = z * z, t = z, s = 0;
  for (int k = 1; k <= 21; k += 2) {
    s += t / k;
    t *= z2;
  }
  return -(e * 0.69314718055994530942 + 2 * s);
}

// The bytes to the next sample at the current rate: INT64_MAX when the
// profile is off (the next GC arms the caches again, memprof_rearm).
static int64_t draw(void) {
  int64_t rate = rate_now();
  if (rate <= 0) return INT64_MAX;
  if (rate == 1) return 0;
  double u = (double)((rt_fastrand() >> 11) + 1) * (1.0 / 9007199254740992.0);  // (0, 1]
  double d = neg_log(u) * (double)rate;
  return d >= 9e18 ? INT64_MAX : (int64_t)d;
}

static int64_t armed_rate = -1;  // the rate the caches were armed with (world stopped)

void memprof_arm(mcache *c) { c->next_sample = draw(); }

// World stopped (memprof_sweep): a changed MemProfileRate takes effect now
// on every P, as gc's does at the next sample.
static void memprof_rearm(void) {
  int64_t rate = rate_now();
  if (rate == armed_rate) return;
  armed_rate = rate;
  mcache_arm_all();
}

// An allocation of the fast paths took next_sample below zero: draw the next
// distance and record p. Called from compiled code (the inlined fast path),
// so its caller is the program's allocation site.
NOINLINE void *rt_alloc_sampled(void *p, uintptr_t size) {
  rt_m *m = getm();
  m->locks++;
  m->mcache->next_sample = draw();
  m->locks--;
  if (rate_now() > 0) record(p, size, __builtin_frame_address(0));
  return p;
}

static _Atomic int64_t nop_next;  // allocations on an M with no P

// The slow path allocated p (clsize bytes): count it. fp is the frame of the
// exported allocation function that the program called.
void memprof_count(void *p, uintptr_t size, uintptr_t clsize, void *fp) {
  rt_m *m = getm();
  m->locks++;
  mcache *c = m->p ? m->p->mcache : NULL;
  bool hit;
  if (c) {
    hit = (c->next_sample -= (int64_t)clsize) < 0;
    if (hit) c->next_sample = draw();
  } else {
    hit = atomic_fetch_sub(&nop_next, (int64_t)clsize) - (int64_t)clsize < 0;
    if (hit) atomic_store(&nop_next, draw());
  }
  m->locks--;
  if (hit && rate_now() > 0) record(p, size, fp);
}

#endif

static uintptr_t slot_of(uintptr_t obj) { return (obj >> 4) * 0x9E3779B97F4A7C15ull; }

// mp_lock held.
static void obj_insert(uintptr_t obj, mp_bucket *b) {
  if ((mp_used + 1) * 2 > mp_cap) {
    uintptr_t ncap = mp_cap ? mp_cap * 2 : 1024;
    mp_obj *n = persistent_alloc(rt_mulsize(ncap, sizeof *n), 8);
    __builtin_memset(n, 0, ncap * sizeof *n);
    uintptr_t used = 0;
    for (uintptr_t i = 0; i < mp_cap; i++)
      if (mp_objs[i].obj > 1) {
        uintptr_t k = slot_of(mp_objs[i].obj) & (ncap - 1);
        while (n[k].obj) k = (k + 1) & (ncap - 1);
        n[k] = mp_objs[i];
        used++;
      }
    mp_objs = n;  // the old table is not returned (persistent memory)
    mp_cap = ncap;
    mp_used = used;
  }
  uintptr_t k = slot_of(obj) & (mp_cap - 1);
  while (mp_objs[k].obj > 1) k = (k + 1) & (mp_cap - 1);
  if (mp_objs[k].obj == 0) mp_used++;
  mp_objs[k] = (mp_obj){obj, b};
}

// mp_lock held: the object's entry, or NULL.
static mp_obj *obj_find(uintptr_t obj) {
  if (!mp_cap) return NULL;
  uintptr_t k = slot_of(obj) & (mp_cap - 1);
  for (uintptr_t probes = 0; probes < mp_cap && mp_objs[k].obj; probes++, k = (k + 1) & (mp_cap - 1))
    if (mp_objs[k].obj == obj) return &mp_objs[k];
  return NULL;
}

// rt_free of an object: a sampled one is freed now.
void memprof_free(uintptr_t obj) {
  if (!mp_cap) return;
  spin_lock(&mp_lock);
  mp_obj *o = obj_find(obj);
  if (o) {
    o->b->frees++;
    o->obj = 1;
  }
  spin_unlock(&mp_lock);
}

// World stopped, after marking: sampled objects the mark did not reach are
// freed by this cycle's sweep.
void memprof_sweep(bool (*marked)(uintptr_t)) {
#if RT_MSAMPLE
  memprof_rearm();
#endif
  if (!mp_cap) return;
  spin_lock(&mp_lock);
  for (uintptr_t i = 0; i < mp_cap; i++)
    if (mp_objs[i].obj > 1 && !marked(mp_objs[i].obj)) {
      mp_objs[i].b->frees++;
      mp_objs[i].obj = 1;
    }
  spin_unlock(&mp_lock);
}

// memprofRec in lib/src/runtime/profile.go.
typedef struct {
  int64_t alloc_bytes, free_bytes, alloc_objects, free_objects;
  int64_t nstk;
  rt_gouintptr stk[MP_FRAMES];
} rt_memprof_rec;
_Static_assert(sizeof(rt_memprof_rec) == 296, "rt_memprof_rec must have the layout of memprofRec (profile.go)");

// Up to n records into out (inuse_zero: also buckets with nothing in use);
// returns how many there are.
RT_API intptr_t rt_memprof_read(rt_memprof_rec *out, intptr_t n, int32_t inuse_zero) {
  intptr_t k = 0;
  spin_lock(&mp_lock);
  for (mp_bucket *b = mp_all; b; b = b->all) {
    if (!inuse_zero && b->allocs == b->frees) continue;
    if (k < n) {
      rt_memprof_rec *r = &out[k];
      r->alloc_objects = b->allocs;
      r->free_objects = b->frees;
      r->alloc_bytes = b->allocs * (int64_t)b->size;
      r->free_bytes = b->frees * (int64_t)b->size;
      r->nstk = b->nstk;
#if UINTPTR_MAX == UINT64_MAX
      __builtin_memcpy(r->stk, b->stk, sizeof r->stk);
#else
      for (int j = 0; j < MP_FRAMES; j++) r->stk[j] = b->stk[j];
#endif
    }
    k++;
  }
  spin_unlock(&mp_lock);
  return k;
}
