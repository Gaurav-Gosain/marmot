// Gpu.cpp: GPU offload of parallel loop bodies. The PTX is produced in-process by LLVM's NVPTX
// target; no CUDA toolkit is needed at compile time.
#include "marmot/Driver/Gpu.h"
#include "marmot/Driver/Targets.h"
#include "marmot/Loops/RemarkLine.h"

#include "llvm/ADT/SetVector.h"
#include "llvm/Analysis/AssumptionCache.h"
#include "llvm/Analysis/LoopInfo.h"
#include "llvm/Analysis/ScalarEvolution.h"
#include "llvm/Analysis/TargetLibraryInfo.h"
#include "llvm/Analysis/ValueTracking.h"
#include "llvm/IR/Dominators.h"
#include "llvm/IR/InstIterator.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/IntrinsicInst.h"
#include "llvm/IR/IntrinsicsNVPTX.h"
#include "llvm/IR/LegacyPassManager.h"
#include "llvm/IR/Module.h"
#include "llvm/MC/TargetRegistry.h"
#include "llvm/Passes/PassBuilder.h"
#include "llvm/Support/raw_ostream.h"
#include "llvm/Target/TargetMachine.h"
#include "llvm/Target/TargetOptions.h"
#include "llvm/Transforms/InstCombine/InstCombine.h"
#include "llvm/Transforms/Scalar/EarlyCSE.h"
#include "llvm/Transforms/Scalar/SROA.h"
#include "llvm/Transforms/Utils/BasicBlockUtils.h"
#include "llvm/Transforms/Utils/Cloning.h"
#include "llvm/Transforms/Utils/LoopSimplify.h"
#include "llvm/Transforms/Utils/LoopUtils.h"
#include "llvm/Transforms/Utils/ModuleUtils.h"
#include "llvm/Transforms/Utils/ScalarEvolutionExpander.h"

#include "llvm/ADT/DenseSet.h"

#include <cstdlib>
#include <mutex>
#include <string_view>

#if MARMOT_HAVE_NVPTX
extern "C" {
void LLVMInitializeNVPTXTargetInfo();
void LLVMInitializeNVPTXTarget();
void LLVMInitializeNVPTXTargetMC();
void LLVMInitializeNVPTXAsmPrinter();
}
#endif

using namespace llvm;

