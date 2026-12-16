// WasmSret.cpp: big results through a caller slot on wasm32 (WasmSret.h).

#include "marmot/Driver/WasmSret.h"

#include "llvm/IR/Attributes.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/Instructions.h"
#include "llvm/IR/IntrinsicInst.h"
#include "llvm/IR/Module.h"
#include "llvm/Support/ErrorHandling.h"

#include <map>
#include <vector>

using namespace llvm;

namespace marmot {

// bigResultSize is codegen's bigValueSize (internal/codegen/types.go).
static constexpr uint64_t bigResultSize = 256;

static bool bigResult(Type *t, const DataLayout &dl) {
  return (t->isStructTy() || t->isArrayTy()) && dl.getTypeAllocSize(t).getFixedValue() > bigResultSize;
}

// sretType is ft with the slot first and no result.
static FunctionType *sretType(FunctionType *ft) {
  LLVMContext &ctx = ft->getContext();
  SmallVector<Type *, 8> ps{PointerType::get(ctx, 0)};
  ps.append(ft->param_begin(), ft->param_end());
  return FunctionType::get(Type::getVoidTy(ctx), ps, ft->isVarArg());
}

// sretAttrs moves the parameter attributes of al one place on, gives the
// slot sret, noalias and its alignment, and drops the result attributes and
// what no longer holds: the function writes memory through the slot, and no
// parameter is returned.
static AttributeList sretAttrs(LLVMContext &ctx, AttributeList al, Type *rt, Align a, unsigned nparams) {
  AttrBuilder slot(ctx);
  slot.addStructRetAttr(rt);
  slot.addAttribute(Attribute::NoAlias);
  slot.addAlignmentAttr(a);
  SmallVector<AttributeSet, 8> ps{AttributeSet::get(ctx, slot)};
  for (unsigned i = 0; i < nparams; i++)
    ps.push_back(al.getParamAttrs(i).removeAttribute(ctx, Attribute::Returned));
  AttributeSet fn = al.getFnAttrs();
  fn = fn.removeAttribute(ctx, Attribute::Memory);
  fn = fn.removeAttribute(ctx, Attribute::Speculatable);
  return AttributeList::get(ctx, fn, AttributeSet(), ps);
}

void sretBigResults(Module &m) {
  const DataLayout &dl = m.getDataLayout();
  LLVMContext &ctx = m.getContext();

  // Calls first, direct and indirect: each gets the function's slot for its
  // type, live from the call to the load after it.
  std::vector<CallBase *> calls;
  for (Function &f : m)
    for (BasicBlock &bb : f)
      for (Instruction &i : bb)
        if (auto *cb = dyn_cast<CallBase>(&i); cb && !cb->isInlineAsm() && bigResult(cb->getType(), dl))
          calls.push_back(cb);
  std::map<std::pair<Function *, Type *>, AllocaInst *> slots;
  for (CallBase *cb : calls) {
    auto *ci = dyn_cast<CallInst>(cb);
    if (!ci || ci->isMustTailCall())
      report_fatal_error("wasm32: a big result through an invoke or musttail call is not supported");
    Function *caller = cb->getFunction();
    Type *rt = cb->getType();
    Align a = dl.getPrefTypeAlign(rt);
    AllocaInst *&slot = slots[{caller, rt}];
    if (!slot) {
      IRBuilder<> eb(&*caller->getEntryBlock().getFirstInsertionPt());
      slot = eb.CreateAlloca(rt, nullptr, "result.slot");
      slot->setAlignment(a);
    }
    IRBuilder<> b(cb);
    SmallVector<Value *, 8> args{slot};
    args.append(cb->arg_begin(), cb->arg_end());
    SmallVector<OperandBundleDef, 1> bundles;
    cb->getOperandBundlesAsDefs(bundles);
    b.CreateLifetimeStart(slot);
    CallInst *nc = b.CreateCall(sretType(cb->getFunctionType()), cb->getCalledOperand(), args, bundles);
    nc->setCallingConv(cb->getCallingConv());
    nc->setAttributes(sretAttrs(ctx, cb->getAttributes(), rt, a, cb->arg_size()));
    nc->copyMetadata(*cb);
    nc->setDebugLoc(cb->getDebugLoc());
    // A tail call may not read the caller's frame, and the slot is there.
    nc->setTailCallKind(CallInst::TCK_None);
    LoadInst *v = b.CreateAlignedLoad(rt, slot, a);
    b.CreateLifetimeEnd(slot);
    v->takeName(cb);
    cb->replaceAllUsesWith(v);
    cb->eraseFromParent();
  }

  // Then the functions, definitions and declarations: a return stores its
  // value through the slot.
  std::vector<Function *> fns;
  for (Function &f : m)
    if (!f.isIntrinsic() && bigResult(f.getReturnType(), dl))
      fns.push_back(&f);
  for (Function *f : fns) {
    FunctionType *ft = f->getFunctionType();
    Type *rt = ft->getReturnType();
    Align a = dl.getPrefTypeAlign(rt);
    Function *nf = Function::Create(sretType(ft), f->getLinkage(), f->getAddressSpace(), "");
    m.getFunctionList().insert(f->getIterator(), nf);
    nf->copyAttributesFrom(f);
    nf->setAttributes(sretAttrs(ctx, f->getAttributes(), rt, a, ft->getNumParams()));
    nf->copyMetadata(f, 0);
    f->clearMetadata();
    nf->splice(nf->begin(), f);
    nf->takeName(f);
    for (unsigned i = 0; i < ft->getNumParams(); i++) {
      nf->getArg(i + 1)->takeName(f->getArg(i));
      f->getArg(i)->replaceAllUsesWith(nf->getArg(i + 1));
    }
    std::vector<ReturnInst *> rets;
    for (BasicBlock &bb : *nf)
      if (auto *r = dyn_cast<ReturnInst>(bb.getTerminator()))
        rets.push_back(r);
    for (ReturnInst *r : rets) {
      IRBuilder<> b(r);
      b.CreateAlignedStore(r->getReturnValue(), nf->getArg(0), a);
      b.CreateRetVoid()->setDebugLoc(r->getDebugLoc());
      r->eraseFromParent();
    }
    f->replaceAllUsesWith(nf);
    f->eraseFromParent();
  }
}

} // namespace marmot
