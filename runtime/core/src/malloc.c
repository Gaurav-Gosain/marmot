// malloc.c: the heap. Size classes, per-P caches, central span lists, page heap.
//
// All heap memory comes from one reserved arena, committed as it grows, so a
// pointer is a heap pointer iff it is in [rt_arena_start, rt_arena_used) and
// its page maps to an in-use span (rt_pagemap). Small objects (<= 32 KiB) live
// in spans of one size class and one kind (noscan, conservative, precise);
// large objects get their own span. Allocation state per span is Go's:
// allocbits plus freeindex, with a 64-bit alloc_cache of free bits so the
// fast path is a count-trailing-zeros and two stores. Precise objects record
// their pointer words in rt_heapbits, one bit per heap word.
//
// Stop-the-world safety: the fast path runs with m->locks raised, so an M is
// never stopped half way through updating a span. The GC flushes all caches
// while the world is stopped.

#include "malloc.h"

RT_DATA uint8_t rt_size_to_class8[1024 / 8 + 1];
RT_DATA uint8_t rt_size_to_class128[(MAX_SMALL - 1024) / 128 + 1];
RT_DATA uint32_t rt_class_size[NUM_CLASSES];
RT_DATA static uint8_t class_npages[NUM_CLASSES];

RT_NOTPTR uintptr_t rt_arena_start, rt_arena_used, rt_arena_end;
RT_ROOT mspan **rt_pagemap;
RT_ROOT uint64_t *rt_heapbits;
RT_NOTPTR static uintptr_t meta_committed;  // arena bytes whose pagemap and heapbits are committed

RT_DATA rt_spin heap_lock;
RT_ROOT mspan **allspans;
RT_DATA int32_t nallspans;
RT_DATA static int32_t capallspans;
RT_DATA _Atomic uint64_t heap_live;
#if RT_OS_DARWIN
bool rt_madv_reuse;  // unless MARMOT_MADV_REUSE=0 (os_reuse)
#endif
// Written under heap_lock, read without it by sysmon (gc_idle_wanted) and
// rt_gc_stats: atomic, as heap_live.
RT_DATA _Atomic uint64_t heap_sys, heap_released;
RT_DATA _Atomic uint64_t heap_inuse;  // bytes of spans that hold objects (gc's HeapInuse)
RT_DATA _Atomic uint64_t stat_mallocs, stat_total_alloc, stat_frees;
RT_DATA _Atomic uint64_t next_gc = 4 << 20;
RT_DATA uint64_t gc_trigger = 4 << 20;  // heap_live that starts a cycle (next_gc unless marking is concurrent)
RT_DATA int32_t gc_percent = 100;
RT_DATA int64_t rt_gcstress;
RT_DATA static _Atomic int64_t gcstress_count;

// cannot_stop: a stop of the world waits for this M. It holds or waits for an rt_mutex (lock.c), or
// it is pinned (procPin). Such an M never starts or waits for a cycle: the two would wait for each
// other.
INLINE bool cannot_stop(void) {
  rt_m *m = getm();
  return m && (m->rtlocks > 0 || m->locks > 0);
}

RT_ROOT static mspan empty_span;  // alloc_cache 0: always takes the slow path
RT_ROOT static fixalloc span_alloc;
RT_ROOT static fixalloc bits_alloc[5];  // 1, 2, 4, 8, 16 words
RT_ROOT static mcache *all_mcaches[257];
RT_DATA static int32_t nmcaches;
RT_DATA static uint8_t zerobase[16];
// Central lists per span class: spans with free objects and full spans.
RT_ROOT static mspan *central_partial[NUM_SPANCLASS];
RT_ROOT static mspan *central_full[NUM_SPANCLASS];

// Page heap free lists: exact sizes below 128 pages, one list for larger.
#define FREE_EXACT 128
RT_ROOT static mspan *free_exact[FREE_EXACT];
RT_ROOT static mspan *free_large;

// ---- size classes ----

// Object size and span bytes per class, as in the gc runtime.
static const uint32_t class_def[NUM_CLASSES][2] = {
    {0, 0},          {8, 8192},       {16, 8192},     {24, 8192},     {32, 8192},
    {48, 8192},      {64, 8192},      {80, 8192},     {96, 8192},     {112, 8192},
    {128, 8192},     {144, 8192},     {160, 8192},    {176, 8192},    {192, 8192},
    {208, 8192},     {224, 8192},     {240, 8192},    {256, 8192},    {288, 8192},
    {320, 8192},     {352, 8192},     {384, 8192},    {416, 8192},    {448, 8192},
    {480, 8192},     {512, 8192},     {576, 8192},    {640, 8192},    {704, 8192},
    {768, 8192},     {896, 8192},     {1024, 8192},   {1152, 8192},   {1280, 8192},
    {1408, 16384},   {1536, 8192},    {1792, 16384},  {2048, 8192},   {2304, 16384},
    {2688, 8192},    {3072, 24576},   {3200, 16384},  {3456, 24576},  {4096, 8192},
    {4864, 24576},   {5376, 16384},   {6144, 24576},  {6528, 32768},  {6784, 40960},
    {6912, 49152},   {8192, 8192},    {9472, 57344},  {9728, 49152},  {10240, 40960},
    {10880, 32768},  {12288, 24576},  {13568, 40960}, {14336, 57344}, {16384, 16384},
    {18432, 73728}, {19072, 57344}, {20480, 40960}, {21760, 65536}, {24576, 24576},
    {27264, 81920}, {28672, 57344}, {32768, 32768},
};

static void classes_init(void) {
  for (int c = 1; c < NUM_CLASSES; c++) {
    rt_class_size[c] = class_def[c][0];
    class_npages[c] = (uint8_t)(class_def[c][1] / PAGE_SIZE);
  }
  int c = 1;
  for (uint32_t s = 0; s <= 1024; s += 8) {
    while (rt_class_size[c] < s) c++;
    rt_size_to_class8[s / 8] = (uint8_t)c;
  }
  for (uint32_t s = 1024; s <= MAX_SMALL; s += 128) {
    while (rt_class_size[c] < s) c++;
    rt_size_to_class128[(s - 1024) / 128] = (uint8_t)c;
  }
}

// ---- metadata ----

static uint64_t *bits_new(uint32_t nwords) {
  int k = 0;
  while ((1u << k) < nwords) k++;
  return fixalloc_alloc(&bits_alloc[k]);
}

static void bits_free(uint64_t *b, uint32_t nwords) {
  int k = 0;
  while ((1u << k) < nwords) k++;
  fixalloc_free(&bits_alloc[k], b);
}

static void allspans_add(mspan *s) {
  if (nallspans == capallspans) {
    int32_t ncap = capallspans ? capallspans * 2 : 1024;
    mspan **n = os_map(rt_mulsize(ncap, sizeof *n));
    if (!n) rt_throw("out of memory (allspans)");
    if (nallspans) __builtin_memcpy(n, allspans, (uintptr_t)nallspans * sizeof *n);
    if (allspans) os_unmap(allspans, (uintptr_t)capallspans * sizeof *n);
    allspans = n;
    capallspans = ncap;
  }
  s->allidx = nallspans;
  allspans[nallspans++] = s;
}

static void allspans_remove(mspan *s) {
  int32_t i = s->allidx;
  mspan *last = allspans[--nallspans];
  allspans[i] = last;
  last->allidx = i;
  s->allidx = -1;
}