namespace marmot {

namespace {

constexpr StringLiteral kGpuBody = "marmot-gpu-body";

std::unique_ptr<TargetMachine> nvptxMachine(const std::string &arch, std::string &err) {
#if !MARMOT_HAVE_NVPTX
  (void)arch;
  err = "this marmot-backend was built with an LLVM without the NVPTX target: -gpu needs one (LLVM_TARGETS_TO_BUILD with NVPTX)";
  return nullptr;
#else
  static std::once_flag once;
  std::call_once(once, [] {
    LLVMInitializeNVPTXTargetInfo();
    LLVMInitializeNVPTXTarget();
    LLVMInitializeNVPTXTargetMC();
    LLVMInitializeNVPTXAsmPrinter();
  });
  Triple triple("nvptx64-nvidia-cuda");
  const Target *t = TargetRegistry::lookupTarget(triple, err);
  if (!t)
    return nullptr;
  TargetOptions to;
  // Go: no contraction into fma by default, so a kernel gives the CPU loop's
  // bits. MARMOT_GPU_FMA=1 lets NVPTX fuse a*b+c into fma.rn in offloaded
  // bodies only (the Go spec permits fused operations; gc fuses on arm64):
  // results may then differ from the CPU in the last bits.
  const char *fma = std::getenv("MARMOT_GPU_FMA");
  to.AllowFPOpFusion = fma && std::string_view(fma) == "1" ? FPOpFusion::Fast : FPOpFusion::Strict;
  return std::unique_ptr<TargetMachine>(t->createTargetMachine(
      triple, arch, "", to, std::nullopt, std::nullopt, CodeGenOptLevel::Aggressive));
#endif
}

// Intrinsics a kernel may use: those the NVPTX backend lowers to PTX
// instructions. Others (llvm.sin, llvm.exp, llvm.pow, ...) become calls to
// library functions that a PTX module does not have. memcpy and memmove are
// left out: a copy can move pointer values, which the runtime's copy back must
// not store into the heap.
bool ptxIntrinsic(CallBase *cb) {
  switch (cb->getIntrinsicID()) {
  case Intrinsic::sqrt:
  case Intrinsic::fabs:
  case Intrinsic::fma:
  case Intrinsic::fmuladd:
  case Intrinsic::floor:
  case Intrinsic::ceil:
  case Intrinsic::trunc:
  case Intrinsic::rint:
  case Intrinsic::nearbyint:
  case Intrinsic::roundeven:
  case Intrinsic::copysign:
  case Intrinsic::minnum:
  case Intrinsic::maxnum:
  case Intrinsic::minimum:
  case Intrinsic::maximum:
  case Intrinsic::smin:
  case Intrinsic::smax:
  case Intrinsic::umin:
  case Intrinsic::umax:
  case Intrinsic::abs:
  case Intrinsic::ctpop:
  case Intrinsic::ctlz:
  case Intrinsic::cttz:
  case Intrinsic::bswap:
  case Intrinsic::bitreverse:
  case Intrinsic::fshl:
  case Intrinsic::fshr:
  case Intrinsic::sadd_with_overflow:
  case Intrinsic::uadd_with_overflow:
  case Intrinsic::ssub_with_overflow:
  case Intrinsic::usub_with_overflow:
  case Intrinsic::smul_with_overflow:
  case Intrinsic::umul_with_overflow:
  case Intrinsic::lifetime_start:
  case Intrinsic::lifetime_end:
  case Intrinsic::assume:
  case Intrinsic::expect:
  case Intrinsic::experimental_noalias_scope_decl:
  case Intrinsic::nvvm_read_ptx_sreg_ctaid_x:
  case Intrinsic::nvvm_read_ptx_sreg_ntid_x:
  case Intrinsic::nvvm_read_ptx_sreg_tid_x:
    return true;
  case Intrinsic::memset:
    return isa<ConstantInt>(cb->getArgOperand(2));
  default:
    return false;
  }
}

// Defined functions reachable by calls from root.
SetVector<Function *> callClosure(Function *root) {
  SetVector<Function *> out;
  SmallVector<Function *, 8> work{root};
  out.insert(root);
  while (!work.empty()) {
    Function *f = work.pop_back_val();
    for (BasicBlock &bb : *f)
      for (Instruction &inst : bb)
        if (auto *cb = dyn_cast<CallBase>(&inst))
          if (Function *c = cb->getCalledFunction())
            if (!c->isDeclaration() && out.insert(c))
              work.push_back(c);
  }
  return out;
}

// Returns the PTX for body, or an empty string with err set.
std::string compileKernel(Module &host, Function *body, const std::string &arch,
                          std::string &kname, std::string &err) {
  SetVector<Function *> need = callClosure(body);
  for (Function *f : need)
    for (BasicBlock &bb : *f)
      for (Instruction &inst : bb) {
        for (Value *op : inst.operands())
          if (isa<GlobalVariable>(op->stripPointerCasts())) {
            err = body->getName().str() + ": GPU body references a global variable";
            return "";
          }
        if (auto *cb = dyn_cast<CallBase>(&inst)) {
          Function *c = cb->getCalledFunction();
          if (!c || (c->isDeclaration() && !c->isIntrinsic())) {
            err = body->getName().str() + ": GPU body calls an external function";
            return "";
          }
          if (c->isIntrinsic() && !ptxIntrinsic(cb)) {
            err = body->getName().str() + ": GPU body uses " + c->getName().str() +
                  ", which has no PTX lowering here";
            return "";
          }
        }
      }
  ValueToValueMapTy vmap;
  std::unique_ptr<Module> dev = CloneModule(host, vmap, [&](const GlobalValue *gv) {
    auto *f = dyn_cast<Function>(gv);
    return f && need.count(const_cast<Function *>(f));
  });
  auto tm = nvptxMachine(arch, err);
  if (!tm)
    return "";
  dev->setTargetTriple(tm->getTargetTriple());
  dev->setDataLayout(tm->createDataLayout());
  // Keep only the kernel's functions; drop host globals and attributes.
  for (GlobalVariable &v : make_early_inc_range(dev->globals()))
    if (v.use_empty())
      v.eraseFromParent();
  for (Function &f : make_early_inc_range(*dev)) {
    if (f.isDeclaration() && !f.isIntrinsic() && f.use_empty()) {
      f.eraseFromParent();
      continue;
    }
    f.removeFnAttr("target-cpu");
    f.removeFnAttr("target-features");
    f.removeFnAttr("frame-pointer");
    if (!f.isDeclaration())
      f.setLinkage(GlobalValue::InternalLinkage);
  }
  Function *dbody = cast<Function>(vmap[body]);
  // kernel(ctx, base, n): one thread per iteration of [base, base+n). The
  // runtime launches a long loop in slices (display watchdog), each with its
  // own base.
  LLVMContext &ctx = dev->getContext();
  Type *i64 = Type::getInt64Ty(ctx);
  Type *ptr = PointerType::get(ctx, 0);
  kname = (body->getName() + ".kernel").str();
  for (char &c : kname)
    if (!isAlnum(c) && c != '_')
      c = '_';
  // kernel(ctx, base, count, inner). A 2-D body (ctx, lo, hi, jlo, jhi) runs
  // one (i, j) of a nest: the linear index k gives i = k / inner, j = k % inner.
  auto *kty = FunctionType::get(Type::getVoidTy(ctx), {ptr, i64, i64, i64}, false);
  bool twoD = dbody->arg_size() == 5;
  Function *k = Function::Create(kty, GlobalValue::ExternalLinkage, kname, *dev);
  k->setCallingConv(CallingConv::PTX_Kernel);
  BasicBlock *entry = BasicBlock::Create(ctx, "entry", k);
  BasicBlock *run = BasicBlock::Create(ctx, "run", k);
  BasicBlock *done = BasicBlock::Create(ctx, "done", k);
  IRBuilder<> b(entry);
  auto sreg = [&](Intrinsic::ID id) {
    return b.CreateZExt(b.CreateIntrinsic(id, ArrayRef<Type *>{}, ArrayRef<Value *>{}), i64);
  };
  Value *bid = sreg(Intrinsic::nvvm_read_ptx_sreg_ctaid_x);
  Value *bdim = sreg(Intrinsic::nvvm_read_ptx_sreg_ntid_x);
  Value *tid = sreg(Intrinsic::nvvm_read_ptx_sreg_tid_x);
  Value *idx = b.CreateAdd(b.CreateMul(bid, bdim), tid);
  b.CreateCondBr(b.CreateICmpULT(idx, k->getArg(2)), run, done);
  b.SetInsertPoint(run);
  Value *i = b.CreateAdd(k->getArg(1), idx);
  Value *one = ConstantInt::get(i64, 1);
  if (twoD) {
    Value *row = b.CreateUDiv(i, k->getArg(3)), *col = b.CreateURem(i, k->getArg(3));
    b.CreateCall(dbody, {k->getArg(0), row, b.CreateAdd(row, one), col, b.CreateAdd(col, one)});
  } else {
    b.CreateCall(dbody, {k->getArg(0), i, b.CreateAdd(i, one)});
  }
  b.CreateBr(done);
  b.SetInsertPoint(done);
  b.CreateRetVoid();
  dbody->removeFnAttr(kGpuBody);

  // Optimize and emit PTX.
  {
    LoopAnalysisManager lam;
    FunctionAnalysisManager fam;
    CGSCCAnalysisManager cgam;
    ModuleAnalysisManager mam;
    PassBuilder pb(tm.get());
    pb.registerModuleAnalyses(mam);
    pb.registerCGSCCAnalyses(cgam);
    pb.registerFunctionAnalyses(fam);
    pb.registerLoopAnalyses(lam);
    pb.crossRegisterProxies(lam, fam, cgam, mam);
    pb.buildPerModuleDefaultPipeline(OptimizationLevel::O3).run(*dev, mam);
  }
  SmallString<0> ptx;
  {
    raw_svector_ostream os(ptx);
    legacy::PassManager cg;
    if (tm->addPassesToEmitFile(cg, os, nullptr, CodeGenFileType::AssemblyFile)) {
      err = "NVPTX cannot emit PTX";
      return "";
    }
    cg.run(*dev);
  }
  return std::string(ptx);
}

// ---- residency regions (MARMOT_GPU_RESIDENT=1) ----
//
// Without regions every rt_gpu_for copies its ranges in and the written bytes
// out, so a loop that runs offloaded loops pass after pass moves all its data
// over PCIe on every pass. A region is a loop around offloaded loops; inside
// it the runtime keeps ranges on the device between calls and copies written
// bytes back only at a flush or at the end (runtime/core/gpu/gpu.c). The
// compiler makes that sound with no run time write tracking: it calls
// rt_gpu_region_flush before every instruction in the region that may touch
// memory other than the offload calls' own tables (any call, load, store or
// atomic), so the host never sees a stale range, and the device never reads a
// range the host changed after the copy in. Another goroutine that touches a
// range without synchronizing with this one is a data race under the Go memory
// model; synchronizing takes a call, which is flushed before.
//
// The region is the outermost loop around an offload call whose flushes all
// stay off the path every pass takes (a flush in a block that dominates the
// latch would copy everything back each pass); else the next inner loop. A
// flush for an access inside a nested loop without offload calls goes to
// that loop's preheader, once per entry.

// sizeof(rt_gpu_region) in runtime/core/include/rt.h. rt_gpu_region_begin
// checks it: on a mismatch the region keeps every loop on the CPU.
constexpr uint64_t kRegionBytes = 824;

bool residentEnabled() {
  const char *e = std::getenv("MARMOT_GPU_RESIDENT");
  return e && std::string_view(e) == "1";
}

bool isGpuFor(const Instruction &inst, const Function *marker) {
  auto *cb = dyn_cast<CallBase>(&inst);
  return cb && cb->getCalledFunction() == marker;
}

// needsFlush: inst may touch memory a range can live in. The context, range
// and pointer tables of the offload calls (allocas in tables) cannot hold a
// range.
bool needsFlush(Instruction &inst, const Function *marker, const SmallPtrSetImpl<const Value *> &tables) {
  if (isGpuFor(inst, marker))
    return false;
  if (auto *ii = dyn_cast<IntrinsicInst>(&inst))
    if (ii->isAssumeLikeIntrinsic() || ii->isLifetimeStartOrEnd() || isa<DbgInfoIntrinsic>(ii))
      return false;
  if (isa<CallBase>(inst))
    return !isa<IntrinsicInst>(inst) || inst.mayReadOrWriteMemory();
  if (!inst.mayReadOrWriteMemory())
    return false;
  if (Value *p = getLoadStorePointerOperand(&inst))
    return !tables.count(getUnderlyingObject(p));
  return true;
}

struct RegionPlan {
  BasicBlock *header;                       // of the region loop
  SmallVector<CallBase *, 4> calls;         // offload calls inside it
  SmallVector<Instruction *, 8> flushAt;    // flush right before these
  SmallVector<BasicBlock *, 4> flushLoops;  // flush in the preheaders of these loops (headers)
};

// planRegion fills p for loop r, or returns false with why set.
bool planRegion(Loop *r, const SmallVectorImpl<CallBase *> &gpuCalls, const Function *marker,
                const SmallPtrSetImpl<const Value *> &tables, LoopInfo &li, DominatorTree &dt,
                RegionPlan &p, std::string &why) {
  p = RegionPlan{r->getHeader(), {}, {}, {}};
  BasicBlock *latch = r->getLoopLatch();
  if (!latch) {
    why = "the loop has more than one latch";
    return false;
  }
  SmallVector<BasicBlock *, 4> exits;
  r->getExitBlocks(exits);
  for (BasicBlock *e : exits)
    if (e->isEHPad()) {
      why = "the loop exits to an exception handler";
      return false;
    }
  SmallPtrSet<Loop *, 8> withCall;
  for (CallBase *c : gpuCalls)
    if (r->contains(c->getParent())) {
      p.calls.push_back(c);
      for (Loop *l = li.getLoopFor(c->getParent()); l && l != r; l = l->getParentLoop())
        withCall.insert(l);
    }
  SmallPtrSet<Loop *, 4> subs;
  for (BasicBlock *bb : r->blocks()) {
    // The outermost loop inside r that holds bb and no offload call.
    Loop *sub = nullptr;
    for (Loop *l = li.getLoopFor(bb); l && l != r; l = l->getParentLoop())
      if (!withCall.count(l))
        sub = l;
    bool need = true;
    for (Instruction &inst : *bb) {
      if (isGpuFor(inst, marker)) {
        need = true;
        continue;
      }
      if (!needsFlush(inst, marker, tables))
        continue;
      if (sub) {
        if (subs.insert(sub).second)
          p.flushLoops.push_back(sub->getHeader());
        break;
      }
      if (need) {
        p.flushAt.push_back(&inst);
        need = false;
      }
    }
  }
  auto hot = [&](BasicBlock *bb) { return dt.dominates(bb, latch); };
  for (Instruction *inst : p.flushAt)
    if (hot(inst->getParent())) {
      std::string s;
      raw_string_ostream os(s);
      if (auto *cb = dyn_cast<CallBase>(inst); cb && cb->getCalledFunction()) {
        os << "a call to " << cb->getCalledFunction()->getName();
      } else {
        os << "a memory access (" << inst->getOpcodeName();
        if (Value *ptr = getLoadStorePointerOperand(inst)) {
          os << " of ";
          getUnderlyingObject(ptr)->printAsOperand(os, false);
        }
        os << ")";
      }
      why = "every pass would flush before " + s;
      return false;
    }
  for (Loop *s : subs)
    if (hot(s->getHeader())) {
      why = "every pass runs a loop that touches memory on the host";
      return false;
    }
  return true;
}

// inlineGoForBodies: a go for body is a function of its own that is not
// inlined (internal/codegen/gofor.go), so a loop that runs a go for
// statement pass after pass calls it, and the offload call is in no loop of
// the caller. With regions on, each go for body that holds an offload call
// is inlined into the callers that call it from inside a loop; the body
// stays for its other callers. SROA, EarlyCSE and InstCombine then turn the
// closure context copies (stores before the call, loads in the body) back
// into values, so they are not host memory accesses in the pass loop.
void inlineGoForBodies(Module &m, const Function *marker) {
  SmallVector<CallBase *, 8> sites;
  for (Function &g : m) {
    if (g.isDeclaration() || !g.hasFnAttribute("marmot-go-for") ||
        llvm::none_of(instructions(g), [&](Instruction &i) { return isGpuFor(i, marker); }))
      continue;
    for (User *u : g.users())
      if (auto *cb = dyn_cast<CallBase>(u); cb && cb->getCalledFunction() == &g && cb->getFunction() != &g)
        sites.push_back(cb);
  }
  SetVector<Function *> changed;
  DenseMap<Function *, std::unique_ptr<LoopInfo>> loops;
  DenseMap<Function *, std::unique_ptr<DominatorTree>> doms;
  SmallVector<CallBase *, 8> inLoop;
  for (CallBase *cb : sites) {
    Function *f = cb->getFunction();
    if (!loops.count(f)) {
      doms[f] = std::make_unique<DominatorTree>(*f);
      loops[f] = std::make_unique<LoopInfo>(*doms[f]);
    }
    if (loops[f]->getLoopFor(cb->getParent()))
      inLoop.push_back(cb);
  }
  loops.clear();
  doms.clear();
  for (CallBase *cb : inLoop) {
    Function *f = cb->getFunction();
    InlineFunctionInfo ifi;
    if (InlineFunction(*cb, ifi).isSuccess())
      changed.insert(f);
  }
  if (changed.empty())
    return;
  PassBuilder pb;
  LoopAnalysisManager lam;
  FunctionAnalysisManager fam;
  CGSCCAnalysisManager cam;
  ModuleAnalysisManager mam;
  pb.registerModuleAnalyses(mam);
  pb.registerCGSCCAnalyses(cam);
  pb.registerFunctionAnalyses(fam);
  pb.registerLoopAnalyses(lam);
  pb.crossRegisterProxies(lam, fam, cam, mam);
  FunctionPassManager fpm;
  fpm.addPass(SROAPass(SROAOptions::ModifyCFG));
  fpm.addPass(EarlyCSEPass(true));
  fpm.addPass(InstCombinePass());
  for (Function *f : changed)
    fpm.run(*f, fam);
}

// formRegions picks the regions of f for its offload calls gpuCalls and
// rewrites f: an rt_gpu_region in the frame, begin in the preheader, flushes,
// end in every exit. regionOf maps each call in a region to its region
// pointer.
void formRegions(Function &f, const SmallVectorImpl<CallBase *> &gpuCalls, const Function *marker,
                 DenseMap<CallBase *, Value *> &regionOf) {
  bool remarks = getenv("MARMOT_GPU_REMARKS");
  SmallPtrSet<const Value *, 16> tables;
  for (BasicBlock &bb : f)
    for (Instruction &inst : bb)
      if (isGpuFor(inst, marker))
        for (unsigned a : {2u, 4u, 7u})
          if (auto *al = dyn_cast<AllocaInst>(cast<CallBase>(inst).getArgOperand(a)->stripPointerCasts()))
            tables.insert(al);
  SmallVector<RegionPlan, 2> plans;
  {
    DominatorTree dt(f);
    LoopInfo li(dt);
    SmallPtrSet<Loop *, 4> taken;
    for (CallBase *c : gpuCalls) {
      if (llvm::any_of(plans, [&](RegionPlan &p) { return llvm::is_contained(p.calls, c); }))
        continue;
      SmallVector<Loop *, 4> chain;
      for (Loop *l = li.getLoopFor(c->getParent()); l; l = l->getParentLoop())
        chain.push_back(l);
      std::string why = "the offloaded loop is in no other loop";
      bool found = false;
      for (Loop *r : llvm::reverse(chain)) {
        if (llvm::any_of(taken, [&](Loop *t) { return t->contains(r) || r->contains(t); }))
          continue;
        RegionPlan p;
        if (planRegion(r, gpuCalls, marker, tables, li, dt, p, why)) {
          taken.insert(r);
          if (remarks)
            RemarkLine() << "gpu: " << f.getName() << ": residency region at loop depth " << r->getLoopDepth()
                         << ", " << p.calls.size() << " offloaded loops, "
                         << p.flushAt.size() + p.flushLoops.size() << " flush points\n";
          plans.push_back(std::move(p));
          found = true;
          break;
        }
      }
      if (!found && remarks)
        RemarkLine() << "gpu: " << f.getName() << ": no residency region: " << why << "\n";
    }
  }
  if (plans.empty())
    return;

  // CFG changes first: preheaders and dedicated exits.
  {
    DominatorTree dt(f);
    LoopInfo li(dt);
    auto preheader = [&](BasicBlock *h) {
      Loop *l = li.getLoopFor(h);
      if (!l->getLoopPreheader())
        InsertPreheaderForLoop(l, &dt, &li, nullptr, false);
    };
    for (RegionPlan &p : plans) {
      preheader(p.header);
      for (BasicBlock *h : p.flushLoops)
        preheader(h);
      Loop *r = li.getLoopFor(p.header);
      if (!r->hasDedicatedExits())
        formDedicatedExitBlocks(r, &dt, &li, nullptr, false);
    }
  }

  LLVMContext &ctx = f.getContext();
  Module &m = *f.getParent();
  Type *i64 = Type::getInt64Ty(ctx);
  Type *ptr = PointerType::get(ctx, 0);
  Type *voidTy = Type::getVoidTy(ctx);
  FunctionCallee begin = m.getOrInsertFunction("rt_gpu_region_begin", FunctionType::get(voidTy, {ptr, i64, i64}, false));
  FunctionCallee flush = m.getOrInsertFunction("rt_gpu_region_flush", FunctionType::get(voidTy, {ptr}, false));
  FunctionCallee end = m.getOrInsertFunction("rt_gpu_region_end", FunctionType::get(voidTy, {ptr}, false));
  DominatorTree dt(f);
  LoopInfo li(dt);
  TargetLibraryInfoImpl tlii(f.getParent()->getTargetTriple());
  TargetLibraryInfo tli(tlii);
  AssumptionCache ac(f);
  ScalarEvolution se(f, tli, ac, dt, li);
  IRBuilder<> eb(&*f.getEntryBlock().getFirstInsertionPt());
  for (RegionPlan &p : plans) {
    Loop *r = li.getLoopFor(p.header);
    AllocaInst *rg = eb.CreateAlloca(ArrayType::get(Type::getInt8Ty(ctx), kRegionBytes), nullptr, "gpu.region");
    rg->setAlignment(Align(8));
    BasicBlock *pre = r->getLoopPreheader();
    // trips: the expected number of passes, so the cost model counts the
    // copies once for all of them (1 when unknown).
    Value *trips = ConstantInt::get(i64, 1);
    if (unsigned tc = se.getSmallConstantTripCount(r)) {
      trips = ConstantInt::get(i64, tc);
    } else {
      const SCEV *btc = se.getBackedgeTakenCount(r);
      if (!isa<SCEVCouldNotCompute>(btc) && btc->getType()->isIntegerTy()) {
        const SCEV *t = se.getAddExpr(se.getTruncateOrZeroExtend(btc, i64), se.getOne(i64));
        SCEVExpander exp(se, "gpu.region");
        if (exp.isSafeToExpand(t))
          trips = exp.expandCodeFor(t, i64, pre->getTerminator());
      }
    }
    IRBuilder<> b(pre->getTerminator());
    b.CreateCall(begin, {rg, ConstantInt::get(i64, kRegionBytes), trips});
    for (Instruction *inst : p.flushAt)
      IRBuilder<>(inst).CreateCall(flush, {rg});
    for (BasicBlock *h : p.flushLoops)
      IRBuilder<>(li.getLoopFor(h)->getLoopPreheader()->getTerminator()).CreateCall(flush, {rg});
    SmallVector<BasicBlock *, 4> exits;
    r->getUniqueExitBlocks(exits);
    for (BasicBlock *e : exits)
      IRBuilder<>(&*e->getFirstInsertionPt()).CreateCall(end, {rg});
    for (CallBase *c : p.calls)
      regionOf[c] = rg;
  }
}

Constant *cstring(Module &m, StringRef data, const Twine &name) {
  Constant *init = ConstantDataArray::getString(m.getContext(), data, /*AddNull=*/true);
  auto *g = new GlobalVariable(m, init->getType(), true, GlobalValue::PrivateLinkage, init,
                               name);
  g->setUnnamedAddr(GlobalValue::UnnamedAddr::Global);
  g->setAlignment(Align(8));
  return g;
}

} // namespace

bool lowerGpuLoops(Module &m, const std::string &gpuArch, std::string &err) {
  Function *marker = m.getFunction("marmot_gpu_for");
  if (!marker)
    return true;
  LLVMContext &ctx = m.getContext();
  Type *i64 = Type::getInt64Ty(ctx);
  Type *ptr = PointerType::get(ctx, 0);
  // rt_gpu_for(ptx, ptxlen, kname, n, ctx, ctxsize, ranges, nranges, costPerIter, ptrs,
  //            nptrs, inner) -> i1
  FunctionCallee gpuFor = m.getOrInsertFunction(
      "rt_gpu_for", FunctionType::get(Type::getInt1Ty(ctx),
                                      {ptr, i64, ptr, i64, ptr, i64, ptr, i64, i64, ptr, i64, i64},
                                      false));
  DenseMap<Function *, std::pair<Constant *, std::pair<Constant *, uint64_t>>> compiled;
  DenseSet<Function *> failed;

  if (!gpuArch.empty() && residentEnabled())
    inlineGoForBodies(m, marker);
  SmallVector<CallBase *, 8> calls;
  for (Use &u : marker->uses())
    if (auto *cb = dyn_cast<CallBase>(u.getUser()); cb && cb->isCallee(&u))
      calls.push_back(cb);
  // First compile every body, so regions know which calls go to the GPU.
  DenseMap<CallBase *, bool> onGpu;
  for (CallBase *cb : calls) {
    if (cb->arg_size() != 10 || !cb->getType()->isIntegerTy(1)) {
      err = "marmot_gpu_for is i1 (body, n, ctx, ctxsize, ranges, nranges, costPerIter, ptrs, "
            "nptrs, inner)";
      return false;
    }
    auto *body = dyn_cast<Function>(cb->getArgOperand(0)->stripPointerCasts());
    bool gpu = !gpuArch.empty() && body && body->hasFnAttribute(kGpuBody) &&
               !failed.count(body);
    if (gpu && !compiled.count(body)) {
      std::string kname, kerr;
      std::string ptx = compileKernel(m, body, gpuArch, kname, kerr);
      if (ptx.empty()) {
        failed.insert(body); // stays on the CPU path
        gpu = false;
        if (getenv("MARMOT_GPU_REMARKS"))
          RemarkLine() << "gpu: " << kerr << "\n";
      } else {
        compiled[body] = {cstring(m, ptx, body->getName() + ".ptx"),
                          {cstring(m, kname, body->getName() + ".kname"), ptx.size() + 1}};
      }
    }
    onGpu[cb] = gpu;
  }
  DenseMap<CallBase *, Value *> regionOf;
  if (!gpuArch.empty() && residentEnabled())
    for (Function &f : m) {
      SmallVector<CallBase *, 4> gpuCalls;
      for (CallBase *cb : calls)
        if (cb->getFunction() == &f && onGpu[cb])
          gpuCalls.push_back(cb);
      if (!gpuCalls.empty())
        formRegions(f, gpuCalls, marker, regionOf);
    }
  // rt_gpu_for_region(region, then rt_gpu_for's arguments) -> i1
  FunctionCallee gpuForRegion;
  if (!regionOf.empty())
    gpuForRegion = m.getOrInsertFunction(
        "rt_gpu_for_region",
        FunctionType::get(Type::getInt1Ty(ctx),
                          {ptr, ptr, i64, ptr, i64, ptr, i64, ptr, i64, i64, ptr, i64, i64}, false));
  for (CallBase *cb : calls) {
    Value *repl;
    if (onGpu[cb]) {
      auto *body = cast<Function>(cb->getArgOperand(0)->stripPointerCasts());
      IRBuilder<> b(cb);
      auto &[ptxG, kn] = compiled[body];
      if (Value *rg = regionOf.lookup(cb))
        repl = b.CreateCall(gpuForRegion, {rg, ptxG, ConstantInt::get(i64, kn.second), kn.first,
                                           cb->getArgOperand(1), cb->getArgOperand(2),
                                           cb->getArgOperand(3), cb->getArgOperand(4),
                                           cb->getArgOperand(5), cb->getArgOperand(6),
                                           cb->getArgOperand(7), cb->getArgOperand(8),
                                           cb->getArgOperand(9)});
      else
        repl = b.CreateCall(gpuFor, {ptxG, ConstantInt::get(i64, kn.second), kn.first,
                                   cb->getArgOperand(1), cb->getArgOperand(2),
                                   cb->getArgOperand(3), cb->getArgOperand(4),
                                   cb->getArgOperand(5), cb->getArgOperand(6),
                                   cb->getArgOperand(7), cb->getArgOperand(8),
                                   cb->getArgOperand(9)});
    } else {
      repl = ConstantInt::getFalse(ctx); // the caller's CPU path runs
    }
    cb->replaceAllUsesWith(repl);
    cb->eraseFromParent();
  }
  // rtcore loads registered modules on its startup thread, so the first rt_gpu_for finds the
  // kernel compiled: one constructor per module calls rt_gpu_register(ptx, ptxlen) for each
  // embedded image, with the same pointer the calls pass.
  if (!compiled.empty()) {
    FunctionCallee reg = m.getOrInsertFunction(
        "rt_gpu_register", FunctionType::get(Type::getVoidTy(ctx), {ptr, i64}, false));
    auto *ctor = Function::Create(FunctionType::get(Type::getVoidTy(ctx), false),
                                  GlobalValue::InternalLinkage, "marmot.gpu.register", m);
    IRBuilder<> b(BasicBlock::Create(ctx, "entry", ctor));
    SmallVector<std::pair<Constant *, uint64_t>, 4> images;
    for (auto &[body, c] : compiled)
      images.push_back({c.first, c.second.second});
    llvm::sort(images, [](auto &x, auto &y) {
      return x.first->getName() < y.first->getName(); // deterministic order
    });
    for (auto &[img, len] : images)
      b.CreateCall(reg, {img, ConstantInt::get(i64, len)});
    b.CreateRetVoid();
    appendToGlobalCtors(m, ctor, 65535);
  }
  for (Function &f : m)
    f.removeFnAttr(kGpuBody);
  if (marker->use_empty())
    marker->eraseFromParent();
  return true;
}

} // namespace marmot
