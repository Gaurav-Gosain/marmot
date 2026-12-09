// VecForm.cpp: small float arrays as vectors across direct calls (see
// VecForm.h).
#include "marmot/Driver/VecForm.h"

#include "llvm/ADT/SmallVector.h"
#include "llvm/Analysis/TargetTransformInfo.h"
#include "llvm/IR/AttributeMask.h"
#include "llvm/IR/Attributes.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/InstIterator.h"
#include "llvm/IR/Instructions.h"
#include "llvm/IR/Module.h"
#include "llvm/Support/MathExtras.h"

#include <cstdlib>
#include <string_view>

using namespace llvm;

namespace marmot {

bool vecFormEnabled() {
  const char *e = std::getenv("MARMOT_VECFORM");
  return e && std::string_view(e) == "1";
}

// vecType returns <N x T> for an [N x T] of float or double with N in 2..4
// when the target has vector registers of at least 128 bits and the vector,
// rounded up to a power of two elements, fits one of them; else nullptr.
static FixedVectorType *vecType(Type *t, const TargetTransformInfo &tti) {
  auto *at = dyn_cast<ArrayType>(t);
  if (!at)
    return nullptr;
  Type *et = at->getElementType();
  if (!et->isFloatTy() && !et->isDoubleTy())
    return nullptr;
  uint64_t n = at->getNumElements();
  if (n < 2 || n > 4)
    return nullptr;
  uint64_t reg = tti.getRegisterBitWidth(TargetTransformInfo::RGK_FixedWidthVector).getFixedValue();
  uint64_t bits = PowerOf2Ceil(n) * et->getPrimitiveSizeInBits().getFixedValue();
  if (reg < 128 || bits > reg)
    return nullptr;
  return FixedVectorType::get(et, n);
}

// candidate reports whether f may change its type: a definition with local
// linkage, not variadic, whose every use is a direct call that is not
// musttail, and which makes no musttail call itself (that call would need
// the old return type).
static bool candidate(Function &f) {
  if (f.isDeclaration() || !f.hasLocalLinkage() || f.isVarArg() || f.hasFnAttribute(Attribute::Naked))
    return false;
  if (f.use_empty())
    return false;
  for (Use &u : f.uses()) {
    auto *ci = dyn_cast<CallInst>(u.getUser());
    if (!ci || !ci->isCallee(&u) || ci->isMustTailCall() || ci->getFunctionType() != f.getFunctionType())
      return false;
  }
  for (Instruction &i : instructions(f)) {
    auto *ci = dyn_cast<CallInst>(&i);
    if (ci && ci->isMustTailCall())
      return false;
  }
  return true;
}

// toVector builds the vector vt from the array a, before the insert point.
static Value *toVector(IRBuilder<> &b, Value *a, FixedVectorType *vt) {
  Value *v = PoisonValue::get(vt);
  for (unsigned i = 0; i < vt->getNumElements(); i++) {
    Value *e = b.CreateExtractValue(a, i);
    v = b.CreateInsertElement(v, e, b.getInt64(i));
  }
  return v;
}

// toArray builds the array at from the vector v, before the insert point.
static Value *toArray(IRBuilder<> &b, Value *v, Type *at) {
  Value *a = PoisonValue::get(at);
  unsigned n = cast<ArrayType>(at)->getNumElements();
  for (unsigned i = 0; i < n; i++) {
    Value *e = b.CreateExtractElement(v, b.getInt64(i));
    a = b.CreateInsertValue(a, e, i);
  }
  return a;
}

// fitAttrs returns al with the parameter and return attributes that the
// new types cannot carry removed.
static AttributeList fitAttrs(LLVMContext &ctx, AttributeList al, ArrayRef<FixedVectorType *> pv,
                              FixedVectorType *rv, unsigned nargs) {
  SmallVector<AttributeSet, 8> params;
  for (unsigned i = 0; i < nargs; i++) {
    AttributeSet as = al.getParamAttrs(i);
    if (i < pv.size() && pv[i]) {
      AttributeMask drop = AttributeFuncs::typeIncompatible(pv[i], as);
      as = as.removeAttributes(ctx, drop);
    }
    params.push_back(as);
  }
  AttributeSet ret = al.getRetAttrs();
  if (rv) {
    AttributeMask drop = AttributeFuncs::typeIncompatible(rv, ret);
    ret = ret.removeAttributes(ctx, drop);
  }
  return AttributeList::get(ctx, al.getFnAttrs(), ret, params);
}

// convert gives f its vector form, when it has an array to convert.
static bool convert(Function &f, FunctionAnalysisManager &fam) {
  const TargetTransformInfo &tti = fam.getResult<TargetIRAnalysis>(f);
  FunctionType *ft = f.getFunctionType();
  SmallVector<FixedVectorType *, 8> pv;
  SmallVector<Type *, 8> params;
  bool any = false;
  for (Type *t : ft->params()) {
    FixedVectorType *v = vecType(t, tti);
    pv.push_back(v);
    params.push_back(v ? v : t);
    any |= v != nullptr;
  }
  FixedVectorType *rv = vecType(ft->getReturnType(), tti);
  any |= rv != nullptr;
  if (!any)
    return false;
  LLVMContext &ctx = f.getContext();
  Type *ret = rv ? rv : ft->getReturnType();
  FunctionType *nft = FunctionType::get(ret, params, false);
  Function *nf = Function::Create(nft, f.getLinkage(), f.getAddressSpace(), "");
  f.getParent()->getFunctionList().insert(f.getIterator(), nf);
  nf->copyAttributesFrom(&f);
  nf->setAttributes(fitAttrs(ctx, f.getAttributes(), pv, rv, ft->getNumParams()));
  nf->copyMetadata(&f, 0);
  f.clearMetadata();
  nf->splice(nf->begin(), &f);
  nf->takeName(&f);

  // Parameters: an element read becomes extractelement; any other use gets
  // the array, built once at the entry. Every array is built before any
  // extractvalue is erased: the entry's first instruction can be one of them.
  SmallVector<Value *, 8> arrs(ft->getNumParams(), nullptr);
  IRBuilder<> entry(&*nf->getEntryBlock().getFirstInsertionPt());
  for (unsigned i = 0; i < ft->getNumParams(); i++) {
    if (!pv[i])
      continue;
    Argument *oa = f.getArg(i);
    bool need = oa->isUsedByMetadata();
    for (User *u : oa->users()) {
      auto *ev = dyn_cast<ExtractValueInst>(u);
      need |= !ev || ev->getNumIndices() != 1;
    }
    if (need)
      arrs[i] = toArray(entry, nf->getArg(i), oa->getType());
  }
  for (unsigned i = 0; i < ft->getNumParams(); i++) {
    Argument *oa = f.getArg(i);
    Argument *na = nf->getArg(i);
    na->takeName(oa);
    if (!pv[i]) {
      oa->replaceAllUsesWith(na);
      continue;
    }
    SmallVector<User *, 8> users(oa->users());
    for (User *u : users) {
      auto *ev = dyn_cast<ExtractValueInst>(u);
      if (ev && ev->getNumIndices() == 1) {
        IRBuilder<> b(ev);
        Value *e = b.CreateExtractElement(na, b.getInt64(ev->getIndices()[0]));
        e->takeName(ev);
        ev->replaceAllUsesWith(e);
        ev->eraseFromParent();
        continue;
      }
      u->replaceUsesOfWith(oa, arrs[i]);
    }
    if (oa->isUsedByMetadata())
      oa->replaceAllUsesWith(arrs[i]);
  }

  // Result: each return builds the vector from the array it returned.
  if (rv) {
    SmallVector<ReturnInst *, 4> rets;
    for (BasicBlock &bb : *nf)
      if (auto *ri = dyn_cast<ReturnInst>(bb.getTerminator()))
        rets.push_back(ri);
    for (ReturnInst *ri : rets) {
      IRBuilder<> b(ri);
      Value *v = toVector(b, ri->getReturnValue(), rv);
      ri->setOperand(0, v);
    }
  }

  // Calls: vectors in, the array back out for the old uses.
  SmallVector<CallInst *, 8> calls;
  for (User *u : f.users())
    calls.push_back(cast<CallInst>(u));
  for (CallInst *ci : calls) {
    IRBuilder<> b(ci);
    SmallVector<Value *, 8> args;
    for (unsigned i = 0; i < ci->arg_size(); i++) {
      Value *a = ci->getArgOperand(i);
      if (pv[i])
        a = toVector(b, a, pv[i]);
      args.push_back(a);
    }
    SmallVector<OperandBundleDef, 1> bundles;
    ci->getOperandBundlesAsDefs(bundles);
    CallInst *nc = b.CreateCall(nft, nf, args, bundles);
    nc->setCallingConv(ci->getCallingConv());
    nc->setTailCallKind(ci->getTailCallKind());
    nc->setAttributes(fitAttrs(ctx, ci->getAttributes(), pv, rv, ci->arg_size()));
    nc->copyMetadata(*ci);
    Value *res = nc;
    if (rv && (!ci->use_empty() || ci->isUsedByMetadata())) {
      IRBuilder<> after(ci->getNextNode());
      res = toArray(after, nc, ft->getReturnType());
    }
    if (!rv)
      nc->takeName(ci);
    if (!ci->use_empty() || ci->isUsedByMetadata())
      ci->replaceAllUsesWith(res);
    ci->eraseFromParent();
  }
  fam.clear(f, f.getName());
  f.eraseFromParent();
  return true;
}

PreservedAnalyses VecFormPass::run(Module &m, ModuleAnalysisManager &mam) {
  FunctionAnalysisManager &fam = mam.getResult<FunctionAnalysisManagerModuleProxy>(m).getManager();
  SmallVector<Function *, 32> todo;
  for (Function &f : m)
    if (candidate(f))
      todo.push_back(&f);
  bool changed = false;
  for (Function *f : todo)
    changed |= convert(*f, fam);
  return changed ? PreservedAnalyses::none() : PreservedAnalyses::all();
}

} // namespace marmot