// ---- arena ----

static void arena_init(void) {
#if RT_ARCH_WASM32
  // wasm32: 4 GiB of linear memory in all, and a reservation is memory
  // grown at once (zeroed, backed by the engine only as it is touched).
  // A host may cap linear memory well below 256 MiB (Cloudflare Workers:
  // 128 MB for the whole isolate, where no grow of 256 MiB succeeds and
  // the program stopped at startup), so the largest size that the host
  // grows wins, down to 16 MiB.
  uintptr_t size = (uintptr_t)1 << 30, least = (uintptr_t)16 << 20;
#else
  uintptr_t size = (uintptr_t)64 << 30, least = (uintptr_t)256 << 20;
#endif
  void *p = NULL;
#if RT_RACE
  // TSan's Go mapping: the heap lies in 0xc000000000-0xe000000000.
  p = os_reserve_at((uintptr_t)0xc000000000, size);
  if (!p) rt_throw("race: cannot reserve the heap arena at 0xc000000000");
#endif
  while (!p && size >= least) {
    p = os_reserve(size);
    if (p) break;
    size >>= 1;
  }
  if (!p) rt_throw("cannot reserve heap arena");
  // Align the start to a page so page numbers are exact.
  uintptr_t start = ((uintptr_t)p + PAGE_SIZE - 1) & ~(PAGE_SIZE - 1);
  rt_arena_start = start;
  rt_arena_end = (uintptr_t)p + size;
  rt_arena_used = start;
  uintptr_t npages = (rt_arena_end - start) >> PAGE_SHIFT;
  rt_pagemap = os_reserve(npages * sizeof(mspan *) + rt_pagesize);
  rt_heapbits = os_reserve((rt_arena_end - start) / (8 * WORDSZ) + rt_pagesize);
  if (!rt_pagemap || !rt_heapbits) rt_throw("cannot reserve heap metadata");
}

// ---- card table ----

RT_ROOT uint8_t *rt_card_table;  // hidden (rt.h)
static uintptr_t card_table_size;

// 128 MiB of address space, mapped read-write and backed on first write
// (only the heap's cards are written while no cycle runs): no fault
// handling, and a card read of an untouched page sees 0 (dirty) and writes
// nothing. The cost of a mapping grows with its size on darwin, so the
// table is small and repeats.
static void cards_init(void) {
#if !RT_OS_WASI
  card_table_size = RT_CARD_MASK + 1;
  rt_card_table = os_map(card_table_size);
  if (!rt_card_table) card_table_size = 0;
#endif
}

RT_API RT_PRESERVE_ALL void rt_card_range(void *dst, uintptr_t n) {
  if (!rt_card_table || !n) return;
  uintptr_t a = (uintptr_t)dst >> RT_CARD_SHIFT, b = ((uintptr_t)dst + n - 1) >> RT_CARD_SHIFT;
  for (uintptr_t i = a; i <= b; i++) {
    uint8_t *c = &rt_card_table[i & RT_CARD_MASK];
    if (*c) *c = 0;
  }
}

static void meta_commit(uintptr_t upto) {
  if (upto <= meta_committed) return;
  uintptr_t ps = rt_pagesize;
  uintptr_t pm_lo = (meta_committed >> PAGE_SHIFT) * sizeof(mspan *);
  uintptr_t pm_hi = (upto >> PAGE_SHIFT) * sizeof(mspan *);
  pm_lo &= ~(ps - 1);
  pm_hi = (pm_hi + ps - 1) & ~(ps - 1);
  if (!os_commit((uint8_t *)rt_pagemap + pm_lo, pm_hi - pm_lo)) rt_throw("out of memory (pagemap)");
  uintptr_t hb_lo = (meta_committed / (8 * WORDSZ)) & ~(ps - 1);
  uintptr_t hb_hi = (upto / (8 * WORDSZ) + ps - 1) & ~(ps - 1);
  if (hb_hi > hb_lo && !os_commit((uint8_t *)rt_heapbits + hb_lo, hb_hi - hb_lo))
    rt_throw("out of memory (heapbits)");
  meta_committed = upto;
}

INLINE void pagemap_set(uintptr_t base, uintptr_t npages, mspan *s) {
  uintptr_t i = (base - rt_arena_start) >> PAGE_SHIFT;
  for (uintptr_t k = 0; k < npages; k++) rt_pagemap[i + k] = s;
}

INLINE mspan *pagemap_get(uintptr_t addr) {
  return rt_pagemap[(addr - rt_arena_start) >> PAGE_SHIFT];
}

// ---- page heap (heap_lock held) ----

static void freelist_insert(mspan *s) {
  mspan **head = s->npages < FREE_EXACT ? &free_exact[s->npages] : &free_large;
  s->prev = NULL;
  s->next = *head;
  if (*head) (*head)->prev = s;
  *head = s;
}

static void freelist_remove(mspan *s) {
  mspan **head = s->npages < FREE_EXACT ? &free_exact[s->npages] : &free_large;
  if (s->prev)
    s->prev->next = s->next;
  else
    *head = s->next;
  if (s->next) s->next->prev = s->prev;
  s->next = s->prev = NULL;
}

// Retire a span structure. Stale page map entries may still point to it, so
// mark it dead: it must never look like a free or in-use span again.
static void span_struct_free(mspan *s) {
  s->state = SPAN_DEAD;
  fixalloc_free(&span_alloc, s);
}

// A merged span is released only if both halves were; a released half
// merged into an unreleased one counts as backed again (its pages are
// released again by the next scavenge, which counts them then).
static void merge_released(mspan *s, mspan *o) {
#if RT_OS_DARWIN
  if (s->released != o->released && rt_madv_reuse) {
    // darwin (unless MARMOT_MADV_REUSE=0): release the backed half too, so the
    // merged span stays released and phys_footprint stays exact. Free
    // pages cost nothing to give back there (MADV_FREE_REUSABLE faults
    // nothing until the system takes them).
    mspan *b = s->released ? o : s;
    os_release((void *)b->base, b->npages * PAGE_SIZE);
    b->needzero = 1;
    heap_released += b->npages * PAGE_SIZE;
    s->released = 1;
    return;
  }
#endif
  if (s->released != o->released) heap_released -= (s->released ? s->npages : o->npages) * PAGE_SIZE;
  s->released &= o->released;
}

// Insert a free span, merging with free neighbors. The page map entries on
// both sides of s must be current (they are boundaries of other spans).
static void free_span_insert(mspan *s) {
  s->state = SPAN_FREE;
  if (s->base > rt_arena_start) {
    mspan *l = pagemap_get(s->base - 1);
    if (l && l->state == SPAN_FREE && l->limit == s->base) {
      freelist_remove(l);
      merge_released(s, l);
      s->base = l->base;
      s->npages += l->npages;
      s->needzero |= l->needzero;
      span_struct_free(l);
    }
  }
  if (s->limit < rt_arena_used) {
    mspan *r = pagemap_get(s->limit);
    if (r && r->state == SPAN_FREE && r->base == s->limit) {
      freelist_remove(r);
      merge_released(s, r);
      s->npages += r->npages;
      s->needzero |= r->needzero;
      span_struct_free(r);
    }
  }
  s->limit = s->base + s->npages * PAGE_SIZE;
  // Only the end pages need to map to a free span (for merging).
  rt_pagemap[(s->base - rt_arena_start) >> PAGE_SHIFT] = s;
  rt_pagemap[(s->limit - 1 - rt_arena_start) >> PAGE_SHIFT] = s;
  freelist_insert(s);
}

