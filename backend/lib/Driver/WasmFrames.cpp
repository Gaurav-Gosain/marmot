// WasmFrames.cpp: a frame stack in the module, for stacks on any wasm host.
//
// wasm has no instruction that reads the call stack, and a plain WASI host
// (wasmtime, wasmer, node's WASI) offers no import that does. So
// runtime.Callers, tracebacks and the block and mutex profiles had no frames
// there. With MARMOT_WASM_FRAMES=1 every function that makes calls pushes a
// slot of two words on a frame stack, an array per goroutine whose top is the
// wasm global __marmot_ftop, and keeps the index of its current call in the
// wasm global __marmot_fsite:
//
//   entry:          T = __marmot_frames_push(&block): a slot {block, the
//                   caller's __marmot_fsite}; __marmot_ftop = T + 8
//   before call i:  __marmot_fsite = i (the index of the call's line)
//   after setjmp, in a landing pad:  __marmot_ftop = T + 8 (a longjmp or an
//                   exception left a deeper top)
//   at a return:    __marmot_ftop = T
//
// So a call costs one global.set of a small constant. The site of the
// innermost frame is __marmot_fsite; the site of each other frame is the
// value its callee's slot saved. The push is a call (wasm-frames.o): it
// moves to a new segment of the stack when one is full. A function needs no
// shadow stack frame for this, so the stack limit checks stay where they
// were. Before a tail call the frame goes too.
//
// The site block of a function is a constant in the data section
// "marmot_sites", packed (alignment 1):
//
//   uvarint nsites*2 + inline, u32 ctx, uvarint line[0], name tail, NUL,
//   svarint line[i] - line[i-1] for i = 1 .. nsites-1,
//   with inline: uvarint nnodes, nnodes x {uvarint parent, u32 name,
//   uvarint call line}, then (nnodes > 0) uvarint node[i] for each site
//
// ctx points to {u32 prefix, u32 file}: the package prefix of the name
// ("encoding/json.") and the file, both NUL terminated strings, shared by
// the functions of a module with the same pair. The name tail is the rest of
// the name. Line i is the line of call i: in MARMOT_WASM_FRAMES=1, the line
// in the innermost inlined function it is in. The inline nodes are the
// inlined calls the sites are in: the node of the enclosing call (parent, 0
// for the function itself), a name record of the inlined function ({u32 ctx,
// name tail, NUL}) and the line of the call. node[i] is the node (1-based)
// site i is in, 0 for none. A block is longer than nsites bytes, so block +
// i is the site's "pc", unique. The runtime (wasm-frames.o, linked with the
// switch) walks the stack and builds the pc table from the blocks.
//
// MARMOT_WASM_FRAMES=fn has one site per function (its first line) and stores
// nothing before calls: names in profiles and tracebacks, no lines, less code.
//
// The goroutine switch must keep each goroutine's top: the link sends the
// calls of rt_ctx_switch and rt_ctx_init_wasm to wasm-frames.o's __wrap_*
// (wasm-ld --wrap). The definitions are always in the runtime archive, also
// at -release, where the runtime bitcode in the module only lends bodies
// for inlining, so every call reaches the wrappers.

#include "marmot/Driver/Pcln.h"

#include "llvm/IR/BasicBlock.h"
#include "llvm/IR/Constants.h"
#include "llvm/IR/DebugInfoMetadata.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/Instructions.h"
#include "llvm/IR/IntrinsicInst.h"
#include "llvm/IR/Module.h"
#include "llvm/Support/CommandLine.h"
#include "llvm/TargetParser/Triple.h"

#include "llvm/ADT/DenseMap.h"

#include <cstdlib>
#include <cstring>
#include <functional>
#include <string>
#include <utility>

