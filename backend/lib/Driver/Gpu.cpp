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
#include "llvm/IRReader/IRReader.h"
#include "llvm/Linker/Linker.h"
#include "llvm/MC/TargetRegistry.h"
#include "llvm/Support/SourceMgr.h"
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
#include "llvm/Transforms/Utils/Local.h"
#include "llvm/Transforms/Utils/ScalarEvolutionExpander.h"
#include "llvm/IR/InlineAsm.h"
#include "llvm/Support/Path.h"
#include "llvm/ADT/StringExtras.h"

#include "llvm/ADT/DenseSet.h"

#include <array>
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
  case Intrinsic::fptosi_sat: // Go's float to int conversion; LLVM expands it for NVPTX
  case Intrinsic::fptoui_sat:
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

std::string optimizeAndEmit(Module &dev, TargetMachine &tm, std::string &err);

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
  return optimizeAndEmit(*dev, *tm, err);
}

// Optimizes dev at O3 and returns its PTX, or "" with err set.
std::string optimizeAndEmit(Module &dev, TargetMachine &tm, std::string &err) {
  {
    LoopAnalysisManager lam;
    FunctionAnalysisManager fam;
    CGSCCAnalysisManager cgam;
    ModuleAnalysisManager mam;
    PassBuilder pb(&tm);
    pb.registerModuleAnalyses(mam);
    pb.registerCGSCCAnalyses(cgam);
    pb.registerFunctionAnalyses(fam);
    pb.registerLoopAnalyses(lam);
    pb.crossRegisterProxies(lam, fam, cgam, mam);
    pb.buildPerModuleDefaultPipeline(OptimizationLevel::O3).run(dev, mam);
  }
  SmallString<0> ptx;
  {
    raw_svector_ostream os(ptx);
    legacy::PassManager cg;
    if (tm.addPassesToEmitFile(cg, os, nullptr, CodeGenFileType::AssemblyFile)) {
      err = "NVPTX cannot emit PTX";
      return "";
    }
    cg.run(dev);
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

// ---- kernel funcs ----
//
// A kernel func of a -gpu build (internal/codegen/gpukernel.go) carries the
// attribute "marmot-gpu-kernel" = "NAME;POS;POS;...": its Go name and its
// check table. lowerGpuKernels compiles each one to a PTX module of its own
// before the host optimizer runs, then removes the markers from the host
// version, so that the host function is the one of a build without -gpu.
//
// The PTX module has one entry, NAME.kernel(u64 slots...): the Thread is
// built from the special registers, and the parameters after it come as
// 64-bit slots (a slice as data, len, cap; a value in the low bits). A
// failed check stores max(fault, id) in the module's global
// marmot_gpu_fault and ends the thread (PTX exit).

constexpr StringLiteral kGpuKernel = "marmot-gpu-kernel";
constexpr StringLiteral kFault = "marmot_gpu_fault";

bool callsNamed(const CallBase *cb, StringRef name) {
  const Function *c = cb ? cb->getCalledFunction() : nullptr;
  return c && c->getName() == name;
}

// A runtime panic: the GPU version records a fault instead.
bool isPanic(const Function *c) {
  if (!c)
    return false;
  StringRef n = c->getName();
  return n.starts_with("runtime.panic") || n == "runtime.gopanic";
}

// The calls of f that the GPU version drops: the gpu.Shared and
// Thread.Barrier calls that markers follow.
DenseSet<const CallBase *> markedCalls(Function &f) {
  DenseSet<const CallBase *> out;
  for (BasicBlock &bb : f)
    for (Instruction &inst : bb) {
      auto *cb = dyn_cast<CallBase>(&inst);
      if (callsNamed(cb, "marmot_gpu_shared")) {
        if (auto *p = dyn_cast<CallBase>(cb->getArgOperand(0)))
          out.insert(p);
      } else if (callsNamed(cb, "marmot_gpu_barrier")) {
        if (auto *p = dyn_cast_or_null<CallBase>(inst.getPrevNode()))
          out.insert(p);
      }
    }
  return out;
}

// The defined functions the GPU version of k runs: k and what it calls,
// without the calls it drops.
SetVector<Function *> kernelClosure(Function *k) {
  SetVector<Function *> out;
  SmallVector<Function *, 8> work{k};
  out.insert(k);
  while (!work.empty()) {
    Function *f = work.pop_back_val();
    DenseSet<const CallBase *> drop = markedCalls(*f);
    for (BasicBlock &bb : *f)
      for (Instruction &inst : bb)
        if (auto *cb = dyn_cast<CallBase>(&inst))
          if (Function *c = cb->getCalledFunction())
            if (!drop.count(cb) && !c->isDeclaration() && out.insert(c))
              work.push_back(c);
  }
  return out;
}

// The Go name of a symbol, without its package path: math.Sin.
std::string goName(StringRef sym) {
  size_t slash = sym.rfind('/');
  return (slash == StringRef::npos ? sym : sym.drop_front(slash + 1)).str();
}

// Where f is, as file:line, or "".
std::string where(const Instruction &inst) {
  if (const DebugLoc &dl = inst.getDebugLoc())
    return (sys::path::filename(dl->getFilename()) + ":" + Twine(dl->getLine())).str();
  return "";
}

Function *nvvmIntrinsic(Module &m, StringRef name) {
  Intrinsic::ID id = Intrinsic::lookupIntrinsicID(name);
  if (id == Intrinsic::not_intrinsic)
    return nullptr;
  return Intrinsic::getOrInsertDeclaration(&m, id);
}

// Emits the block barrier before at.
void emitBarrier(Module &m, Instruction *at) {
  IRBuilder<> b(at);
  CallInst *c;
  if (Function *f = nvvmIntrinsic(m, "llvm.nvvm.barrier.cta.sync.aligned.all"))
    c = b.CreateCall(f, {b.getInt32(0)});
  else
    c = b.CreateCall(nvvmIntrinsic(m, "llvm.nvvm.barrier0"), {});
  c->addFnAttr(Attribute::Convergent);
}

// Emits the end of the thread before at.
void emitExit(Module &m, Instruction *at) {
  IRBuilder<> b(at);
  if (Function *f = nvvmIntrinsic(m, "llvm.nvvm.exit")) {
    b.CreateCall(f, {});
    return;
  }
  auto *ty = FunctionType::get(b.getVoidTy(), false);
  b.CreateCall(ty, InlineAsm::get(ty, "exit;", "", /*hasSideEffects=*/true));
}

// The GPU version of one kernel func.
struct KernelResult {
  std::string ptx, entry, table;
  std::string reason; // why the kernel stays on the CPU, when ptx is ""
};

// Rewrites the markers and panics of f, a function of the device module dev,
// for the GPU. table holds the check positions; a panic without a check
// marker gets the position "?".
void deviceMarkers(Module &dev, Function &f, GlobalVariable *fault, std::vector<std::string> &table,
                   DenseMap<int64_t, GlobalVariable *> &shared) {
  // Weak handles: a rewrite erases calls further down the list (the panic
  // after a check marker, the gpu.Shared call of a shared marker).
  SmallVector<WeakVH, 16> calls;
  for (BasicBlock &bb : f)
    for (Instruction &inst : bb)
      if (isa<CallBase>(&inst))
        calls.push_back(&inst);
  int64_t unknown = 0;
  for (WeakVH &h : calls) {
    auto *cb = dyn_cast_or_null<CallBase>(h);
    if (!cb)
      continue; // erased by an earlier rewrite
    if (callsNamed(cb, "marmot_gpu_shared")) {
      int64_t size = cast<ConstantInt>(cb->getArgOperand(1))->getSExtValue();
      int64_t align = cast<ConstantInt>(cb->getArgOperand(2))->getSExtValue();
      auto *kc = dyn_cast<ConstantInt>(cb->getArgOperand(3));
      int64_t k = kc ? kc->getSExtValue() : -1;
      GlobalVariable *&g = shared[k];
      if (!g) {
        auto *ty = ArrayType::get(Type::getInt8Ty(dev.getContext()), std::max<int64_t>(size, 1));
        g = new GlobalVariable(dev, ty, false, GlobalValue::InternalLinkage, UndefValue::get(ty),
                               "marmot.shared." + Twine(shared.size()), nullptr,
                               GlobalValue::NotThreadLocal, 3);
        g->setAlignment(Align(std::max<int64_t>(align, 4)));
      }
      IRBuilder<> b(cb);
      Value *p = b.CreatePointerBitCastOrAddrSpaceCast(g, cb->getType());
      auto *orig = dyn_cast<CallBase>(cb->getArgOperand(0));
      cb->replaceAllUsesWith(p);
      cb->eraseFromParent();
      if (orig && orig->use_empty())
        orig->eraseFromParent();
      continue;
    }
    if (callsNamed(cb, "marmot_gpu_barrier")) {
      if (auto *prev = dyn_cast_or_null<CallBase>(cb->getPrevNode()); prev && prev->use_empty())
        prev->eraseFromParent();
      emitBarrier(dev, cb);
      cb->eraseFromParent();
      continue;
    }
    bool marker = callsNamed(cb, "marmot_gpu_check");
    if (!marker && !isPanic(cb->getCalledFunction()))
      continue;
    uint64_t id;
    if (marker) {
      id = cast<ConstantInt>(cb->getArgOperand(0))->getZExtValue();
    } else {
      if (!unknown) {
        table.push_back("?");
        unknown = table.size();
      }
      id = unknown;
    }
    IRBuilder<> b(cb);
    b.CreateAtomicRMW(AtomicRMWInst::UMax, fault, b.getInt32(id), MaybeAlign(4),
                      AtomicOrdering::Monotonic);
    emitExit(dev, cb);
    changeToUnreachable(cb);
  }
}

// Why inst keeps the GPU version from compiling, or "".
std::string blocker(const Instruction &inst, const DenseSet<const GlobalValue *> &own) {
  for (const Value *op : inst.operands())
    if (auto *gv = dyn_cast<GlobalVariable>(op->stripPointerCasts()); gv && !own.count(gv))
      return "it uses the package variable " + goName(gv->getName());
  auto *cb = dyn_cast<CallBase>(&inst);
  if (!cb || isa<InlineAsm>(cb->getCalledOperand()))
    return "";
  const Function *c = cb->getCalledFunction();
  if (!c)
    return "it calls a func value";
  if (c->isIntrinsic()) {
    if (c->getName().starts_with("llvm.nvvm.") || ptxIntrinsic(const_cast<CallBase *>(cb)))
      return "";
    switch (c->getIntrinsicID()) {
    case Intrinsic::memcpy:
    case Intrinsic::memmove:
    case Intrinsic::memset:
      return "";
    default:
      return "it uses " + c->getName().str() + ", which has no PTX lowering here";
    }
  }
  if (c->isDeclaration())
    return "it calls " + goName(c->getName());
  return "";
}

// The math functions of package gpu that -gpu=fast runs with libdevice, the
// CUDA toolkit's math library, and the libdevice function of each.
constexpr std::pair<StringLiteral, StringLiteral> kFastMath[] = {
    {"github.com/Gaurav-Gosain/marmot/gpu.Sin", "__nv_sinf"},
    {"github.com/Gaurav-Gosain/marmot/gpu.Cos", "__nv_cosf"},
    {"github.com/Gaurav-Gosain/marmot/gpu.Exp", "__nv_expf"},
    {"github.com/Gaurav-Gosain/marmot/gpu.Log", "__nv_logf"},
    {"github.com/Gaurav-Gosain/marmot/gpu.Tanh", "__nv_tanhf"},
    {"github.com/Gaurav-Gosain/marmot/gpu.Pow", "__nv_powf"},
};

// fastMath gives each math function of package gpu in dev a body that calls
// libdevice's function, then links the libdevice functions those bodies
// need from the bitcode file at path. Denormals are kept (no flush to zero),
// as on the CPU. Sqrt, Abs, Floor and Ceil stay: they are PTX instructions
// with the CPU's bits already.
bool fastMath(Module &dev, const std::string &path, std::string &err) {
  LLVMContext &ctx = dev.getContext();
  Type *f32 = Type::getFloatTy(ctx);
  bool any = false;
  for (auto &[goFn, nv] : kFastMath) {
    Function *f = dev.getFunction(goFn);
    if (!f || f->isDeclaration())
      continue;
    FunctionType *ft = f->getFunctionType();
    bool shape = ft->getReturnType() == f32 && ft->getNumParams() >= 1 && ft->getNumParams() <= 2;
    for (Type *p : ft->params())
      shape = shape && p == f32;
    if (!shape)
      continue; // not the float32 function of package gpu: keep its Go body
    f->deleteBody();
    FunctionCallee c = dev.getOrInsertFunction(nv, ft);
    IRBuilder<> b(BasicBlock::Create(ctx, "entry", f));
    SmallVector<Value *, 2> args;
    for (Argument &a : f->args())
      args.push_back(&a);
    b.CreateRet(b.CreateCall(c, args));
    any = true;
  }
  if (!any)
    return true;
  // Lazy: the linker reads only the bodies the kernel needs (LinkOnlyNeeded).
  // A whole parse of libdevice took about 45 ms for each kernel; this takes
  // about 2 ms, and the PTX is the same.
  SMDiagnostic diag;
  std::unique_ptr<Module> lib = getLazyIRFileModule(path, diag, ctx);
  if (!lib) {
    err = "-gpu=fast cannot read libdevice " + path + ": " + diag.getMessage().str();
    return false;
  }
  lib->setTargetTriple(dev.getTargetTriple());
  lib->setDataLayout(dev.getDataLayout());
  if (Linker::linkModules(dev, std::move(lib), Linker::Flags::LinkOnlyNeeded)) {
    err = "-gpu=fast cannot link libdevice " + path;
    return false;
  }
  // NVVMReflect (in the NVPTX pass pipeline) reads this flag: 0 keeps
  // denormals in libdevice's code.
  dev.addModuleFlag(Module::Override, "nvvm-reflect-ftz", uint32_t(0));
  return true;
}

KernelResult compileGpuKernel(Module &host, Function *k, StringRef name, std::vector<std::string> table,
                              const std::string &arch, const std::string &libdevice) {
  KernelResult r;
  LLVMContext &ctx = host.getContext();
  auto *thread = k->arg_size() ? dyn_cast<StructType>(k->getArg(0)->getType()) : nullptr;
  if (!thread || thread->getNumElements() != 6) {
    r.reason = "its first parameter is not a gpu.Thread";
    return r;
  }
  SetVector<Function *> need = kernelClosure(k);
  ValueToValueMapTy vmap;
  std::unique_ptr<Module> dev = CloneModule(host, vmap, [&](const GlobalValue *gv) {
    auto *f = dyn_cast<Function>(gv);
    return f && need.count(const_cast<Function *>(f));
  });
  std::string err;
  auto tm = nvptxMachine(arch, err);
  if (!tm) {
    r.reason = err;
    return r;
  }
  dev->setTargetTriple(tm->getTargetTriple());
  dev->setDataLayout(tm->createDataLayout());
  Type *i32 = Type::getInt32Ty(ctx), *i64 = Type::getInt64Ty(ctx);
  auto *fault = new GlobalVariable(*dev, i32, false, GlobalValue::ExternalLinkage,
                                   ConstantInt::get(i32, 0), kFault, nullptr,
                                   GlobalValue::NotThreadLocal, 1);
  fault->setAlignment(Align(4));
  DenseMap<int64_t, GlobalVariable *> shared;
  for (Function *f : need)
    deviceMarkers(*dev, *cast<Function>(vmap[f]), fault, table, shared);
  DenseSet<const GlobalValue *> own{fault};
  for (auto &[_, g] : shared)
    own.insert(g);
  for (Function *f : need)
    for (BasicBlock &bb : *cast<Function>(vmap[f]))
      for (Instruction &inst : bb)
        if (std::string why = blocker(inst, own); !why.empty()) {
          r.reason = why;
          if (std::string at = where(inst); !at.empty())
            r.reason += " (" + at + ")";
          return r;
        }
  // -gpu=fast: the math functions run libdevice's code.
  if (!libdevice.empty() && !fastMath(*dev, libdevice, err)) {
    r.reason = err;
    return r;
  }
  // Drop what the kernel does not use: host globals, declarations,
  // host attributes.
  for (GlobalVariable &v : make_early_inc_range(dev->globals()))
    if (v.use_empty() && &v != fault)
      v.eraseFromParent();
  for (Function &f : make_early_inc_range(*dev)) {
    if (f.isDeclaration() && !f.isIntrinsic()) {
      if (f.use_empty())
        f.eraseFromParent();
      continue;
    }
    f.removeFnAttr("target-cpu");
    f.removeFnAttr("target-features");
    f.removeFnAttr("frame-pointer");
    f.removeFnAttr(kGpuKernel);
    if (!f.isDeclaration())
      f.setLinkage(GlobalValue::InternalLinkage);
  }
  Function *dk = cast<Function>(vmap[k]);
  // The entry: Thread from the special registers, the parameters from slots.
  SmallVector<Type *, 16> slots;
  for (unsigned i = 1; i < dk->arg_size(); i++) {
    Type *t = dk->getArg(i)->getType();
    auto *st = dyn_cast<StructType>(t);
    if (st && st->getNumElements() == 3 && st->getElementType(0)->isPointerTy())
      slots.append(3, i64); // a slice
    else if (t->isPointerTy() || t->isIntegerTy() || t->isFloatTy())
      slots.push_back(i64);
    else {
      std::string ts;
      raw_string_ostream os(ts);
      t->print(os);
      r.reason = "parameter " + Twine(i).str() + " has the type " + ts + ", which a launch cannot pass";
      return r;
    }
  }
  r.entry = (name + ".kernel").str();
  for (char &c : r.entry)
    if (!isAlnum(c) && c != '_')
      c = '_';
  Function *e = Function::Create(FunctionType::get(Type::getVoidTy(ctx), slots, false),
                                 GlobalValue::ExternalLinkage, r.entry, *dev);
  e->setCallingConv(CallingConv::PTX_Kernel);
  IRBuilder<> b(BasicBlock::Create(ctx, "entry", e));
  auto sreg = [&](StringRef reg, char d) {
    std::string n = ("llvm.nvvm.read.ptx.sreg." + reg + "." + Twine(d)).str();
    return b.CreateCall(nvvmIntrinsic(*dev, n), {});
  };
  auto dim = [&](StructType *dt, StringRef reg) {
    Value *v = PoisonValue::get(dt);
    for (unsigned j = 0; j < 3; j++)
      v = b.CreateInsertValue(v, sreg(reg, "xyz"[j]), j);
    return v;
  };
  Value *th = PoisonValue::get(thread);
  auto *dt = cast<StructType>(thread->getElementType(0));
  // Global = Group*GroupSize + Local, in each dimension.
  Value *glob = PoisonValue::get(dt);
  for (unsigned j = 0; j < 3; j++) {
    char d = "xyz"[j];
    // One read per statement: the order of a call's arguments is the
    // compiler's (backend/test/driver/arg-order.mlir).
    Value *group = sreg("ctaid", d);
    Value *size = sreg("ntid", d);
    Value *local = sreg("tid", d);
    Value *g = b.CreateAdd(b.CreateMul(group, size), local);
    glob = b.CreateInsertValue(glob, g, j);
  }
  th = b.CreateInsertValue(th, glob, 0);
  th = b.CreateInsertValue(th, dim(dt, "tid"), 1);
  th = b.CreateInsertValue(th, dim(dt, "ctaid"), 2);
  th = b.CreateInsertValue(th, dim(dt, "ntid"), 3);
  th = b.CreateInsertValue(th, dim(dt, "nctaid"), 4);
  th = b.CreateInsertValue(th, Constant::getNullValue(thread->getElementType(5)), 5);
  SmallVector<Value *, 16> args{th};
  unsigned s = 0;
  for (unsigned i = 1; i < dk->arg_size(); i++) {
    Type *t = dk->getArg(i)->getType();
    if (auto *st = dyn_cast<StructType>(t)) {
      Value *v = PoisonValue::get(st);
      v = b.CreateInsertValue(v, b.CreateIntToPtr(e->getArg(s++), st->getElementType(0)), 0);
      v = b.CreateInsertValue(v, e->getArg(s++), 1);
      v = b.CreateInsertValue(v, e->getArg(s++), 2);
      args.push_back(v);
    } else if (t->isPointerTy()) {
      args.push_back(b.CreateIntToPtr(e->getArg(s++), t));
    } else if (t->isIntegerTy()) {
      args.push_back(b.CreateTrunc(e->getArg(s++), t));
    } else {
      args.push_back(b.CreateBitCast(b.CreateTrunc(e->getArg(s++), i32), t));
    }
  }
  // Shared variables start at zero, as in Go and on the CPU device. CUDA
  // keeps shared memory from an earlier launch, so the threads of the block
  // clear each one together (thread i clears words i, i+n, ...; thread 0
  // the bytes after the last word) and wait at a barrier before the kernel.
  SmallVector<GlobalVariable *, 4> sharedVars;
  for (GlobalVariable &v : dev->globals())
    if (v.getAddressSpace() == 3 && v.getName().starts_with("marmot.shared."))
      sharedVars.push_back(&v);
  if (!sharedVars.empty()) {
    Value *tx = sreg("tid", 'x'), *ty = sreg("tid", 'y'), *tz = sreg("tid", 'z');
    Value *nx = sreg("ntid", 'x'), *ny = sreg("ntid", 'y'), *nz = sreg("ntid", 'z');
    Value *flat = b.CreateAdd(tx, b.CreateMul(nx, b.CreateAdd(ty, b.CreateMul(ny, tz))));
    Value *nthreads = b.CreateMul(nx, b.CreateMul(ny, nz));
    Type *i8 = Type::getInt8Ty(ctx);
    for (GlobalVariable *g : sharedVars) {
      uint64_t bytes = dev->getDataLayout().getTypeAllocSize(g->getValueType());
      uint64_t words = bytes / 4;
      BasicBlock *pre = b.GetInsertBlock();
      BasicBlock *head = BasicBlock::Create(ctx, "zero.head", e);
      BasicBlock *body = BasicBlock::Create(ctx, "zero.body", e);
      BasicBlock *done = BasicBlock::Create(ctx, "zero.done", e);
      b.CreateBr(head);
      b.SetInsertPoint(head);
      PHINode *i = b.CreatePHI(i32, 2);
      i->addIncoming(flat, pre);
      b.CreateCondBr(b.CreateICmpULT(i, b.getInt32(uint32_t(words))), body, done);
      b.SetInsertPoint(body);
      b.CreateStore(b.getInt32(0), b.CreateGEP(i32, g, i));
      i->addIncoming(b.CreateAdd(i, nthreads), body);
      b.CreateBr(head);
      b.SetInsertPoint(done);
      if (bytes % 4 != 0) {
        BasicBlock *tail = BasicBlock::Create(ctx, "zero.tail", e);
        BasicBlock *next = BasicBlock::Create(ctx, "zero.next", e);
        b.CreateCondBr(b.CreateICmpEQ(flat, b.getInt32(0)), tail, next);
        b.SetInsertPoint(tail);
        for (uint64_t t = words * 4; t < bytes; t++)
          b.CreateStore(b.getInt8(0), b.CreateConstGEP1_64(i8, g, t));
        b.CreateBr(next);
        b.SetInsertPoint(next);
      }
    }
  }
  CallInst *call = b.CreateCall(dk, args);
  if (!sharedVars.empty())
    emitBarrier(*dev, call);
  b.CreateRetVoid();
  r.ptx = optimizeAndEmit(*dev, *tm, err);
  if (r.ptx.empty())
    r.reason = err;
  r.table = join(table, ";");
  return r;
}

} // namespace

bool lowerGpuKernels(Module &m, const std::string &gpuArch, bool strict, const std::string &libdevice,
                     std::string &err) {
  SmallVector<Function *, 4> kernels;
  for (Function &f : m)
    if (f.hasFnAttribute(kGpuKernel) && !f.isDeclaration())
      kernels.push_back(&f);
  LLVMContext &ctx = m.getContext();
  Type *ptr = PointerType::get(ctx, 0), *i64 = Type::getInt64Ty(ctx);
  SmallVector<std::array<Constant *, 5>, 4> images;
  for (Function *k : kernels) {
    SmallVector<StringRef, 16> parts;
    k->getFnAttribute(kGpuKernel).getValueAsString().split(parts, ';');
    StringRef name = parts.empty() ? k->getName() : parts[0];
    std::vector<std::string> table;
    for (size_t i = 1; i < parts.size(); i++)
      table.push_back(parts[i].str());
    std::string reason;
    Function *fv = m.getFunction((k->getName() + "$fv").str());
    KernelResult r;
    if (gpuArch.empty())
      reason = "this build has no -gpu";
    else if (!fv)
      reason = "it has no func value in this module";
    else {
      r = compileGpuKernel(m, k, name, table, gpuArch, libdevice);
      reason = r.reason;
    }
    if (!reason.empty()) {
      std::string at;
      if (DISubprogram *sp = k->getSubprogram())
        at = (" (" + sys::path::filename(sp->getFilename()) + ":" + Twine(sp->getLine()) + ")").str();
      std::string line = ("gpu: kernel " + name + at + " runs on the CPU: " + reason).str();
      if (strict) {
        err = ("gpu: kernel " + name + at + " cannot run on the GPU: " + reason +
               ". To run it on the CPU, remove -gpu=strict and MARMOT_GPU_STRICT")
                  .str();
        return false;
      }
      RemarkLine() << line << "\n";
      continue;
    }
    images.push_back({fv, cstring(m, r.ptx, k->getName() + ".ptx"),
                      ConstantInt::get(i64, r.ptx.size() + 1), cstring(m, r.entry, k->getName() + ".kname"),
                      cstring(m, r.table, k->getName() + ".checks")});
  }
  // The host version: no markers.
  for (Function &f : m) {
    f.removeFnAttr(kGpuKernel);
    for (BasicBlock &bb : f)
      for (Instruction &inst : make_early_inc_range(bb)) {
        auto *cb = dyn_cast<CallBase>(&inst);
        if (callsNamed(cb, "marmot_gpu_shared")) {
          cb->replaceAllUsesWith(cb->getArgOperand(0));
          cb->eraseFromParent();
        } else if (callsNamed(cb, "marmot_gpu_check") || callsNamed(cb, "marmot_gpu_barrier")) {
          cb->eraseFromParent();
        }
      }
  }
  for (StringRef n : {"marmot_gpu_shared", "marmot_gpu_check", "marmot_gpu_barrier"})
    if (Function *f = m.getFunction(n); f && f->use_empty())
      f->eraseFromParent();
  if (images.empty())
    return true;
  // rt_gpu_kernel_register(fv, ptx, ptxlen, entry, checks) for each kernel,
  // in a constructor: the gpu package finds a kernel's PTX by its func value.
  FunctionCallee reg = m.getOrInsertFunction(
      "rt_gpu_kernel_register",
      FunctionType::get(Type::getVoidTy(ctx), {ptr, ptr, i64, ptr, ptr}, false));
  auto *ctor = Function::Create(FunctionType::get(Type::getVoidTy(ctx), false),
                                GlobalValue::InternalLinkage, "marmot.gpu.kernels", m);
  IRBuilder<> b(BasicBlock::Create(ctx, "entry", ctor));
  for (auto &im : images)
    b.CreateCall(reg, {im[0], im[1], im[2], im[3], im[4]});
  b.CreateRetVoid();
  appendToGlobalCtors(m, ctor, 65535);
  return true;
}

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