static void arena_grow(uintptr_t npages) {
  uintptr_t n = npages * PAGE_SIZE;
  uintptr_t chunk = 4 << 20;
  if (n < chunk) n = chunk;
  n = (n + rt_pagesize - 1) & ~(rt_pagesize - 1);
  if (rt_arena_used + n > rt_arena_end) {
    n = npages * PAGE_SIZE;
    if (rt_arena_used + n > rt_arena_end) rt_throw("out of memory: heap arena exhausted");
  }
  if (!os_commit((void *)rt_arena_used, n)) rt_throw("out of memory");
  uintptr_t base = rt_arena_used;
  rt_arena_used += n;
  meta_commit(rt_arena_used - rt_arena_start);
  heap_sys += n;
  mspan *s = fixalloc_alloc(&span_alloc);
  s->base = base;
  s->npages = n / PAGE_SIZE;
  s->limit = base + n;
  s->allidx = -1;
  free_span_insert(s);
}

// Allocate npages of pages as a new in-use span (not yet initialized).
static mspan *page_alloc(uintptr_t npages) {
  mspan *s = NULL;
  for (;;) {
    for (uintptr_t k = npages; k < FREE_EXACT && !s; k++)
      if (free_exact[k]) s = free_exact[k];
    if (!s) {
      // Best fit among large free spans.
      for (mspan *x = free_large; x; x = x->next)
        if (x->npages >= npages && (!s || x->npages < s->npages || (x->npages == s->npages && x->base < s->base))) s = x;
    }
    if (s) break;
    // Garbage waits unswept (gc.c, sweep_defer): sweep it all before the
    // heap grows.
    if (atomic_load_explicit(&sweep_deferred, memory_order_relaxed) && sweep_unswept_all()) continue;
    arena_grow(npages);
  }
  freelist_remove(s);
  // Published as SPAN_INUSE by the caller once its fields and bits are set:
  // a concurrent mark reads spans without the heap lock.
  s->state = SPAN_DEAD;
  s->unswept = 0;
  if (s->npages > npages) {
    mspan *rest = fixalloc_alloc(&span_alloc);
    rest->base = s->base + npages * PAGE_SIZE;
    rest->npages = s->npages - npages;
    rest->limit = s->limit;
    rest->needzero = s->needzero;
    rest->released = s->released;
    rest->allidx = -1;
    s->npages = npages;
    s->limit = rest->base;
    // Map s first: rest's left neighbor lookup reads s's last page.
    pagemap_set(s->base, s->npages, s);
    free_span_insert(rest);
  } else {
    pagemap_set(s->base, s->npages, s);
  }
  if (s->released) {
    os_reuse((void *)s->base, s->npages * PAGE_SIZE);
    heap_released -= s->npages * PAGE_SIZE;
    s->released = 0;
  }
  heap_inuse += s->npages * PAGE_SIZE;
  allspans_add(s);
  return s;
}

void span_free(mspan *s) {
  allspans_remove(s);
  heap_inuse -= s->npages * PAGE_SIZE;
  heap_released -= s->partrel;
  s->partrel = 0;
  if (s->allocbits) {
    uint32_t nw = (s->nelems + 63) / 64;
    bits_free(s->allocbits, nw);
    bits_free(s->markbits, nw);
    s->allocbits = s->markbits = NULL;
  }
  pagemap_set(s->base, s->npages, NULL);
  s->needzero = 1;
  s->cached = 0;
  s->cls = 0;
  s->kind = 0;
  s->ptrmap = NULL;
  s->finalizers = 0;
  free_span_insert(s);
}

// Return free memory to the OS after a GC, keeping up to retain bytes of
// free pages backed (the heap goal): a program that frees and allocates
// the same amount every cycle reuses its pages instead of faulting them in
// and clearing them again after each collection. The largest spans go
// first. Spans under 64 KiB are kept.
void heap_scavenge(uint64_t retain) { heap_scavenge_min(retain, 64 << 10); }

// heap_scavenge with spans of min bytes or more released (the idle
// collection releases down to the OS page).
void heap_scavenge_min(uint64_t retain, uintptr_t min) {
  if (min < rt_pagesize) min = rt_pagesize;
  uint64_t idle = 0;
  for (mspan *s = free_large; s; s = s->next)
    if (!s->released) idle += s->npages * PAGE_SIZE;
  for (uintptr_t k = 0; k < FREE_EXACT; k++)
    for (mspan *s = free_exact[k]; s; s = s->next)
      if (!s->released) idle += s->npages * PAGE_SIZE;
  if (idle <= retain) return;
  for (uintptr_t k = FREE_EXACT + 1; k-- > 0 && idle > retain;) {
    for (mspan *s = k == FREE_EXACT ? free_large : free_exact[k]; s && idle > retain; s = s->next) {
      uintptr_t n = s->npages * PAGE_SIZE;
      if (s->released || n < min) continue;
      os_release((void *)s->base, n);  // whole OS pages only
      s->released = 1;
      s->needzero = 1;
      heap_released += n;
      idle -= n;
    }
  }
}

// Release the OS pages inside small in-use spans that hold no allocated
// object (an object across a page boundary keeps both pages). Spans owned
// by a cache are skipped: their owner hands out objects without the lock.
// The pages read back as zero or stale; needzero makes the allocator clear
// each object it hands out from them. Returns the bytes released.
uintptr_t heap_scavenge_partial(void) {
  uintptr_t ps = rt_pagesize, total = 0;
  for (int32_t i = 0; i < nallspans; i++) {
    mspan *s = allspans[i];
    if (!s->cls || s->cached || s->unswept || s->state != SPAN_INUSE || s->partrel) continue;
    uintptr_t lo = (s->base + ps - 1) & ~(ps - 1), end = s->base + s->npages * PAGE_SIZE;
    uintptr_t got = 0;
    for (uintptr_t pg = lo; pg + ps <= end; pg += ps) {
      uintptr_t first = (pg - s->base) / s->elemsize, last = (pg + ps - 1 - s->base) / s->elemsize;
      if (last >= s->nelems) last = s->nelems - 1;
      bool used = false;
      for (uintptr_t k = first; k <= last && !used; k++) used = (s->allocbits[k / 64] >> (k % 64)) & 1;
      if (used) continue;
      os_release((void *)pg, ps);
      got += ps;
    }
    if (got) {
      s->needzero = 1;
      s->partrel = (uint32_t)got;
      total += got;
    }
  }
  heap_released += total;
  return total;
}

// ---- central lists (heap_lock held) ----

void central_reset(void) {
  __builtin_memset(central_partial, 0, sizeof central_partial);
  __builtin_memset(central_full, 0, sizeof central_full);
}

void central_put(mspan *s) {
  uint32_t spc = s->cls * NUM_KINDS + s->kind;
  uintptr_t nfree = 0;
  uint32_t nw = (s->nelems + 63) / 64;
  for (uint32_t i = 0; i < nw; i++) nfree += popcount64(~s->allocbits[i]);
  nfree -= nw * 64 - s->nelems;  // tail bits beyond nelems are zero
  mspan **head = nfree ? &central_partial[spc] : &central_full[spc];
  s->next = *head;
  *head = s;
}

