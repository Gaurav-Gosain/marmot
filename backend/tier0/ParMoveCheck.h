// Check a trace of MoveOps against the simultaneous assignment. No knowledge
// of the resolver's scheduling, cycle detection or source rewrites.
#pragma once

#include "ParMove.h"

#include <array>
#include <bitset>
#include <map>
#include <string>
#include <utility>

namespace marmot::tier0::mir::movecheck {

struct Step {
  Place dst, src;
  bool swap = false;
};

// Forward to the actual target, including its decision whether to swap.
struct Recorder : MoveOps {
  MoveOps &target;
  std::vector<Step> steps;

  explicit Recorder(MoveOps &target) : target(target) {}
  unsigned cycleScratch(bool fp) override { return target.cycleScratch(fp); }
  Place cyclePlace(bool fp) override { return target.cyclePlace(fp); }
  void move(const Place &dst, const Place &src) override {
    steps.push_back({dst, src});
    target.move(dst, src);
  }
  bool swap(unsigned x, unsigned y) override {
    if (!target.swap(x, y)) return false;
    steps.push_back({Place::reg_(x, false), Place::reg_(y, false), true});
    return true;
  }
};

inline std::string name(const Place &p) {
  switch (p.k) {
  case Place::Reg: return (p.fp ? "f" : "r") + std::to_string(p.reg);
  case Place::Slot: return "slot" + std::to_string(p.slot);
  case Place::Mem:
    return "[r" + std::to_string(p.base) + " + " + std::to_string(p.off) + "], " + std::to_string(p.size) + " bytes";
  case Place::Remat: return "inst" + std::to_string(p.inst);
  default: return "none";
  }
}

struct Error {
  std::size_t step = 0; // 0: input, 1..n: emitted steps, n+1: end of trace
  std::string message;
  explicit operator bool() const { return !message.empty(); }
};

class Checker {
  // Each byte starts with its own index as token. Token zero is the high
  // part of a narrow load. Slot identity is independent of register class.
  struct Byte {
    unsigned value, want = 0, copies = 1;
    unsigned destination = 0; // one-based assignment index
    bool scratch = false, needed = false;
    std::size_t lastWrite = 0;
  };
  std::vector<Byte> bytes{{0}};
  std::map<std::pair<unsigned, int64_t>, unsigned> memory;
  struct Word {
    Place::K kind;
    unsigned id, first;
  };
  std::vector<Word> words;
  using Indices = std::array<unsigned, 8>;

  static unsigned width(const Place &p) { return p.k == Place::Mem ? p.size : 8; }

  Indices locate(const Place &p) {
    Indices ix{};
    if (p.k == Place::Mem) {
      for (unsigned i = 0; i < p.size; ++i) {
        unsigned &id = memory[{p.base, p.off + i}];
        if (!id) {
          id = unsigned(bytes.size());
          bytes.push_back({id});
        }
        ix[i] = id;
      }
    } else {
      unsigned id = p.k == Place::Reg ? p.reg + 256u * p.fp : p.k == Place::Slot ? p.slot : p.inst;
      unsigned first = 0;
      for (const Word &w : words)
        if (w.kind == p.k && w.id == id) {
          first = w.first;
          break;
        }
      if (!first) {
        first = unsigned(bytes.size());
        words.push_back({p.k, id, first});
        for (unsigned i = 0; i < 8; ++i) bytes.push_back({first + i});
      }
      for (unsigned i = 0; i < 8; ++i) ix[i] = first + i;
    }
    return ix;
  }

