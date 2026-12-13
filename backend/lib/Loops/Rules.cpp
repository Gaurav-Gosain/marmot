// Rules.cpp: which loop rules -par may use.
//
// -par covers the rules that are proved or checked by certificate: Rule P
// (same-base windows, strided form, noalias pairs, integer reductions,
// polynomial inductions, the structural clauses) and Rule V for affine and
// nil checks. Every other rule has its own switch, off until it is proved
// or checked; -loops-all-rules turns them all on (tests, fuzzing, benchmarks
// of the full optimizer).

#include "Internal.h"

#include "llvm/Support/CommandLine.h"

using namespace llvm;

namespace marmot {
namespace loops {

static cl::opt<bool> AllRules("loops-all-rules", cl::Hidden,
                              cl::desc("Loop optimizer: every rule, signed off or not"));
static cl::opt<bool> RtChecks("loops-rtchecks", cl::Hidden,
                              cl::desc("Rule P: run time range checks and row families"));
static cl::opt<bool> Privatize("loops-privatize", cl::Hidden,
                               cl::desc("Rule P: privatized reduction arrays (histograms)"));
static cl::opt<bool> BcvGrowth("loops-bcv-growth", cl::Hidden,
                               cl::desc("Rule V: append growth branches"));
static cl::opt<bool> BcvLoaded("loops-bcv-loaded", cl::Hidden,
                               cl::desc("Rule V: loaded bounds (check loops)"));
static cl::opt<bool> BcvPin("loops-bcv-pin", cl::Hidden,
                            cl::desc("Rule V: use values computed after other loops in the precondition"));
static cl::opt<bool> BcvStride("loops-bcv-stride", cl::Hidden,
                               cl::desc("Rule V: compare two sides with equal steps per iteration"));
static cl::opt<bool> BcvNest("loops-bcv-nest", cl::Hidden,
                             cl::desc("Rule V: version a loop that holds other loops (versioning-only pass)"));
static cl::opt<bool> ByteCount("loops-bytecount", cl::Hidden,
                               cl::desc("Rule D: byte count loops to rt_count_byte"));
static cl::opt<bool> Scan("loops-scan", cl::Hidden, cl::desc("Rule D: parallel prefix scans"));
static cl::opt<bool> InterchangeOn("loops-interchange", cl::Hidden,
                                   cl::desc("Rule I: reduction interchange"));
static cl::opt<bool> JamOn("loops-jam", cl::Hidden, cl::desc("loop-jam of chunk loops"));
static cl::opt<bool> RtSign("loops-rtsign", cl::Hidden,
                            cl::desc("Rule P: a stride of unknown sign (c[i*n+j] with a run time n) "
                                     "is checked positive at run time"));
static cl::opt<bool> BcvLatch("loops-bcv-latch", cl::Hidden,
                              cl::desc("Rule V: derive the latch count of i += c; i < n when the "
                                       "step has no no-wrap flag (guard s < n <= 2^63 - 1 - c)"));
static cl::opt<bool> BcvMinMax("loops-bcv-minmax", cl::Hidden,
                               cl::desc("Rule V: bound an inner recurrence whose trip count varies in "
                                        "the loop (j < min(jj+B, n)) by min/max of affine terms"));
static cl::opt<bool> MaskedJamOn("loops-masked-jam", cl::Hidden,
                                 cl::desc("Rule M: masked jam (outer loop vectorization)"));

// Set while the versioning-only pass runs (VersionOnlyRules): it uses the
// loaded-bound, pin, stride, nest, run time sign and derived latch count
// forms of rule V unless the command line sets the switch explicitly
// (-loops-bcv-stride=false turns one off). The run time sign form guards a stride of unknown sign, the row cut
// c[i*n : i*n+n] with a run time n, with 1 <= n <= 2^30 (sym_step_ok in
// RuleV.lean; verify/check/versioning.go checks it from -loops-version-report). That pass
// runs a loaded bound's check loop once per run of an enclosing loop (a
// cache) and does not version a loop whose check loop would run on every
// entry: for a loop bound by a float reduction's latency (matmul) that costs
// more cycles than the removed checks save.
static thread_local bool versionOnlyRules = false;

VersionOnlyRules::VersionOnlyRules() : prev(versionOnlyRules) { versionOnlyRules = true; }
VersionOnlyRules::~VersionOnlyRules() { versionOnlyRules = prev; }

static bool versionOnlyDefault(const cl::opt<bool> &o) {
  return o.getNumOccurrences() ? bool(o) : (versionOnlyRules || o);
}

bool ruleOn(Rule r) {
  if (AllRules)
    return true;
  switch (r) {
  case Rule::RtChecks:
    return RtChecks;
  case Rule::Privatize:
    return Privatize;
  case Rule::BcvGrowth:
    return BcvGrowth;
  case Rule::BcvLoaded:
    return versionOnlyDefault(BcvLoaded);
  case Rule::BcvPin:
    return versionOnlyDefault(BcvPin);
  case Rule::BcvStride:
    return versionOnlyDefault(BcvStride);
  case Rule::BcvNest:
    return versionOnlyDefault(BcvNest);
  case Rule::ByteCount:
    return ByteCount;
  case Rule::Scan:
    return Scan;
  case Rule::Interchange:
    return InterchangeOn;
  case Rule::Jam:
    return JamOn;
  case Rule::MaskedJam:
    return MaskedJamOn;
  case Rule::RtSign:
    return versionOnlyDefault(RtSign);
  case Rule::BcvLatch:
    return versionOnlyDefault(BcvLatch);
  case Rule::BcvMinMax:
    // Off unless set, in the versioning-only pass too.
    return BcvMinMax;
  }
  return false;
}

const char *ruleFlag(Rule r) {
  switch (r) {
  case Rule::RtChecks:
    return "-loops-rtchecks";
  case Rule::Privatize:
    return "-loops-privatize";
  case Rule::BcvGrowth:
    return "-loops-bcv-growth";
  case Rule::BcvLoaded:
    return "-loops-bcv-loaded";
  case Rule::BcvPin:
    return "-loops-bcv-pin";
  case Rule::BcvStride:
    return "-loops-bcv-stride";
  case Rule::BcvNest:
    return "-loops-bcv-nest";
  case Rule::ByteCount:
    return "-loops-bytecount";
  case Rule::Scan:
    return "-loops-scan";
  case Rule::Interchange:
    return "-loops-interchange";
  case Rule::Jam:
    return "-loops-jam";
  case Rule::MaskedJam:
    return "-loops-masked-jam";
  case Rule::RtSign:
    return "-loops-rtsign";
  case Rule::BcvLatch:
    return "-loops-bcv-latch";
  case Rule::BcvMinMax:
    return "-loops-bcv-minmax";
  }
  return "";
}

// Every hidden loop option that changes generated code, as text for the
// backend's cache keys (Options holds only the flags it parses itself).
std::string cacheKey() {
  std::string k = "loops:";
  k += AllRules ? 'A' : '-';
  for (Rule r : {Rule::RtChecks, Rule::Privatize, Rule::BcvGrowth, Rule::BcvLoaded, Rule::ByteCount,
                 Rule::Scan, Rule::Interchange, Rule::Jam, Rule::MaskedJam})
    k += ruleOn(r) ? '1' : '0';
  // Rules added later: only when on, so default keys stay the same.
  if (ruleOn(Rule::BcvPin))
    k += "pin";
  if (ruleOn(Rule::BcvStride))
    k += "stride";
  if (ruleOn(Rule::BcvNest))
    k += "nest";
  if (ruleOn(Rule::RtSign))
    k += "rtsign";
  if (ruleOn(Rule::BcvLatch))
    k += "latch";
  if (ruleOn(Rule::BcvMinMax))
    k += "minmax";
  // Later options: only when on, so default keys stay the same.
  if (unsigned vs = versionShortOption())
    k += "vs" + std::to_string(vs);
  if (unsigned vm = versionMaxSizeOption(); vm != 400)
    k += "vm" + std::to_string(vm);
  if (!versionVectorOption())
    k += "nvv";
  k += forceParOption() ? "F" : "-";
  k += tileOption() ? "T" : "-";
  k += "mv" + std::to_string(mvLevelOption());
  k += "mj" + maskedJamOptions();
  return k;
}

} // namespace loops
} // namespace marmot