namespace {

enum class Mode { Off, Sites, Fn };

Mode frameMode() {
  const char *e = getenv("MARMOT_WASM_FRAMES");
  if (!e || !*e || !strcmp(e, "0"))
    return Mode::Off;
  if (!strcmp(e, "fn"))
    return Mode::Fn;
  return Mode::Sites;
}

// Calls that need no site: intrinsics and inline assembly.
bool realCall(llvm::Instruction &inst) {
  auto *cb = llvm::dyn_cast<llvm::CallBase>(&inst);
  return cb && !cb->isInlineAsm() && !llvm::isa<llvm::IntrinsicInst>(cb);
}

// The runtime's switch code runs with the shadow stack moved or unwinding,
// and the frame stack's own code runs below it: no push there.
bool skipFunction(llvm::Function &f) {
  if (f.isDeclaration() || f.hasFnAttribute(llvm::Attribute::Naked))
    return true;
  llvm::StringRef n = f.getName();
  return n == "ctx_run" || n == "rt_ctx_switch" || n == "rt_spill_regs" || n == "unwind_to" ||
         n == "rt_ctx_init_wasm" || n.starts_with("jspi_") || n.starts_with("__marmot_frames") ||
         n.starts_with("__wrap_") || n.starts_with("__real_") || n == "rt_wasm_host_callers" ||
         n == "rt_wasm_host_pcln" || n == "frames_start";
}

// -wasm-frames-main (the driver passes it with MARMOT_WASM_FRAMES): the
// import path of the main package, which the names call main as gc does.
// A command line option, so object caches key on it.
llvm::cl::opt<std::string> framesMain("wasm-frames-main",
                                      llvm::cl::desc("Import path of the main package (wasm frame names)"),
                                      llvm::cl::Hidden);

// The symbol of a function: its linkage name, as the native pc table reads
// it from DWARF.
std::string symName(llvm::DISubprogram *sp, llvm::Function *f) {
  if (sp && !sp->getLinkageName().empty())
    return sp->getLinkageName().str();
  if (sp && !sp->getName().empty())
    return sp->getName().str();
  return f ? f->getName().str() : "";
}

// The name of a function as gc and the native pc table give it
// (marmot-pcln): main.main.func1 for the closure main.main$1, main for the
// main package.
std::string goName(const std::string &sym) { return marmot::pcln::mainAsMain(marmot::pcln::gcName(sym), framesMain); }

// A func value wrapper ($fv), method expression wrapper ($thunk$fv) or
// method table wrapper ($ifn, $tfn): its frame has the file <autogenerated>
// and line 1, as marmot-pcln's markWrappers gives it, so the runtime elides
// it as gc does (lib/src/runtime/frames_marmot.go).
bool isWrapper(const std::string &n) {
  size_t at = n.find('@');
  size_t end = at == std::string::npos ? n.size() : at;
  auto ends = [&](const char *suf, size_t k) { return end >= k && n.compare(end - k, k, suf) == 0; };
  return ends("$fv", 3) || ends("$ifn", 4) || ends("$tfn", 4);
}

std::string fileName(llvm::DIScope *s) {
  if (!s)
    return "";
  std::string file = s->getFilename().str(), dir = s->getDirectory().str();
  if (file.empty() || file[0] == '/' || dir.empty())
    return file;
  return dir + "/" + file;
}

// A C word shim (codegen's cWordWrapper, sym$cwHASH): an always_inline
// function that only converts the arguments of a C call. gc has no frame for
// it, so a call inlined from it belongs to the shim's call site.
bool isCShim(llvm::DILocation *loc) {
  llvm::DISubprogram *sp = loc->getScope() ? loc->getScope()->getSubprogram() : nullptr;
  if (!sp)
    return false;
  llvm::StringRef n = sp->getLinkageName().empty() ? sp->getName() : sp->getLinkageName();
  return n.contains("$cw");
}

// The location of a call: innermost first, then each inlinedAt. Locations
// inside an inlined C word shim are dropped: the call is the shim's call.
llvm::SmallVector<llvm::DILocation *, 4> callChain(llvm::Instruction &inst) {
  llvm::SmallVector<llvm::DILocation *, 4> chain;
  for (llvm::DILocation *loc = inst.getDebugLoc().get(); loc; loc = loc->getInlinedAt())
    if (!(chain.empty() && loc->getInlinedAt() && isCShim(loc)))
      chain.push_back(loc);
  return chain;
}

llvm::Constant *cstring(llvm::Module &m, llvm::StringMap<llvm::Constant *> &cache, const std::string &s) {
  auto [it, fresh] = cache.try_emplace(s, nullptr);
  if (fresh) {
    llvm::Constant *init = llvm::ConstantDataArray::getString(m.getContext(), s, true);
    auto *g = new llvm::GlobalVariable(m, init->getType(), true, llvm::GlobalValue::PrivateLinkage, init,
                                       ".marmot.frames.str");
    g->setUnnamedAddr(llvm::GlobalValue::UnnamedAddr::Global);
    g->setAlignment(llvm::Align(1));
    it->second = g;
  }
  return it->second;
}

void putUvarint(std::string &s, uint64_t v) {
  while (v >= 0x80) {
    s.push_back(char(v | 0x80));
    v >>= 7;
  }
  s.push_back(char(v));
}

void putSvarint(std::string &s, int64_t v) { putUvarint(s, (uint64_t(v) << 1) ^ uint64_t(v >> 63)); }

// The package prefix of a Go name, up to the dot after its last path
// element ("encoding/json." of "encoding/json.(*decodeState).object"), and
// the rest. A name without a dot there (a C function) has no prefix.
std::pair<std::string, std::string> splitName(const std::string &name) {
  size_t slash = name.rfind('/', name.find('('));
  size_t from = slash == std::string::npos ? 0 : slash + 1;
  size_t dot = name.find('.', from);
  if (dot == std::string::npos)
    return {"", name};
  return {name.substr(0, dot + 1), name.substr(dot + 1)};
}

} // namespace