  static bool valid(const Place &p, bool write) {
    if (p.k == Place::Mem)
      return p.base <= UINT8_MAX && p.size && p.size <= 8 && p.off <= INT64_MAX - p.size;
    return p.k == Place::Reg || p.k == Place::Slot || (!write && p.k == Place::Remat);
  }

public:
  // Build the expected state before asking the resolver for any moves.
  Error prepare(const std::vector<Move> &moves, const std::vector<Place> &scratch) {
    bytes.reserve(1 + 8 * (2 * moves.size() + scratch.size()));
    words.reserve(2 * moves.size() + scratch.size());
    std::bitset<256> bases, written;
    for (const Place &p : scratch) {
      if (!valid(p, true)) return {0, "Invalid scratch " + name(p)};
      if (p.k == Place::Mem) bases.set(p.base);
      if (p.k == Place::Reg && !p.fp) written.set(p.reg);
      for (unsigned id : locate(p))
        if (id) bytes[id].scratch = true;
    }
    unsigned assignment = 0;
    for (const Move &m : moves) {
      ++assignment;
      if (m.dst.k == Place::None || m.src.k == Place::None) continue;
      if (!valid(m.dst, true) || !valid(m.src, false)) return {0, "Invalid move to " + name(m.dst)};
      if (m.dst.k == Place::Reg && !m.dst.fp) written.set(m.dst.reg);
      if (m.dst.k == Place::Mem) bases.set(m.dst.base);
      if (m.src.k == Place::Mem) bases.set(m.src.base);
      Indices d = locate(m.dst), s = locate(m.src);
      for (unsigned id : s)
        if (bytes[id].scratch) return {0, "Scratch overlaps source " + name(m.src)};
      for (unsigned i = 0; i < width(m.dst); ++i) {
        Byte &b = bytes[d[i]];
        if (b.scratch) return {0, "Scratch overlaps destination " + name(m.dst)};
        if (b.destination) return {0, "Repeated destination byte in " + name(m.dst)};
        b.destination = assignment;
        b.want = s[i];
        bytes[s[i]].needed = true;
      }
    }
    if ((written & bases).any())
      for (unsigned r = 0; r < bases.size(); ++r)
        if (written[r] && bases[r]) return {0, "Write to memory base r" + std::to_string(r)};
    return {};
  }

  Error check(const std::vector<Step> &steps) {
    std::size_t n = 0;
    for (const Step &op : steps) {
      ++n;
      if (!valid(op.dst, true) || !valid(op.src, op.swap) ||
          (op.swap && (op.dst.k != Place::Reg || op.src.k != Place::Reg || op.dst.fp || op.src.fp)))
        return {n, "Invalid operation on " + name(op.dst)};
      Indices d = locate(op.dst), s = locate(op.src);
      auto allowed = [&](unsigned id) { return bytes[id].destination || bytes[id].scratch; };
      for (unsigned i = 0; i < width(op.dst); ++i) {
        if (!allowed(d[i])) return {n, "Unexpected write to " + name(op.dst)};
        if (op.swap && !allowed(s[i])) return {n, "Unexpected write to " + name(op.src)};
      }
      if (op.swap) {
        for (unsigned i = 0; i < 8; ++i) {
          std::swap(bytes[d[i]].value, bytes[s[i]].value);
          bytes[d[i]].lastWrite = bytes[s[i]].lastWrite = n;
        }
        continue;
      }
      // Read all bytes before writing any, even for an overlapping copy.
      // Count the new copies first so the last copy can move within a word.
      Indices value{};
      for (unsigned i = 0; i < width(op.dst); ++i) {
        value[i] = bytes[s[i]].value;
        ++bytes[value[i]].copies;
      }
      for (unsigned i = 0; i < width(op.dst); ++i) {
        Byte &b = bytes[d[i]];
        Byte &old = bytes[b.value];
        if (--old.copies == 0 && old.needed)
          return {n, "Lost the last copy of byte " + std::to_string(i) + " in " + name(op.dst)};
        b.value = value[i];
        b.lastWrite = n;
      }
    }
    Error error;
    for (const Byte &b : bytes) {
      if (!b.destination || b.want == b.value) continue;
      std::size_t step = b.lastWrite ? b.lastWrite : n + 1;
      if (!error || step < error.step)
        error = {step, "Assignment " + std::to_string(b.destination) + " failed. Expected token " +
                           std::to_string(b.want) + ", got " + std::to_string(b.value)};
    }
    return error;
  }
};

inline Error resolve(const std::vector<Move> &moves, MoveOps &target) {
  Checker checker;
  Error error = checker.prepare(moves, {target.cyclePlace(false), target.cyclePlace(true)});
  if (error) return error;
  Recorder recorder(target);
  recorder.steps.reserve(moves.size() + moves.size() / 2);
  parallelMove(moves, recorder);
  error = checker.check(recorder.steps);
  if (error && error.step <= recorder.steps.size()) {
    const Step &op = recorder.steps[error.step - 1];
    error.message += " (" + name(op.dst) + (op.swap ? " <-> " : " <- ") + name(op.src) + ")";
  }
  return error;
}

} // namespace marmot::tier0::mir::movecheck