static mspan *span_new_small(uint32_t cls, uint32_t kind) {
  mspan *s = page_alloc(class_npages[cls]);
  s->cls = (uint8_t)cls;
  s->kind = (uint8_t)kind;
  s->elemsize = rt_class_size[cls];
  s->nelems = (uint32_t)((s->npages * PAGE_SIZE) / s->elemsize);
  uint32_t nw = (s->nelems + 63) / 64;
  s->allocbits = bits_new(nw);
  s->markbits = bits_new(nw);
  s->freeindex = 0;
  s->divmul = (uint32_t)(0xffffffffu / (uint32_t)s->elemsize + 1);
  __atomic_store_n(&s->state, SPAN_INUSE, __ATOMIC_RELEASE);
  return s;
}

// Fill alloc_cache from allocbits starting at freeindex (a multiple of 64).
INLINE void refill_alloc_cache(mspan *s) {
  uint32_t w = s->freeindex / 64;
  s->alloc_cache = ~s->allocbits[w];
}

// Find the next free index at or after freeindex, updating alloc_cache.
// Returns nelems if the span is full.
static uint32_t next_free_index(mspan *s) {
  uint32_t fi = s->freeindex;
  uint32_t n = s->nelems;
  if (fi == n) return n;
  uint64_t cache = s->alloc_cache;
  for (;;) {
    if (cache) {
      uint32_t b = (uint32_t)__builtin_ctzll(cache);
      uint32_t r = fi + b;
      if (r >= n) {
        s->freeindex = n;
        s->alloc_cache = 0;
        return n;
      }
      s->alloc_cache = b == 63 ? 0 : cache >> (b + 1);
      s->freeindex = r + 1;
      if (s->freeindex % 64 == 0 && s->freeindex != n) refill_alloc_cache(s);
      return r;
    }
    // Move to the next 64-bit word.
    fi = (fi + 64) & ~63u;
    if (fi >= n) {
      s->freeindex = n;
      s->alloc_cache = 0;
      return n;
    }
    s->freeindex = fi;
    refill_alloc_cache(s);
    cache = s->alloc_cache;
  }
}

// Objects of cached span s handed out since it was cached.
static uint32_t span_handed_out(mspan *s) {
  uint32_t left = 0;
  if (s->freeindex < s->nelems) {
    uint32_t fi = s->freeindex;
    uint32_t nw = (s->nelems + 63) / 64;
    for (uint32_t w = fi / 64; w < nw; w++) {
      uint64_t free = ~s->allocbits[w];
      if (w == fi / 64) free &= ~0ull << (fi % 64);
      if (w == nw - 1 && s->nelems % 64) free &= (1ull << (s->nelems % 64)) - 1;
      left += (uint32_t)popcount64(free);
    }
  }
  return s->nfree_cached - left;
}

void mcache_pending(uint64_t *mallocs, uint64_t *bytes, uint64_t *frees) {
  uint64_t n = 0, b = 0, f = 0;
  spin_lock(&heap_lock);
  for (int32_t i = 0; i < nmcaches; i++) {
    mcache *c = all_mcaches[i];
    for (int j = 0; j < NUM_SPANCLASS; j++) {
      mspan *s = c->e[j].span;
      if (s == &empty_span) continue;
      uint32_t u = span_handed_out(s);
      n += u;
      b += (uint64_t)u * s->elemsize;
    }
    n += c->nreuse;
    b += c->reuse_bytes;
    f += c->nreuse;
  }
  spin_unlock(&heap_lock);
  *mallocs = n;
  *bytes = b;
  *frees = f;
}

// Return a cached span to the central lists. heap_lock held.
static void mcache_release(mspan *s) {
  // Objects at or after freeindex that are still free were never handed out.
  uint32_t left = 0;
  if (s->freeindex < s->nelems) {
    uint32_t fi = s->freeindex;
    uint32_t nw = (s->nelems + 63) / 64;
    for (uint32_t w = fi / 64; w < nw; w++) {
      uint64_t free = ~s->allocbits[w];
      if (w == fi / 64) free &= ~0ull << (fi % 64);
      if (w == nw - 1 && s->nelems % 64) free &= (1ull << (s->nelems % 64)) - 1;
      left += (uint32_t)popcount64(free);
    }
  }
  uint32_t used = s->nfree_cached - left;
  atomic_fetch_add(&stat_mallocs, used);
  atomic_fetch_add(&stat_total_alloc, (uint64_t)used * s->elemsize);
  atomic_fetch_sub(&heap_live, (uint64_t)left * s->elemsize);
  // Fold the cache's progress into allocbits: everything below freeindex
  // is allocated. While marking runs beside the program, the objects handed
  // out since the span was cached are allocated black.
  uint32_t fi = s->freeindex;
  if (rt_gc_marking) {
    for (uint32_t w = 0; w * 64 < fi; w++) {
      uint64_t upto = fi - w * 64 >= 64 ? ~0ull : (1ull << (fi - w * 64)) - 1;
      uint64_t fresh = upto & ~s->allocbits[w];
      if (fresh) __atomic_fetch_or(&s->markbits[w], fresh, __ATOMIC_RELAXED);
    }
  }
  for (uint32_t w = 0; w < fi / 64; w++) s->allocbits[w] = ~0ull;
  if (fi % 64) s->allocbits[fi / 64] |= (1ull << (fi % 64)) - 1;
  uint32_t nw = (s->nelems + 63) / 64;
  if (s->nelems % 64) s->allocbits[nw - 1] &= (1ull << (s->nelems % 64)) - 1;
  s->freeindex = 0;
  s->alloc_cache = 0;
  s->cached = 0;
}

// Take a span with free objects for spanclass spc into cache c.
static void mcache_refill(mcache *c, uint32_t spc) {
  uint32_t cls = spc / NUM_KINDS, kind = spc % NUM_KINDS;
  mspan *old = c->e[spc].span;
  spin_lock(&heap_lock);
  if (old != &empty_span) {
    // The cached span is exhausted: fold its state and retire it. Objects
    // of it on the freed list go too (rt_free: the list holds objects of
    // the cached span only); the sweep reclaims them.
    mcache_release(old);
    old->next = central_full[spc];
    central_full[spc] = old;
    c->e[spc].freed = NULL;
  }
  mspan *s = central_partial[spc];
  // After a concurrent cycle, spans of this class may wait unswept
  // (gc.c, sweep_defer): sweep them until one has a free object.
  while (!s && unswept[spc]) {
    mspan *u = unswept[spc];
    unswept[spc] = u->next;
    u->next = NULL;
    sweep_unswept(u);
    s = central_partial[spc];
  }
  if (s) {
    central_partial[spc] = s->next;
    s->next = NULL;
  } else {
    s = span_new_small(cls, kind);
  }
  s->freeindex = 0;
  refill_alloc_cache(s);
  // Pages released inside it come back as the cache allocates from it.
  if (s->partrel) os_reuse((void *)s->base, s->npages * PAGE_SIZE);
  heap_released -= s->partrel;
  s->partrel = 0;
  uint32_t nw = (s->nelems + 63) / 64;
  uint32_t nfree = 0;
  for (uint32_t i = 0; i < nw; i++) nfree += (uint32_t)popcount64(~s->allocbits[i]);
  nfree -= nw * 64 - s->nelems;
  s->nfree_cached = nfree;
  s->cached = 1;
  spin_unlock(&heap_lock);
  atomic_fetch_add(&heap_live, (uint64_t)nfree * s->elemsize);
  c->e[spc].span = s;
  SNAP_SPAN(s);
  TV2_HEAP_ALLOC();
}