bool marmotWasmFrames(llvm::Module &m) {
  llvm::Triple triple(m.getTargetTriple());
  if (!triple.isWasm())
    return true;
  Mode mode = frameMode();
  if (mode == Mode::Off)
    return true;
  llvm::LLVMContext &ctx = m.getContext();
  llvm::PointerType *ptr = llvm::PointerType::get(ctx, 0);
  llvm::Type *ip = m.getDataLayout().getIntPtrType(ctx);
  // Wasm globals (address space 1), which wasm-frames.o defines.
  auto wasmGlobal = [&](const char *name) {
    if (llvm::GlobalVariable *g = m.getGlobalVariable(name))
      return g;
    return new llvm::GlobalVariable(m, ip, false, llvm::GlobalValue::ExternalLinkage, nullptr, name, nullptr,
                                    llvm::GlobalValue::NotThreadLocal, 1);
  };
  llvm::GlobalVariable *top = wasmGlobal("__marmot_ftop");
  llvm::GlobalVariable *site = wasmGlobal("__marmot_fsite");
  llvm::AttributeList pushAttrs = llvm::AttributeList().addFnAttribute(ctx, llvm::Attribute::NoUnwind);
  llvm::FunctionCallee pushFn = m.getOrInsertFunction("__marmot_frames_push", pushAttrs, ip, ptr);
  llvm::StringMap<llvm::Constant *> strs, ctxs, names;
  // {u32 prefix, u32 file}, one per pair.
  auto ctxRecord = [&](const std::string &prefix, const std::string &file) {
    llvm::Constant *&rec = ctxs[prefix + '\0' + file];
    if (!rec) {
      llvm::StructType *ctxTy = llvm::StructType::get(ctx, {ptr, ptr});
      auto *g = new llvm::GlobalVariable(
          m, ctxTy, true, llvm::GlobalValue::PrivateLinkage,
          llvm::ConstantStruct::get(ctxTy, {cstring(m, strs, prefix), cstring(m, strs, file)}), ".marmot.frames.ctx");
      g->setUnnamedAddr(llvm::GlobalValue::UnnamedAddr::Global);
      g->setAlignment(llvm::Align(4));
      rec = g;
    }
    return rec;
  };
  // A name record of an inlined function: {u32 ctx, name tail, NUL}.
  auto nameRecord = [&](const std::string &name, const std::string &file) {
    llvm::Constant *&rec = names[name + '\0' + file];
    if (!rec) {
      auto [prefix, tail] = splitName(name);
      llvm::Constant *t = llvm::ConstantDataArray::getString(ctx, tail, true);
      llvm::StructType *ty = llvm::StructType::get(ctx, {ptr, t->getType()}, true);
      auto *g = new llvm::GlobalVariable(m, ty, true, llvm::GlobalValue::PrivateLinkage,
                                         llvm::ConstantStruct::get(ty, {ctxRecord(prefix, file), t}),
                                         ".marmot.frames.name");
      g->setUnnamedAddr(llvm::GlobalValue::UnnamedAddr::Global);
      g->setAlignment(llvm::Align(1));
      rec = g;
    }
    return rec;
  };
  llvm::SmallVector<unsigned, 8> nodeParent;
  llvm::SmallVector<llvm::DISubprogram *, 8> nodeCallee;
  llvm::SmallVector<llvm::Function *, 0> funcs;
  for (llvm::Function &f : m)
    if (!skipFunction(f))
      funcs.push_back(&f);
  for (llvm::Function *fp : funcs) {
    llvm::Function &f = *fp;
    llvm::SmallVector<llvm::CallBase *, 16> calls;
    for (llvm::BasicBlock &bb : f)
      for (llvm::Instruction &inst : bb)
        if (realCall(inst))
          calls.push_back(llvm::cast<llvm::CallBase>(&inst));
    if (calls.empty())
      continue;
    llvm::DISubprogram *sp = f.getSubprogram();
    // The site block.
    std::string sym = symName(sp, &f);
    bool wrapper = isWrapper(sym);
    std::string file = wrapper ? "<autogenerated>" : fileName(sp ? sp->getFile() : nullptr);
    llvm::SmallVector<unsigned, 16> lines;
    // Mode::Sites: the inline nodes (the inlined calls the sites are in),
    // by their call location, and each site's node (0: none).
    llvm::SmallVector<llvm::DILocation *, 8> nodes;
    llvm::DenseMap<llvm::DILocation *, unsigned> nodeOf;
    llvm::SmallVector<unsigned, 16> siteNode;
    std::function<unsigned(llvm::ArrayRef<llvm::DILocation *>)> node = [&](llvm::ArrayRef<llvm::DILocation *> chain) {
      // chain[0] is inside the inlined callee, chain[1] is its call.
      if (chain.size() < 2)
        return 0u;
      auto [it, fresh] = nodeOf.try_emplace(chain[1], 0);
      if (fresh) {
        unsigned parent = node(chain.drop_front());
        nodes.push_back(chain[1]);
        it->second = nodes.size();
        nodeParent.push_back(parent);
        nodeCallee.push_back(chain[0]->getScope()->getSubprogram());
      }
      return it->second;
    };
    nodeParent.clear();
    nodeCallee.clear();
    if (mode == Mode::Fn)
      lines.push_back(sp ? sp->getLine() : 0);
    else
      for (llvm::CallBase *cb : calls) {
        llvm::SmallVector<llvm::DILocation *, 4> chain = callChain(*cb);
        lines.push_back(chain.empty() ? (sp ? sp->getLine() : 0) : chain.front()->getLine());
        siteNode.push_back(node(chain));
      }
    if (wrapper)
      for (size_t i = 0; i < lines.size(); i++)
        if (mode == Mode::Fn || siteNode[i] == 0)
          lines[i] = 1;
    std::string head, rest, inl;
    putUvarint(head, lines.size() * 2 + (mode == Mode::Sites));
    auto [prefix, tail] = splitName(goName(sym));
    putUvarint(rest, lines[0]);
    rest += tail;
    rest.push_back('\0');
    for (size_t i = 1; i < lines.size(); i++)
      putSvarint(rest, int64_t(lines[i]) - int64_t(lines[i - 1]));
    llvm::SmallVector<llvm::Constant *, 8> fields{llvm::ConstantDataArray::getString(ctx, head, false),
                                                  ctxRecord(prefix, file)};
    llvm::SmallVector<llvm::Type *, 8> types{fields[0]->getType(), ptr};
    auto addBytes = [&](std::string &s) {
      if (s.empty())
        return;
      fields.push_back(llvm::ConstantDataArray::getString(ctx, s, false));
      types.push_back(fields.back()->getType());
      s.clear();
    };
    if (mode == Mode::Sites) {
      // The inline nodes: parent, callee (a name record), call line.
      putUvarint(rest, nodes.size());
      for (size_t k = 0; k < nodes.size(); k++) {
        putUvarint(rest, nodeParent[k]);
        addBytes(rest);
        llvm::DISubprogram *callee = nodeCallee[k];
        std::string cname = callee ? goName(symName(callee, nullptr)) : "";
        fields.push_back(nameRecord(cname, fileName(callee ? callee->getFile() : nullptr)));
        types.push_back(ptr);
        putUvarint(rest, nodes[k]->getLine());
      }
      if (!nodes.empty())
        for (unsigned n : siteNode)
          putUvarint(rest, n);
    }
    addBytes(rest);
    llvm::StructType *blockTy = llvm::StructType::get(ctx, types, true);
    auto *block = new llvm::GlobalVariable(m, blockTy, true, llvm::GlobalValue::PrivateLinkage,
                                           llvm::ConstantStruct::get(blockTy, fields), ".marmot.frames.block");
    block->setSection("marmot_sites");
    block->setAlignment(llvm::Align(1));
    llvm::DebugLoc loc;
    if (sp)
      loc = llvm::DILocation::get(ctx, 0, 0, sp);
    // Entry: the push, after the static allocas.
    llvm::BasicBlock &entry = f.getEntryBlock();
    llvm::BasicBlock::iterator at = entry.getFirstInsertionPt();
    while (at != entry.end() && llvm::isa<llvm::AllocaInst>(*at) &&
           llvm::cast<llvm::AllocaInst>(*at).isStaticAlloca())
      ++at;
    llvm::IRBuilder<> b(&entry, at);
    b.SetCurrentDebugLocation(loc);
    llvm::Value *t = b.CreateCall(pushFn, {block}, "frames.slot");
    llvm::Value *next = nullptr;
    auto repush = [&](llvm::IRBuilder<> &bld) {
      if (!next) {
        llvm::IRBuilder<> nb(llvm::cast<llvm::Instruction>(t)->getNextNode());
        next = nb.CreateAdd(t, llvm::ConstantInt::get(ip, 8), "frames.next");
      }
      bld.CreateStore(next, top);
    };
    // Each call: its index in the site global; after setjmp, the push again.
    for (unsigned i = 0; i < calls.size(); i++) {
      llvm::CallBase *cb = calls[i];
      if (mode == Mode::Sites) {
        llvm::IRBuilder<> cbld(cb);
        cbld.CreateStore(llvm::ConstantInt::get(ip, i), site);
      }
      if (cb->hasFnAttr(llvm::Attribute::ReturnsTwice))
        if (auto *ci = llvm::dyn_cast<llvm::CallInst>(cb)) {
          llvm::IRBuilder<> after(ci->getNextNode());
          repush(after);
        }
    }
    // An exception that unwound callees skipped their pops: each landing
    // pad sets the top again.
    for (llvm::BasicBlock &bb : f) {
      if (!bb.isEHPad() || llvm::isa<llvm::CatchSwitchInst>(*bb.getFirstNonPHIIt()))
        continue;
      llvm::IRBuilder<> pb(&bb, std::next(bb.getFirstNonPHIIt()));
      pb.SetCurrentDebugLocation(loc);
      repush(pb);
    }
    // Each return, and each tail call (its frame goes first): pop.
    for (llvm::BasicBlock &bb : f) {
      llvm::Instruction *term = bb.getTerminator();
      if (!term || !llvm::isa<llvm::ReturnInst>(term))
        continue;
      llvm::Instruction *popAt = term;
      if (llvm::CallInst *tc = bb.getTerminatingMustTailCall())
        popAt = tc;
      else if (auto *prev = llvm::dyn_cast_or_null<llvm::CallInst>(term->getPrevNode()); prev && prev->isTailCall())
        prev->setTailCallKind(llvm::CallInst::TCK_None);
      llvm::IRBuilder<> rb(popAt);
      rb.SetCurrentDebugLocation(loc);
      rb.CreateStore(t, top);
    }
  }
  // A module with no frame (a -release split group of data, or of
  // functions without calls) keeps no declaration of the two wasm globals.
  // The WebAssembly asm printer types a wasm global from the subtarget of
  // the functions it compiled; with none, it stops with "Aggregate globals
  // not yet implemented" (runtime/debug.SetGCPercent at -release).
  for (llvm::GlobalVariable *g : {top, site})
    if (g->isDeclaration() && g->use_empty())
      g->eraseFromParent();
  return true;
}
