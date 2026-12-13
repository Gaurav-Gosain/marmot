// Versioning.cpp: bounds check versioning (rule V).
//
// A loop L whose only exits besides the latch are checks that never fire
// when a precondition computed before L holds (bounds checks `i < len`, the
// rotated form `i != len`, slice checks `lo <= hi`) is versioned:
//
//     if (precondition)  fast copy of L, the check exits removed
//     else               L unchanged (panics exactly where Go panics)
//
// The precondition is built from the ranges ScalarEvolution gives the
// checked values over L's whole iteration space, plus bounds that rule out
// wrapping in the index arithmetic, so it implies every check passes in
// every iteration. The fast copy then has a single exit, which is what
// loop-parallelize and LLVM's vectorizer need.

#include "Internal.h"
#include "marmot/Loops/RemarkLine.h"

#include "llvm/Analysis/AliasAnalysis.h"
#include "llvm/Analysis/LoopInfo.h"
#include "llvm/Analysis/MemoryLocation.h"
#include "llvm/Analysis/ScalarEvolution.h"
#include "llvm/Analysis/ScalarEvolutionExpressions.h"
#include "llvm/IR/Dominators.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/Instructions.h"
#include "llvm/Support/CommandLine.h"
#include "llvm/Support/FileSystem.h"
#include "llvm/Support/raw_ostream.h"
#include "llvm/Transforms/Utils/BasicBlockUtils.h"
#include "llvm/Transforms/Utils/Cloning.h"
#include "llvm/Transforms/Utils/LoopUtils.h"
#include "llvm/Transforms/Utils/PromoteMemToReg.h"
#include "llvm/Transforms/Utils/ScalarEvolutionExpander.h"

#include <functional>
#include <mutex>

using namespace llvm;

namespace marmot {
namespace loops {
namespace {

// Whether leaving a loop through exit block s always ends in a panic: a short
// chain of blocks (dedicated exits, LCSSA blocks, a shared panic block) that
// reaches a call to a noreturn function or `unreachable`, with nothing that
// branches back to normal code.
bool leadsToPanic(BasicBlock *s) {
  for (unsigned steps = 0; s && steps < 8; steps++) {
    for (Instruction &I : *s)
      if (auto *cb = dyn_cast<CallBase>(&I); cb && cb->doesNotReturn())
        return true;
    if (isa<UnreachableInst>(s->getTerminator()))
      return true;
    s = s->getSingleSuccessor();
  }
  return false;
}

// Magnitude limits that keep `invariant + sum of terms` from wrapping in 64
// bits: invariant parts in [-2^61, 2^61], each term step*j at most 2^60, at
// most MaxTerms terms.
constexpr int64_t InvariantLimit = int64_t(1) << 61;
constexpr int64_t TermLimit = int64_t(1) << 60;
constexpr unsigned MaxTerms = 4;

struct Cond {
  ICmpInst::Predicate pred; // signed or unsigned compare
  const SCEV *lhs, *rhs;
};

// A checked value loaded inside L (a row length len(b[k])): it takes the
// values at addresses base + start + step*j, j in [0, count]. A check loop
// before L computes their minimum and maximum.
struct LoadBound {
  LoadInst *ld;
  const SCEV *base, *start, *step, *count;
  // count before pinning (pinned values exist only at L's preheader).
  const SCEV *rawCount = nullptr;
  Value *mn = nullptr, *mx = nullptr;
  Value *vbase = nullptr, *vstart = nullptr, *vstep = nullptr, *vcount = nullptr;
  // -loops-version-report: the address shape and its inner terms.
  const char *shape = "one";
  SmallVector<Term, 2> terms;
};

// A condition on a loaded value: (loadLeft ? bound pred other : other pred
// bound), where bound is the minimum or maximum of load.
struct LoadCond {
  ICmpInst::Predicate pred;
  const SCEV *other;
  int load;
  bool useMax, loadLeft;
  Value *vother = nullptr;
};

// One side of a compare: a range of an affine value, or a loaded value.
struct Side {
  const SCEV *mn = nullptr, *mx = nullptr;
  int load = -1;
};

// -verify-loop-info: LoopInfo after a change must equal a fresh one, block by
// block (LoopInfo::verify does nothing in a release build of LLVM).
void checkLoopInfo(Function &F, LoopInfo &LI, DominatorTree &DT) {
  LoopInfo fresh(DT);
  for (BasicBlock &bb : F) {
    Loop *a = LI.getLoopFor(&bb), *b = fresh.getLoopFor(&bb);
    if (!a != !b || (a && (a->getHeader() != b->getHeader() || a->getLoopDepth() != b->getLoopDepth())))
      report_fatal_error(Twine("loops: LoopInfo out of date after versioning in ") + F.getName() +
                         " at block " + bb.getName());
  }
}

static cl::opt<bool> NoPrune("loops-bcv-no-prune", cl::Hidden,
                             cl::desc("Rule V: keep guard conditions that others imply (measurement)"));
static cl::opt<bool> RemarkConds("loops-remarks-conds", cl::Hidden,
                                 cl::desc("Rule V: print each run time condition of a guard"));
static cl::opt<std::string> VersionReport(
    "loops-version-report", cl::Hidden,
    cl::desc("Rule V: append one JSON object per versioned loop to this file (checked by "
             "verify/check -loops-version-report against RuleV.lean)"));

class Versioner {
public:
  Versioner(Function &F, LoopInfo &LI, ScalarEvolution &SE, DominatorTree &DT, AAResults &AA,
            bool cache, int maxConds)
      : F(F), LI(LI), SE(SE), DT(DT), AA(AA), cache(cache), maxConds(maxConds) {}
  bool run(Loop *L, std::string &why);

private:
  Function &F;
  LoopInfo &LI;
  ScalarEvolution &SE;
  DominatorTree &DT;
  AAResults &AA;
  // Cached check loops (versioning-only mode): a loaded bound's check loop
  // runs at L's guard as before (after the scalar conditions, where the
  // original code reaches the loads), but only on the first entry of L in
  // each run of M, the outermost loop around L where its inputs are
  // invariant and nothing writes the loaded memory. Later entries reuse the
  // minimum and maximum. Without a loop M other than L, L is not versioned.
  bool cache;
  Loop *M = nullptr;
  // A short loop (the caller's cost policy): version only when the
  // precondition has no check loop and at most maxConds run time conditions,
  // so it costs a few compares per entry. -1: no limit.
  int maxConds;
  std::string why;
  std::vector<Cond> conds;
  std::vector<LoadBound> loads;
  std::vector<LoadCond> loadConds;

  // -loops-version-report: what each dropped check came to, for a checker
  // that re-derives the guard RuleV.lean needs and finds it among conds.
  struct SideRec {
    enum Kind { None, Inv, Load, Aff, MinMax } kind = None;
    const SCEV *value = nullptr, *lo = nullptr, *hi = nullptr, *coef = nullptr;
    const SCEV *mn = nullptr, *mx = nullptr;
    const char *coefSign = "zero";
    SmallVector<Term, 4> terms; // counts as range() uses them (i64)
    int load = -1;
    // MinMax (-loops-bcv-minmax): the leaves (each an Inv or Aff record of
    // the value in mmLeafVals) and the inner recurrences whose count varies.
    std::vector<const SCEV *> mmLeafVals;
    std::vector<SideRec> mmLeaves;
    struct Inner {
      const SCEV *rec, *count, *end;
    };
    std::vector<Inner> mmInner;
  };
  struct CheckRec {
    BranchInst *br = nullptr;
    BasicBlock *exit = nullptr;
    std::string kind, stay;
    SideRec x, y;
    bool hasY = true, growth = false;
    const SCEV *d = nullptr;
    size_t condsFrom = 0, condsTo = 0, lcondsFrom = 0, lcondsTo = 0;
  };
  const bool rep = !VersionReport.empty();
  std::vector<CheckRec> recs;
  CheckRec *curRec = nullptr;
  SideRec *curSide = nullptr;

  // -loops-bcv-minmax: the range of a value that holds an inner recurrence
  // {a,+,s}<A> (s = 1 or -1) whose latch count c varies in L, as in a
  // blocked loop, for j := jj; j < min(jj+B, n); j++. Over A the value runs
  // from a to end = a + s*c; ScalarEvolution folds end (jj cancels), and the
  // forms below push adds and constant factors into smin/smax until every
  // leaf is affine in L (range() handles a leaf as before). The range is
  // then the interval rule: mn(smin(p, q)) = smin(mn p, mn q) and so on.
  // Guards: 0 <= c <= 2^60, each smin/smax operand in [-2^61, 2^61] and each
  // umin/umax operand in [0, 2^61] (then it is the smin/smax), plus the
  // guards of each leaf. Adds and constant products need none: they are
  // exact mod 2^64, and only min/max needs operands whose words are their
  // integer values. RuleV.lean, section "min/max of affine".
  struct MM {
    enum Kind { Leaf, SMin, SMax } k = Leaf;
    const SCEV *leaf = nullptr;
    std::vector<MM> ops;
  };
  static constexpr unsigned MMMaxLeaves = 16;
  SideRec *mmRec = nullptr;
  DenseMap<const SCEV *, std::pair<const SCEV *, const SCEV *>> mmLeafRange;
  bool mmLeafOK(Loop *L, const SCEV *S);
  MM mmAdd(const MM &a, const MM &b);
  MM mmScale(const SCEVConstant *k, const MM &a);
  static unsigned mmLeaves(const MM &f) {
    if (f.k == MM::Leaf)
      return 1;
    unsigned n = 0;
    for (const MM &x : f.ops)
      n += mmLeaves(x);
    return n;
  }
  bool mmForms(Loop *L, const SCEV *S, MM &lo, MM &hi, unsigned depth);
  bool mmEval(Loop *L, const MM &f, bool upper, const SCEV *&v);
  bool mmBound(Loop *L, const MM &lo, const MM &hi, int64_t least, int64_t most);
  bool mmRange(Loop *L, const SCEV *S, const SCEV *&mn, const SCEV *&mx);
  std::string reportHead; // the object up to "panics", built before cloning
  std::string buildReport(Loop *L, const std::vector<size_t> &runtimeIdx,
                          const std::vector<size_t> &knownIdx,
                          const std::vector<std::pair<size_t, size_t>> &pruned);
  // Header phis that change only on a growth path (append's cap and ptr):
  // when no growth happens they keep their start value.
  ValueToSCEVMapTy frozen;

  // True when s refers to an induction of a loop that does not contain L:
  // expanding it before L recomputes that loop's exit values from its
  // inductions, and LSR then keeps extra values live in that loop.
  bool foreign(Loop *L, const SCEV *s) {
    return SCEVExprContains(s, [&](const SCEV *x) {
      auto *ar = dyn_cast<SCEVAddRecExpr>(x);
      return ar && !ar->getLoop()->contains(L);
    });
  }