mcache *mcache_new(void) {
  mcache *c = persistent_alloc(sizeof(mcache), 64);
  for (int i = 0; i < NUM_SPANCLASS; i++) c->e[i].span = &empty_span;
#if RT_MSAMPLE
  memprof_arm(c);
#endif
  spin_lock(&heap_lock);
  all_mcaches[nmcaches++] = c;
  spin_unlock(&heap_lock);
  return c;
}

#if RT_MSAMPLE
void mcache_arm_all(void) {
  spin_lock(&heap_lock);
  for (int32_t i = 0; i < nmcaches; i++) memprof_arm(all_mcaches[i]);
  spin_unlock(&heap_lock);
}
#endif

// World stopped. Return all cached spans; central lists are rebuilt by the
// sweep that follows.
void mcache_flush_all(void) {
  spin_lock(&heap_lock);
  for (int32_t i = 0; i < nmcaches; i++) {
    mcache *c = all_mcaches[i];
    for (int k = 0; k < NUM_SPANCLASS; k++) {
      mspan *s = c->e[k].span;
      if (s != &empty_span) {
        mcache_release(s);
        c->e[k].span = &empty_span;
      }
      c->e[k].freed = NULL;  // garbage to the GC; the sweep reclaims it
    }
  }
  // Spans on central lists also keep allocbits exact already.
  spin_unlock(&heap_lock);
}

// ---- allocation ----

// map_bits returns the n (1 to 64) bits of a pointer map from bit at on. It reads no byte that holds
// none of them.
INLINE uint64_t map_bits(const uint8_t *map, uintptr_t at, uintptr_t n) {
  const uint8_t *b = map + at / 8;
  uintptr_t skip = at % 8;
  uint64_t v = (uint64_t)(b[0] >> skip);
  for (uintptr_t got = 8 - skip; got < n; got += 8) v |= (uint64_t)*++b << got;
  return n == 64 ? v : v & ((1ull << n) - 1);
}

// rt_heapbits_set writes the pointer bits of the object of clsize bytes at p. It works on up to 64
// words at a time: an element that is short and starts at a bitmap word's next free bit is repeated
// up to the end of that word.
void rt_heapbits_set(uintptr_t p, uintptr_t size, uintptr_t clsize, const uint8_t *ptrmap,
                     uintptr_t elemsize) {
  static const uint8_t all_ptrs[1] = {1};
  if (!ptrmap || elemsize == 0 || elemsize % WORDSZ != 0) {
    // Invalid precise request: every word may be a pointer.
    ptrmap = all_ptrs;
    elemsize = WORDSZ;
    size = clsize;
  }
  uintptr_t w0 = (p - rt_arena_start) / WORDSZ;
  uintptr_t nw = clsize / WORDSZ;
  uintptr_t ew = elemsize / WORDSZ;
  uintptr_t used = size == elemsize ? ew : (size / elemsize) * ew;  // words covered by whole elements
  uintptr_t e = 0;                          // word index within the element
  for (uintptr_t i = 0; i < nw;) {
    uintptr_t w = w0 + i;
    uintptr_t shift = w % 64;
    uintptr_t n = 64 - shift;
    if (n > nw - i) n = nw - i;
    uint64_t bits = 0;
    uintptr_t m = i >= used ? 0 : n < used - i ? n : used - i;
    for (uintptr_t k = 0; k < m;) {
      uintptr_t left = m - k;
      uintptr_t c = ew - e < left ? ew - e : left;
      uint64_t v = map_bits(ptrmap, e, c);
      if (e == 0 && ew < left) {
        for (uintptr_t w2 = ew; w2 < left; w2 *= 2) v |= v << w2;
        if (left < 64) v &= (1ull << left) - 1;
        c = left;
        e = left % ew;
      } else if ((e += c) == ew) {
        e = 0;
      }
      bits |= v << k;
      k += c;
    }
    i += n;
    uint64_t mask = n == 64 ? ~0ull : ((1ull << n) - 1) << shift;
    rt_heapbits[w / 64] = (rt_heapbits[w / 64] & ~mask) | (bits << shift);
  }
}

static void *alloc_large(uintptr_t size, uint32_t kind, const uint8_t *ptrmap,
                         uintptr_t elemsize, bool zero) {
  uintptr_t npages = (size + PAGE_SIZE - 1) >> PAGE_SHIFT;
  if (npages == 0 || npages > (rt_arena_end - rt_arena_start) >> PAGE_SHIFT)
    rt_throw("out of memory: allocation size too large");
  spin_lock(&heap_lock);
  mspan *s = page_alloc(npages);
  s->cls = 0;
  s->kind = (uint8_t)kind;
  s->elemsize = npages * PAGE_SIZE;
  s->nelems = 1;
  s->allocbits = bits_new(1);
  s->markbits = bits_new(1);
  s->allocbits[0] = 1;
  if (rt_gc_marking) s->markbits[0] = 1;  // allocated black
  s->freeindex = 1;
  if (kind == RT_ALLOC_PRECISE) {
    s->ptrmap = ptrmap;
    s->ptrelem = elemsize;
    s->ptrcount = size / elemsize;
  }
  __atomic_store_n(&s->state, SPAN_INUSE, __ATOMIC_RELEASE);
  SNAP_SPAN(s);
  bool dirty = s->needzero;
  s->needzero = 0;
  spin_unlock(&heap_lock);
  // A scanned object is cleared up to its span's end: the tail past size is
  // scanned too, and a stale pointer there would keep garbage alive (and
  // hide from a concurrent mark, which does not scan objects allocated
  // during it).
  if (dirty && zero) __builtin_memset((void *)s->base, 0, kind == RT_ALLOC_NOSCAN ? size : s->elemsize);
  if (SNAP_SLACK && dirty) __builtin_memset((void *)(s->base + size), 0, s->elemsize - size);
  if (dirty && !zero) s->needzero = 1;  // not cleared here: the next owner of these pages must
  atomic_fetch_add(&heap_live, s->elemsize);
  atomic_fetch_add(&stat_mallocs, 1);
  atomic_fetch_add(&stat_total_alloc, s->elemsize);
  TV2_HEAP_ALLOC();
  return (void *)s->base;
}

INLINE uint32_t size_class(uintptr_t size) {
  return size <= 1024 ? rt_size_to_class8[(size + 7) >> 3]
                      : rt_size_to_class128[(size - 1024 + 127) >> 7];
}

// Allocate from the span cached for spc, refilling as needed. m->locks held.
static void *alloc_small_locked(mcache *c, uint32_t spc, uintptr_t size,
                                const uint8_t *ptrmap, uintptr_t elemsize, bool zero) {
  mspan *s = c->e[spc].span;
  uint32_t idx = s == &empty_span ? 0 : next_free_index(s);
  if (s == &empty_span || idx == s->nelems) {
    mcache_refill(c, spc);
    s = c->e[spc].span;
    idx = next_free_index(s);
    if (idx == s->nelems) rt_throw("mcache_refill: span has no free object");
  }
  uintptr_t p = s->base + idx * s->elemsize;
  if (s->needzero && zero) __builtin_memset((void *)p, 0, s->elemsize);
  if (s->kind == RT_ALLOC_PRECISE) rt_heapbits_set(p, size, s->elemsize, ptrmap, elemsize);
  return (void *)p;
}

