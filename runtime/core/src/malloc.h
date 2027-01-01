// malloc.h: heap layout shared by malloc.c, gc.c and the inlinable fast path.

#ifndef MARMOT_MALLOC_H
#define MARMOT_MALLOC_H

#include "internal.h"

// The heap's word: the unit of the pointer bitmaps (rt_heapbits, ptrmaps)
// and of conservative scans. 8 bytes, or 4 on wasm32.
#define WORDSZ ((uintptr_t)sizeof(uintptr_t))

#pragma GCC visibility push(hidden)

#define PAGE_SHIFT 13
#define PAGE_SIZE ((uintptr_t)1 << PAGE_SHIFT)
#define MAX_SMALL 32768
#define NUM_CLASSES 68            // class 0 is unused (large objects)
#define NUM_KINDS 3               // RT_ALLOC_NOSCAN, CONSERVATIVE, PRECISE
#define NUM_SPANCLASS (NUM_CLASSES * NUM_KINDS)

enum { SPAN_FREE = 0, SPAN_INUSE = 1, SPAN_DEAD = 2 };

struct mspan {
  // Hot fields for the allocation fast path.
  uint64_t alloc_cache;    // free bits for [freeindex, next multiple of 64), 1 = free
  uint32_t freeindex;      // next index to examine
  uint32_t nelems;
  uintptr_t base;
  uintptr_t elemsize;      // object size (whole span size for large objects)
  uint8_t needzero;        // memory may be dirty
  uint8_t kind;            // RT_ALLOC_*
  uint8_t cls;             // size class, 0 for a large object
  uint8_t state;           // SPAN_FREE or SPAN_INUSE
  uint8_t cached;          // owned by an mcache
  uint8_t released;        // free span returned to the OS
  uint8_t finalizers;      // some object in the span has a finalizer
  uint8_t poisoned;        // MARMOT_POISON: large object freed with rt_free (pages inaccessible)
  uint8_t unswept;         // on an unswept list: marked by the last cycle, not yet swept (gc.c)
  uintptr_t limit;         // base + npages*PAGE_SIZE
  uintptr_t npages;
  mspan *next, *prev;      // central or free list links
  uint64_t *allocbits;     // 1 = allocated (valid below freeindex too after refill)
  uint64_t *markbits;
  uint32_t nfree_cached;   // free objects when it was cached
  int32_t allidx;          // index in allspans
  uint32_t divmul;         // index = (offset * divmul) >> 32 for small spans
  uint32_t swept_live;     // live objects found by the last sweep
  uint32_t partrel;        // bytes of free OS pages released inside this in-use span
  // Large precise objects: pointer map of one element.
  const uint8_t *ptrmap;
  uintptr_t ptrelem;       // element size
  uintptr_t ptrcount;      // number of elements
};

// Per span class: the cached span and a list of objects returned with
// rt_free (linked through their first word), reused first. The lists are
// dropped at every GC (those objects are garbage to the GC and the sweep
// reclaims them), so an object is never handed out twice.
typedef struct mcentry {
  mspan *span;
  void *freed;
} mcentry;

// MARMOT_POISON (poison.c).
extern bool rt_poison;
void poison_init(void);
void poison_free_small(uintptr_t p, uintptr_t size);
void poison_free_large(mspan *s);
void poison_free_chunk(uintptr_t data, uintptr_t n);
void poison_gc(void (*mark)(uintptr_t p));
bool poison_fault(uintptr_t addr, uintptr_t pc);
void poison_fault_hint(uintptr_t addr);
bool region_poisoned_at(uintptr_t addr);

struct mcache {
  mcentry e[NUM_SPANCLASS];
  uint64_t nreuse;       // allocations served from an rt_free list (each also ends a dead object)
  uint64_t reuse_bytes;  // their bytes
#if RT_MSAMPLE
  int64_t next_sample;  // bytes left before the allocation profile samples one (memprof.c)
#endif
};

// World stopped: allocations made from the caches but not yet in stat_mallocs.
void mcache_pending(uint64_t *mallocs, uint64_t *bytes, uint64_t *frees);

// Exported (non-static) so the fast path can be inlined from rtcore.bc.
extern uint8_t rt_size_to_class8[1024 / 8 + 1];
extern uint8_t rt_size_to_class128[(MAX_SMALL - 1024) / 128 + 1];
extern uint32_t rt_class_size[NUM_CLASSES];
extern uintptr_t rt_arena_start, rt_arena_used, rt_arena_end;
extern mspan **rt_pagemap;
extern uint64_t *rt_heapbits;

void *rt_alloc_slow(uintptr_t size, uint32_t kind, const uint8_t *ptrmap, uintptr_t elemsize)
    NOINLINE;
void rt_heapbits_set(uintptr_t p, uintptr_t size, uintptr_t clsize, const uint8_t *ptrmap,
                     uintptr_t elemsize) NOINLINE;
void rt_alloc_finish(uintptr_t p, uintptr_t size, uintptr_t clsize, uint32_t kind,
                     const uint8_t *ptrmap, uintptr_t elemsize, bool zero) NOINLINE;
#if RT_MSAMPLE
// MARMOT_MSAMPLE builds (build/lib/msample): the allocation profile counts
// the bytes of every allocation down from mcache.next_sample, in the fast
// paths too, and records the one that takes it below zero (memprof.c).
void *rt_alloc_sampled(void *p, uintptr_t size) NOINLINE;
void memprof_count(void *p, uintptr_t size, uintptr_t clsize, void *fp);
void memprof_arm(mcache *c);
void mcache_arm_all(void);  // memprof_arm for every P's cache
#endif

// Internal to the heap.
extern rt_spin heap_lock;
extern mspan **allspans;
extern int32_t nallspans;
extern _Atomic uint64_t heap_live;
extern _Atomic uint64_t heap_sys, heap_released, heap_inuse;
extern _Atomic uint64_t stat_mallocs, stat_total_alloc, stat_frees;
extern _Atomic uint64_t next_gc;
extern uint64_t gc_trigger;
extern int32_t gc_percent;
void span_free(mspan *s);   // heap_lock held
void central_reset(void);   // heap_lock held
void central_put(mspan *s); // heap_lock held, swept span with free or full
void heap_scavenge(uint64_t retain);   // heap_lock held
// The sweep a concurrent cycle leaves for after its second stop (gc.c): the
// unswept spans by span class, large spans last, all with heap_lock held.
extern mspan *unswept[NUM_SPANCLASS + 1];
extern _Atomic bool sweep_deferred;  // some span may be unswept
void sweep_unswept(mspan *s);        // heap_lock held; s off its list
bool sweep_unswept_all(void);        // heap_lock held; false if none was left
// memprof.c: allocation sampling (runtime.MemProfile).
extern uintptr_t memprof_cap;
void memprof_maybe(void *p, uintptr_t size, void *fp);
void memprof_free(uintptr_t obj);
void memprof_sweep(bool (*marked)(uintptr_t));
void heap_scavenge_min(uint64_t retain, uintptr_t min);  // heap_lock held
uintptr_t heap_scavenge_partial(void);                   // heap_lock held
void gc_collect(bool forced);
void gc_mark_new(void *p);  // an object reused while marking runs: allocated black
bool gc_has_finalizers(void);

INLINE uintptr_t popcount64(uint64_t x) { return (uintptr_t)__builtin_popcountll(x); }

#pragma GCC visibility pop

#endif