  // Rewrites foreign parts of a SCEV to IR values that already hold them, so
  // the expander does not rebuild another loop's exit values from its
  // inductions:
  // - a subexpression equal to the SCEV of a value defined outside L that L
  //   uses, or a header phi's incoming value from the preheader, becomes that
  //   value (each one dominates L's preheader);
  // - an induction of L whose start is foreign gets the start of a header phi
  //   with the same step (its preheader incoming value) plus an invariant offset.
  // The values stay the same, so the precondition is unchanged. The pinned
  // values dominate L's preheader only: a precondition expanded further out
  // must not use them (expansion is at L's preheader).
  DenseMap<const SCEV *, Value *> pinVals;
  Loop *pinLoop = nullptr;
  void collectPinVals(Loop *L) {
    pinVals.clear();
    pinLoop = L;
    BasicBlock *pre = L->getLoopPreheader();
    auto add = [&](Value *v) {
      auto *I = dyn_cast<Instruction>(v);
      if (!I || L->contains(I) || !SE.isSCEVable(I->getType()) ||
          !DT.dominates(I, pre->getTerminator()))
        return;
      const SCEV *s = SE.getSCEV(I);
      // Closed forms too: an exit value of another loop (an LCSSA phi) has a
      // SCEV in terms of that loop's start values, which expanding would
      // keep live across that loop.
      if (!isa<SCEVUnknown>(s) && !isa<SCEVConstant>(s))
        pinVals.try_emplace(s, I);
    };
    for (PHINode &h : L->getHeader()->phis())
      add(h.getIncomingValueForBlock(pre));
    for (BasicBlock *bb : L->blocks())
      for (Instruction &I : *bb)
        for (Value *op : I.operands())
          add(op);
  }
  struct Pinner : SCEVRewriteVisitor<Pinner> {
    Versioner &V;
    Loop *L;
    Pinner(Versioner &v, Loop *l) : SCEVRewriteVisitor(v.SE), V(v), L(l) {}
    const SCEV *visit(const SCEV *s) {
      auto it = V.pinVals.find(s);
      if (it != V.pinVals.end())
        return V.SE.getUnknown(it->second);
      return SCEVRewriteVisitor::visit(s);
    }
    const SCEV *visitAddRecExpr(const SCEVAddRecExpr *e) {
      if (e->getLoop() != L || !e->isAffine() || !V.foreign(L, e->getStart()))
        return SCEVRewriteVisitor::visitAddRecExpr(e);
      // Prefer a header phi of L with the same step whose start differs by a
      // constant (pop's len-1 against its own len phi): its preheader value
      // holds exactly this side. Then a value that holds the start, then a
      // phi with an invariant offset.
      BasicBlock *pre = L->getLoopPreheader();
      const SCEV *step = e->getStepRecurrence(V.SE);
      const SCEV *fallback = nullptr;
      for (PHINode &h : L->getHeader()->phis()) {
        if (!V.SE.isSCEVable(h.getType()))
          continue;
        auto *ph = dyn_cast<SCEVAddRecExpr>(V.SE.getSCEV(&h));
        if (!ph || ph->getLoop() != L || !ph->isAffine() || ph->getStepRecurrence(V.SE) != step ||
            ph->getType() != e->getType())
          continue;
        const SCEV *off = V.SE.getMinusSCEV(e->getStart(), ph->getStart());
        const SCEV *start = V.SE.getAddExpr(V.SE.getUnknown(h.getIncomingValueForBlock(pre)), off);
        // Same values as e in every iteration: keep e's wrap flags.
        if (isa<SCEVConstant>(off))
          return V.SE.getAddRecExpr(start, step, L, e->getNoWrapFlags());
        if (!fallback && !V.foreign(L, off))
          fallback = V.SE.getAddRecExpr(start, step, L, e->getNoWrapFlags());
      }
      const SCEV *s0 = visit(e->getStart());
      if (!V.foreign(L, s0))
        return V.SE.getAddRecExpr(s0, step, L, e->getNoWrapFlags());
      if (fallback)
        return fallback;
      return SCEVRewriteVisitor::visitAddRecExpr(e);
    }
  };
  const SCEV *pin(Loop *L, const SCEV *s) {
    if (pinLoop != L)
      collectPinVals(L);
    return Pinner(*this, L).visit(s);
  }
  // Assumptions (no-wrap of an induction) under which a loop's exit count is
  // exact; checked at run time like conds.
  SmallVector<const SCEVPredicate *, 4> preds;

  // Exit count of L's latch, if needed under predicates (Go's `i <= n`
  // only terminates when i does not wrap, so its count needs one).
  const SCEV *latchCount(Loop *L) {
    // The derived count's fields describe the last loop asked about: reset
    // them so a count from SCEV never carries another loop's guard.
    dLoop = L;
    dStart = dN = nullptr;
    dStep = 0;
    BasicBlock *latch = L->getLoopLatch();
    const SCEV *c = SE.getExitCount(L, latch);
    if (!isa<SCEVCouldNotCompute>(c))
      return c;
    SmallVector<const SCEVPredicate *, 4> p;
    c = SE.getPredicatedExitCount(L, latch, &p);
    if (!isa<SCEVCouldNotCompute>(c)) {
      for (const SCEVPredicate *q : p)
        if (!is_contained(preds, q))
          preds.push_back(q);
      return c;
    }
    return deriveLatchCount(L);
  }

  // -loops-bcv-latch: the exit count of a latch that tests x < n (signed)
  // where x is an add recurrence of L with a constant step c >= 1 and no
  // no-wrap flag (jj += 64 in a blocked loop): ScalarEvolution gives none,
  // since x might wrap. With s = x's start - c (the value before the first
  // step), the count is (n - s + c - 1) /u c - 1 under the guard s < n and
  // n <= 2^63 - 1 - c, which run() adds to conds (latch_count in
  // RuleV.lean; verify/check/versioning.go checks the count and the guard
  // from the report's "latch"). The count is not pinned.
  Loop *dLoop = nullptr;
  const SCEV *dStart = nullptr, *dN = nullptr;
  int64_t dStep = 0;
  // A derived count for L (latchCount(L) set the fields).
  bool derived(Loop *L) const { return dStart && dLoop == L; }
  const SCEV *deriveLatchCount(Loop *L) {
    const SCEV *none = SE.getCouldNotCompute();
    if (!ruleOn(Rule::BcvLatch))
      return none;
    BasicBlock *latch = L->getLoopLatch();
    auto *br = dyn_cast<BranchInst>(latch->getTerminator());
    if (!br || !br->isConditional())
      return none;
    auto *cmp = dyn_cast<ICmpInst>(br->getCondition());
    if (!cmp || !cmp->getOperand(0)->getType()->isIntegerTy(64))
      return none;
    // Normalize to "a pred b" true while the loop continues.
    ICmpInst::Predicate pred = cmp->getPredicate();
    if (!L->contains(br->getSuccessor(0)))
      pred = ICmpInst::getInversePredicate(pred);
    Value *a = cmp->getOperand(0), *b = cmp->getOperand(1);
    if (pred == ICmpInst::ICMP_SGT) {
      std::swap(a, b);
      pred = ICmpInst::ICMP_SLT;
    }
    if (pred != ICmpInst::ICMP_SLT)
      return none;
    auto *x = dyn_cast<SCEVAddRecExpr>(SE.getSCEV(a));
    const SCEV *n = SE.getSCEV(b);
    if (!x || x->getLoop() != L || !x->isAffine() || !SE.isLoopInvariant(n, L))
      return none;
    auto *c = dyn_cast<SCEVConstant>(x->getStepRecurrence(SE));
    if (!c || c->getAPInt().slt(1) || c->getAPInt().sgt(int64_t(1) << 30))
      return none;
    Type *ty = x->getType();
    dStep = c->getAPInt().getSExtValue();
    dStart = SE.getMinusSCEV(x->getStart(), c);
    dN = n;
    const SCEV *num = SE.getAddExpr(n, SE.getNegativeSCEV(dStart), SE.getConstant(ty, dStep - 1));
    return SE.getMinusSCEV(SE.getUDivExpr(num, c), SE.getOne(ty));
  }