#if RT_MSAMPLE
// The frame of the exported allocation function: the profile's stack starts
// at its caller.
#define ALLOC_FP , void *entry_fp
#define ALLOC_FP_ARG , __builtin_frame_address(0)
#else
#define ALLOC_FP
#define ALLOC_FP_ARG
#endif
static void *alloc_slow(uintptr_t size, uint32_t kind, const uint8_t *ptrmap, uintptr_t elemsize,
                        bool zero ALLOC_FP) {
  if (size == 0) return zerobase;
  if (kind > RT_ALLOC_PRECISE) rt_throw("rt_alloc: bad kind");
  if (kind == RT_ALLOC_PRECISE && (!ptrmap || elemsize == 0 || elemsize % WORDSZ != 0))
    kind = RT_ALLOC_CONSERVATIVE;
  rt_safepoint();
  if (UNLIKELY(rt_gcstress) &&
      (atomic_fetch_add(&gcstress_count, 1) + 1) % rt_gcstress == 0 && !cannot_stop())
    gc_collect(true);
  void *p;
  if (size > MAX_SMALL) {
    p = alloc_large(size, kind, ptrmap, elemsize, zero);
  } else {
    rt_m *m = getm();
    m->locks++;
    mcache *c = m->p->mcache;
    uint32_t spc = size_class(size) * NUM_KINDS + kind;
    p = alloc_small_locked(c, spc, size, ptrmap, elemsize, zero);
    if (UNLIKELY(rt_gcstress)) {
      // Keep every allocation on the slow path.
      spin_lock(&heap_lock);
      mspan *s = c->e[spc].span;
      mcache_release(s);
      c->e[spc].span = &empty_span;
      c->e[spc].freed = NULL;  // objects of s only (rt_free); s may go to another P
      central_put(s);
      spin_unlock(&heap_lock);
    }
    m->locks--;
  }
  if (atomic_load_explicit(&heap_live, memory_order_relaxed) >= gc_trigger && gc_trigger != UINT64_MAX)
    gc_collect(false);
#if RT_MSAMPLE
  memprof_count(p, size, size > MAX_SMALL ? size : rt_class_size[size_class(size)], entry_fp);
#else
  memprof_maybe(p, size, __builtin_frame_address(0));
#endif
  return p;
}

void *rt_alloc_slow(uintptr_t size, uint32_t kind, const uint8_t *ptrmap, uintptr_t elemsize) {
#if !RT_ARCH_WASM32  // wasm has no __builtin_return_address, and no asynchronous preemption
  if (UNLIKELY(preempt_on)) preempt_kept((uintptr_t)__builtin_return_address(0));
#endif
  return alloc_slow(size, kind, ptrmap, elemsize, true ALLOC_FP_ARG);
}

// MARMOT_POISON: rt_alloc_nozero memory is filled with 0xFB (0xFA marks
// freed memory), so a caller that reads a byte it did not write sees a
// nonzero value in tests instead of a lucky zero.
NOINLINE void *rt_alloc_nozero_slow(uintptr_t size) {
  void *p = alloc_slow(size, RT_ALLOC_NOSCAN, NULL, 0, false ALLOC_FP_ARG);
  if (UNLIKELY(rt_poison) && size) __builtin_memset(p, 0xFB, size);
  if (SNAP_SLACK && size - 1 < MAX_SMALL) {
    uintptr_t cs = rt_class_size[size_class(size)];
    __builtin_memset((char *)p + size, 0, cs - size);
  }
  return p;
}

#if RT_RACE
// Race builds: rt_alloc and rt_alloc_nozero below become the inner functions
// of wrappers (end of file) that tell TSan about each new object.
#define rt_alloc rt_alloc_norace
#define rt_alloc_nozero rt_alloc_nozero_norace
#endif

// A NOSCAN object whose contents are not zeroed: the caller overwrites all
// of it before reading (string and slice copies, conversion buffers).
// Inlinable from rtcore.bc.
RT_API void *rt_alloc_nozero(uintptr_t size) {
  if (LIKELY(size - 1 < MAX_SMALL) && LIKELY(!rt_poison) && !SNAP_SLACK) {
    uint32_t cls = size <= 1024 ? rt_size_to_class8[(size + 7) >> 3]
                                : rt_size_to_class128[(size - 1024 + 127) >> 7];
    rt_m *m = getm();
    m->locks++;
    mcentry *ent = &m->mcache->e[cls * NUM_KINDS + RT_ALLOC_NOSCAN];
    void *fr = ent->freed;
    if (UNLIKELY(fr != NULL)) {
      ent->freed = *(void **)fr;
      if (UNLIKELY(rt_gc_marking)) gc_mark_new(fr);
      m->mcache->nreuse++;
      m->mcache->reuse_bytes += rt_class_size[cls];
#if RT_MSAMPLE
      if (UNLIKELY((m->mcache->next_sample -= (int64_t)rt_class_size[cls]) < 0)) {
        m->locks--;
        return rt_alloc_sampled(fr, size);
      }
#endif
      m->locks--;
      return fr;
    }
    mspan *s = ent->span;
    uint64_t cache = s->alloc_cache;
    if (LIKELY(cache != 0)) {
      uint32_t b = (uint32_t)__builtin_ctzll(cache);
      uint32_t idx = s->freeindex + b;
      uint32_t fi = idx + 1;
      if (LIKELY(idx < s->nelems && (fi % 64 != 0 || fi == s->nelems))) {
        s->alloc_cache = (cache >> b) >> 1;
        s->freeindex = fi;
#if RT_MSAMPLE
        if (UNLIKELY((m->mcache->next_sample -= (int64_t)s->elemsize) < 0)) {
          m->locks--;
          return rt_alloc_sampled((void *)(s->base + idx * s->elemsize), size);
        }
#endif
        m->locks--;
        return (void *)(s->base + idx * s->elemsize);
      }
    }
    m->locks--;
  }
  return rt_alloc_nozero_slow(size);
}

// Heap bits for a single-element precise object of at most 8 words (one
// ptrmap byte) in a class of at most 8 words.
INLINE void heapbits_byte(uintptr_t p, uintptr_t size, uintptr_t clsize, uint8_t pm) {
  uint64_t bits = pm & ((1u << (size / WORDSZ)) - 1);
  uint64_t mask = (1ull << (clsize / WORDSZ)) - 1;
  uintptr_t w = (p - rt_arena_start) / WORDSZ;
  uintptr_t sh = w % 64;
  uint64_t *hb = &rt_heapbits[w / 64];
  hb[0] = (hb[0] & ~(mask << sh)) | (bits << sh);
  if (sh + clsize / WORDSZ > 64) hb[1] = (hb[1] & ~(mask >> (64 - sh))) | (bits >> (64 - sh));
}

// Cold part of the fast path: zeroing larger objects and general heap bits.
NOINLINE void rt_alloc_finish(uintptr_t p, uintptr_t size, uintptr_t clsize, uint32_t kind,
                              const uint8_t *ptrmap, uintptr_t elemsize, bool zero) {
  if (zero) __builtin_memset((void *)p, 0, clsize);
  if (kind == RT_ALLOC_PRECISE) rt_heapbits_set(p, size, clsize, ptrmap, elemsize);
}

