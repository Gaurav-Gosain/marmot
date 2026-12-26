// Standalone differential test of the MIR parallel move resolver.
#include "ParMoveCheck.h"

#include <algorithm>
#include <cstdio>
#include <cstdlib>
#include <random>

using namespace marmot::tier0::mir;
using namespace marmot::tier0::mir::movecheck;

namespace {

Place reg(unsigned r, bool fp = false) { return Place::reg_(r, fp); }

Place slot(unsigned s, bool fp = false) {
  Place p;
  p.k = Place::Slot;
  p.fp = fp;
  p.slot = s;
  return p;
}

Place mem(int64_t off, unsigned size = 8, unsigned base = 31) {
  Place p;
  p.k = Place::Mem;
  p.base = base;
  p.off = off;
  p.size = uint8_t(size);
  return p;
}

Place remat(unsigned inst, bool fp = false) {
  Place p;
  p.k = Place::Remat;
  p.inst = inst;
  p.fp = fp;
  return p;
}

struct Target : MoveOps {
  bool swaps, memory;
  Target(bool swaps, bool memory) : swaps(swaps), memory(memory) {}
  bool swap(unsigned, unsigned) override { return swaps; }
  void move(const Place &, const Place &) override {}
  unsigned cycleScratch(bool fp) override { return fp ? 31 : 30; }
  Place cyclePlace(bool fp) override {
    if (!memory) return MoveOps::cyclePlace(fp);
    Place p = mem(fp ? -16 : -8);
    p.fp = fp;
    return p;
  }
};

unsigned long long cases = 0;

void run(const std::vector<Move> &moves) {
  for (bool swaps : {false, true}) {
    for (bool memory : {false, true}) {
      Target target(swaps, memory);
      Error e = resolve(moves, target);
      if (e) {
        std::fprintf(stderr, "Case %llu, swap %d, memory scratch %d, step %zu. %s\n",
                     cases, swaps, memory, e.step, e.message.c_str());
        for (const Move &m : moves)
          std::fprintf(stderr, "  %s <- %s\n", name(m.dst).c_str(), name(m.src).c_str());
        std::exit(1);
      }
      ++cases;
    }
  }
}

// Each destination independently takes any source or is absent. Keep
// identities too: a dropped identity must still keep its original value.
void exhaust(std::vector<Move> &moves, const std::vector<Place> &dst,
             const std::vector<Place> &src, std::size_t i = 0) {
  if (i == dst.size()) {
    run(moves);
    return;
  }
  exhaust(moves, dst, src, i + 1);
  for (const Place &p : src) {
    moves.push_back({dst[i], p});
    exhaust(moves, dst, src, i + 1);
    moves.pop_back();
  }
}

void small() {
  std::vector<Move> moves;
  std::vector<Place> all{reg(0), reg(1), reg(2), reg(0, true), reg(1, true), slot(0), mem(0)};
  exhaust(moves, all, all);

  // The first read straddles two destinations. Its register is never
  // a source, so the partial overlaps cannot participate in a cycle.
  moves = {{reg(7), mem(2, 4)}};
  std::vector<Place> dst{mem(0, 4), mem(4, 4), reg(0), reg(1), slot(0)};
  exhaust(moves, dst, {reg(0), reg(1), slot(0), remat(1), mem(0, 4, 29)});
  run({{mem(1), mem(0)}, {reg(0), mem(0, 2)}, {mem(9, 1), reg(0)}});
  run({{mem(0), mem(8)}, {mem(8), mem(0)}, {reg(0), mem(6, 4)}});
  run({{mem(0, 4), reg(0)}, {mem(4, 4), reg(1)}, {reg(2), mem(2, 4)}});
  run({{reg(29, true), mem(0, 8, 29)}, {reg(0), reg(29, true)}});
  run({{reg(1), {}}, {{}, reg(0)}, {reg(2), reg(1)}});
  run({{slot(1), slot(2)}, {slot(2), slot(1, true)}, {slot(3), slot(4)}, {slot(4), slot(3)}});
}

void large() {
  std::mt19937 rng(0x5eede123);
  for (unsigned trial = 0; trial < 10000; ++trial) {
    std::vector<Place> dst;
    unsigned n = 8 + rng() % 57;
    for (unsigned i = 0; i < n; ++i) {
      switch (i % 4) {
      case 0: dst.push_back(reg(i / 4)); break;
      case 1: dst.push_back(reg(i / 4, true)); break;
      case 2: dst.push_back(slot(i / 4, rng() & 1)); break;
      case 3: dst.push_back(mem(8 * (i / 4))); break;
      }
    }
    std::shuffle(dst.begin(), dst.end(), rng);
    auto src = dst;
    std::shuffle(src.begin(), src.end(), rng);
    std::vector<Move> moves;
    for (unsigned i = 0; i < n; ++i) {
      // Include permutations with long cycles as well as fan-out and
      // sources outside the destination set.
      Place p = trial % 2 ? src[i] : src[rng() % n];
      if (trial % 4 == 0 && rng() % 5 == 0) p = remat(rng() % 10, p.fp);
      if (p.k == Place::Slot) p.fp = rng() & 1;
      moves.push_back({dst[i], p});
    }
    run(moves);
  }
}

// Expand the implicit scratch writes of Emitter::move for both targets.
// The regular recorder sees the MoveOps boundary, before these writes.
struct Copies : MoveOps {
  bool arm, leaf;
  std::vector<Step> trace;

