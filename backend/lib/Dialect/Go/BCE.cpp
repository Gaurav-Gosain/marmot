// BCE.cpp: bounds check and nil check elimination by the rules B1-B3 and
// N1-N2 below; nothing else is removed. N3 moves a nil check to the pointer
// a derived pointer comes from, so that N2 and LLVM see one check per base.
#include "marmot/Dialect/Go/Passes.h"

#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/Dominance.h"
#include "mlir/IR/Matchers.h"
#include "mlir/Interfaces/ControlFlowInterfaces.h"
#include "llvm/Support/FileSystem.h"
#include "llvm/Support/raw_ostream.h"

namespace marmot::go {
#define GEN_PASS_DEF_GOBCE
#include "marmot/Dialect/Go/Passes.h.inc"
} // namespace marmot::go

using namespace mlir;
using namespace marmot::go;

namespace {

std::optional<APInt> constInt(Value v) {
  APInt c;
  if (matchPattern(v, m_ConstantInt(&c)))
    return c;
  return std::nullopt;
}

// E1: two values are the same Go value when they are the same SSA value,
// equal integer constants of the same type, or llvm.extractvalue at the same
// position of the same SSA aggregate.
bool sameValue(Value a, Value b) {
  if (a == b)
    return true;
  if (a.getType() != b.getType())
    return false;
  auto ca = constInt(a), cb = constInt(b);
  if (ca && cb)
    return *ca == *cb;
  auto ea = a.getDefiningOp<LLVM::ExtractValueOp>();
  auto eb = b.getDefiningOp<LLVM::ExtractValueOp>();
  return ea && eb && ea.getContainer() == eb.getContainer() &&
         ea.getPosition() == eb.getPosition();
}

// B1: constants with 0 <= i < n (as signed values, so n is a valid length).
bool constantInRange(Value i, Value n) {
  auto ci = constInt(i), cn = constInt(n);
  return ci && cn && !ci->isNegative() && ci->slt(*cn);
}

// B3: i is a block argument of a header block H, and
//  (a) every edge into H passes for i either an integer constant >= 0 or
//      `llvm.add %i, 1` (either operand order) whose block is dominated by
//      the guard's true successor T;
//  (b) H ends in `llvm.cond_br %c, ^T, ^F` with %c = `llvm.icmp "slt"|"ult"
//      %i, %m` (i on the left);
//  (c) T has H as its only predecessor and T dominates the check (and T != F);
//  (d) %m is the same value as the check's length n (E1).
// Then at the check 0 <= i < m = n.
bool inductionInRange(Value i, Value n, Operation *check, DominanceInfo &dom) {
  auto arg = dyn_cast<BlockArgument>(i);
  if (!arg)
    return false;
  Block *h = arg.getOwner();
  if (h->isEntryBlock())
    return false;
  auto br = dyn_cast<LLVM::CondBrOp>(h->getTerminator());
  if (!br)
    return false;
  auto cmp = br.getCondition().getDefiningOp<LLVM::ICmpOp>();
  if (!cmp || cmp.getLhs() != i ||
      (cmp.getPredicate() != LLVM::ICmpPredicate::slt &&
       cmp.getPredicate() != LLVM::ICmpPredicate::ult))
    return false;
  if (!sameValue(cmp.getRhs(), n))
    return false;
  Block *t = br.getTrueDest();
  if (t == br.getFalseDest() || t->getSinglePredecessor() != h ||
      !dom.dominates(t, check->getBlock()))
    return false;
  unsigned idx = arg.getArgNumber();
  for (auto it = h->pred_begin(); it != h->pred_end(); ++it) {
    Block *pred = *it;
    auto bri = dyn_cast<BranchOpInterface>(pred->getTerminator());
    if (!bri)
      return false;
    for (unsigned s = 0; s < pred->getTerminator()->getNumSuccessors(); ++s) {
      if (pred->getTerminator()->getSuccessor(s) != h)
        continue;
      SuccessorOperands ops = bri.getSuccessorOperands(s);
      if (idx >= ops.size() || ops.isOperandProduced(idx))
        return false;
      Value in = ops[idx];
      if (auto c = constInt(in)) {
        if (c->isNegative())
          return false;
        continue;
      }
      auto add = in.getDefiningOp<LLVM::AddOp>();
      if (!add)
        return false;
      Value other = add.getLhs() == i ? add.getRhs() : add.getRhs() == i ? add.getLhs() : Value();
      auto step = other ? constInt(other) : std::nullopt;
      if (!step || !step->isOne() || !dom.dominates(t, add->getBlock()))
        return false;
    }
  }
  return true;
}

// N1: pointers that are never nil.
bool knownNonNil(Value p) {
  Operation *def = p.getDefiningOp();
  if (!def)
    return false;
  if (isa<NewOp, BoxOp, MakeClosureOp, LLVM::AllocaOp, LLVM::AddressOfOp>(def))
    return true;
  if (auto call = dyn_cast<LLVM::CallOp>(def))
    if (auto callee = call.getCallee())
      return *callee == "runtime.newobject" || *callee == "runtime.mallocgc";
  return false;
}

// N3: the pointer whose nil check stands for a check of p. p is followed
// through llvm.getelementptr to its base, and through a block argument whose
// incoming values all have one root other than the argument itself (a loop
// cursor: the entry value, and the argument advanced on the back edges). The
// rule assumes what gc's nilcheckelim assumes (go.dev/issue/27180): pointer
// arithmetic never turns a non-nil pointer into nil. A nil base with an offset
// then panics at the check, as the nil dereference does in gc. depth bounds the
// block arguments followed; verify/check (bce.go, n3Root) uses the same bound.
constexpr int kN3Depth = 4;

Value stripGEP(Value p) {
  while (auto g = p.getDefiningOp<LLVM::GEPOp>())
    p = g.getBase();
  return p;
}

Value n3Root(Value p, SmallVectorImpl<Value> &stack) {
  p = stripGEP(p);
  auto arg = dyn_cast<BlockArgument>(p);
  if (!arg || arg.getOwner()->isEntryBlock() || stack.size() >= kN3Depth ||
      llvm::is_contained(stack, p))
    return p;
  Block *h = arg.getOwner();
  stack.push_back(p);
  Value root;
  bool ok = true;
  for (auto it = h->pred_begin(), e = h->pred_end(); ok && it != e; ++it) {
    auto br = dyn_cast<BranchOpInterface>((*it)->getTerminator());
    Value in = br ? br.getSuccessorOperands(it.getSuccessorIndex())[arg.getArgNumber()] : Value();
    if (!in) {
      ok = false;
      break;
    }
    Value r = n3Root(in, stack);
    if (r == p)
      continue; // the cursor advanced on a back edge
    if (root && root != r)
      ok = false;
    root = r;
  }
  stack.pop_back();
  return ok && root ? root : p;
}

// The pointer the nil check of p at op tests under N3: the root when it is
// defined before op, else the GEP base.
Value n3Target(Value p, Operation *op, DominanceInfo &dom) {
  SmallVector<Value> stack;
  Value r = n3Root(p, stack);
  if (r != p && dom.properlyDominates(r, op))
    return r;
  return stripGEP(p);
}

struct GoBCEPass : marmot::go::impl::GoBCEBase<GoBCEPass> {
  using GoBCEBase::GoBCEBase;
  void runOnOperation() override {
    // -report: "<func>\t<walk index>\t<rule>[\t<walk index of the dominating check>]" per
    // removed check, and an N3 line (no dominating index) per nil check moved to its base;
    // a moved check can be removed after that by N1 or N2 of the base. The walk index counts go.bounds_check, go.index (also those already
    // nocheck) and go.nil_check ops in pre-order walk order within the function.
    std::string lines;
    llvm::raw_string_ostream rep(lines);
    getOperation().walk([&](LLVM::LLVMFuncOp fn) {
      if (fn.isExternal())
        return;
      DominanceInfo dom(fn);
      SmallVector<Operation *> kept;     // checks that stay, in walk order
      SmallVector<Operation *> toErase;
      DenseMap<Operation *, unsigned> index;
      unsigned next = 0;
      auto note = [&](Operation *op, StringRef rule, Operation *dominator) {
        if (report.empty())
          return;
        rep << fn.getName() << '\t' << index[op] << '\t' << rule;
        if (dominator)
          rep << '\t' << index[dominator];
        rep << '\n';
      };
      fn.walk([&](Operation *op) {
        if (isa<BoundsCheckOp, IndexOp, NilCheckOp>(op))
          index[op] = next++;
        Value i, n;
        if (auto bc = dyn_cast<BoundsCheckOp>(op)) {
          i = bc.getIndex();
          n = bc.getLen();
        } else if (auto ix = dyn_cast<IndexOp>(op)) {
          if (ix.getNocheck())
            return;
          i = ix.getIndex();
          n = ix.getLen();
        } else if (auto nc = dyn_cast<NilCheckOp>(op)) {
          Value p = nc.getPtr();
          if (Value r = n3Target(p, op, dom); r != p) {
            nc.getPtrMutable().assign(r);
            p = r;
            note(op, "N3", nullptr);
          }
          bool remove = knownNonNil(p);
          if (remove)
            note(op, "N1", nullptr);
          // N2: a nil check of the same pointer dominates this one.
          for (Operation *k : kept)
            if (!remove)
              if (auto knc = dyn_cast<NilCheckOp>(k))
                if ((remove = knc.getPtr() == p && dom.properlyDominates(k, op)))
                  note(op, "N2", k);
          if (remove)
            toErase.push_back(op);
          else
            kept.push_back(op);
          return;
        } else {
          return;
        }
        bool remove = false;
        if (constantInRange(i, n)) {
          remove = true;
          note(op, "B1", nullptr);
        } else if (inductionInRange(i, n, op, dom)) {
          remove = true;
          note(op, "B3", nullptr);
        }
        // B2: a bounds check of the same index and length dominates this one.
        for (Operation *k : kept) {
          if (remove)
            break;
          Value ki, kn;
          if (auto kb = dyn_cast<BoundsCheckOp>(k)) {
            ki = kb.getIndex();
            kn = kb.getLen();
          } else if (auto kx = dyn_cast<IndexOp>(k)) {
            ki = kx.getIndex();
            kn = kx.getLen();
          } else {
            continue;
          }
          remove = sameValue(ki, i) && sameValue(kn, n) && dom.properlyDominates(k, op);
          if (remove)
            note(op, "B2", k);
        }
        if (!remove) {
          kept.push_back(op);
          return;
        }
        if (auto ix = dyn_cast<IndexOp>(op)) {
          ix.setNocheck(true);
        } else {
          // Keep the proven fact for LLVM (see go.index nocheck lowering).
          OpBuilder b(op);
          Value inRange =
              LLVM::ICmpOp::create(b, op->getLoc(), LLVM::ICmpPredicate::ult, i, n);
          LLVM::AssumeOp::create(b, op->getLoc(), inRange);
          toErase.push_back(op);
        }
      });
      for (Operation *op : toErase)
        op->erase();
    });
    if (!report.empty() && !lines.empty()) {
      std::error_code ec;
      llvm::raw_fd_ostream os(report, ec, llvm::sys::fs::OF_Append);
      if (ec) {
        getOperation().emitError("go-bce: cannot write report ") << report << ": " << ec.message();
        return signalPassFailure();
      }
      // One write: modules compiled at once append to the same file.
      os.SetUnbuffered();
      os << lines;
    }
  }
};

} // namespace
