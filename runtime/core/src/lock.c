// lock.c: rt_mutex for the Go runtime, internal spin locks, notes.

#include "internal.h"

#if defined(__has_feature)
#if __has_feature(thread_sanitizer)
#include <unistd.h>
#define RT_TSAN_SIGNALS 1  // the runtime itself built with -fsanitize=thread
#endif
#endif

// Lock word states.
enum { UNLOCKED = 0, LOCKED = 1, CONTENDED = 2 };

INLINE void cpu_relax(void) {
#if RT_ARCH_ARM64
  __asm__ volatile("yield");
#elif RT_ARCH_AMD64
  __asm__ volatile("pause");
#endif  // wasm: one thread, nothing to wait for
}

static void lock_slow(_Atomic uint32_t *v) {
  for (int spin = 0; spin < 64; spin++) {
    uint32_t s = atomic_load_explicit(v, memory_order_relaxed);
    if (s == UNLOCKED &&
        atomic_compare_exchange_weak_explicit(v, &s, LOCKED, memory_order_acquire,
                                              memory_order_relaxed))
      return;
    cpu_relax();
  }
  // Mark contended and sleep until it is released.
  while (atomic_exchange_explicit(v, CONTENDED, memory_order_acquire) != UNLOCKED) {
#if RT_TSAN_SIGNALS
    // A worldsema waiter sleeps here with its P running, and the stop of
    // the world stops it with a signal (sigurg). TSan defers a signal that
    // arrives outside an intercepted call, and the futex wait is a raw
    // syscall: the signal waited for the release and the release for the
    // stop, so a TSan run hung. Wake every millisecond and make one
    // intercepted blocking call, which runs the deferred handlers.
    os_futex_wait(v, CONTENDED, 1000000);
    usleep(0);
#else
    os_futex_wait(v, CONTENDED, -1);
#endif
  }
}

INLINE void lock_word(_Atomic uint32_t *v) {
  uint32_t s = UNLOCKED;
  if (LIKELY(atomic_compare_exchange_weak_explicit(v, &s, LOCKED, memory_order_acquire,
                                                   memory_order_relaxed)))
    return;
  lock_slow(v);
}

INLINE void unlock_word(_Atomic uint32_t *v) {
  if (UNLIKELY(atomic_exchange_explicit(v, UNLOCKED, memory_order_release) == CONTENDED))
    os_futex_wake(v, false);
}

// rt_mutex: m->rtlocks counts the rt_mutexes the M holds or waits for, from
// before it tries the word until after it released it, and an M with
// m->rtlocks > 0 is not stopped for GC or preempted (rt_safepoint, sigurg,
// preempt.c), as gc's lock raises m.locks. A stop of the world waits until
// the holder lets go and every waiter has had its turn. A holder must not
// stop: a pinned M (procPin, m->locks > 0) waiting on its mutex cannot stop
// either, and the stop would wait for it forever (sync.Pool's pinSlow
// unlocks a Mutex, semrelease1 takes the sema root lock, whose holder had
// stopped at the safepoint of its sudog allocation). A waiter must not stop
// either: woken by the unlock and stopped before it takes the word, it
// leaves a pinned waiter asleep on a free mutex (verify/model stw_test.go).
// So a critical section never blocks, enters a syscall or waits for a GC:
// an allocation that holds one starts no collection (gc.c). The signal
// fences order the count against the word for this M's own handler. A
// mutex is released on the M that took it, even when a goroutine parks with
// it (the unlock runs on g0).
RT_API void rt_lock(rt_mutex *mu) {
  rt_m *m = getm();
  if (m) m->rtlocks++;
  atomic_signal_fence(memory_order_seq_cst);
  lock_word((_Atomic uint32_t *)&mu->state);
}
RT_API void rt_unlock(rt_mutex *mu) {
  unlock_word((_Atomic uint32_t *)&mu->state);
  atomic_signal_fence(memory_order_seq_cst);
  rt_m *m = getm();
  if (m) m->rtlocks--;
}

// The same, not counted, for a mutex held across a syscall or a stop of the
// world, whose holder may change M before it releases it (gc_mu), and for
// worldsema, whose waiters must stay stoppable: they wait for a whole
// collection, and its holder stops the world itself.
void rt_lock_nocount(rt_mutex *mu) { lock_word((_Atomic uint32_t *)&mu->state); }
void rt_unlock_nocount(rt_mutex *mu) { unlock_word((_Atomic uint32_t *)&mu->state); }

void spin_lock(rt_spin *l) {
  rt_m *m = getm();
  if (m) m->locks++;
  lock_word(&l->v);
}

void spin_unlock(rt_spin *l) {
  unlock_word(&l->v);
  rt_m *m = getm();
  if (m) m->locks--;
}

// ---- notes ----

void noteclear(note *n) { atomic_store_explicit(&n->key, 0, memory_order_relaxed); }

void notewakeup(note *n) {
  uint32_t old = atomic_exchange_explicit(&n->key, 1, memory_order_release);
  if (old != 0) rt_throw("notewakeup: double wakeup");
  os_futex_wake(&n->key, true);
}

void notesleep(note *n) {
  while (atomic_load_explicit(&n->key, memory_order_acquire) == 0)
    os_futex_wait(&n->key, 0, -1);
}

bool notetsleep(note *n, int64_t ns) {
  if (ns < 0) {
    notesleep(n);
    return true;
  }
  int64_t deadline = os_nanotime() + ns;
  while (atomic_load_explicit(&n->key, memory_order_acquire) == 0) {
    int64_t left = deadline - os_nanotime();
    if (left <= 0) return false;
    os_futex_wait(&n->key, 0, left);
  }
  return true;
}