  Copies(bool arm, bool leaf) : arm(arm), leaf(leaf) {}
  Place temp(bool fp) const { return reg(arm ? (fp ? 30 : 10) : (fp ? 14 : 11), fp); }
  unsigned cycleScratch(bool fp) override { return arm ? (fp ? 31 : 11) : (fp ? 15 : 10); }
  Place cyclePlace(bool fp) override {
    return leaf && !fp ? mem(64, 8, 4) : MoveOps::cyclePlace(fp);
  }
  bool swap(unsigned x, unsigned y) override {
    if (!leaf) return false;
    trace.push_back({reg(x), reg(y), true});
    return true;
  }
  void move(const Place &dst, const Place &src) override {
    Place from = src;
    if (src.k == Place::Remat && src.fp) {
      trace.push_back({temp(false), from});
      from = temp(false);
    }
    if (dst.k != Place::Reg && src.k != Place::Reg) {
      trace.push_back({temp(src.fp), from});
      from = temp(src.fp);
    }
    trace.push_back({dst, from});
  }
};

void scratch() {
  for (Copies target : {Copies(true, false), Copies(false, false), Copies(false, true)}) {
    // Two independent cycles of each class. Interleave their assignments.
    // Copy between slots while the cycle place contains the only saved copy.
    std::vector<Move> moves;
    for (unsigned i = 0; i < 4; ++i) {
      bool fp = i >= 2;
      moves.push_back({slot(i, fp), slot(i + 4, fp)});
      moves.push_back({slot(i + 8, fp), remat(i, fp)});
    }
    for (unsigned i = 0; i < 4; ++i)
      moves.push_back({slot(i + 4, i >= 2), slot(i, i >= 2)});
    Checker checker;
    Error e = checker.prepare(moves, {target.cyclePlace(false), target.cyclePlace(true),
                                      target.temp(false), target.temp(true)});
    if (!e) {
      parallelMove(moves, target);
      e = checker.check(target.trace);
    }
    if (e) {
      std::fprintf(stderr, "Scratch test failed at step %zu. %s\n", e.step, e.message.c_str());
      std::exit(1);
    }
  }
}

void expect(const char *test, const Error &error, std::size_t step, const char *reason) {
  if (!error || error.step != step || error.message.find(reason) == std::string::npos) {
    std::fprintf(stderr, "%s failed. Expected '%s' at step %zu. Got '%s' at step %zu.\n",
                 test, reason, step, error.message.c_str(), error.step);
    std::exit(1);
  }
}

// Inject faults into the operations, independently of how the resolver
// chooses among equivalent schedules.
void faults() {
  Place a = reg(0), b = reg(1), c = reg(2), t = reg(30);
  auto replay = [&](const std::vector<Move> &moves, const std::vector<Step> &trace) {
    Checker checker;
    Error e = checker.prepare(moves, {t});
    return e ? e : checker.check(trace);
  };
  expect("wrong order", replay({{a, b}, {b, c}}, {{b, c}, {a, b}}), 1, "Lost");
  expect("unrenamed swap", replay({{a, b}, {b, c}, {c, a}}, {{a, b, true}, {b, c}, {c, a}}), 2, "Lost");
  expect("lost cycle place", replay({{a, b}, {b, a}}, {{t, a}, {a, b}, {t, c}, {b, t}}), 3, "Lost");
  expect("two live cycles", replay({{a, b}, {b, a}, {c, reg(3)}, {reg(3), c}},
                                    {{t, a}, {a, b}, {t, c}, {c, reg(3)}, {reg(3), t}, {b, t}}), 3, "Lost");
  expect("remat clobber", replay({{a, b}, {b, a}, {c, remat(0)}},
                                  {{t, a}, {a, b}, {t, remat(0)}, {c, t}, {b, t}}), 3, "Lost");
  expect("dropped move", replay({{a, b}, {b, c}}, {{a, b}}), 2, "Expected token");
  expect("wrong value", replay({{a, b}}, {{a, c}}), 1, "Expected token");
  expect("extra write", replay({{a, b}}, {{a, b}, {c, c}}), 2, "Unexpected write");
  expect("extra swap write", replay({{a, b}}, {{a, b, true}}), 1, "Unexpected write");
  expect("wide store", replay({{mem(0, 4), a}}, {{mem(0), a}}), 1, "Unexpected write");
  expect("wrong byte", replay({{a, mem(0)}}, {{a, mem(1)}}), 1, "Expected token");
  expect("source base", replay({{a, b}, {c, mem(0, 8, 0)}}, {}), 0, "memory base");
  expect("destination base", replay({{mem(0, 8, 0), c}, {a, b}}, {}), 0, "memory base");
  expect("duplicate", replay({{a, a}, {a, b}}, {}), 0, "Repeated");
  expect("overlap", replay({{mem(0), a}, {mem(7, 2), b}}, {}), 0, "Repeated");
  expect("scratch alias", replay({{t, a}}, {}), 0, "Scratch");
  expect("slot alias", replay({{slot(0), a}, {slot(0, true), b}}, {}), 0, "Repeated");

  // A partial read in a cycle cannot be redirected to the whole saved
  // destination. Neither emitter mixes incoming and outgoing memory.
  Target target(false, false);
  expect("widen in place", resolve({{mem(0), mem(0, 4)}}, target), 1, "Expected token");
  expect("partial cycle", resolve({{mem(0), a}, {a, mem(4)}}, target), 3, "Expected token");
}

} // namespace

int main() {
  faults();
  scratch();
  small();
  auto exhaustive = cases;
  large();
  std::printf("parmove: %llu small cases and %llu random cases passed. Caught all injected faults.\n",
              exhaustive, cases - exhaustive);
}