// Fast path: small objects from the P's cache. Inlinable from rtcore.bc.
RT_API void *rt_alloc(uintptr_t size, uint32_t kind, const uint8_t *ptrmap, uintptr_t elemsize) {
  if (LIKELY(size - 1 < MAX_SMALL && kind <= RT_ALLOC_PRECISE)) {
    uint32_t cls = size <= 1024 ? rt_size_to_class8[(size + 7) >> 3]
                                : rt_size_to_class128[(size - 1024 + 127) >> 7];
    rt_m *m = getm();
    m->locks++;
    mcentry *ent = &m->mcache->e[cls * NUM_KINDS + kind];
    void *fr = ent->freed;
    if (UNLIKELY(fr != NULL)) {
      // An object returned with rt_free: reuse it.
      ent->freed = *(void **)fr;
      if (UNLIKELY(rt_gc_marking)) gc_mark_new(fr);
      uintptr_t p = (uintptr_t)fr, es = rt_class_size[cls];
      m->mcache->nreuse++;
      m->mcache->reuse_bytes += es;
      if (LIKELY(es <= 8 * WORDSZ && (kind != RT_ALLOC_PRECISE || (elemsize == size && ptrmap)))) {
        uint64_t *q = (uint64_t *)p;
        for (uintptr_t i = 0; i < es / 8; i++) __atomic_store_n(&q[i], 0, __ATOMIC_RELAXED);
        if (kind == RT_ALLOC_PRECISE) heapbits_byte(p, size, es, ptrmap[0]);
      } else {
        rt_alloc_finish(p, size, es, kind, ptrmap, elemsize, true);
      }
#if RT_MSAMPLE
      if (UNLIKELY((m->mcache->next_sample -= (int64_t)es) < 0)) {
        m->locks--;
        return rt_alloc_sampled(fr, size);
      }
#endif
      m->locks--;
      return fr;
    }
    mspan *s = ent->span;
    uint64_t cache = s->alloc_cache;
    if (LIKELY(cache != 0)) {
      uint32_t b = (uint32_t)__builtin_ctzll(cache);
      uint32_t idx = s->freeindex + b;
      uint32_t fi = idx + 1;
      if (LIKELY(idx < s->nelems && (fi % 64 != 0 || fi == s->nelems))) {
        s->alloc_cache = (cache >> b) >> 1;
        s->freeindex = fi;
        uintptr_t es = s->elemsize;
        uintptr_t p = s->base + idx * es;
        bool zero = s->needzero;
        if (LIKELY(es <= 8 * WORDSZ && (kind != RT_ALLOC_PRECISE || (elemsize == size && ptrmap)))) {
          if (zero) {
            uint64_t *q = (uint64_t *)p;
            for (uintptr_t i = 0; i < es / 8; i++) __atomic_store_n(&q[i], 0, __ATOMIC_RELAXED);
          }
          if (kind == RT_ALLOC_PRECISE) heapbits_byte(p, size, es, ptrmap[0]);
        } else {
          rt_alloc_finish(p, size, es, kind, ptrmap, elemsize, zero);
        }
#if RT_MSAMPLE
        if (UNLIKELY((m->mcache->next_sample -= (int64_t)es) < 0)) {
          m->locks--;
          return rt_alloc_sampled((void *)p, size);
        }
#endif
        m->locks--;
        return (void *)p;
      }
    }
    m->locks--;
  }
  return rt_alloc_slow(size, kind, ptrmap, elemsize);
}

#if RT_OS_LINUX
// Linux, unless MARMOT_NOHUGE=0: no transparent huge pages for the card
// table and the heap metadata (page map, heap bits). With THP=always, the
// first touch of a 2 MiB-aligned region commits a whole huge page, so a
// program that uses a few hundred KiB of heap pays 2 MiB or more for each
// sparse table.
static bool rt_nohuge;
#endif

void malloc_init(void) {
#if RT_OS_LINUX
  const char *nh = rt_getenv("MARMOT_NOHUGE");
  rt_nohuge = !(nh && nh[0] == '0');
#endif
  cards_init();
  os_data_segments_init();
  poison_init();
  classes_init();
  fixalloc_init(&span_alloc, sizeof(mspan));
  for (int k = 0; k < 5; k++) fixalloc_init(&bits_alloc[k], (uintptr_t)8 << k);
  arena_init();
#if RT_OS_LINUX
  if (rt_nohuge) {
    if (rt_card_table) os_nohuge(rt_card_table, card_table_size);
    uintptr_t npages = (rt_arena_end - rt_arena_start) >> PAGE_SHIFT;
    os_nohuge(rt_pagemap, npages * sizeof(mspan *));
    os_nohuge(rt_heapbits, (rt_arena_end - rt_arena_start) / (8 * WORDSZ));
    // The heap itself keeps huge pages: marking its first 2 MiB cost
    // allocation-heavy programs up to 36% (strconcat, quicksort).
  }
#endif
  // Keep the first page unused: rt_arena_start itself is stored in the data
  // segment, which the GC scans conservatively.
  spin_lock(&heap_lock);
  arena_grow(1);
  mspan *first = page_alloc(1);
  first->cls = 0;
  first->nelems = 0;
  first->elemsize = PAGE_SIZE;
  first->state = SPAN_INUSE;
  allspans_remove(first);  // never swept, never freed
  spin_unlock(&heap_lock);
  bool ok;
  int64_t n = rt_atoi(rt_getenv("MARMOT_GCSTRESS"), &ok);
  if (ok && n > 0) rt_gcstress = n;
#if RT_OS_DARWIN
  // On by default; MARMOT_MADV_REUSE=0 turns it off.
  const char *mr = rt_getenv("MARMOT_MADV_REUSE");
  rt_madv_reuse = !(mr && mr[0] == '0');
#endif
  const char *g = rt_getenv("GOGC");
  if (g && __builtin_strcmp(g, "off") == 0) {
    gc_percent = -1;
  } else {
    n = rt_atoi(g, &ok);
    if (ok) gc_percent = (int32_t)n;
  }
}

// 1 if p points into an allocated heap object (as gc's spanOfHeap != nil):
// a page map lookup and an allocation bit test, no locks. 0 for globals,
// stacks, region memory and C memory.
RT_API int32_t rt_heap_object(void *ptr) {
  uintptr_t p = (uintptr_t)ptr;
  if (p - rt_arena_start >= rt_arena_used - rt_arena_start) return 0;
  mspan *s = rt_pagemap[(p - rt_arena_start) >> PAGE_SHIFT];
  if (!s || s->state != SPAN_INUSE || p < s->base || p >= s->limit) return 0;
  uintptr_t idx = s->cls ? (uintptr_t)(((uint64_t)(p - s->base) * s->divmul) >> 32) : 0;
  if (idx >= s->nelems) return 0;
  // A cached span's allocation bits lag behind its free index: everything
  // below the free index has been handed out.
  if (s->cached && idx < s->freeindex) return 1;
  // The background sweep (sweep_span_running) stores the word atomically
  // while this runs.
  return (int32_t)((__atomic_load_n(&s->allocbits[idx / 64], __ATOMIC_RELAXED) >> (idx % 64)) & 1);
}