  bool reject(const Twine &msg) {
    why = msg.str();
    return false;
  }
  // Range [min, max] of S over all iterations of L, with conditions that
  // make it exact (no wrap) appended to conds.
  bool range(Loop *L, const SCEV *S, const SCEV *&mn, const SCEV *&mx);
  bool checkCondition(Loop *L, BranchInst *br, BasicBlock *exit);
  bool side(Loop *L, const SCEV *S, Side &out);
  int loadBound(Loop *L, LoadInst *ld);
  bool findCacheLoop(Loop *L);
  void pruneImplied(std::vector<Cond> &cs, std::vector<size_t> *idx = nullptr,
                    std::vector<std::pair<size_t, size_t>> *pairs = nullptr);
  void emitCheckLoops(BasicBlock *&at);
  // Blocks emitCheckLoops made: each loop's body (a one-block loop) and the
  // block after it.
  SmallVector<BasicBlock *, 2> checkBodies, checkAfters;
  Value *loadCondValue(IRBuilder<> &b, BasicBlock *at);
};

// Rule V, loaded bounds: ld runs in every iteration of every loop between it
// and L, reads one address per iteration of exactly one recurrence, and no
// store or call in L may write what it reads.
int Versioner::loadBound(Loop *L, LoadInst *ld) {
  if (!ruleOn(Rule::BcvLoaded)) {
    reject(Twine("loaded bound (") + ruleFlag(Rule::BcvLoaded) + ")");
    return -1;
  }
  if (!ld->isSimple() || !ld->getType()->isIntegerTy(64)) {
    reject("loaded bound is not a plain 64-bit load");
    return -1;
  }
  for (Loop *m = LI.getLoopFor(ld->getParent()); m; m = m->getParentLoop()) {
    if (!DT.dominates(ld->getParent(), m->getLoopLatch())) {
      reject("loaded bound is not read in every iteration");
      return -1;
    }
    if (m == L)
      break;
  }
  const SCEV *ps = SE.getSCEV(ld->getPointerOperand());
  const SCEV *base = SE.getPointerBase(ps);
  if (!isa<SCEVUnknown>(base) || !SE.isLoopInvariant(base, L)) {
    reject("loaded bound through a pointer computed in the loop");
    return -1;
  }
  const SCEV *off = SE.getMinusSCEV(ps, base);
  const SCEV *coef, *lo, *hi;
  SmallVector<Term, 2> terms;
  SmallVector<const SCEVPredicate *, 4> p;
  SmallVector<const SCEV *, 2> signs;
  if (isa<SCEVCouldNotCompute>(off) ||
      !decomposeAffine(SE, off, L, coef, lo, hi, &terms, /*latchOnly=*/true, &p,
                       ruleOn(Rule::RtSign) ? &signs : nullptr)) {
    reject("loaded bound address is not affine");
    return -1;
  }
  for (const SCEVPredicate *q : p)
    if (!is_contained(preds, q))
      preds.push_back(q);
  for (const SCEV *s : signs)
    conds.push_back({ICmpInst::ICMP_SGE, s, SE.getZero(s->getType())});
  LoadBound lb{ld, base, lo, nullptr, nullptr};
  lb.terms.assign(terms.begin(), terms.end());
  if (coef->isZero() && terms.empty()) {
    // One address for all of L (the load could not be hoisted because it
    // sits after a check): a check loop of one iteration.
    lb.step = SE.getZero(lo->getType());
    lb.count = SE.getZero(lo->getType());
  } else if (!coef->isZero() && terms.empty()) {
    lb.shape = "coef";
    lb.step = coef;
    lb.count = latchCount(L);
    lb.rawCount = lb.count;
    if (ruleOn(Rule::BcvPin) && !isa<SCEVCouldNotCompute>(lb.count))
      lb.count = pin(L, lb.count);
  } else if (coef->isZero() && terms.size() == 1 && lo == hi) {
    // (decomposeAffine widened hi by the inner range; the start is lo.)
    lb.shape = "inner";
    lb.step = terms[0].step;
    lb.count = terms[0].count;
  } else if (coef->isZero() && terms.size() == 1) {
    lb.shape = "innerwide";
    lb.step = terms[0].step;
    lb.count = terms[0].count;
    if (!SE.isKnownNonNegative(lb.step)) {
      reject("loaded bound address decreases");
      return -1;
    }
  } else {
    reject("loaded bound address depends on more than one induction");
    return -1;
  }
  if (isa<SCEVCouldNotCompute>(lb.count)) {
    reject("loaded bound trip count not computable");
    return -1;
  }
  lb.count = SE.getTruncateOrZeroExtend(lb.count, lo->getType());
  lb.rawCount = lb.rawCount && !isa<SCEVCouldNotCompute>(lb.rawCount)
                    ? SE.getTruncateOrZeroExtend(lb.rawCount, lo->getType())
                    : lb.count;
  MemoryLocation loc = MemoryLocation::getBeforeOrAfter(ld->getPointerOperand(),
                                                        ld->getAAMetadata());
  for (BasicBlock *bb : L->blocks())
    for (Instruction &I : *bb) {
      if (!I.mayWriteToMemory())
        continue;
      if (isa<CallBase>(I) || !isa<StoreInst>(I) || isModSet(AA.getModRefInfo(&I, loc))) {
        reject("the loop may write a loaded bound");
        return -1;
      }
    }
  loads.push_back(lb);
  return int(loads.size() - 1);
}

bool Versioner::side(Loop *L, const SCEV *S, Side &out) {
  if (auto *u = dyn_cast<SCEVUnknown>(S))
    if (auto *ld = dyn_cast<LoadInst>(u->getValue()))
      if (L->contains(ld)) {
        out.load = loadBound(L, ld);
        if (curSide && out.load >= 0) {
          curSide->kind = SideRec::Load;
          curSide->load = out.load;
        }
        return out.load >= 0;
      }
  return range(L, S, out.mn, out.mx);
}

bool Versioner::range(Loop *L, const SCEV *S, const SCEV *&mn, const SCEV *&mx) {
  if (SE.isLoopInvariant(S, L)) {
    mn = mx = S;
    if (curSide) {
      curSide->kind = SideRec::Inv;
      curSide->value = curSide->mn = curSide->mx = S;
    }
    return true;
  }
  Type *ty = S->getType();
  if (!ty->isIntegerTy(64))
    return reject("checked value is not a 64-bit integer");
  const SCEV *coef, *lo, *hi;
  SmallVector<Term, 4> terms;
  SmallVector<const SCEVPredicate *, 4> p;
  SmallVector<const SCEV *, 2> signs;
  if (!decomposeAffine(SE, S, L, coef, lo, hi, &terms, /*latchOnly=*/true, &p,
                       ruleOn(Rule::RtSign) ? &signs : nullptr)) {
    if (ruleOn(Rule::BcvMinMax))
      return mmRange(L, S, mn, mx);
    return reject("checked value is not affine in the loop");
  }
  for (const SCEV *s : signs)
    conds.push_back({ICmpInst::ICMP_SGE, s, SE.getZero(s->getType())});
  for (const SCEVPredicate *q : p)
    if (!is_contained(preds, q))
      preds.push_back(q);
  const SCEV *btc = latchCount(L);
  if (isa<SCEVCouldNotCompute>(btc))
    return reject("latch exit count not computable");
  if (ruleOn(Rule::BcvPin) && !derived(L))
    btc = pin(L, btc);
  btc = SE.getTruncateOrZeroExtend(btc, ty);
  if (!coef->isZero())
    terms.push_back({coef, btc});
  if (terms.size() > MaxTerms)
    return reject("too many recurrences in a checked value");
  // Each term step*j, j in [0, count]: |step| * count <= TermLimit.
  for (Term &t : terms) {
    const SCEV *count = SE.getTruncateOrZeroExtend(t.count, ty);
    auto *c = dyn_cast<SCEVConstant>(t.step);
    if (c && c->getAPInt().isZero())
      continue;
    if (c && c->getAPInt().abs().ule(TermLimit)) {
      uint64_t maxCount = uint64_t(TermLimit) / c->getAPInt().abs().getZExtValue();
      conds.push_back({ICmpInst::ICMP_ULE, count, SE.getConstant(ty, maxCount)});
      continue;
    }
    // Symbolic step (nsieve's j += i): |step| <= 2^30 and count <= 2^30.
    int64_t half = int64_t(1) << 30;
    conds.push_back({ICmpInst::ICMP_SLE, t.step, SE.getConstant(ty, half)});
    conds.push_back({ICmpInst::ICMP_SGE, t.step, SE.getConstant(ty, -half)});
    conds.push_back({ICmpInst::ICMP_ULE, count, SE.getConstant(ty, half)});
  }
  // The invariant parts lo and hi (lo == hi + inner ranges) stay small.
  for (const SCEV *v : {lo, hi}) {
    conds.push_back({ICmpInst::ICMP_SLE, v, SE.getConstant(ty, InvariantLimit)});
    conds.push_back({ICmpInst::ICMP_SGE, v, SE.getConstant(ty, -InvariantLimit)});
  }
  const SCEV *span = SE.getMulExpr(coef, btc);
  if (coef->isZero()) {
    mn = lo;
    mx = hi;
  } else if (SE.isKnownPositive(coef)) {
    mn = lo;
    mx = SE.getAddExpr(hi, span);
  } else if (SE.isKnownNegative(coef)) {
    mn = SE.getAddExpr(lo, span);
    mx = hi;
  } else if (ruleOn(Rule::RtSign)) {
    // -loops-rtsign: the guard checks coef >= 1 (c[i*n+j] with a run time
    // n), so the range is the one of a positive stride.
    // coef <= 2^30 and the count <= 2^30 keep coef * count from wrapping.
    int64_t half = int64_t(1) << 30;
    conds.push_back({ICmpInst::ICMP_SGE, coef, SE.getOne(ty)});
    conds.push_back({ICmpInst::ICMP_SLE, coef, SE.getConstant(ty, half)});
    conds.push_back({ICmpInst::ICMP_ULE, btc, SE.getConstant(ty, half)});
    mn = lo;
    mx = SE.getAddExpr(hi, span);
  } else {
    return reject("stride of unknown sign");
  }
  if (curSide) {
    SideRec &r = *curSide;
    r.kind = SideRec::Aff;
    r.value = S;
    r.lo = lo;
    r.hi = hi;
    r.coef = coef;
    r.mn = mn;
    r.mx = mx;
    r.coefSign = coef->isZero()                ? "zero"
                 : SE.isKnownPositive(coef)    ? "pos"
                 : SE.isKnownNegative(coef)    ? "neg"
                                               : "rtsign";
    r.terms.clear();
    for (Term t : terms) {
      t.count = SE.getTruncateOrZeroExtend(t.count, ty);
      r.terms.push_back(t);
    }
    // The last term is (coef, btc) when coef != 0: its sign is coef's.
    if (!coef->isZero() && !r.terms.empty()) {
      Term &t = r.terms.back();
      StringRef cs = r.coefSign;
      t.sign = cs == "neg" ? Term::SignNonPos : cs == "rtsign" ? Term::SignChecked : Term::SignNonNeg;
      t.checked = cs == "rtsign" ? coef : nullptr;
    }
  }
  return true;
}

bool Versioner::mmLeafOK(Loop *L, const SCEV *S) {
  if (SE.isLoopInvariant(S, L))
    return true;
  const SCEV *coef, *lo, *hi;
  SmallVector<Term, 4> terms;
  SmallVector<const SCEVPredicate *, 4> p;
  SmallVector<const SCEV *, 2> signs;
  return decomposeAffine(SE, S, L, coef, lo, hi, &terms, /*latchOnly=*/true, &p,
                         ruleOn(Rule::RtSign) ? &signs : nullptr);
}

// a + b, with the add pushed into a min/max: a + smin(p, q) = smin(a+p, a+q).
Versioner::MM Versioner::mmAdd(const MM &a, const MM &b) {
  MM r;
  if (a.k == MM::Leaf && b.k == MM::Leaf) {
    r.leaf = SE.getAddExpr(a.leaf, b.leaf);
    return r;
  }
  const MM &n = a.k != MM::Leaf ? a : b, &o = a.k != MM::Leaf ? b : a;
  r.k = n.k;
  for (const MM &x : n.ops)
    r.ops.push_back(mmAdd(x, o));
  return r;
}

// k * a: k * smin(p, q) = smin(k*p, k*q) for k >= 0, smax for k < 0.
Versioner::MM Versioner::mmScale(const SCEVConstant *k, const MM &a) {
  MM r;
  if (a.k == MM::Leaf) {
    r.leaf = SE.getMulExpr(k, a.leaf);
    return r;
  }
  r.k = !k->getAPInt().isNegative() ? a.k : a.k == MM::SMin ? MM::SMax : MM::SMin;
  for (const MM &x : a.ops)
    r.ops.push_back(mmScale(k, x));
  return r;
}

// lo and hi: forms whose value bounds S from below and above, for each
// iteration of L and of the loops inside it where A runs.
bool Versioner::mmForms(Loop *L, const SCEV *S, MM &lo, MM &hi, unsigned depth) {
  if (depth > 8)
    return reject("min/max bound: expression too deep");
  if (mmLeafOK(L, S)) {
    lo = MM();
    lo.leaf = S;
    hi = lo;
    return true;
  }
  Type *ty = S->getType();
  if (!ty->isIntegerTy(64))
    return reject("min/max bound: not a 64-bit value");
  auto small = [&](const MM &l, const MM &h) {
    return mmLeaves(l) <= MMMaxLeaves && mmLeaves(h) <= MMMaxLeaves ? true
                                                                     : reject("min/max bound: too many leaves");
  };
  if (auto *ar = dyn_cast<SCEVAddRecExpr>(S)) {
    const Loop *al = ar->getLoop();
    if (!ar->isAffine() || al == L || !L->contains(al))
      return reject("checked value is not affine in the loop");
    auto *st = dyn_cast<SCEVConstant>(ar->getStepRecurrence(SE));
    if (!st || !(st->getAPInt().isOne() || st->getAPInt().isAllOnes()))
      return reject("min/max bound needs a unit inner step");
    BasicBlock *latch = al->getLoopLatch();
    if (!latch || !al->isLoopExiting(latch))
      return reject("min/max bound: inner loop without a latch exit");
    const SCEV *c = SE.getExitCount(al, latch);
    if (isa<SCEVCouldNotCompute>(c)) {
      SmallVector<const SCEVPredicate *, 4> p;
      c = SE.getPredicatedExitCount(al, latch, &p);
      // A downward inner loop (j >= jj; j--) without nsw has no count here:
      // the s = -1 path is proved and checked but has no producer yet.
      if (isa<SCEVCouldNotCompute>(c))
        return reject(st->getAPInt().isOne() ? "min/max bound: inner latch count not computable"
                                             : "min/max bound: no latch count for a downward inner loop");
      for (const SCEVPredicate *q : p)
        if (!is_contained(preds, q))
          preds.push_back(q);
    }
    c = SE.getTruncateOrZeroExtend(c, ty);
    // 0 <= c <= 2^60 in every iteration of L: A runs c+1 times (const_step_ok).
    MM clo, chi;
    if (!mmForms(L, c, clo, chi, depth + 1) || !mmBound(L, clo, chi, 0, TermLimit))
      return false;
    bool up = st->getAPInt().isOne();
    const SCEV *a = ar->getStart();
    const SCEV *end = up ? SE.getAddExpr(a, c) : SE.getMinusSCEV(a, c);
    MM alo, ahi, elo, ehi;
    if (!mmForms(L, a, alo, ahi, depth + 1) || !mmForms(L, end, elo, ehi, depth + 1))
      return false;
    if (mmRec)
      mmRec->mmInner.push_back({S, c, end});
    lo = up ? alo : elo;
    hi = up ? ehi : ahi;
    return small(lo, hi);
  }
  if (auto *add = dyn_cast<SCEVAddExpr>(S)) {
    bool first = true;
    for (const SCEV *op : add->operands()) {
      MM ol, oh;
      if (!mmForms(L, op, ol, oh, depth + 1))
        return false;
      lo = first ? ol : mmAdd(lo, ol);
      hi = first ? oh : mmAdd(hi, oh);
      first = false;
      if (!small(lo, hi))
        return false;
    }
    return true;
  }
  if (auto *mul = dyn_cast<SCEVMulExpr>(S)) {
    auto *k = mul->getNumOperands() == 2 ? dyn_cast<SCEVConstant>(mul->getOperand(0)) : nullptr;
    if (!k)
      return reject("min/max bound: a product other than a constant times a value");
    MM ol, oh;
    if (!mmForms(L, mul->getOperand(1), ol, oh, depth + 1))
      return false;
    bool neg = k->getAPInt().isNegative();
    lo = mmScale(k, neg ? oh : ol);
    hi = mmScale(k, neg ? ol : oh);
    return small(lo, hi);
  }
  if (auto *m = dyn_cast<SCEVMinMaxExpr>(S)) {
    SCEVTypes t = m->getSCEVType();
    bool isMin = t == scSMinExpr || t == scUMinExpr;
    bool uns = t == scUMinExpr || t == scUMaxExpr;
    lo = MM();
    hi = MM();
    lo.k = hi.k = isMin ? MM::SMin : MM::SMax;
    for (const SCEV *op : m->operands()) {
      MM ol, oh;
      if (!mmForms(L, op, ol, oh, depth + 1))
        return false;
      // The operand's word is its integer value (min_word); umin/umax of
      // operands in [0, 2^61] is their smin/smax (umin_nonneg).
      if (!mmBound(L, ol, oh, uns ? 0 : -InvariantLimit, InvariantLimit))
        return false;
      lo.ops.push_back(std::move(ol));
      hi.ops.push_back(std::move(oh));
    }
    return small(lo, hi);
  }
  return reject("checked value is not affine in the loop");
}

// The lower (upper = false) or upper bound of form f over L.
bool Versioner::mmEval(Loop *L, const MM &f, bool upper, const SCEV *&v) {
  if (f.k == MM::Leaf) {
    auto it = mmLeafRange.find(f.leaf);
    if (it == mmLeafRange.end()) {
      SideRec rec;
      SideRec *saved = curSide;
      curSide = mmRec ? &rec : nullptr;
      const SCEV *mn, *mx;
      bool ok = range(L, f.leaf, mn, mx);
      curSide = saved;
      if (!ok)
        return false;
      it = mmLeafRange.try_emplace(f.leaf, mn, mx).first;
      if (mmRec) {
        mmRec->mmLeafVals.push_back(f.leaf);
        mmRec->mmLeaves.push_back(std::move(rec));
      }
    }
    v = upper ? it->second.second : it->second.first;
    return true;
  }
  SmallVector<const SCEV *, 4> vs;
  for (const MM &x : f.ops) {
    const SCEV *y;
    if (!mmEval(L, x, upper, y))
      return false;
    vs.push_back(y);
  }
  v = f.k == MM::SMin ? SE.getSMinExpr(vs) : SE.getSMaxExpr(vs);
  return true;
}

// Guards least <= mn(lo) and mx(hi) <= most.
bool Versioner::mmBound(Loop *L, const MM &lo, const MM &hi, int64_t least, int64_t most) {
  const SCEV *mn, *mx;
  if (!mmEval(L, lo, false, mn) || !mmEval(L, hi, true, mx))
    return false;
  Type *ty = mn->getType();
  conds.push_back({ICmpInst::ICMP_SGE, mn, SE.getConstant(ty, least)});
  conds.push_back({ICmpInst::ICMP_SLE, mx, SE.getConstant(ty, most)});
  return true;
}

bool Versioner::mmRange(Loop *L, const SCEV *S, const SCEV *&mn, const SCEV *&mx) {
  SideRec rec;
  SideRec *outer = curSide;
  mmRec = outer ? &rec : nullptr;
  curSide = nullptr;
  mmLeafRange.clear();
  MM lo, hi;
  bool ok = mmForms(L, S, lo, hi, 0) && mmEval(L, lo, false, mn) && mmEval(L, hi, true, mx);
  curSide = outer;
  mmRec = nullptr;
  mmLeafRange.clear();
  if (!ok)
    return false;
  if (outer) {
    rec.kind = SideRec::MinMax;
    rec.value = S;
    rec.mn = mn;
    rec.mx = mx;
    *outer = std::move(rec);
  }
  return true;
}

// br on an icmp whose exit edge goes to `exit`: add conditions under which
// the exit edge is never taken.
bool Versioner::checkCondition(Loop *L, BranchInst *br, BasicBlock *exit) {
  auto *cmp = dyn_cast<ICmpInst>(br->getCondition());
  if (!cmp)
    return reject("exit condition is not an integer compare");
  // Predicate that must hold to stay in the loop.
  ICmpInst::Predicate stay = cmp->getPredicate();
  if (br->getSuccessor(0) == exit)
    stay = ICmpInst::getInversePredicate(stay);
  Value *a = cmp->getOperand(0), *b = cmp->getOperand(1);
  if (!SE.isSCEVable(a->getType()))
    return reject("exit compare on a non-integer");
  // Nil check on an address inside an object (p := &s[i]): p != nil holds
  // in every iteration when the address, as an integer, stays above zero
  // over the whole range (with the usual no-wrap bounds).
  if (a->getType()->isPointerTy()) {
    if (isa<ConstantPointerNull>(a))
      std::swap(a, b);
    if (!isa<ConstantPointerNull>(b) || stay != ICmpInst::ICMP_NE)
      return reject("pointer compare other than a nil check");
    Type *ity = Type::getInt64Ty(F.getContext());
    const SCEV *pa = SE.getPtrToIntExpr(SE.getSCEV(a), ity);
    if (isa<SCEVCouldNotCompute>(pa))
      return reject("nil check on an address ScalarEvolution cannot follow");
    const SCEV *mn, *mx;
    if (curRec) {
      curRec->kind = "nil";
      curRec->hasY = false;
      curSide = &curRec->x;
    }
    if (!range(L, pa, mn, mx))
      return false;
    conds.push_back({ICmpInst::ICMP_SGT, mn, SE.getZero(ity)});
    return true;
  }
  const SCEV *sa = SE.getSCEV(a), *sb = SE.getSCEV(b);
  if (!frozen.empty()) {
    sa = SCEVParameterRewriter::rewrite(sa, SE, frozen);
    sb = SCEVParameterRewriter::rewrite(sb, SE, frozen);
  }
  if (ruleOn(Rule::BcvPin)) {
    sa = pin(L, sa);
    sb = pin(L, sb);
  }
  // Normalize to a stay predicate of the form x < y or x <= y (or x != y).
  switch (stay) {
  case ICmpInst::ICMP_UGT:
  case ICmpInst::ICMP_UGE:
  case ICmpInst::ICMP_SGT:
  case ICmpInst::ICMP_SGE:
    std::swap(sa, sb);
    stay = ICmpInst::getSwappedPredicate(stay);
    break;
  case ICmpInst::ICMP_NE: {
    // i != len: the affine side must stay below the other side (invariant,
    // or a loaded bound).
    auto isLoad = [&](const SCEV *x) {
      auto *u = dyn_cast<SCEVUnknown>(x);
      return u && isa<LoadInst>(u->getValue()) &&
             L->contains(cast<Instruction>(u->getValue()));
    };
    if (SE.isLoopInvariant(sa, L) || isLoad(sa))
      std::swap(sa, sb);
    if (!SE.isLoopInvariant(sb, L) && !isLoad(sb))
      return reject("x != y with both sides varying");
    break;
  }
  default:
    break;
  }
  // x != 0 with x affine (pop's len != 0): min(x) > 0, as for a nil check
  // (RuleV.lean nil_sound). The general x != y form below needs x < y,
  // which never holds for y = 0.
  if (ruleOn(Rule::BcvStride) && stay == ICmpInst::ICMP_NE && sb->isZero() &&
      !SE.isLoopInvariant(sa, L)) {
    const SCEV *mn, *mx;
    if (curRec) {
      curRec->kind = "nez";
      curRec->hasY = false;
      curSide = &curRec->x;
    }
    if (!range(L, sa, mn, mx))
      return false;
    conds.push_back({ICmpInst::ICMP_SGT, mn, SE.getZero(sa->getType())});
    return true;
  }
  bool isUnsigned = ICmpInst::isUnsigned(stay) || stay == ICmpInst::ICMP_NE;
  bool strict = stay == ICmpInst::ICMP_ULT || stay == ICmpInst::ICMP_SLT ||
                stay == ICmpInst::ICMP_NE;
  if (stay == ICmpInst::ICMP_EQ)
    return reject("exit unless equal");
  if (SE.isLoopInvariant(sa, L) && SE.isLoopInvariant(sb, L)) {
    if (curRec) {
      curRec->kind = "inv";
      curRec->stay = ICmpInst::getPredicateName(stay).str();
      curRec->x.kind = curRec->y.kind = SideRec::Inv;
      curRec->x.value = curRec->x.mn = curRec->x.mx = sa;
      curRec->y.value = curRec->y.mn = curRec->y.mx = sb;
    }
    conds.push_back({stay, sa, sb});
    return true;
  }
  if (curRec) {
    curRec->kind = ICmpInst::getPredicateName(stay).str();
    curSide = &curRec->x;
  }
  Side A, B;
  if (!side(L, sa, A))
    return false;
  if (curRec)
    curSide = &curRec->y;
  if (!side(L, sb, B))
    return false;
  curSide = nullptr;
  if (A.load >= 0 && B.load >= 0)
    return reject("both sides of a check are loaded");
  // max(a) < min(b) (or <=), compared signed; for unsigned and != also
  // min(a) >= 0, so signed and unsigned agree.
  Type *ty = sa->getType();
  ICmpInst::Predicate lt = strict ? ICmpInst::ICMP_SLT : ICmpInst::ICMP_SLE;
  if (isUnsigned) {
    if (A.load >= 0)
      loadConds.push_back({ICmpInst::ICMP_SGE, SE.getZero(ty), A.load, false, true});
    else
      conds.push_back({ICmpInst::ICMP_SGE, A.mn, SE.getZero(ty)});
  }
  // Both sides affine in L with the same step (s[len(s)-1] with a shrinking
  // length): a_j - b_j is the same in every iteration, so compare the
  // difference once. The term limits checked by side() keep a_j and b_j
  // from wrapping, so a_j < b_j iff 0 < b_0 - a_0 (RuleV.lean, equal steps).
  auto *ra = dyn_cast<SCEVAddRecExpr>(sa), *rb = dyn_cast<SCEVAddRecExpr>(sb);
  if (ruleOn(Rule::BcvStride) && A.load < 0 && B.load < 0 && ra && rb && ra->getLoop() == L &&
      rb->getLoop() == L && ra->isAffine() && rb->isAffine() &&
      ra->getStepRecurrence(SE) == rb->getStepRecurrence(SE)) {
    const SCEV *d = SE.getMinusSCEV(rb->getStart(), ra->getStart());
    if (SE.isLoopInvariant(d, L)) {
      if (curRec) {
        curRec->stay = curRec->kind;
        curRec->kind = "stride";
        curRec->d = d;
      }
      conds.push_back({lt, SE.getZero(ty), d});
      return true;
    }
  }
  if (A.load >= 0)
    loadConds.push_back({lt, B.mn, A.load, true, true});
  else if (B.load >= 0)
    loadConds.push_back({lt, A.mx, B.load, false, false});
  else
    conds.push_back({lt, A.mx, B.mn});
  return true;
}

bool Versioner::run(Loop *L, std::string &whyOut) {
  auto done = [&](bool ok) {
    whyOut = why;
    return ok;
  };
  if (!L->isLoopSimplifyForm())
    return done(reject("not in simplified form"));
  BasicBlock *latch = L->getLoopLatch();
  auto *latchBr = dyn_cast<BranchInst>(latch->getTerminator());
  if (!latchBr || !latchBr->isConditional() || L->isLoopExiting(latch) == false)
    return done(reject("latch is not the loop's counted exit"));
  if (isa<SCEVCouldNotCompute>(latchCount(L)))
    return done(reject("latch exit count not computable"));
  if (derived(L)) {
    // The guard of a derived latch count (deriveLatchCount).
    Type *ty = dStart->getType();
    conds.push_back({ICmpInst::ICMP_SLT, dStart, dN});
    conds.push_back({ICmpInst::ICMP_SLE, dN, SE.getConstant(ty, INT64_MAX - dStep)});
  }
  BasicBlock *latchExit = nullptr;
  for (BasicBlock *s : successors(latch))
    if (!L->contains(s))
      latchExit = s;

  // Every other exiting branch of L (at any depth) is a check to version.
  SmallVector<std::pair<BranchInst *, BasicBlock *>, 8> checks;
  for (BasicBlock *bb : L->blocks()) {
    if (bb == latch)
      continue;
    for (BasicBlock *s : successors(bb)) {
      if (L->contains(s))
        continue;
      auto *br = dyn_cast<BranchInst>(bb->getTerminator());
      if (!br || !br->isConditional())
        return done(reject("exit through a non-branch"));
      if (s == latchExit)
        return done(reject("break to the loop's normal exit"));
      // A check fails into a panic. Any other exit is the loop's own
      // condition (quicksort's `for a[i] < p`): versioning it would scan
      // the whole remaining range before every entry of a loop that
      // usually leaves early.
      if (!leadsToPanic(s))
        return done(reject("exit that does not panic (a data dependent loop condition)"));
      checks.push_back({br, s});
    }
  }
  // Growth branches (append): bb -> S -> M and bb -> M, S calls
  // runtime.growslice. Removing them in the fast copy is like removing a
  // check: the precondition proves the branch never goes to S.
  SmallVector<std::pair<BranchInst *, BasicBlock *>, 4> grows;
  for (BasicBlock *bb : L->blocks()) {
    auto *br = dyn_cast<BranchInst>(bb->getTerminator());
    if (!br || !br->isConditional() || bb == latch)
      continue;
    for (unsigned i = 0; i < 2; i++) {
      BasicBlock *S = br->getSuccessor(i), *M = br->getSuccessor(1 - i);
      if (!L->contains(S) || S->getSinglePredecessor() != bb || S->getSingleSuccessor() != M)
        continue;
      bool grows1 = false;
      for (Instruction &I : *S)
        if (auto *cb = dyn_cast<CallBase>(&I))
          if (Function *f = cb->getCalledFunction())
            grows1 |= f->getName() == "runtime.growslice";
      if (grows1)
        grows.push_back({br, S});
    }
  }
  if (!grows.empty() && !ruleOn(Rule::BcvGrowth))
    return done(reject(Twine("append growth branches (") + ruleFlag(Rule::BcvGrowth) + ")"));
  if (checks.empty() && grows.empty())
    return done(reject("no checks"));
  // Frozen phis: the latch value is a phi of a merge block whose incoming
  // values from outside the growth blocks are the header phi itself.
  for (PHINode &h : L->getHeader()->phis()) {
    auto *m = dyn_cast<PHINode>(h.getIncomingValueForBlock(latch));
    if (!m || grows.empty())
      continue;
    bool ok = true, viaGrow = false;
    for (unsigned i = 0; i < m->getNumIncomingValues(); i++) {
      bool fromGrow = any_of(grows, [&](auto &g) { return g.second == m->getIncomingBlock(i); });
      if (fromGrow)
        viaGrow = true;
      else if (m->getIncomingValue(i) != &h)
        ok = false;
    }
    if (ok && viaGrow && SE.isSCEVable(h.getType()))
      frozen[&h] = SE.getSCEV(h.getIncomingValueForBlock(L->getLoopPreheader()));
  }
  // -loops-version-report: one record per checked branch, with the conds
  // and load conds its check added (recs does not grow inside the call).
  auto begin = [&](BranchInst *br, BasicBlock *exit, bool growth) {
    if (!rep)
      return;
    recs.emplace_back();
    curRec = &recs.back();
    curRec->br = br;
    curRec->exit = exit;
    curRec->growth = growth;
    curRec->condsFrom = conds.size();
    curRec->lcondsFrom = loadConds.size();
  };
  auto end = [&]() {
    if (!curRec)
      return;
    curRec->condsTo = conds.size();
    curRec->lcondsTo = loadConds.size();
    curRec = nullptr;
    curSide = nullptr;
  };
  for (auto &g : grows) {
    begin(g.first, g.second, true);
    if (!checkCondition(L, g.first, g.second)) {
      why = "growth branch: " + why;
      return done(false);
    }
    end();
  }
  for (auto &c : checks) {
    begin(c.first, c.second, false);
    if (!checkCondition(L, c.first, c.second)) {
      std::string s;
      raw_string_ostream os(s);
      c.first->getCondition()->print(os);
      why += " [" + StringRef(s).trim().str() + "]";
      return done(false);
    }
    end();
  }

  // Drop conditions ScalarEvolution proves; the rest must be expandable.
  BasicBlock *pre = L->getLoopPreheader();
  SCEVExpander exp(SE, "bcv");
  std::vector<Cond> runtime;
  std::vector<size_t> runtimeIdx, knownIdx; // indices into conds (report)
  for (size_t ci = 0; ci < conds.size(); ci++) {
    Cond &c = conds[ci];
    if (SE.isKnownPredicate(c.pred, c.lhs, c.rhs)) {
      knownIdx.push_back(ci);
      continue;
    }
    if (SE.isKnownPredicate(ICmpInst::getInversePredicate(c.pred), c.lhs, c.rhs))
      return done(reject("a check always fails"));
    if (!exp.isSafeToExpandAt(c.lhs, pre->getTerminator()) ||
        !exp.isSafeToExpandAt(c.rhs, pre->getTerminator()))
      return done(reject("precondition not expandable before the loop"));
    runtime.push_back(c);
    runtimeIdx.push_back(ci);
  }
  for (LoadBound &lb : loads)
    for (const SCEV *x : {lb.base, lb.start, lb.step, lb.count})
      if (!exp.isSafeToExpandAt(x, pre->getTerminator()))
        return done(reject("loaded bound range not expandable before the loop"));
  for (LoadCond &c : loadConds)
    if (!exp.isSafeToExpandAt(c.other, pre->getTerminator()))
      return done(reject("precondition not expandable before the loop"));
  // Drop conditions another condition implies, by integer order on one value:
  // the same lhs SCEV against constants (x >= 0 implies x >= -2^61; x < 11
  // implies x <= 2^61), and exact duplicates. Each compares one machine value
  // with a constant in the same signedness, so no wraparound is involved.
  // Versioning-only mode for now, so -par output stays the same.
  std::vector<std::pair<size_t, size_t>> pruned;
  if (cache && !NoPrune)
    pruneImplied(runtime, &runtimeIdx, &pruned);
  if (RemarkConds) {
    for (Cond &c : runtime) {
      RemarkLine() << "loops: guard: " << F.getName() << ": "
                   << L->getHeader()->getName() << ": "
                   << ICmpInst::getPredicateName(c.pred) << " " << *c.lhs
                   << " , " << *c.rhs << "\n";
    }
    for (const SCEVPredicate *p : preds) {
      RemarkLine r;
      r << "loops: guard: " << F.getName() << ": " << L->getHeader()->getName()
        << ": pred ";
      p->print(r.stream());
    }
    RemarkLine() << "loops: guard: " << F.getName() << ": "
                 << L->getHeader()->getName() << ": total " << runtime.size()
                 << " conds, " << preds.size() << " preds, " << loadConds.size()
                 << " load conds, " << loads.size() << " check loops\n";
  }
  if (maxConds >= 0) {
    if (!loads.empty())
      return done(reject("short loop: the precondition needs a check loop"));
    size_t n = runtime.size() + preds.size() + loadConds.size();
    if (n > size_t(maxConds))
      return done(reject("short loop: the precondition has " + std::to_string(n) +
                         " run time conditions"));
  }
  if (cache && !loads.empty() && !findCacheLoop(L))
    return done(false);

  // The decisions are final: describe them before cloning changes L.
  if (rep)
    reportHead = buildReport(L, runtimeIdx, knownIdx, pruned);
  formLCSSARecursively(*L, DT, &LI, &SE);

  // Expand every value the precondition needs before cloning anything: the
  // expander may put values of other loops into LCSSA form and rewrite their
  // uses, which must happen while the dominator tree is still exact (a clone
  // made first would see such a use rewritten to poison).
  Instruction *at = pre->getTerminator();
  IRBuilder<> b(at);
  Value *cond = b.getTrue();
  for (Cond &c : runtime) {
    Value *l = exp.expandCodeFor(c.lhs, nullptr, at);
    Value *r = exp.expandCodeFor(c.rhs, l->getType(), at);
    b.SetInsertPoint(at);
    cond = b.CreateAnd(cond, b.CreateICmp(c.pred, l, r), "bcv.ok");
  }
  for (const SCEVPredicate *p : preds) {
    Value *fails = exp.expandCodeForPredicate(p, at);
    b.SetInsertPoint(at);
    cond = b.CreateAnd(cond, b.CreateNot(fails), "bcv.ok");
  }
  Type *i64 = Type::getInt64Ty(F.getContext());
  for (LoadBound &lb : loads) {
    lb.vbase = exp.expandCodeFor(lb.base, nullptr, at);
    lb.vstart = exp.expandCodeFor(lb.start, i64, at);
    lb.vstep = exp.expandCodeFor(lb.step, i64, at);
    lb.vcount = exp.expandCodeFor(lb.count, i64, at);
  }
  for (LoadCond &c : loadConds)
    c.vother = exp.expandCodeFor(c.other, i64, at);
  if (std::getenv("MARMOT_LOOPS_DEBUG")) {
    RemarkLine() << "loops: before versioning\n";
    F.print(errs());
  }

  // Guard block: the old preheader. The slow loop gets a fresh preheader.
  BasicBlock *header = L->getHeader();
  BasicBlock *slowPre = SplitEdge(pre, header, &DT, &LI);
  slowPre->setName(header->getName() + ".slow.pre");
  ValueToValueMapTy vmap;
  SmallVector<BasicBlock *, 16> blocks;
  Loop *fast = cloneLoopWithPreheader(slowPre, pre, L, vmap, ".fast", &LI, &DT, blocks);
  remapInstructionsInBlocks(blocks, vmap);
  auto *fastPre = cast<BasicBlock>(vmap[slowPre]);

  // Exit phis of the normal exit get the fast loop's values.
  for (PHINode &phi : latchExit->phis()) {
    for (unsigned i = 0, e = phi.getNumIncomingValues(); i < e; i++) {
      BasicBlock *in = phi.getIncomingBlock(i);
      if (!L->contains(in))
        continue;
      Value *v = phi.getIncomingValue(i);
      auto it = vmap.find(v);
      phi.addIncoming(it != vmap.end() ? static_cast<Value *>(it->second) : v,
                      cast<BasicBlock>(vmap[in]));
    }
  }
  // In the fast copy the checks never fire: branch straight on.
  for (auto &c : checks) {
    auto *nbr = cast<BranchInst>(vmap[c.first]);
    BasicBlock *stay = nbr->getSuccessor(0) == c.second ? nbr->getSuccessor(1)
                                                         : nbr->getSuccessor(0);
    BranchInst::Create(stay, nbr->getIterator());
    nbr->eraseFromParent();
  }

  // In the fast copy no growth happens: drop the growth blocks and fold the
  // merge phis they fed (append's ptr and cap become loop invariant).
  SmallVector<BasicBlock *, 4> deadGrow;
  SmallPtrSet<BasicBlock *, 4> merges;
  for (auto &g : grows) {
    auto *nbr = cast<BranchInst>(vmap[g.first]);
    auto *nS = cast<BasicBlock>(vmap[g.second]);
    BasicBlock *stay = nbr->getSuccessor(0) == nS ? nbr->getSuccessor(1) : nbr->getSuccessor(0);
    BranchInst::Create(stay, nbr->getIterator());
    nbr->eraseFromParent();
    deadGrow.push_back(nS);
    merges.insert(stay);
  }
  DeleteDeadBlocks(deadGrow);
  for (BasicBlock *m : merges)
    FoldSingleEntryPHINodes(m);
  if (!grows.empty())
    for (PHINode &h : make_early_inc_range(fast->getHeader()->phis()))
      if (Value *v = h.hasConstantValue()) {
        h.replaceAllUsesWith(v);
        h.eraseFromParent();
      }

  // The guard: pre now ends in "br slowPre".
  Instruction *preBr = pre->getTerminator();
  if (loads.empty()) {
    BranchInst::Create(fastPre, slowPre, cond, preBr->getIterator());
    preBr->eraseFromParent();
  } else if (M) {
    // Cached: pre -> bcv.cache (done?) -> [bcv.loads: check loops, store] ->
    // bcv.use -> fast or slow. The check loops run where they ran before (the
    // scalar conditions hold and the original code reaches the loads), on
    // the first entry of L in a run of M. done, min and max live in stack
    // slots reset at M's preheader, promoted to registers below.
    LLVMContext &C = F.getContext();
    Type *i1 = Type::getInt1Ty(C);
    IRBuilder<> ab(&F.getEntryBlock(), F.getEntryBlock().getFirstInsertionPt());
    SmallVector<AllocaInst *, 8> slots;
    AllocaInst *aDone = ab.CreateAlloca(i1, nullptr, "bcv.done");
    slots.push_back(aDone);
    SmallVector<std::pair<AllocaInst *, AllocaInst *>, 2> aBounds;
    for (size_t i = 0; i < loads.size(); i++) {
      aBounds.push_back({ab.CreateAlloca(i64, nullptr, "bcv.min"), ab.CreateAlloca(i64, nullptr, "bcv.max")});
      slots.push_back(aBounds.back().first);
      slots.push_back(aBounds.back().second);
    }
    IRBuilder<> mb(M->getLoopPreheader()->getTerminator());
    mb.CreateStore(ConstantInt::getFalse(C), aDone);
    for (auto &a : aBounds) {
      mb.CreateStore(ConstantInt::get(i64, 0), a.first);
      mb.CreateStore(ConstantInt::get(i64, 0), a.second);
    }
    BasicBlock *cache = BasicBlock::Create(C, "bcv.cache", &F, slowPre);
    BasicBlock *checks0 = BasicBlock::Create(C, "bcv.loads", &F, slowPre);
    BranchInst::Create(cache, slowPre, cond, preBr->getIterator());
    preBr->eraseFromParent();
    BasicBlock *useB = BasicBlock::Create(C, "bcv.use", &F, slowPre);
    IRBuilder<> qb(cache);
    qb.CreateCondBr(qb.CreateLoad(i1, aDone, "bcv.done.v"), useB, checks0);
    BasicBlock *cur = checks0;
    emitCheckLoops(cur);
    IRBuilder<> sb(cur);
    for (size_t i = 0; i < loads.size(); i++) {
      sb.CreateStore(loads[i].mn, aBounds[i].first);
      sb.CreateStore(loads[i].mx, aBounds[i].second);
    }
    sb.CreateStore(ConstantInt::getTrue(C), aDone);
    sb.CreateBr(useB);
    IRBuilder<> ub(useB);
    for (size_t i = 0; i < loads.size(); i++) {
      loads[i].mn = ub.CreateLoad(i64, aBounds[i].first, "bound.min.c");
      loads[i].mx = ub.CreateLoad(i64, aBounds[i].second, "bound.max.c");
    }
    ub.CreateCondBr(loadCondValue(ub, useB), fastPre, slowPre);
    // LoopInfo: the new blocks sit in L's parent loop (M or inside it); each
    // check loop body is a loop of its own.
    Loop *P = L->getParentLoop();
    for (BasicBlock *bb : {cache, checks0, useB})
      P->addBasicBlockToLoop(bb, LI);
    for (BasicBlock *bb : checkAfters)
      P->addBasicBlockToLoop(bb, LI);
    for (BasicBlock *bb : checkBodies) {
      Loop *CL = LI.AllocateLoop();
      P->addChildLoop(CL);
      CL->addBasicBlockToLoop(bb, LI);
    }
    DT.recalculate(F);
    PromoteMemToReg(slots, DT);
    if (VerifyLoopInfo)
      checkLoopInfo(F, LI, DT);
  } else {
    // Scalar conditions first: they keep the check loops' reads in bounds.
    BasicBlock *checks0 = BasicBlock::Create(F.getContext(), "bcv.loads", &F, slowPre);
    BranchInst::Create(checks0, slowPre, cond, preBr->getIterator());
    preBr->eraseFromParent();
    BasicBlock *cur = checks0;
    emitCheckLoops(cur);
    IRBuilder<> eb(cur);
    Value *c2 = loadCondValue(eb, cur);
    eb.CreateCondBr(c2, fastPre, slowPre);
  }
  (void)fast;
  if (RemarkConds) {
    size_t n = 0;
    for (Instruction &I : *pre)
      n += !isa<DbgInfoIntrinsic>(I);
    RemarkLine() << "loops: guard: " << F.getName() << ": "
                 << L->getHeader()->getName() << ": guard block instructions "
                 << n << "\n";
  }
  if (rep) {
    // Exit branches to a panic in L (the original, kept as the slow copy)
    // and in the fast copy.
    auto panics = [](Loop *X) {
      unsigned n = 0;
      for (BasicBlock *bb : X->blocks())
        for (BasicBlock *s : successors(bb))
          n += !X->contains(s) && leadsToPanic(s);
      return n;
    };
    std::string j = reportHead + ",\"panics\":{\"original\":" + std::to_string(panics(L)) +
                    ",\"fast\":" + std::to_string(panics(fast)) + "}}\n";
    static std::mutex mu; // batch mode compiles modules on several threads
    std::lock_guard<std::mutex> lock(mu);
    std::error_code ec;
    raw_fd_ostream out(VersionReport, ec, sys::fs::OF_Append);
    if (!ec)
      out << j;
  }
  whyOut = std::to_string(checks.size()) + " checks, " + std::to_string(grows.size()) +
           " growth branches, " +
           std::to_string(runtime.size() + preds.size() + loadConds.size()) +
           " run time conditions, " + std::to_string(loads.size()) + " check loops";
  return true;
}

// A condition x pred C, with x a SCEV and C a constant, as a bound on x:
// lower (x >= lo) or upper (x <= hi), signed or unsigned.
struct ConstBound {
  const SCEV *x;
  bool isSigned, upper;
  APInt c; // inclusive bound
};

static std::optional<ConstBound> asConstBound(ICmpInst::Predicate pred, const SCEV *lhs,
                                              const SCEV *rhs) {
  // Put the constant on the right.
  if (isa<SCEVConstant>(lhs) && !isa<SCEVConstant>(rhs)) {
    std::swap(lhs, rhs);
    pred = ICmpInst::getSwappedPredicate(pred);
  }
  auto *k = dyn_cast<SCEVConstant>(rhs);
  if (!k || isa<SCEVConstant>(lhs))
    return std::nullopt;
  APInt c = k->getAPInt();
  switch (pred) {
  case ICmpInst::ICMP_SLE:
    return ConstBound{lhs, true, true, c};
  case ICmpInst::ICMP_SLT:
    if (c.isMinSignedValue())
      return std::nullopt;
    return ConstBound{lhs, true, true, c - 1};
  case ICmpInst::ICMP_SGE:
    return ConstBound{lhs, true, false, c};
  case ICmpInst::ICMP_SGT:
    if (c.isMaxSignedValue())
      return std::nullopt;
    return ConstBound{lhs, true, false, c + 1};
  case ICmpInst::ICMP_ULE:
    return ConstBound{lhs, false, true, c};
  case ICmpInst::ICMP_ULT:
    if (c.isZero())
      return std::nullopt;
    return ConstBound{lhs, false, true, c - 1};
  case ICmpInst::ICMP_UGE:
    return ConstBound{lhs, false, false, c};
  case ICmpInst::ICMP_UGT:
    if (c.isMaxValue())
      return std::nullopt;
    return ConstBound{lhs, false, false, c + 1};
  default:
    return std::nullopt;
  }
}

// a implies b when both bound the same value in the same direction and
// signedness and a's bound is at least as tight.
static bool boundImplies(const ConstBound &a, const ConstBound &b) {
  if (a.x != b.x || a.isSigned != b.isSigned || a.upper != b.upper ||
      a.c.getBitWidth() != b.c.getBitWidth())
    return false;
  if (a.upper)
    return a.isSigned ? a.c.sle(b.c) : a.c.ule(b.c);
  return a.isSigned ? a.c.sge(b.c) : a.c.uge(b.c);
}

void Versioner::pruneImplied(std::vector<Cond> &cs, std::vector<size_t> *idx,
                             std::vector<std::pair<size_t, size_t>> *pairs) {
  std::vector<Cond> out;
  std::vector<size_t> outIdx;
  std::vector<std::optional<ConstBound>> bs;
  for (Cond &c : cs)
    bs.push_back(asConstBound(c.pred, c.lhs, c.rhs));
  for (size_t i = 0; i < cs.size(); i++) {
    bool implied = false;
    size_t by = 0;
    for (size_t j = 0; j < cs.size() && !implied; j++) {
      if (i == j)
        continue;
      // Exact duplicates: keep the first.
      if (cs[j].pred == cs[i].pred && cs[j].lhs == cs[i].lhs && cs[j].rhs == cs[i].rhs) {
        implied = j < i;
        by = j;
        continue;
      }
      // Equal bounds imply each other: keep the first of them.
      if (bs[i] && bs[j] && boundImplies(*bs[j], *bs[i])) {
        implied = !boundImplies(*bs[i], *bs[j]) || j < i;
        by = j;
      }
    }
    if (!implied) {
      out.push_back(cs[i]);
      if (idx)
        outIdx.push_back((*idx)[i]);
    } else if (pairs && idx) {
      pairs->push_back({(*idx)[i], (*idx)[by]});
    }
  }
  cs = std::move(out);
  if (idx)
    *idx = std::move(outIdx);
}

// -loops-version-report: the loop's object up to "panics" (run adds the
// panic counts once the fast copy exists). SCEVs are listed once each as a
// DAG of ids, after the pass's own rewriting (frozen phis, pin).
std::string Versioner::buildReport(Loop *L, const std::vector<size_t> &runtimeIdx,
                                   const std::vector<size_t> &knownIdx,
                                   const std::vector<std::pair<size_t, size_t>> &pruned) {
  (void)runtimeIdx;
  auto str = [](StringRef s) {
    std::string o = "\"";
    for (char ch : s) {
      if (ch == '"' || ch == '\\')
        o += '\\';
      if (uint8_t(ch) < 0x20)
        continue;
      o += ch;
    }
    return o + "\"";
  };
  auto loc = [&](const Instruction *I) -> std::string {
    if (!I)
      return "\"\"";
    DebugLoc dl = I->getDebugLoc();
    if (!dl)
      return "\"\"";
    return str((dl->getFilename() + ":" + Twine(dl.getLine()) + ":" + Twine(dl.getCol())).str());
  };
  // Values by a name unique in F: named values keep theirs, others get one.
  DenseMap<const Value *, unsigned> anon;
  auto valueText = [&](const Value *v) -> std::string {
    if (v->hasName())
      return (isa<GlobalValue>(v) ? "@" : "%") + v->getName().str();
    auto [it, fresh] = anon.try_emplace(v, anon.size());
    (void)fresh;
    return "%u" + std::to_string(it->second);
  };
  std::vector<std::string> exprs;
  DenseMap<const SCEV *, int> ids;
  std::function<int(const SCEV *)> id = [&](const SCEV *s) -> int {
    if (!s)
      return -1;
    if (auto it = ids.find(s); it != ids.end())
      return it->second;
    std::string e;
    raw_string_ostream es(e);
    if (auto *c = dyn_cast<SCEVConstant>(s)) {
      int n = int(exprs.size());
      SmallString<32> v;
      c->getAPInt().toStringSigned(v);
      es << "{\"id\":" << n << ",\"op\":\"const\",\"v\":\"" << v << "\"}";
      exprs.push_back(e);
      ids[s] = n;
      return n;
    }
    if (auto *u = dyn_cast<SCEVUnknown>(s)) {
      int n = int(exprs.size());
      es << "{\"id\":" << n << ",\"op\":\"sym\",\"text\":" << str(valueText(u->getValue())) << "}";
      exprs.push_back(e);
      ids[s] = n;
      return n;
    }
    std::vector<int> args;
    for (const SCEV *op : s->operands())
      args.push_back(id(op));
    const char *op = nullptr;
    const char *kind = "";
    switch (s->getSCEVType()) {
    case scAddExpr: op = "add"; break;
    case scMulExpr: op = "mul"; break;
    case scZeroExtend: kind = "zext"; break;
    case scSignExtend: kind = "sext"; break;
    case scTruncate: kind = "trunc"; break;
    case scSMaxExpr: kind = "smax"; break;
    case scUMaxExpr: kind = "umax"; break;
    case scSMinExpr: kind = "smin"; break;
    case scUMinExpr: kind = "umin"; break;
    case scSequentialUMinExpr: kind = "umin_seq"; break;
    case scUDivExpr: kind = "udiv"; break;
    case scAddRecExpr: kind = "addrec"; break;
    case scPtrToInt: kind = "ptrtoint"; break;
    default: kind = "unknown"; break;
    }
    int n = int(exprs.size());
    es << "{\"id\":" << n << ",\"op\":";
    if (op) {
      es << "\"" << op << "\"";
    } else {
      std::string t;
      raw_string_ostream ts(t);
      s->print(ts);
      es << "\"other\",\"kind\":\"" << kind << "\",\"text\":" << str(t);
    }
    es << ",\"args\":[";
    for (size_t i = 0; i < args.size(); i++)
      es << (i ? "," : "") << args[i];
    es << "]}";
    exprs.push_back(e);
    ids[s] = n;
    return n;
  };
  auto sign = [](const Term &t) {
    return t.sign == Term::SignNonNeg ? "nonneg" : t.sign == Term::SignNonPos ? "nonpos" : "check";
  };
  auto termsJSON = [&](ArrayRef<Term> ts) {
    std::string o = "[";
    for (size_t i = 0; i < ts.size(); i++) {
      o += (i ? "," : "");
      o += "{\"step\":" + std::to_string(id(ts[i].step)) + ",\"count\":" + std::to_string(id(ts[i].count)) +
           ",\"sign\":\"" + sign(ts[i]) + "\"";
      if (ts[i].checked)
        o += ",\"checked\":" + std::to_string(id(ts[i].checked));
      o += "}";
    }
    return o + "]";
  };
  std::function<std::string(const SideRec &)> sideJSON = [&](const SideRec &r) -> std::string {
    switch (r.kind) {
    case SideRec::Inv:
      return "{\"inv\":" + std::to_string(id(r.mn)) + "}";
    case SideRec::Load:
      return "{\"load\":" + std::to_string(r.load) + "}";
    case SideRec::Aff:
      return "{\"aff\":{\"value\":" + std::to_string(id(r.value)) + ",\"lo\":" + std::to_string(id(r.lo)) +
             ",\"hi\":" + std::to_string(id(r.hi)) + ",\"coef\":" + std::to_string(id(r.coef)) +
             ",\"coefSign\":\"" + r.coefSign + "\",\"terms\":" + termsJSON(r.terms) +
             ",\"mn\":" + std::to_string(id(r.mn)) + ",\"mx\":" + std::to_string(id(r.mx)) + "}}";
    case SideRec::MinMax: {
      std::string o = "{\"mm\":{\"value\":" + std::to_string(id(r.value)) + ",\"mn\":" + std::to_string(id(r.mn)) +
                      ",\"mx\":" + std::to_string(id(r.mx)) + ",\"leaves\":[";
      for (size_t i = 0; i < r.mmLeaves.size(); i++)
        o += (i ? "," : "") + std::string("{\"value\":") + std::to_string(id(r.mmLeafVals[i])) +
             ",\"side\":" + sideJSON(r.mmLeaves[i]) + "}";
      o += "],\"inner\":[";
      for (size_t i = 0; i < r.mmInner.size(); i++)
        o += (i ? "," : "") + std::string("{\"rec\":") + std::to_string(id(r.mmInner[i].rec)) +
             ",\"count\":" + std::to_string(id(r.mmInner[i].count)) + ",\"end\":" +
             std::to_string(id(r.mmInner[i].end)) + "}";
      return o + "]}}";
    }
    case SideRec::None:
      break;
    }
    return "null";
  };
  // The panic an exit leads to, as leadsToPanic finds it: a noreturn
  // call, or the last call before an unreachable (a panic function not
  // marked noreturn at the call).
  auto panicCallee = [](BasicBlock *s) -> std::string {
    for (unsigned steps = 0; s && steps < 8; steps++) {
      std::string last;
      for (Instruction &I : *s)
        if (auto *cb = dyn_cast<CallBase>(&I)) {
          Function *f = cb->getCalledFunction();
          if (f && !f->isIntrinsic())
            last = f->getName().str();
          if (cb->doesNotReturn() && f)
            return f->getName().str();
        }
      if (isa<UnreachableInst>(s->getTerminator()))
        return last.empty() ? "unreachable" : last;
      s = s->getSingleSuccessor();
    }
    return "";
  };
  auto idxList = [](size_t from, size_t to) {
    std::string o = "[";
    for (size_t i = from; i < to; i++)
      o += (i > from ? "," : "") + std::to_string(i);
    return o + "]";
  };
  std::string body;
  raw_string_ostream os(body);
  // btc: the latch count as range() uses it.
  const SCEV *btc = latchCount(L);
  if (!isa<SCEVCouldNotCompute>(btc)) {
    if (ruleOn(Rule::BcvPin) && !derived(L))
      btc = pin(L, btc);
    btc = SE.getTruncateOrZeroExtend(btc, Type::getInt64Ty(F.getContext()));
  } else {
    btc = nullptr;
  }
  // The loop's location: the first instruction of its header with a
  // column (a statement), else the first with any location.
  const Instruction *headLoc = nullptr;
  for (const Instruction &I : *L->getHeader())
    if (DebugLoc dl = I.getDebugLoc()) {
      if (!headLoc)
        headLoc = &I;
      if (dl.getCol() > 1) {
        headLoc = &I;
        break;
      }
    }
  os << ",\"btc\":" << id(btc);
  if (derived(L))
    os << ",\"latch\":{\"start\":" << id(dStart) << ",\"n\":" << id(dN) << ",\"step\":" << dStep << "}";
  os << ",\"checks\":[";
  for (size_t i = 0; i < recs.size(); i++) {
    const CheckRec &r = recs[i];
    // The compare names the check's source line; the branch often has
    // only the enclosing scope (column 1).
    const Instruction *at = r.br;
    if (r.br)
      if (auto *ci = dyn_cast<Instruction>(r.br->getCondition()); ci && ci->getDebugLoc())
        at = ci;
    os << (i ? "," : "") << "{\"br\":" << loc(at) << ",\"panic\":" << str(r.growth ? "" : panicCallee(r.exit))
       << ",\"kind\":\"" << r.kind << "\",\"x\":" << sideJSON(r.x);
    if (r.hasY)
      os << ",\"y\":" << sideJSON(r.y);
    if (r.d)
      os << ",\"d\":" << id(r.d) << ",\"stay\":\"" << r.stay << "\"";
    if (r.growth)
      os << ",\"growth\":true";
    os << ",\"conds\":" << idxList(r.condsFrom, r.condsTo) << ",\"loadConds\":" << idxList(r.lcondsFrom, r.lcondsTo)
       << "}";
  }
  os << "],\"loads\":[";
  for (size_t i = 0; i < loads.size(); i++) {
    const LoadBound &lb = loads[i];
    os << (i ? "," : "") << "{\"base\":" << id(lb.base) << ",\"start\":" << id(lb.start)
       << ",\"step\":" << id(lb.step) << ",\"count\":" << id(lb.count) << ",\"rawCount\":" << id(lb.rawCount)
       << ",\"shape\":\"" << lb.shape << "\",\"terms\":" << termsJSON(lb.terms) << ",\"loc\":" << loc(lb.ld) << "}";
  }
  os << "],\"conds\":[";
  for (size_t i = 0; i < conds.size(); i++)
    os << (i ? "," : "") << "{\"pred\":\"" << ICmpInst::getPredicateName(conds[i].pred) << "\",\"lhs\":"
       << id(conds[i].lhs) << ",\"rhs\":" << id(conds[i].rhs) << "}";
  os << "],\"loadConds\":[";
  for (size_t i = 0; i < loadConds.size(); i++) {
    const LoadCond &c = loadConds[i];
    os << (i ? "," : "") << "{\"pred\":\"" << ICmpInst::getPredicateName(c.pred) << "\",\"other\":" << id(c.other)
       << ",\"load\":" << c.load << ",\"useMax\":" << (c.useMax ? "true" : "false")
       << ",\"loadLeft\":" << (c.loadLeft ? "true" : "false") << "}";
  }
  os << "],\"pruned\":[";
  for (size_t i = 0; i < pruned.size(); i++)
    os << (i ? "," : "") << "{\"cond\":" << pruned[i].first << ",\"by\":" << pruned[i].second << "}";
  // Conds ScalarEvolution proves (trusted, as isKnownPredicate).
  os << "],\"known\":" << "[";
  for (size_t i = 0; i < knownIdx.size(); i++)
    os << (i ? "," : "") << knownIdx[i];
  os << "],\"preds\":[";
  for (size_t i = 0; i < preds.size(); i++) {
    std::string t;
    raw_string_ostream ts(t);
    preds[i]->print(ts);
    os << (i ? "," : "") << str(StringRef(t).trim());
  }
  os << "]";
  std::string head = "{\"func\":" + str(F.getName()) + ",\"loop\":" + loc(headLoc) + ",\"exprs\":[";
  for (size_t i = 0; i < exprs.size(); i++)
    head += (i ? "," : "") + exprs[i];
  return head + "]" + body;
}

// Picks M for the cached check loops (see cache). Fails with a reason when
// L is the only candidate.
bool Versioner::findCacheLoop(Loop *L) {
  Loop *best = nullptr;
  for (Loop *P = L->getParentLoop(); P; P = P->getParentLoop()) {
    if (!P->getLoopPreheader())
      break;
    bool ok = true;
    for (LoadBound &lb : loads)
      for (const SCEV *x : {lb.base, lb.start, lb.step, lb.rawCount})
        ok &= SE.isLoopInvariant(x, P);
    for (BasicBlock *bb : P->blocks()) {
      if (!ok)
        break;
      for (Instruction &I : *bb) {
        if (!I.mayWriteToMemory())
          continue;
        if (isa<CallBase>(I) || !isa<StoreInst>(I)) {
          ok = false;
          break;
        }
        for (LoadBound &lb : loads) {
          MemoryLocation loc = MemoryLocation::getBeforeOrAfter(lb.ld->getPointerOperand(),
                                                                lb.ld->getAAMetadata());
          if (isModSet(AA.getModRefInfo(&I, loc)))
            ok = false;
        }
        if (!ok)
          break;
      }
    }
    if (!ok)
      break;
    best = P;
  }
  if (!best)
    return reject("loaded bound check loop cannot be cached outside the loop");
  M = best;
  return true;
}

// The conjunction of the load conditions, built with b at the end of at.
Value *Versioner::loadCondValue(IRBuilder<> &b, BasicBlock *at) {
  (void)at;
  Value *cond = b.getTrue();
  for (LoadCond &c : loadConds) {
    Value *other = c.vother;
    LoadBound &lb = loads[c.load];
    Value *bound = c.useMax ? lb.mx : lb.mn;
    Value *t = c.loadLeft ? b.CreateICmp(c.pred, bound, other) : b.CreateICmp(c.pred, other, bound);
    cond = b.CreateAnd(cond, t, "bcv.ok");
  }
  return cond;
}

// Emits one loop per loaded bound, starting in block `at` (which it leaves
// pointing at the block after the last loop, without a terminator). The
// loops' inputs were expanded before.
void Versioner::emitCheckLoops(BasicBlock *&at) {
  LLVMContext &C = F.getContext();
  Type *i64 = Type::getInt64Ty(C);
  Type *i8 = Type::getInt8Ty(C);
  for (LoadBound &lb : loads) {
    Value *base = lb.vbase, *start = lb.vstart, *step = lb.vstep, *count = lb.vcount;
    BasicBlock *body = BasicBlock::Create(C, "bcv.load", &F, at->getNextNode());
    BasicBlock *after = BasicBlock::Create(C, "bcv.load.done", &F, body->getNextNode());
    checkBodies.push_back(body);
    checkAfters.push_back(after);
    IRBuilder<> b(at);
    b.CreateBr(body);
    IRBuilder<> lb2(body);
    PHINode *j = lb2.CreatePHI(i64, 2, "j");
    PHINode *mn = lb2.CreatePHI(i64, 2, "mn");
    PHINode *mx = lb2.CreatePHI(i64, 2, "mx");
    j->addIncoming(ConstantInt::get(i64, 0), at);
    mn->addIncoming(ConstantInt::get(i64, INT64_MAX), at);
    mx->addIncoming(ConstantInt::get(i64, INT64_MIN), at);
    Value *off = lb2.CreateAdd(start, lb2.CreateMul(step, j));
    Value *addr = lb2.CreateGEP(i8, base, off);
    LoadInst *v = lb2.CreateLoad(i64, addr, "bound");
    v->setAAMetadata(lb.ld->getAAMetadata());
    Value *mn2 = lb2.CreateBinaryIntrinsic(Intrinsic::smin, mn, v);
    Value *mx2 = lb2.CreateBinaryIntrinsic(Intrinsic::smax, mx, v);
    Value *j2 = lb2.CreateAdd(j, ConstantInt::get(i64, 1));
    j->addIncoming(j2, body);
    mn->addIncoming(mn2, body);
    mx->addIncoming(mx2, body);
    // j runs over [0, count]; count < 2^62 is implied by the slice sizes the
    // loop itself indexes, and j2 <= count is an unsigned test.
    BranchInst *back = lb2.CreateCondBr(lb2.CreateICmpULE(j2, count), body, after);
    // Not a loop for loop-parallelize to look at.
    back->setMetadata("marmot.par", MDNode::get(C, {}));
    IRBuilder<> ab(after);
    lb.mn = ab.CreatePHI(i64, 1, "bound.min");
    cast<PHINode>(lb.mn)->addIncoming(mn2, body);
    lb.mx = ab.CreatePHI(i64, 1, "bound.max");
    cast<PHINode>(lb.mx)->addIncoming(mx2, body);
    at = after;
  }
}

} // namespace

bool versionBoundsChecks(Function &F, Loop *L, LoopInfo &LI, ScalarEvolution &SE,
                         DominatorTree &DT, AAResults &AA, std::string &why, bool cacheLoads,
                         int maxConds) {
  Versioner v(F, LI, SE, DT, AA, cacheLoads, maxConds);
  return v.run(L, why);
}

} // namespace loops
} // namespace marmot
