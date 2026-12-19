// CardStack.cpp: see CardStack.h.

#include "marmot/Driver/CardStack.h"

#include "llvm/ADT/SmallPtrSet.h"
#include "llvm/Analysis/ValueTracking.h"
#include "llvm/IR/Constants.h"
#include "llvm/IR/InstIterator.h"
#include "llvm/IR/Instructions.h"
#include "llvm/IR/Module.h"
#include "llvm/IR/PatternMatch.h"
#include "llvm/Transforms/Utils/Local.h"

using namespace llvm;
using namespace llvm::PatternMatch;

namespace {

// A load of the card table pointer, or a phi of such loads.
bool isTable(Value *v, GlobalVariable *tab, SmallPtrSetImpl<Value *> &seen) {
  if (!seen.insert(v).second)
    return true;  // a phi cycle: decided by its other inputs
  if (auto *ld = dyn_cast<LoadInst>(v))
    return ld->getPointerOperand() == tab;
  if (auto *phi = dyn_cast<PHINode>(v)) {
    for (Value *in : phi->incoming_values())
      if (!isTable(in, tab, seen))
        return false;
    return true;
  }
  return false;
}

// The slot of a card byte address: gep i8, table, ((ptrtoint slot) >> k) & m.
Value *cardSlot(Value *addr, GlobalVariable *tab) {
  auto *gep = dyn_cast<GetElementPtrInst>(addr);
  if (!tab || !gep || gep->getNumIndices() != 1 || !gep->getSourceElementType()->isIntegerTy(8))
    return nullptr;
  SmallPtrSet<Value *, 8> seen;
  if (!isTable(gep->getPointerOperand(), tab, seen))
    return nullptr;
  Value *slot;
  if (!match(gep->getOperand(1), m_And(m_LShr(m_PtrToInt(m_Value(slot)), m_ConstantInt()), m_ConstantInt())))
    return nullptr;
  return slot;
}

bool onStack(Value *slot) { return slot && isa<AllocaInst>(getUnderlyingObject(slot, 0)); }

} // namespace

PreservedAnalyses marmot::CardStackPass::run(Function &f, FunctionAnalysisManager &) {
  Module *m = f.getParent();
  GlobalVariable *tab = m->getNamedGlobal("rt_card_table");
  Function *range = m->getFunction("rt_card_range"), *stub = m->getFunction("marmot.card");
  if (f.isDeclaration() || (!tab && !range && !stub))
    return PreservedAnalyses::all();
  SmallVector<Instruction *, 8> marks;
  for (Instruction &i : instructions(f)) {
    if (auto *ld = dyn_cast<LoadInst>(&i)) {
      if (ld->getType()->isIntegerTy(8) && onStack(cardSlot(ld->getPointerOperand(), tab)))
        marks.push_back(ld);
    } else if (auto *st = dyn_cast<StoreInst>(&i)) {
      if (st->getValueOperand()->getType()->isIntegerTy(8) && onStack(cardSlot(st->getPointerOperand(), tab)))
        marks.push_back(st);
    } else if (auto *cb = dyn_cast<CallBase>(&i)) {
      Function *callee = cb->getCalledFunction();
      if (callee && (callee == range || callee == stub) && cb->arg_size() >= 1 && cb->use_empty() &&
          onStack(cb->getArgOperand(0)))
        marks.push_back(cb);
    }
  }
  if (marks.empty())
    return PreservedAnalyses::all();
  SmallVector<WeakTrackingVH, 8> addrs;
  for (Instruction *i : marks) {
    if (auto *ld = dyn_cast<LoadInst>(i)) {
      // A clean card (0) skips the store: the branch folds away.
      addrs.push_back(ld->getPointerOperand());
      ld->replaceAllUsesWith(ConstantInt::get(ld->getType(), 0));
    } else if (auto *st = dyn_cast<StoreInst>(i)) {
      addrs.push_back(st->getPointerOperand());
    } else {
      addrs.push_back(cast<CallBase>(i)->getArgOperand(0));
    }
    i->eraseFromParent();
  }
  // The address arithmetic (ptrtoint of the slot) goes with its last mark.
  RecursivelyDeleteTriviallyDeadInstructionsPermissive(addrs);
  PreservedAnalyses pa;
  pa.preserveSet<CFGAnalyses>();
  return pa;
}