// The heap object p points into (gc's findObject for cgocheck): its start
// in *base, its size in *size (the size class or the large span), and how
// its pointer words are known. Lock free, like rt_heap_object.
RT_API int32_t rt_heap_object_span(void *ptr, void **base, uintptr_t *size) {
  uintptr_t p = (uintptr_t)ptr;
  if (!rt_heap_object(ptr)) return RT_HEAPOBJ_NONE;
  mspan *s = rt_pagemap[(p - rt_arena_start) >> PAGE_SHIFT];
  uintptr_t idx = s->cls ? (uintptr_t)(((uint64_t)(p - s->base) * s->divmul) >> 32) : 0;
  *base = (void *)(s->base + idx * s->elemsize);
  *size = s->elemsize;
  switch (s->kind) {
    case RT_ALLOC_NOSCAN: return RT_HEAPOBJ_NOSCAN;
    case RT_ALLOC_PRECISE: return RT_HEAPOBJ_PRECISE;
    default: return RT_HEAPOBJ_CONSERVATIVE;
  }
}

// For an object rt_heap_object_span reported as RT_HEAPOBJ_PRECISE: 1 if
// the word at byte offset off (a multiple of the word size) of the object at base is a
// pointer slot.
RT_API int32_t rt_heap_ptr_word(void *base, uintptr_t off) {
  uintptr_t b = (uintptr_t)base;
  mspan *s = rt_pagemap[(b - rt_arena_start) >> PAGE_SHIFT];
  if (off >= s->elemsize) return 0;
  if (s->cls) {
    uintptr_t w = (b + off - rt_arena_start) / WORDSZ;
    return (int32_t)((rt_heapbits[w / 64] >> (w % 64)) & 1);
  }
  uintptr_t e = off / s->ptrelem, i = (off % s->ptrelem) / WORDSZ;
  if (e >= s->ptrcount) return 0;
  return (s->ptrmap[i / 8] >> (i % 8)) & 1;
}

// A large object freed early gives its pages back to the OS at once from this
// size on: larger allocations cannot reuse them, so they would stay resident.
#define RT_FREE_RELEASE_MIN ((uintptr_t)1 << 20)

// Return a heap object the compiler proved dead. Small objects go on this
// thread's list for their class and are handed out by the next allocation
// of that class; large objects give their pages back at once. Pointers that
// are not to the start of a heap object (zero-size objects, regions,
// stacks, globals, interior pointers) are ignored.
void rt_free(void *ptr, uintptr_t size);

// rt_free outside a concurrent mark, nothing during one: for objects that
// were reachable until just now (a map's old table), which a marker may
// already hold gray.
RT_API void rt_free_idle(void *ptr, uintptr_t size) {
  // No stop (rt_safepoint, the SIGURG handler) between the test and the
  // free: a mark begins only at a stop, which waits while locks > 0.
  rt_m *m = getm();
  if (m) m->locks++;
  if (!rt_gc_marking) rt_free(ptr, size);
  if (m) m->locks--;
}

RT_API void rt_free(void *ptr, uintptr_t size) {
  uintptr_t p = (uintptr_t)ptr;
  if (p - rt_arena_start >= rt_arena_used - rt_arena_start) return;
  if (UNLIKELY(memprof_cap)) memprof_free(p);
  mspan *s = rt_pagemap[(p - rt_arena_start) >> PAGE_SHIFT];
  if (!s || s->state != SPAN_INUSE || p < s->base || p >= s->limit) return;
  if (s->cls == 0) {
    if (p != s->base) return;
#if RT_RACE
    race_free(ptr, s->elemsize);
#endif
    // A concurrent mark may be reading this span's bits; the sweep frees it.
    if (rt_gc_marking) return;
    spin_lock(&heap_lock);
    if (UNLIKELY(rt_poison) && s->state == SPAN_INUSE && !s->poisoned && s->allocbits[0]) {
      poison_free_large(s);
      atomic_fetch_add(&stat_frees, 1);
    } else if (s->state == SPAN_INUSE && !s->cached && !s->unswept && s->allocbits[0] && !s->poisoned) {
      s->allocbits[0] = 0;
      atomic_fetch_sub(&heap_live, s->elemsize);
      atomic_fetch_add(&stat_frees, 1);
      uintptr_t n = s->npages * PAGE_SIZE;
      if (n >= RT_FREE_RELEASE_MIN && !s->released) {
        // A large array freed early (a map's old table): its pages would
        // stay resident until a scavenge, and larger allocations cannot
        // reuse them.
        os_release((void *)s->base, n);
        s->released = 1;
        s->needzero = 1;
        heap_released += n;
      }
      span_free(s);
    }
    spin_unlock(&heap_lock);
    return;
  }
  uintptr_t off = p - s->base;
  if (off % s->elemsize != 0) return;
#if RT_RACE
  race_free(ptr, s->elemsize);
#endif
  if (UNLIKELY(rt_poison)) {
    poison_free_small(p, s->elemsize);
    atomic_fetch_add(&stat_frees, 1);
    return;
  }
  rt_m *m = getm();
  if (!m || !m->mcache) return;
  m->locks++;
  mcentry *ent = &m->mcache->e[s->cls * NUM_KINDS + s->kind];
  // Only an object of the span this P allocates from goes on its list
  // (mcache_refill drops the list when the span leaves the cache). The
  // reuse in rt_alloc writes the object's heap bits with a plain
  // read-modify-write of a word shared with its neighbours; the P that
  // caches the span writes the same words for new neighbours, unlocked. A
  // freed object of another P's span (a map grown after its goroutine moved)
  // could lose a neighbour's pointer bit: a missed mark. Others wait for the
  // sweep.
  if (ent->span == s) {
    *(void **)p = ent->freed;
    ent->freed = (void *)p;
  }
  m->locks--;
  (void)size;
}

#if RT_RACE
#undef rt_alloc
#undef rt_alloc_nozero
// gc's racemalloc: a new object starts with clean shadow, so a reused
// address does not race with the previous object's accesses.
RT_API void *rt_alloc(uintptr_t size, uint32_t kind, const uint8_t *ptrmap, uintptr_t elemsize) {
  void *p = rt_alloc_norace(size, kind, ptrmap, elemsize);
  if (size) race_malloc(p, size, __builtin_return_address(0));
  return p;
}
RT_API void *rt_alloc_nozero(uintptr_t size) {
  void *p = rt_alloc_nozero_norace(size);
  if (size) race_malloc(p, size, __builtin_return_address(0));
  return p;
}
#endif

#if RT_SNAP
// Graph mode (snap.c): return the current thread's cached spans, so the
// next package's objects start on spans (and pages) of their own. Without a
// GC, nothing puts a released span back on a central list.
void rt_snap_flush_mcache(void) {
  rt_m *m = getm();
  if (!m || !m->mcache) return;
  spin_lock(&heap_lock);
  mcache *c = m->mcache;
  for (int k = 0; k < NUM_SPANCLASS; k++) {
    mspan *s = c->e[k].span;
    if (s != &empty_span) {
      mcache_release(s);
      s->next = central_full[k];
      central_full[k] = s;
      c->e[k].span = &empty_span;
    }
    c->e[k].freed = NULL;
  }
  spin_unlock(&heap_lock);
}
#endif
