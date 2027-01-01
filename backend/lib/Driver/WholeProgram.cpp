// WholeProgram.cpp: the batch driver (dev mode and the -wpo release mode).
//
// Phase 1 (parallel, cached): each module is parsed only if the cache cannot
//   answer for it. Escape summaries are propagated across modules in rounds.
//   Then each module is run through the go passes and translated to LLVM IR,
//   summarized (defined symbols and what each one references) and kept as
//   bitcode.
// Dev mode: each module is optimized and emitted on its own (cached).
// -wpo:
//   Phase 2: reachability over the whole program from the roots, internalize
//     decisions, and the cross-module import plan.
//   Phase 3 (parallel, cached): each module is loaded lazily (dead functions
//     are never parsed), dead definitions become declarations, symbols nobody
//     else uses become internal, imported functions are linked in as
//     available_externally, then the normal optimize and emit step runs.
#include "marmot/Driver/WholeProgram.h"
#include "marmot/Dialect/Go/EscapeGraph.h"
#include "marmot/Dialect/Go/Passes.h"
#include "marmot/Driver/Pcln.h"
#include "marmot/Loops/Loops.h"
#include "marmot/Driver/RuntimeBitcode.h"
#include "marmot/Driver/Targets.h"
#include "marmot/Driver/Watchdog.h"
#include "tier0/Tier0.h"

#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"

#include "llvm/ADT/BitVector.h"
#include "llvm/ADT/DenseSet.h"
#include "llvm/ADT/ScopeExit.h"
#include "llvm/ADT/SetVector.h"
#include "llvm/ADT/StringMap.h"
#include "llvm/ADT/StringSet.h"
#include "llvm/Passes/PassBuilder.h"
#include "llvm/Transforms/AggressiveInstCombine/AggressiveInstCombine.h"
#include "llvm/Transforms/IPO/FunctionImport.h"
#include "llvm/Transforms/InstCombine/InstCombine.h"
#include "llvm/Transforms/Scalar/CorrelatedValuePropagation.h"
#include "llvm/Transforms/Scalar/EarlyCSE.h"
#include "llvm/Transforms/Scalar/SROA.h"
#include "llvm/Transforms/Scalar/SimplifyCFG.h"
#include "llvm/Transforms/Utils/BasicBlockUtils.h"
#include "llvm/Transforms/Utils/Local.h"
#include "llvm/Transforms/Utils/ModuleUtils.h"
#include "llvm/Bitcode/BitcodeReader.h"
#include "llvm/Bitcode/BitcodeWriter.h"
#include "llvm/IR/Constants.h"
#include "llvm/IR/LLVMContext.h"
#include "llvm/IR/Module.h"
#include "llvm/IR/ModuleSlotTracker.h"
#include "llvm/IR/StructuralHash.h"
#include "llvm/Linker/Linker.h"
#include "llvm/Support/Compression.h"
#include "llvm/Support/FileSystem.h"
#include "llvm/Support/MemoryBuffer.h"
#include "llvm/TargetParser/Host.h"
#include "llvm/Support/Path.h"
#include "llvm/Support/Process.h"
#include "llvm/Support/SHA256.h"
#include "llvm/Support/ThreadPool.h"
#include "llvm/Support/raw_ostream.h"
#include "llvm/Support/xxhash.h"
#include "llvm/Target/TargetMachine.h"
#include "llvm/Transforms/Utils/CallPromotionUtils.h"
#include "llvm/Transforms/Utils/Cloning.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/MDBuilder.h"

#include "llvm/ADT/StringExtras.h"
#include "llvm/Config/llvm-config.h"

#include <atomic>
#include <cmath>
#include <cstring>
#if defined(__APPLE__)
#include <mach-o/dyld.h>
#include <mach-o/loader.h>
#elif defined(__linux__)
#include <elf.h>
#include <link.h>
#endif
#if defined(__linux__)
#include <malloc.h> // malloc_trim
#elif defined(__APPLE__)
#include <malloc/malloc.h> // malloc_zone_statistics
#endif
#include <ctime>
#include <chrono>
#include <functional>
#include <condition_variable>
#include <cstdlib>
#include <map>
#include <mutex>
#include <set>
#include <tuple>

using namespace llvm;

// ParkClear.cpp: whether the park clear pass is on (it also registers it).
bool marmotParkClearLinked();

namespace marmot {

// Defined below; fingerprint() puts their values in the cache key.
bool splitReachOn();
// The size limit of an import counts instructions, and the frontend emits a
// bounds check for every index. binary.LittleEndian.Uint64 is over the limit
// that way, and one load and one check after simplification. Only functions
// that can be imported and are a little over the limit get the passes.
void simplifyImportCandidates(Module &m, TargetMachine &tm, unsigned over, unsigned atMost) {
  SmallVector<Function *, 32> work;
  for (Function &f : m)
    if (!f.isDeclaration() && f.hasExternalLinkage() && !f.hasFnAttribute(Attribute::NoInline) &&
        !f.hasFnAttribute(Attribute::OptimizeNone) && !f.getFunctionType()->isVarArg())
      if (unsigned n = f.getInstructionCount(); n > over && n <= atMost)
        work.push_back(&f);
  if (work.empty())
    return;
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
  FunctionPassManager fpm;
  fpm.addPass(SROAPass(SROAOptions::ModifyCFG));
  fpm.addPass(EarlyCSEPass(/*UseMemorySSA=*/true));
  fpm.addPass(CorrelatedValuePropagationPass());
  fpm.addPass(SimplifyCFGPass());
  fpm.addPass(InstCombinePass());
  fpm.addPass(AggressiveInstCombinePass());
  fpm.addPass(InstCombinePass());
  for (Function *f : work)
    fpm.run(*f, fam);
}

bool splitNameHashOn();
bool splitAssocOn();

namespace {

// Bump when the meaning of a cache entry changes.
constexpr const char *kCacheVersion = "marmot-backend-cache-26";

// Largest function, in LLVM instructions, imported into other modules.
constexpr unsigned kImportLimit = 40;

// Functions up to this size are simplified before the summary counts them.
constexpr unsigned kImportSimplifyLimit = 200;

// Local symbols are written "@:<name>" in summaries (so cache entries do not
// depend on job order) and become "<module index>:<name>" when loaded.
constexpr StringLiteral kLocal = "@:";

std::string hashHex(StringRef data) {
  XXH128_hash_t h = xxh3_128bits(arrayRefFromStringRef(data));
  std::string out;
  raw_string_ostream os(out);
  os << format_hex_no_prefix(h.high64, 16) << format_hex_no_prefix(h.low64, 16);
  return out;
}

// Background tier 1 spool (see runTier1): at most this many modules wait
// (entries are hard links to the MLIR cache, so a whole cold build of a
// large program fits: tuios is about 500 modules).
constexpr int kTier1SpoolMax = 4096;

// Part zero may inline definitions from its pinned instance part. Only
// its optimized object depends on that part. Keep the instance job and
// the two tier 0 keys independent.
std::string instanceDigest(StringRef text) {
  return toHex(SHA256::hash(arrayRefFromStringRef(text)), /*LowerCase=*/true);
}

std::string importKey(StringRef inHash, StringRef digest, StringRef fpHash) {
  // Mark paired keys independently of .fp. A missing or substituted
  // check file must never turn a pair into an ordinary compilation.
  return hashHex((inHash + "|t1-import|" + digest + "|" + fpHash).str()) + "-i";
}

// The keys of the modules in a tier 1 spool, newest first.
std::vector<std::string> tier1Spooled(StringRef dir) {
  std::vector<std::pair<sys::TimePoint<>, std::string>> found;
  std::error_code ec;
  for (sys::fs::directory_iterator it(dir, ec), end; !ec && it != end; it.increment(ec)) {
    StringRef name = sys::path::filename(it->path());
    if (!name.consume_back(".mlir"))
      continue;
    sys::fs::file_status st;
    if (sys::fs::status(it->path(), st))
      continue;
    found.push_back({st.getLastModificationTime(), name.str()});
  }
  std::sort(found.begin(), found.end(), [](auto &a, auto &b) { return a.first > b.first; });
  std::vector<std::string> keys;
  for (auto &f : found)
    keys.push_back(f.second);
  return keys;
}

class Cache {
public:
  explicit Cache(std::string dir) : dir(std::move(dir)) {
    if (!this->dir.empty())
      sys::fs::create_directories(this->dir);
  }
  bool enabled() const { return !dir.empty(); }

  // Every entry ends with a check: the data's length and xxh3 hash, then
  // "MCK1". An entry whose check does not match (cut short, zeroed, a
  // flipped byte, or an entry from before the check) is a miss; the build
  // compiles again and a later put replaces it by rename, so nothing here
  // removes an entry another process may have just written.
  static constexpr StringLiteral checkMagic = "MCK1";
  static constexpr size_t checkSize = 8 + 8 + 4;

  static std::string withCheck(StringRef data) {
    std::string out;
    out.reserve(data.size() + checkSize);
    out.append(data.begin(), data.end());
    uint64_t n = data.size(), h = xxh3_64bits(data);
    for (int i = 0; i < 8; i++)
      out.push_back(char(n >> (8 * i)));
    for (int i = 0; i < 8; i++)
      out.push_back(char(h >> (8 * i)));
    out.append(checkMagic.begin(), checkMagic.end());
    return out;
  }

  // checked returns the data of an entry, or nothing when its check fails.
  static std::optional<StringRef> checked(StringRef buf) {
    if (buf.size() < checkSize || !buf.ends_with(checkMagic))
      return std::nullopt;
    StringRef data = buf.drop_back(checkSize);
    const unsigned char *t = reinterpret_cast<const unsigned char *>(buf.data()) + data.size();
    uint64_t n = 0, h = 0;
    for (int i = 0; i < 8; i++) {
      n |= uint64_t(t[i]) << (8 * i);
      h |= uint64_t(t[8 + i]) << (8 * i);
    }
    if (n != data.size() || h != xxh3_64bits(data))
      return std::nullopt;
    return data;
  }

  std::optional<std::string> get(const std::string &key, StringRef kind) {
    if (!enabled())
      return std::nullopt;
    std::string p = path(key, kind);
    auto buf = MemoryBuffer::getFile(p, /*IsText=*/false, /*RequiresNullTerminator=*/false);
    if (!buf)
      return std::nullopt;
    std::optional<StringRef> data = checked((*buf)->getBuffer());
    if (!data)
      return std::nullopt;
    ++hits;
    // Recently used entries survive eviction.
    int fd;
    if (!sys::fs::openFileForReadWrite(p, fd, sys::fs::CD_OpenExisting, sys::fs::OF_None)) {
      sys::fs::setLastAccessAndModificationTime(fd, std::chrono::system_clock::now());
      sys::Process::SafelyCloseFileDescriptor(fd);
    }
    return data->str();
  }

  // Keeps the cache under MARMOT_CACHE_MAX_MB (default 4096): a running
  // total in <dir>/.size; past the limit, a scan deletes the least recently
  // used keys down to 75% of it. A key's files (KEY.o, KEY.pcln,
  // KEY.t0parts, ...) go together, the group used last kept longest: a
  // reader that finds one file of a key finds them all, so eviction never
  // leaves half an entry (an object without its pc table fragment gave
  // another executable than a clean build).
  void evict() {
    if (!enabled())
      return;
    uint64_t maxMB = 4096;
    if (const char *e = getenv("MARMOT_CACHE_MAX_MB"))
      if (uint64_t v = strtoull(e, nullptr, 10))
        maxMB = v;
    uint64_t limit = maxMB << 20;
    SmallString<256> sizeFile(dir);
    sys::path::append(sizeFile, ".size");
    uint64_t total = 0;
    if (auto buf = MemoryBuffer::getFile(sizeFile))
      (*buf)->getBuffer().trim().getAsInteger(10, total);
    total += written;
    if (total > limit) {
      struct Group {
        std::vector<std::pair<std::string, uint64_t>> files; // path, size
        sys::TimePoint<> used;
      };
      StringMap<Group> groups;
      total = 0;
      std::error_code ec;
      for (sys::fs::recursive_directory_iterator it(dir, ec), end; it != end && !ec;
           it.increment(ec)) {
        sys::fs::file_status st;
        StringRef name = sys::path::filename(it->path());
        if (sys::fs::status(it->path(), st) || st.type() != sys::fs::file_type::regular_file ||
            name == ".size")
          continue;
        // KEY.kind, or KEY.kind.tmpXXXXXX while put writes it.
        Group &g = groups[name.split('.').first];
        g.files.push_back({it->path(), st.getSize()});
        g.used = std::max(g.used, st.getLastModificationTime());
        total += st.getSize();
      }
      std::vector<Group *> order;
      order.reserve(groups.size());
      for (auto &g : groups)
        order.push_back(&g.second);
      llvm::sort(order, [](const Group *a, const Group *b) { return a->used < b->used; });
      for (const Group *g : order) {
        if (total <= limit * 3 / 4)
          break;
        for (const auto &[p, size] : g->files)
          if (!sys::fs::remove(p))
            total -= size;
      }
    }
    std::error_code ec;
    raw_fd_ostream os(sizeFile, ec);
    if (!ec)
      os << total << "\n";
  }

  bool put(const std::string &key, StringRef kind, StringRef data) {
    if (!enabled())
      return false;
    ++misses;
    std::string final = path(key, kind);
    SmallString<128> tmp;
    if (sys::fs::createUniqueFile(final + ".tmp%%%%%%", tmp))
      return false;
    std::string entry = withCheck(data);
    {
      std::error_code ec;
      raw_fd_ostream os(tmp, ec, sys::fs::OF_None);
      if (ec) {
        sys::fs::remove(tmp);
        return false;
      }
      os << entry;
      os.close();
      if (os.has_error()) {
        // A short write (a full disk): never rename it into the cache.
        os.clear_error();
        sys::fs::remove(tmp);
        return false;
      }
    }
    if (sys::fs::rename(tmp, final)) {
      sys::fs::remove(tmp);
      return false;
    }
    written += entry.size();
    return true;
  }

  // The bitcode of split groups repeats declarations and imported bodies.
  // Compress each module separately so an edit can reuse its neighbours.
  // Raw entries begin with a group's '0' or '1'. Bound the size accepted
  // from a compressed header, and store larger modules raw.
  static constexpr size_t maxPrepared = 128u << 20;
  void putPrepared(const std::string &key, StringRef data) {
    if (data.size() >= 1024 && data.size() <= maxPrepared && compression::zstd::isAvailable()) {
      SmallVector<uint8_t, 0> bytes;
      compression::zstd::compress(arrayRefFromStringRef(data), bytes,
                                  compression::zstd::BestSpeedCompression);
      if (bytes.size() < data.size()) {
        std::string packed = "Z" + std::to_string(data.size()) + ":";
        packed.append(reinterpret_cast<const char *>(bytes.data()), bytes.size());
        put(key, "prepared", packed);
        return;
      }
    }
    put(key, "prepared", data);
  }

  std::optional<std::string> getPrepared(const std::string &key) {
    auto entry = get(key, "prepared");
    if (!entry || !StringRef(*entry).starts_with("Z"))
      return entry;
    StringRef in = StringRef(*entry).drop_front();
    size_t n;
    if (!compression::zstd::isAvailable() || in.consumeInteger(10, n) ||
        !in.consume_front(":") || !n || n > maxPrepared)
      return std::nullopt;
    std::string raw(n, '\0');
    if (Error e = compression::zstd::decompress(arrayRefFromStringRef(in),
                                                 reinterpret_cast<uint8_t *>(raw.data()), n)) {
      consumeError(std::move(e));
      return std::nullopt;
    }
    if (n != raw.size())
      return std::nullopt;
    return raw;
  }

  // Whether an entry exists (no hit is counted, no time touched).
  bool has(const std::string &key, StringRef kind) const {
    return enabled() && sys::fs::exists(path(key, kind));
  }

  std::atomic<unsigned> hits{0}, misses{0};
  std::atomic<uint64_t> written{0};

private:
  std::string path(const std::string &key, StringRef kind) const {
    SmallString<256> p(dir);
    sys::path::append(p, key.substr(0, 2), key + "." + kind.str());
    sys::fs::create_directories(sys::path::parent_path(p));
    return std::string(p);
  }
  std::string dir;
};

struct Def {
  std::string qname; // global name, or "<module>:<name>" for local symbols
  bool isFunc = false, local = false, importable = false;
  bool copyable = false; // linkonce or weak: any module may hold a copy
  std::string hash;      // importable functions: hash of the body
  std::vector<std::string> refs; // qualified names
  // Type descriptors this definition uses for more than allocation (see
  // descriptorEscapes); their reflection tables must stay.
  std::vector<std::string> typeUses;
  // Functions: the LLVM types of their indirect calls (phase 3 promotes
  // such calls by the program's candidates of that type).
  std::vector<std::string> callTypes;
};

struct ModuleInfo {
  WpoJob job;
  std::string mlirHash;
  ParsedModulePtr parsed;
  std::vector<std::pair<std::string, unsigned>> decls; // external functions, arg count
  std::string declTable;                               // restricted escape table
  std::string pkg; // Go package (module attribute marmot.package); dev imports stay inside it
  std::string keyB;                                    // translation cache key
  std::string bitcode;
  std::vector<Def> defs;
  std::vector<std::string> homeOnly; // weak definitions that must stay in their source module
  std::vector<std::string> extraRoots; // from appending globals (llvm.used, ctors)
  // Functions whose address the module takes, with their LLVM type.
  std::vector<std::pair<std::string, std::string>> addrTaken;
  bool ok = false;
};

std::string qualifyRaw(const GlobalValue &gv) {
  if (gv.hasLocalLinkage() || !gv.hasName())
    return (kLocal + gv.getName()).str();
  return gv.getName().str();
}

std::string localize(StringRef q, unsigned mod) {
  if (q.starts_with(kLocal))
    return std::to_string(mod) + ":" + q.drop_front(kLocal.size()).str();
  return q.str();
}

std::string qualify(const GlobalValue &gv, unsigned mod) {
  return localize(qualifyRaw(gv), mod);
}

// RefSet keeps insertion order (the order of the IR): summaries list refs in
// it, and the dev import walk follows that order up to its budget. A pointer
// keyed set iterates in address order above its small size, which differed
// from run to run and changed which bodies a module imported.
using RefSet = SmallSetVector<const GlobalValue *, 16>;

void collectRefs(const Constant *c, RefSet &out, SmallPtrSetImpl<const Constant *> &seen) {
  SmallVector<const Constant *, 16> work{c};
  while (!work.empty()) {
    const Constant *k = work.pop_back_val();
    if (!seen.insert(k).second)
      continue;
    if (auto *gv = dyn_cast<GlobalValue>(k)) {
      out.insert(gv);
      continue;
    }
    for (const Use &op : k->operands())
      if (auto *cc = dyn_cast<Constant>(op.get()))
        work.push_back(cc);
  }
}

void refsOf(const GlobalValue &gv, RefSet &out) {
  SmallPtrSet<const Constant *, 32> seen;
  if (auto *f = dyn_cast<Function>(&gv)) {
    for (const BasicBlock &bb : *f)
      for (const Instruction &inst : bb)
        for (const Use &op : inst.operands())
          if (auto *c = dyn_cast<Constant>(op.get()))
            collectRefs(c, out, seen);
    if (f->hasPersonalityFn())
      collectRefs(f->getPersonalityFn(), out, seen);
  } else if (auto *v = dyn_cast<GlobalVariable>(&gv)) {
    if (v->hasInitializer())
      collectRefs(v->getInitializer(), out, seen);
  } else if (auto *a = dyn_cast<GlobalAlias>(&gv)) {
    collectRefs(a->getAliasee(), out, seen);
  }
}

std::string typeString(Type *t) {
  std::string out;
  raw_string_ostream os(out);
  t->print(os);
  return out;
}

// A type descriptor symbol "type:T" (not one of its sub-tables).
bool isDescriptor(StringRef n) {
  if (!n.starts_with("type:"))
    return false;
  for (StringRef suf : {".fields", ".methods", ".uncommon", ".gcdata", ".imethods", ".params"})
    if (n.ends_with(suf))
      return false;
  return true;
}

bool isAllocCallee(StringRef n) {
  return n == "runtime.newobject" || n == "runtime.mallocgc" || n == "runtime.makeslice" ||
         n == "runtime.makeslice64" || n == "runtime.growslice" || n == "runtime.makechan" ||
         n == "runtime.makechan64" || n == "runtime.newarray";
}

// Descriptors gv uses for more than allocation: anything other than an
// argument of a runtime allocation call (functions), or anything other than
// the type's own pointer type and its own sub-tables (global initializers).
// Those uses can reach getitab, typehash or typeequal (lib/src/runtime), which
// read the fields and methods tables.
void descriptorEscapes(const GlobalValue &gv, std::set<std::string> &out) {
  RefSet refs;
  if (auto *f = dyn_cast<Function>(&gv)) {
    for (const BasicBlock &bb : *f)
      for (const Instruction &inst : bb) {
        auto *cb = dyn_cast<CallBase>(&inst);
        bool alloc = cb && cb->getCalledFunction() &&
                     isAllocCallee(cb->getCalledFunction()->getName());
        if (alloc)
          continue;
        SmallPtrSet<const Constant *, 16> seen;
        for (const Use &op : inst.operands())
          if (auto *c = dyn_cast<Constant>(op.get()))
            collectRefs(c, refs, seen);
      }
  } else {
    refsOf(gv, refs);
  }
  StringRef self = gv.getName();
  for (const GlobalValue *r : refs) {
    StringRef n = r->getName();
    if (!isDescriptor(n))
      continue;
    StringRef t = n.drop_front(5); // "type:"
    // The type's own sub-tables and its pointer type refer to it.
    if (self.starts_with((n + ".").str()) || self == ("type:*" + t).str() ||
        self.starts_with(("type:*" + t + ".").str()))
      continue;
    out.insert(n.str());
  }
}

// Reference summary in cache form: "D\t<flags>\t<qname>" then "R\t<ref>"
// lines; "X\t<root>" for appending-global roots. Names hold no tabs or
// newlines.
// Hash of a function body that does not depend on the rest of the module:
// the instruction text without metadata numbers, the debug line and column
// of each instruction, the shallow text of other attached metadata, and the
// attributes. mst: one slot tracker for the module (printing without one
// renumbers the whole module per instruction).
std::string bodyHash(Function &f, ModuleSlotTracker &mst) {
  std::string text, line;
  raw_string_ostream os(text);
  f.getAttributes().print(os);
  os << "\n" << typeString(f.getFunctionType()) << "\n";
  mst.incorporateFunction(f);
  SmallVector<std::pair<unsigned, MDNode *>, 4> mds;
  auto strip = [&](StringRef l) { // "!123" -> "!"
    for (size_t c = 0; c < l.size(); ++c) {
      os << l[c];
      if (l[c] == '!')
        while (c + 1 < l.size() && isdigit((unsigned char)l[c + 1]))
          ++c;
    }
  };
  for (BasicBlock &bb : f)
    for (Instruction &inst : bb) {
      line.clear();
      raw_string_ostream ls(line);
      inst.print(ls, mst);
      strip(line);
      if (const DebugLoc &dl = inst.getDebugLoc())
        os << " @" << dl.getLine() << ":" << dl.getCol();
      inst.getAllMetadataOtherThanDebugLoc(mds);
      for (auto &[kind, md] : mds) {
        line.clear();
        md->print(ls, mst);
        os << " " << kind << "=";
        strip(line);
      }
      os << "\n";
    }
  return hashHex(text);
}

// Branches on constants become plain branches and the blocks they leave
// unreachable go, before the summary is taken. The frontend emits a test of a
// Go constant (race.Enabled, a GOOS, runtime's allocBound) as a branch on
// false, and what the dead side names counted: runtime.checkAllocSize, empty
// where allocBound is false, named the private string of its throw, so no
// other module could import it and each allocation of a program called it.
void foldConstantBranches(Module &m) {
  for (Function &f : m) {
    bool changed = false;
    for (BasicBlock &bb : f)
      if (Instruction *term = bb.getTerminator();
          term && term->getNumSuccessors() > 1 && isa<ConstantInt>(term->getOperand(0)))
        changed |= ConstantFoldTerminator(&bb);
    if (changed)
      EliminateUnreachableBlocks(f);
  }
}

// A copy of a private constant has a different address. Only duplicate
// it if the address is insignificant or used solely for direct loads.
static bool needsHomeStorage(const GlobalVariable &v) {
  return v.hasLocalLinkage() &&
         (!v.isConstant() || (!v.hasGlobalUnnamedAddr() &&
                              !llvm::all_of(v.users(), [](const User *u) { return isa<LoadInst>(u); })));
}

// importSource drops local functions and mutable local data. A linkonce
// helper copied with an import can win the link (or the owner election),
// so even a transitive reference to one of those locals is unsafe. Walk
// back through the definitions that linkImports can copy, stopping at
// ordinary external definitions: their callers can still call them by name.
static SmallPtrSet<const Value *, 32> homeDependencies(const Module &m) {
  SmallPtrSet<const Value *, 32> blocked;
  SmallVector<const Value *> work;
  for (const Function &f : m)
    if (f.hasLocalLinkage())
      work.push_back(&f);
  // linkImports replaces aliases with declarations. Keep both sides at
  // home: importing a target alone can make its address compare unequal
  // to its alias. LinkOnlyNeeded can also copy a weak target to satisfy
  // an existing declaration while importing an unrelated function.
  for (const GlobalAlias &a : m.aliases()) {
    work.push_back(&a);
    RefSet targets;
    refsOf(a, targets); // Follow casts and other constant expressions.
    for (const GlobalValue *target : targets)
      if (blocked.insert(target).second)
        work.push_back(target);
  }
  for (const GlobalVariable &v : m.globals())
    if (needsHomeStorage(v))
      work.push_back(&v);
  while (!work.empty()) {
    for (const User *u : work.pop_back_val()->users()) {
      const Value *owner = u;
      if (auto *inst = dyn_cast<Instruction>(u))
        owner = inst->getFunction();
      if (!blocked.insert(owner).second)
        continue;
      auto *gv = dyn_cast<GlobalValue>(owner);
      if (!gv || gv->hasLocalLinkage() || gv->hasLinkOnceLinkage() || gv->hasWeakLinkage() ||
          isa<GlobalAlias>(gv))
        work.push_back(owner);
    }
  }
  return blocked;
}

// hashMs (MARMOT_MEMLOG): the time of the body hashes is added to it.
// noHash: no H lines (-release with MARMOT_WPO_NOHASH=1: only the dev import
// key reads the body hashes).
std::string summarize(Module &m, StringRef pkg, double *hashMs = nullptr, bool noHash = false) {
  std::string out;
  raw_string_ostream os(out);
  ModuleSlotTracker mst(&m, /*ShouldInitializeAllMetadata=*/false);
  auto blocked = homeDependencies(m);
  if (!pkg.empty())
    os << "P\t" << pkg << "\n";
  auto add = [&](GlobalValue &gv) {
    if (gv.isDeclaration())
      return;
    RefSet refs;
    refsOf(gv, refs);
    if (gv.hasAppendingLinkage()) {
      for (const GlobalValue *r : refs)
        os << "X\t" << qualifyRaw(*r) << "\n";
      return;
    }
    bool refsLocal = false;
    for (const GlobalValue *r : refs)
      refsLocal |= r->hasLocalLinkage();
    bool importable = false;
    if (auto *f = dyn_cast<Function>(&gv))
      importable = !refsLocal && !blocked.contains(f) && f->hasExternalLinkage() &&
                   !f->hasFnAttribute(Attribute::NoInline) &&
                   !f->hasFnAttribute(Attribute::OptimizeNone) &&
                   !f->getFunctionType()->isVarArg() &&
                   f->getInstructionCount() <= kImportLimit;
    bool copyable = gv.hasLinkOnceLinkage() || gv.hasWeakLinkage();
    bool homeOnly = copyable && blocked.contains(&gv);
    os << "D\t" << (isa<Function>(gv) ? 'f' : 'v') << (gv.hasLocalLinkage() ? 'l' : 'g')
       << (importable ? 'i' : homeOnly ? 'x' : '-') << (copyable ? 'o' : '-') << "\t"
       << qualifyRaw(gv) << "\n";
    if (importable && !noHash) {
      auto h0 = std::chrono::steady_clock::now();
      os << "H\t" << bodyHash(cast<Function>(gv), mst) << "\n";
      if (hashMs)
        *hashMs += std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - h0).count();
    }
    for (const GlobalValue *r : refs)
      os << "R\t" << qualifyRaw(*r) << "\n";
    std::set<std::string> uses;
    descriptorEscapes(gv, uses);
    for (const std::string &u : uses)
      os << "E\t" << u << "\n";
    if (auto *f = dyn_cast<Function>(&gv)) {
      std::set<std::string> types;
      for (BasicBlock &bb : *f)
        for (Instruction &inst : bb)
          if (auto *cb = dyn_cast<CallBase>(&inst); cb && cb->isIndirectCall() && !cb->isInlineAsm())
            types.insert(typeString(cb->getFunctionType()));
      for (const std::string &ty : types)
        os << "C\t" << ty << "\n";
    }
  };
  for (Function &f : m)
    add(f);
  for (GlobalVariable &v : m.globals())
    add(v);
  for (GlobalAlias &a : m.aliases())
    add(a);
  // Address-taken functions: any use other than as the callee of a call.
  for (Function &f : m) {
    if (f.isIntrinsic())
      continue;
    bool taken = llvm::any_of(f.uses(), [](const Use &u) {
      auto *cb = dyn_cast<CallBase>(u.getUser());
      return !cb || !cb->isCallee(&u);
    });
    if (taken)
      os << "A\t" << qualifyRaw(f) << "\t" << typeString(f.getFunctionType()) << "\n";
  }
  return out;
}

void loadSummary(StringRef text, unsigned idx, ModuleInfo &info) {
  SmallVector<StringRef, 0> lines;
  text.split(lines, '\n', -1, false);
  for (StringRef l : lines) {
    auto [tag, rest] = l.split('\t');
    if (tag == "D") {
      auto [flags, name] = rest.split('\t');
      if (flags.size() < 3)
        continue; // a short line: the cache check makes this unreachable
      Def d;
      d.isFunc = flags[0] == 'f';
      d.local = flags[1] == 'l';
      d.importable = flags[2] == 'i';
      d.copyable = flags.size() > 3 && flags[3] == 'o';
      d.qname = localize(name, idx);
      if (flags[2] == 'x')
        info.homeOnly.push_back(d.qname);
      info.defs.push_back(std::move(d));
    } else if (tag == "P") {
      info.pkg = rest.str();
    } else if (tag == "H" && !info.defs.empty()) {
      info.defs.back().hash = rest.str();
    } else if (tag == "R" && !info.defs.empty()) {
      info.defs.back().refs.push_back(localize(rest, idx));
    } else if (tag == "E" && !info.defs.empty()) {
      info.defs.back().typeUses.push_back(rest.str());
    } else if (tag == "C" && !info.defs.empty()) {
      info.defs.back().callTypes.push_back(rest.str());
    } else if (tag == "X") {
      info.extraRoots.push_back(localize(rest, idx));
    } else if (tag == "A") {
      auto [name, type] = rest.split('\t');
      info.addrTaken.push_back({localize(name, idx), type.str()});
    }
  }
}

// A name with no '.' is a C-level symbol (main, marmot_main, functions the
// runtime calls by C name): always a root.
bool isCName(StringRef qname) {
  return !qname.contains('.') && !qname.contains(':') && !qname.starts_with("llvm.");
}

// For MARMOT_MEMLOG: the CPU time of this thread, and the bytes malloc
// has handed out and holds from the system (both 0 where unknown).
double threadCpuMs() {
  timespec ts{};
  clock_gettime(CLOCK_THREAD_CPUTIME_ID, &ts);
  return ts.tv_sec * 1e3 + ts.tv_nsec / 1e6;
}
std::pair<uint64_t, uint64_t> heapStats() {
#if defined(__APPLE__)
  malloc_statistics_t st{};
  malloc_zone_statistics(nullptr, &st);
  return {st.size_in_use, st.size_allocated};
#elif defined(__GLIBC__)
  struct mallinfo2 mi = mallinfo2();
  return {mi.uordblks + mi.hblkhd, mi.arena + mi.hblkhd};
#else
  return {0, 0};
#endif
}

// heapStats(), asked again when at least 20 times as long has passed as malloc
// took to answer (and 20 ms). mallinfo2 walks the free lists of every arena
// under the lock of the arena, which takes over 100 ms in a heap of 2 GB.
std::pair<uint64_t, uint64_t> recentHeapStats() {
  using namespace std::chrono;
  static std::mutex mu;
  static steady_clock::time_point next;
  static std::pair<uint64_t, uint64_t> last;
  std::lock_guard<std::mutex> l(mu);
  if (auto from = steady_clock::now(); from >= next) {
    last = heapStats();
    auto to = steady_clock::now();
    next = to + std::max<steady_clock::duration>(milliseconds(20), 20 * (to - from));
  }
  return last;
}

// The memory the scheduler counts: the heap malloc has in use (what the
// jobs hold), not process memory, which also holds what malloc keeps from
// freed jobs (glibc: 1.95 GB of process memory with 0.82 GB in use, which
// ran tuios -O 2's groups one at a time for 261 s). Process memory where
// malloc cannot say. The watchdog still limits process memory.
uint64_t liveMemory() {
  uint64_t inUse = recentHeapStats().first;
#if defined(__APPLE__)
  // macOS: the watchdog's phys_footprint runs well above the heap in use
  // even after pressure relief (cold tuios -O 2: 3.0 GB with 1.26 GB in
  // use), and it is what the limit kills on, so admit by the larger.
  return std::max(inUse, processMemory());
#else
  return inUse ? inUse : processMemory();
#endif
}

// Whether liveMemory() is over n bytes. Process memory, one short read, answers
// it in most cases: asking malloc for each job took 12% of the CPU time of a
// release build of tuios and held up every thread that wanted memory.
bool liveMemoryOver(uint64_t n) {
#if !defined(__APPLE__)
  if (processMemory() <= n)
    return false;
#endif
  return liveMemory() > n;
}

// Gives what malloc holds from freed memory back to the system after a job.
// glibc keeps freed arenas; the macOS allocator keeps freed pages too, and
// the watchdog's phys_footprint counts them (a cold tuios -O 2 build held
// 4.4 GB with 1 GB in use and passed the 3 GB limit while admission, which
// reads the heap in use, still saw room).
void releaseFreed() {
#if defined(__linux__)
  malloc_trim(0);
#elif defined(__APPLE__)
  malloc_zone_pressure_relief(nullptr, 0);
#endif
}

double msSince(std::chrono::steady_clock::time_point t) {
  return std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - t)
      .count();
}

// The identity of this marmot-backend binary: the linker's build id (ELF
// NT_GNU_BUILD_ID, Mach-O LC_UUID) of the running executable, read once,
// plus the LLVM version (a shared libLLVM is not in the executable's bytes).
// kCacheVersion alone missed code changes: a rebuilt backend reused objects
// of the old one whenever the module text was the same.
const std::string &backendId() {
  static const std::string id = [] {
    std::string out;
#if defined(__APPLE__)
    const auto *h = reinterpret_cast<const mach_header_64 *>(_dyld_get_image_header(0));
    if (h && h->magic == MH_MAGIC_64) {
      const auto *lc = reinterpret_cast<const load_command *>(h + 1);
      for (uint32_t i = 0; i < h->ncmds; ++i) {
        if (lc->cmd == LC_UUID) {
          const auto *u = reinterpret_cast<const uuid_command *>(lc);
          out = toHex(ArrayRef<uint8_t>(u->uuid, sizeof(u->uuid)), true);
          break;
        }
        lc = reinterpret_cast<const load_command *>(reinterpret_cast<const char *>(lc) + lc->cmdsize);
      }
    }
#elif defined(__linux__)
    dl_iterate_phdr(
        [](dl_phdr_info *info, size_t, void *data) -> int {
          // The first object is the executable itself.
          auto &s = *static_cast<std::string *>(data);
          for (int i = 0; i < info->dlpi_phnum && s.empty(); ++i) {
            const ElfW(Phdr) &ph = info->dlpi_phdr[i];
            if (ph.p_type != PT_NOTE)
              continue;
            const char *p = reinterpret_cast<const char *>(info->dlpi_addr + ph.p_vaddr);
            const char *end = p + ph.p_memsz;
            while (p + sizeof(ElfW(Nhdr)) <= end) {
              const auto *n = reinterpret_cast<const ElfW(Nhdr) *>(p);
              const char *name = p + sizeof(*n);
              const char *desc = name + ((n->n_namesz + 3) & ~3u);
              if (desc + n->n_descsz > end)
                break;
              if (n->n_type == NT_GNU_BUILD_ID && n->n_namesz == 4 && std::memcmp(name, "GNU", 4) == 0) {
                s = toHex(ArrayRef<uint8_t>(reinterpret_cast<const uint8_t *>(desc), n->n_descsz), true);
                break;
              }
              p = desc + ((n->n_descsz + 3) & ~3u);
            }
          }
          return 1;
        },
        &out);
#endif
    if (out.empty())
      out = "none";
    return out + "/llvm-" LLVM_VERSION_STRING;
  }();
  return id;
}

// -mcpu=native: the host CPU and every host feature, sorted, so that two
// machines with the same CPU name but different features (virtual machines
// often hide some) do not share objects.
static std::string nativeKey() {
  std::vector<std::string> fs;
  for (auto &kv : sys::getHostCPUFeatures())
    fs.push_back((kv.second ? "+" : "-") + kv.first().str());
  llvm::sort(fs);
  std::string key = sys::getHostCPUName().str();
  for (const std::string &f : fs)
    key += "," + f;
  return key;
}

// The default follows the output target, including cross builds.
bool oneOwnerOn(const CompileOptions &opts, raw_ostream *log = nullptr) {
  // GPU lowering clones the kernel's callees from this module before
  // host optimization. Even a noinline helper needs its device body here.
  if (!opts.gpuArch.empty())
    return false;
  const char *v = std::getenv("MARMOT_ONE_OWNER");
  const bool requested = v && *v ? !strcmp(v, "1") : targetTriple(opts.triple).isOSLinux();
  if (!requested)
    return false;
  // Keep the original definitions when a table depends on object-local
  // records. Use the same decision for the object key and the election.
  auto enabled = [](const char *name) {
    const char *value = std::getenv(name);
    return value && *value == '1';
  };
  if (opts.pclnFragments || enabled("MARMOT_STACKMAPS") || enabled("MARMOT_STACKMAPS_LLVM")) {
    if (log)
      *log << "batch: one owner is off because "
           << (opts.pclnFragments ? "the build requests PC table fragments" : "stack maps are on") << ".\n";
    return false;
  }
  return true;
}

// Everything besides the module's own text that changes what a cache entry
// holds.
std::string fingerprint(const CompileOptions &opts) {
  std::string fp;
  raw_string_ostream os(fp);
  os << kCacheVersion << "|be=" << backendId() << "|O" << opts.optLevel << "|" << int(opts.emit) << "|"
     << "|snc" << opts.stringsNoCopy << "|mf" << opts.mergeFunctions << (opts.race ? "|race" : "") << "|kcs" << opts.keepCallSites << "|" << opts.triple << "|" << opts.cpu
     << (opts.cpu == "native" ? "=" + nativeKey() : std::string()) << "|"
     << opts.features << "|"
     << opts.strings << opts.devirt << opts.boolPack << opts.escape << opts.bce << opts.openDefers
     << opts.initOptNone << opts.wpoImport << opts.wpoClosedWorld << opts.wpoPruneTypes
     << "|loops" << opts.loops.enable
     << opts.loops.parallel << opts.loops.fastFP << opts.loops.remarks
     << opts.loops.versioning << opts.loops.typeAlias << opts.loops.gpu << "|";
  if (opts.rtBitcode)
    os << opts.rtBitcode->fileHash();
  os << "|opts:" << opts.optionKey << "|loopopts:" << loops::cacheKey();
  // Backend switches read from the environment that change objects.
  static const char *const envKey[] = {
#define MARMOT_ENV_KEY(n) #n,
#include "marmot/Driver/EnvSwitches.def"
  };
  for (const char *e : envKey)
    if (const char *v = std::getenv(e)) {
      // Default and explicit graph builds share objects. Both the old
      // analysis (=0) and the cross-check need separate keys.
      if (!strcmp(e, "MARMOT_ESCAPE_GRAPH") && (!*v || !strcmp(v, "1")))
        continue;
      if ((!*v || !strcmp(v, "0")) && (!strcmp(e, "MARMOT_REPARSE_NOVERIFY") ||
                                        !strcmp(e, "MARMOT_REPARSE_NOFAST") ||
                                        !strcmp(e, "MARMOT_REPARSE_BC")))
        continue;
      os << "|" << e << "=" << v;
    }
  os << "|oneowner=" << oneOwnerOn(opts);
  // On by default since the perfcmp gate; objects cached before had it off.
  os << "|parkclear=" << marmotParkClearLinked();
  // Split reach is on by default too: objects cached before had it off.
  os << "|reach=" << splitReachOn();
  // Split name hash too: objects cached before were named by their key.
  os << "|namehash=" << splitNameHashOn();
  // Split associated definitions (a fix): objects cached before lack it.
  os << "|assoc=" << splitAssocOn();
  // Symbol functions in fragments too: fragments cached before had none.
  os << "|symfuncs=" << pcln::symFuncsOn();
  // Only when not the default, so the default keeps its keys.
  if (opts.wpoImportBudget != 400 || !opts.wpoImportTransitive)
    os << "|ib" << opts.wpoImportBudget << "t" << opts.wpoImportTransitive;
  os << "|g" << opts.debugLevel << "|ktc" << opts.keepTailCalls << "|gpu=" << opts.gpuArch << (opts.gpuStrict ? "|gpu-strict" : "")
     << (opts.gpuLibdevice.empty() ? "" : "|gpu-libdevice=" + opts.gpuLibdevice) << "|pgo-gen=" << opts.pgoGen << "|pgo=";
  if (!opts.pgoUse.empty()) {
    if (auto buf = MemoryBuffer::getFile(opts.pgoUse))
      os << hashHex((*buf)->getBuffer());
    else
      os << "missing:" << opts.pgoUse;
  }
  return fp;
}

using EscapeTable = StringMap<std::vector<bool>>;

// The part of the table about the functions module m declares, as text.
std::string restrictTable(const EscapeTable &table, const ModuleInfo &m) {
  std::string out;
  for (auto &[name, nargs] : m.decls) {
    auto it = table.find(name);
    if (it == table.end() || it->second.size() != nargs)
      continue;
    std::string bits;
    for (bool b : it->second)
      bits += b ? '1' : '0';
    if (bits.find('1') == std::string::npos)
      continue;
    out += name + "\t" + bits + "\n";
  }
  return out;
}

// Puts go.noescape on m's declarations as the restricted table says.
void applyTable(mlir::ModuleOp m, StringRef table) {
  StringMap<std::string> t;
  SmallVector<StringRef, 0> lines;
  table.split(lines, '\n', -1, false);
  for (StringRef l : lines) {
    auto [n, bits] = l.split('\t');
    t[n] = bits.str();
  }
  mlir::UnitAttr unit = mlir::UnitAttr::get(m.getContext());
  m.walk([&](mlir::LLVM::LLVMFuncOp f) {
    if (!f.isExternal())
      return;
    auto it = t.find(f.getSymName());
    if (it == t.end() || it->second.size() != f.getNumArguments())
      return;
    for (unsigned a = 0; a < f.getNumArguments(); ++a)
      if (it->second[a] == '1')
        f.setArgAttr(a, "go.noescape", unit);
  });
}

// The summaries of the non-local functions m defines, as "name\tbits" lines.
std::string escapeSummaries(mlir::ModuleOp m) {
  go::summarizeEscapes(m);
  std::string out;
  m.walk([&](mlir::LLVM::LLVMFuncOp f) {
    if (f.isExternal() || f.getLinkage() == mlir::LLVM::Linkage::Internal ||
        f.getLinkage() == mlir::LLVM::Linkage::Private)
      return;
    out += f.getSymName().str() + "\t";
    for (unsigned a = 0; a < f.getNumArguments(); ++a)
      out += f.getArgAttr(a, "go.noescape") ? '1' : '0';
    out += "\n";
  });
  return out;
}

bool writeFile(const std::string &path, StringRef data) {
  std::error_code ec;
  raw_fd_ostream os(path, ec, sys::fs::OF_None);
  if (ec)
    return false;
  os << data;
  os.close();
  if (!os.has_error())
    return true;
  os.clear_error();
  return false;
}

} // namespace

// Links the bodies of the named functions from other modules into m as
// available_externally definitions (inlining only; the source module keeps
// the real definition). imp: source module index -> function names.
// The bitcode imports read from a module: its bitcode without what no
// import uses (importBodies drops the same from it before linking): bodies of
// functions that are not importable and not linkonce or weak, initializers of
// globals that are not linkonce or weak, and appending globals. Every import
// read the whole module again, and its constant data took most of that.
// Declarations stay, even unused ones: the linker merges their visibility
// and unnamed_addr into the importer's definitions. "" if the bitcode does
// not load.
std::string importSource(StringRef bitcode, StringRef name, const StringSet<> &importable) {
  LLVMContext ctx;
  auto mOr = getLazyBitcodeModule(MemoryBufferRef(bitcode, name), ctx);
  if (!mOr) {
    consumeError(mOr.takeError());
    return "";
  }
  Module &src = **mOr;
  // Reducing the bitcode can leave an alias pointing to a declaration.
  // Use the original module and replace aliases before stripping bodies.
  if (!src.alias_empty())
    return "";
  for (Function &f : src)
    if (!f.isDeclaration() && !importable.contains(f.getName()) && !f.hasLinkOnceLinkage() &&
        !f.hasWeakLinkage()) {
      f.deleteBody();
      f.setComdat(nullptr);
      if (f.hasLocalLinkage())
        f.setLinkage(GlobalValue::ExternalLinkage);
    }
  for (GlobalVariable &v : make_early_inc_range(src.globals())) {
    if (v.hasAppendingLinkage()) {
      v.eraseFromParent();
      continue;
    }
    // A local constant (string data, a boxed value) stays defined: a
    // linkonce body linked along may use it, and as a declaration it was an
    // undefined symbol (.str.23) in the importing module. The linker copies
    // it only when a linked body uses it.
    if (!v.isDeclaration() && !v.hasLinkOnceLinkage() && !v.hasWeakLinkage() &&
        !(v.hasLocalLinkage() && v.isConstant())) {
      v.setInitializer(nullptr);
      v.setComdat(nullptr);
      v.setLinkage(GlobalValue::ExternalLinkage);
    }
  }
  if (Error e = src.materializeAll()) {
    consumeError(std::move(e));
    return "";
  }
  std::string out;
  raw_string_ostream os(out);
  WriteBitcodeToFile(src, os);
  return out;
}

// The release batch supplies lazy bitcode modules. The tier 1 worker
// supplies a freshly translated instance module in the same LLVM context.
static bool linkImports(Module &m, const std::map<unsigned, std::set<std::string>> &imp,
                        raw_ostream &es, StringRef in,
                        function_ref<std::unique_ptr<Module>(unsigned)> source) {
  LLVMContext &ctx = m.getContext();
  // One linker for all sources: each new one scanned all of m's types.
  Linker linker(m);
  // Type link entries (marmot_tlinks): every module that defines a copy of
  // a listed descriptor lists it too, as in dev builds. A copy an import
  // links in came without its entry; on ELF the entry is SHF_LINK_ORDER on
  // its own module's copy, so when the linker kept the imported copy, the
  // entry went with the discarded one, reflect found no compiled *T and
  // built a second descriptor (protobuf-go -release on Linux: "types from
  // different scopes"). Entries are added below for such copies.
  auto entryTarget = [](const GlobalVariable &v) -> const GlobalVariable * {
    if (!v.hasInitializer() || !v.getSection().contains("marmot_tlinks"))
      return nullptr;
    return dyn_cast<GlobalVariable>(v.getInitializer()->stripPointerCasts());
  };
  StringSet<> listed; // descriptors m's entries name
  std::string tlinkSection;
  for (GlobalVariable &v : m.globals())
    if (const GlobalVariable *t = entryTarget(v)) {
      listed.insert(t->getName());
      tlinkSection = v.getSection().str();
    }
  std::vector<std::string> wanted; // descriptors the sources list
  for (auto &[si, names] : imp) {
    auto src = source(si);
    if (!src)
      return false;
    if (!src->alias_empty()) {
      // Aliases have no declaration form. Materialize all users before
      // replacing the alias, including uses in as yet unread bodies.
      if (Error e = src->materializeAll()) {
        es << in << ": " << toString(std::move(e)) << "\n";
        return false;
      }
      for (GlobalAlias &a : make_early_inc_range(src->aliases())) {
        convertToDeclaration(a);
        a.eraseFromParent();
      }
    }
    for (GlobalVariable &v : src->globals())
      if (const GlobalVariable *t = entryTarget(v)) {
        wanted.push_back(t->getName().str());
        if (tlinkSection.empty())
          tlinkSection = v.getSection().str();
      }
    // Keep linkonce/weak definitions: an imported body may use one that only
    // the source module defines, and the source module may drop its copy.
    // The linker copies only those that are needed.
    for (Function &f : *src)
      if (!f.isDeclaration() && !names.count(f.getName().str()) &&
          !f.hasLinkOnceLinkage() && !f.hasWeakLinkage()) {
        f.deleteBody();
        f.setComdat(nullptr);
        if (f.hasLocalLinkage())
          f.setLinkage(GlobalValue::ExternalLinkage);
      }
    for (GlobalVariable &v : make_early_inc_range(src->globals())) {
      if (v.hasAppendingLinkage()) {
        v.eraseFromParent();
        continue;
      }
      // A local constant stays defined, as in importSource: a linkonce body
      // linked along may use it.
      if (!v.isDeclaration() && !v.hasLinkOnceLinkage() && !v.hasWeakLinkage() &&
          !(v.hasLocalLinkage() && v.isConstant())) {
        v.setInitializer(nullptr);
        v.setComdat(nullptr);
        v.setLinkage(GlobalValue::ExternalLinkage);
      }
    }
    // The linker reads the bodies it links (the imported functions and the
    // linkonce/weak definitions they use) from the lazy module; reading all
    // of them first took most of the import time.
    if (linker.linkInModule(std::move(src), Linker::Flags::LinkOnlyNeeded)) {
      es << in << ": cross-module import failed\n";
      return false;
    }
    for (const std::string &n : names)
      if (Function *f = m.getFunction(n); f && !f->isDeclaration())
        f->setLinkage(GlobalValue::AvailableExternallyLinkage);
  }
  if (!splitAssocOn())
    return true;
  SmallVector<GlobalValue *, 8> added;
  const bool elf = Triple(m.getTargetTriple()).isOSBinFormatELF();
  for (const std::string &n : wanted) {
    GlobalVariable *d = m.getGlobalVariable(n, /*AllowInternal=*/true);
    if (!d || d->isDeclaration() || !listed.insert(n).second)
      continue;
    auto *e = new GlobalVariable(m, PointerType::get(ctx, 0), /*isConstant=*/true,
                                 GlobalValue::InternalLinkage, d, "marmot.tlink.import");
    e->setSection(tlinkSection);
    e->setAlignment(Align(8));
    if (elf)
      e->setMetadata(LLVMContext::MD_associated, MDNode::get(ctx, ValueAsMetadata::get(d)));
    added.push_back(e);
  }
  if (!added.empty())
    appendToCompilerUsed(m, added);
  return true;
}

// source(si) is the bitcode of module si to read (importSource).
bool importBodies(Module &m, const std::map<unsigned, std::set<std::string>> &imp,
                  std::vector<ModuleInfo> &mods, LLVMContext &ctx, raw_ostream &es,
                  StringRef in, function_ref<StringRef(unsigned)> source) {
  return linkImports(m, imp, es, in, [&](unsigned si) -> std::unique_ptr<Module> {
    auto src = getLazyBitcodeModule(MemoryBufferRef(source(si), mods[si].job.in), ctx);
    if (!src) {
      es << in << ": " << toString(src.takeError()) << "\n";
      return nullptr;
    }
    // LinkOnlyNeeded can satisfy an existing declaration while importing
    // an unrelated function. Make linkImports drop these definitions like
    // other external symbols outside the import list, even on the fallback
    // path that reads the original bitcode.
    for (const std::string &name : mods[si].homeOnly)
      if (auto *gv = (*src)->getNamedValue(name))
        gv->setLinkage(GlobalValue::ExternalLinkage);
    return std::move(*src);
  });
}

// Large modules (dev batch, -split-large N): a module above N instructions
// is split into K function groups that are optimized and emitted in
// parallel and cached one by one. Local symbols become hidden external
// symbols with a suffix that is stable for the module (so other groups can
// reference them and two modules never clash); every definition goes to the
// group given by a hash of its name, so an edit changes few groups; small
// callees from other groups are copied in available_externally, so inlining
// across groups stays. linkonce/weak definitions go to every group that may
// use them (the linker keeps one). Appending globals (constructors, used)
// stay in group 0. Returns the groups as bitcode. A group's cache key is its
// bitcode: exact, and stable across edits elsewhere in the module because
// unused declarations are dropped and no location refers to the input .mlir
// (parseFile), so metadata numbering inside an unchanged group stays the same.
bool splitReachOn() {
  static const bool on = [] {
    const char *e = std::getenv("MARMOT_SPLIT_REACH");
    return !(e && *e == '0');
  }();
  return on;
}
// On by default since the perfcmp gate; MARMOT_SPLIT_NAMEHASH=0 names a
// module without an external definition by its cache key again.
// On by default (a fix); MARMOT_SPLIT_ASSOC=0 copies definitions named by
// !associated into every group again (splitModule), for the perfcmp.
bool splitAssocOn() {
  static const bool on = [] {
    const char *e = std::getenv("MARMOT_SPLIT_ASSOC");
    return !(e && *e == '0');
  }();
  return on;
}
bool splitNameHashOn() {
  static const bool on = [] {
    const char *e = std::getenv("MARMOT_SPLIT_NAMEHASH");
    return !(e && *e == '0');
  }();
  return on;
}

// The optimizer can discard a linkonce definition. Elect the first group
// before optimization and make its definition non-discardable, even if only
// a later group will call it. Import and split both introduce new copies.
struct OwnerDef {
  std::string name, contract;
  bool needsBody = false;
  enum Role { Unchanged, Owner, Import } role = Unchanged;
};

std::vector<OwnerDef> ownerDefs(const Module &m) {
  std::vector<OwnerDef> defs;
  for (const Function &f : m) {
    if (f.isDeclarationForLinker() || f.hasLocalLinkage())
      continue;
    OwnerDef &d = defs.emplace_back();
    d.name = f.getName().str();
    // An empty contract vetoes the name in every group. Never separate
    // a function from its alias, block addresses or comdat companions.
    if (!(f.hasLinkOnceODRLinkage() || f.hasWeakODRLinkage()) || !m.alias_empty() ||
        f.hasComdat() || f.hasSection() || f.hasPersonalityFn() ||
        llvm::any_of(f, [](const BasicBlock &bb) { return bb.hasAddressTaken(); }))
      continue;
    // A direct-only function may disappear from every caller. Forcing
    // those definitions to survive changes the inliner's cost decisions.
    d.needsBody = f.hasAddressTaken() || f.hasFnAttribute(Attribute::NoInline);
    raw_string_ostream os(d.contract);
    os << f.getCallingConv() << '/' << f.getAddressSpace() << '/' << f.getVisibility()
       << '/' << f.getDLLStorageClass() << '/' << f.isDSOLocal() << '/';
    f.getFunctionType()->print(os);
    f.getAttributes().print(os);
  }
  return defs;
}

struct OwnerPlan {
  struct Choice {
    const OwnerDef *first = nullptr;
    bool repeated = false, excluded = false, needsBody = false;
  };
  StringMap<Choice> names;

  // Called in link order. Record the decisions before scheduling by size.
  void add(const std::vector<OwnerDef> &defs) {
    for (const OwnerDef &d : defs) {
      Choice &c = names[d.name];
      c.needsBody |= d.needsBody;
      if (!c.first)
        c.first = &d;
      else if (d.contract.empty() || d.contract != c.first->contract)
        c.excluded = true;
      else
        c.repeated = true;
    }
  }

  // Only local decisions affect the object. A third copy in another group
  // does not invalidate either the winner or an existing importer.
  std::string assign(StringRef base, std::vector<OwnerDef> &defs) const {
    std::string k = base.str();
    raw_string_ostream os(k);
    for (OwnerDef &d : defs) {
      const Choice &c = names.find(d.name)->second;
      if (c.repeated && !c.excluded && c.needsBody) {
        d.role = &d == c.first ? OwnerDef::Owner : OwnerDef::Import;
        os << (d.role == OwnerDef::Owner ? 'W' : 'I') << d.name.size() << ':' << d.name;
      }
    }
    return hashHex(k);
  }

  static void apply(Module &m, const std::vector<OwnerDef> &defs) {
    for (const OwnerDef &d : defs) {
      if (d.role == OwnerDef::Unchanged)
        continue;
      Function &f = *m.getFunction(d.name);
      if (d.role == OwnerDef::Owner) {
        f.setLinkage(GlobalValue::WeakODRLinkage);
        continue;
      }
      // Wrappers referenced only from constant tables (notably reflectcall)
      // have no direct call to inline. Keep the declaration's own attributes.
      // Size alone cannot rule out inlining.
      bool tableOnly = llvm::all_of(f.users(), [](const User *u) {
        return isa<Constant>(u) && !isa<ConstantExpr>(u);
      });
      if (f.hasFnAttribute(Attribute::NoInline) ||
          (tableOnly && !f.hasFnAttribute(Attribute::AlwaysInline)))
        f.deleteBody();
      else
        f.setLinkage(GlobalValue::AvailableExternallyLinkage);
    }
  }
};

// byCalls (-split-adapt): functions are grouped by call graph instead of by
// name hash (clusterByCalls), so a caller and the callees the inliner would
// take stay in one group.
// pkg (name hash): the module's Go package, which tells apart
// two packages whose modules define the same names with the same code.
// groupCopies (MARMOT_MEMLOG): per group, the instructions of the bodies
// copied in from other groups as available_externally.
std::vector<std::string> splitModule(Module &m, unsigned k, StringRef fallback, bool byCalls = false,
                                     StringRef pkg = "",
                                     std::vector<unsigned long long> *groupCopies = nullptr,
                                     std::vector<std::vector<OwnerDef>> *owners = nullptr) {
  // Stable suffix: the smallest strong external definition of the module
  // (a symbol only this module defines).
  std::string anchor;
  for (GlobalValue &gv : m.global_values())
    if (!gv.isDeclaration() && gv.hasExternalLinkage() && gv.hasName() &&
        (anchor.empty() || gv.getName() < anchor))
      anchor = gv.getName().str();
  // Name hash (on unless MARMOT_SPLIT_NAMEHASH=0): a module without one (most modules under
  // -wpo, after internalization) is named by the sorted names of what it
  // defines, so the suffix follows the code alone. The fallback (the
  // module's cache key) holds the options, the env switches and the root
  // path: with it a key-only change renamed every local symbol, moved
  // globals between groups and changed the layout (tuios -O 2, t12).
  if (anchor.empty() && splitNameHashOn()) {
    std::vector<std::string> names;
    for (GlobalValue &gv : m.global_values())
      if (!gv.isDeclaration() && gv.hasName() && !gv.getName().starts_with("."))
        names.push_back(gv.getName().str());
    std::sort(names.begin(), names.end());
    // The structural hash (code and constants, no names, no debug info)
    // tells apart two modules that define the same names with other
    // bodies. Object names (m046.o) are no help: split parts are numbered
    // in the order they finish.
    anchor = pkg.str() + "\n" + std::to_string(StructuralHash(m, /*DetailedHash=*/true)) + "\n";
    for (const std::string &n : names)
      anchor += n + "\n";
  }
  if (anchor.empty())
    anchor = fallback.str();
  std::string suffix = ".g" + hashHex(anchor).substr(0, 8);
  // Local constants (string literals, boxed values) are numbered in emission
  // order (.str.302, .box.507): one more or less renumbers the rest and
  // changes every group that uses them. Name them by their contents instead.
  // unnamed_addr constants with equal contents become one; others keep their
  // identity and get the ordinal among equal contents. Data arrays first,
  // then constants that refer to other globals (printed after those have
  // their final names).
  {
    std::map<std::string, GlobalVariable *> merged;
    std::map<std::string, unsigned> seen;
    auto canon = [&](GlobalVariable &v, const std::string &content) {
      std::string key = typeString(v.getValueType()) + "|" +
                        std::to_string(v.getAlign() ? v.getAlign()->value() : 0) + "|" + content;
      if (v.hasGlobalUnnamedAddr()) {
        auto [it, fresh] = merged.try_emplace(key, &v);
        if (!fresh) {
          v.replaceAllUsesWith(it->second);
          return false; // erase v
        }
        v.setName(".k" + hashHex(key).substr(0, 16));
      } else {
        unsigned n = seen[key]++;
        v.setName(".k" + hashHex(key).substr(0, 16) + "." + std::to_string(n));
      }
      return true;
    };
    auto eligible = [](GlobalVariable &v) {
      return v.hasLocalLinkage() && v.isConstant() && v.hasInitializer() && !v.hasSection() &&
             !v.isThreadLocal();
    };
    SmallVector<GlobalVariable *, 0> dead;
    for (GlobalVariable &v : m.globals())
      if (eligible(v))
        if (auto *cds = dyn_cast<ConstantDataSequential>(v.getInitializer()))
          if (!canon(v, "d" + cds->getRawDataValues().str()))
            dead.push_back(&v);
    for (GlobalVariable *v : dead)
      v->eraseFromParent();
    dead.clear();
    SmallVector<GlobalVariable *, 0> rest;
    for (GlobalVariable &v : m.globals())
      if (eligible(v) && !isa<ConstantDataSequential>(v.getInitializer()))
        rest.push_back(&v);
    for (GlobalVariable *v : rest) {
      std::string text;
      raw_string_ostream os(text);
      os << "c";
      v->getInitializer()->print(os);
      if (!canon(*v, text))
        dead.push_back(v);
    }
    for (GlobalVariable *v : dead)
      v->eraseFromParent();
  }
  DenseSet<const GlobalValue *> wasLocal; // byCalls: local before the split
  for (GlobalValue &gv : m.global_values()) {
    if (gv.isDeclaration() || !gv.hasLocalLinkage())
      continue;
    if (auto *v = dyn_cast<GlobalVariable>(&gv); v && v->hasAppendingLinkage())
      continue;
    if (byCalls && !gv.hasComdat())
      wasLocal.insert(&gv);
    gv.setName((gv.hasName() ? gv.getName().str() : std::string("anon")) + suffix);
    gv.setLinkage(GlobalValue::ExternalLinkage);
    gv.setVisibility(GlobalValue::HiddenVisibility);
    gv.setDSOLocal(true);
  }
  // A global with !associated (ELF marmot_tlinks and marmot_gcvars records)
  // goes to the group of what it is associated with: SHF_LINK_ORDER needs
  // that symbol defined in the same object, and in another group the
  // metadata pointed at nothing and failed verification.
  auto homeOf = [](const GlobalValue &gv) -> const GlobalValue & {
    if (auto *v = dyn_cast<GlobalVariable>(&gv))
      if (MDNode *md = v->getMetadata(LLVMContext::MD_associated); md && md->getNumOperands() == 1)
        if (auto *vam = dyn_cast_or_null<ValueAsMetadata>(md->getOperand(0)))
          if (auto *t = dyn_cast<GlobalValue>(vam->getValue()->stripPointerCasts()))
            return *t;
    return gv;
  };
  DenseMap<const GlobalValue *, unsigned> cluster; // byCalls: function -> group
  auto groupOf = [&](const GlobalValue &gv) {
    const GlobalValue &h = homeOf(gv);
    if (auto it = cluster.find(&h); it != cluster.end())
      return it->second;
    return unsigned(xxh3_64bits(h.getName()) % k);
  };
  // A definition that an ELF record names by !associated (a type link entry
  // in marmot_tlinks, a scan record in marmot_gcvars) lives in one group,
  // the record's: SHF_LINK_ORDER ties the record to that object's copy, and of linkonce copies in several groups the linker
  // keeps one, so the entry went with a discarded copy whenever another
  // group's copy won. reflect then found no compiled *T and built a second
  // descriptor (protobuf-go -release on Linux: "types from different
  // scopes"). Mach-O's live_support follows the kept copy. weak_odr: the
  // other groups declare it, so it must not be dropped in its own. (Scan
  // records name external package variables and private objects today,
  // which are not copied; the rule covers them all the same.)
  DenseSet<const GlobalValue *> typeLinked;
  for (GlobalVariable &v : m.globals()) {
    if (!splitAssocOn())
      break;
    if (MDNode *md = v.getMetadata(LLVMContext::MD_associated); md && md->getNumOperands() == 1)
      if (auto *vam = dyn_cast_or_null<ValueAsMetadata>(md->getOperand(0)))
        if (auto *t = dyn_cast<GlobalObject>(vam->getValue()->stripPointerCasts()); t && !t->isDeclaration()) {
          if (t->hasLinkOnceLinkage())
            t->setLinkage(t->hasLinkOnceODRLinkage() ? GlobalValue::WeakODRLinkage : GlobalValue::WeakAnyLinkage);
          typeLinked.insert(t);
        }
  }
  auto copyable = [&typeLinked](const GlobalValue &gv) {
    return (gv.hasLinkOnceLinkage() || gv.hasWeakLinkage() ||
            gv.hasAvailableExternallyLinkage()) && !typeLinked.contains(&gv);
  };
  auto small = [](const Function &f) {
    return !f.isDeclaration() && f.getInstructionCount() <= kImportLimit &&
           !f.hasFnAttribute(Attribute::NoInline) &&
           !f.hasFnAttribute(Attribute::OptimizeNone) && !f.getFunctionType()->isVarArg();
  };
  // byCalls: union the functions of the module along call edges whose callee
  // the inliner may take (one caller, or at most kClusterCallee
  // instructions), single-caller edges first, then smaller callees, while a
  // cluster stays within its share of the module (total / k). The clusters
  // go to the least loaded group, largest first. Every order is by size and
  // name, so the groups depend only on the module.
  if (byCalls) {
    constexpr unsigned kClusterCallee = 150;
    std::vector<Function *> fns;
    DenseMap<const Function *, unsigned> idx;
    for (Function &f : m)
      if (!f.isDeclaration() && !copyable(f)) {
        idx[&f] = fns.size();
        fns.push_back(&f);
      }
    unsigned nf = fns.size();
    std::vector<unsigned> parent(nf), callers(nf);
    std::vector<uint64_t> size(nf);
    uint64_t total = 0;
    for (unsigned i = 0; i < nf; ++i) {
      parent[i] = i;
      size[i] = std::max(1u, fns[i]->getInstructionCount());
      total += size[i];
    }
    std::vector<std::pair<unsigned, unsigned>> edges;
    DenseSet<std::pair<unsigned, unsigned>> seenEdge;
    for (unsigned i = 0; i < nf; ++i)
      for (const BasicBlock &bb : *fns[i])
        for (const Instruction &inst : bb)
          if (auto *cb = dyn_cast<CallBase>(&inst))
            if (auto *c = cb->getCalledFunction())
              if (auto it = idx.find(c); it != idx.end() && it->second != i &&
                                         seenEdge.insert({i, it->second}).second) {
                edges.push_back({i, it->second});
                ++callers[it->second];
              }
    auto inlinable = [&](unsigned j) {
      return !fns[j]->hasFnAttribute(Attribute::NoInline) &&
             !fns[j]->hasFnAttribute(Attribute::OptimizeNone) &&
             (callers[j] == 1 || size[j] <= kClusterCallee);
    };
    llvm::erase_if(edges, [&](const std::pair<unsigned, unsigned> &e) { return !inlinable(e.second); });
    llvm::sort(edges, [&](const auto &a, const auto &b) {
      auto key = [&](const std::pair<unsigned, unsigned> &e) {
        return std::make_tuple(callers[e.second] == 1 ? 0 : 1, size[e.second], fns[e.second]->getName(),
                               fns[e.first]->getName());
      };
      return key(a) < key(b);
    });
    std::function<unsigned(unsigned)> find = [&](unsigned x) {
      while (parent[x] != x)
        x = parent[x] = parent[parent[x]];
      return x;
    };
    std::vector<uint64_t> csize = size;
    uint64_t cap = std::max<uint64_t>(1, (total + k - 1) / k);
    // The channel and scheduler core of the runtime goes to one cluster
    // whatever its size: its functions call each other on every channel
    // operation, and cut apart they lost inlining (pingpong -release 5%
    // slower). Local names carry the split suffix, so prefixes match.
    static const char *const kCorePrefixes[] = {
        "runtime.chan",      "runtime.(*hchan)",   "runtime.(*waitq)",  "runtime.select",
        "runtime.gopark",    "runtime.goready",    "runtime.notify",    "runtime.recv",
        "runtime.send",      "runtime.canSpin",    "runtime.acquireSudog", "runtime.releaseSudog",
        "runtime.typedmem",  "runtime.lock",       "runtime.unlock",    "runtime.memmove",
        "runtime.memclr",    "runtime.closechan",  "runtime.makechan",  "runtime.malloc",
        "runtime.newobject", "runtime.makeslice",  "runtime.growslice", "runtime.newproc",
        "runtime.rawstring", "runtime.slicebytetostring", "runtime.concatstring", "runtime.slicecopy",
        "runtime.memcmp",    "runtime.cmpstring"};
    int core = -1;
    for (unsigned i = 0; i < nf; ++i) {
      StringRef name = fns[i]->getName();
      if (!llvm::any_of(kCorePrefixes, [&](const char *p) { return name.starts_with(p); }))
        continue;
      if (core < 0) {
        core = int(i);
        continue;
      }
      unsigned ra = find(unsigned(core)), rb = find(i);
      if (ra == rb)
        continue;
      if (fns[rb]->getName() < fns[ra]->getName())
        std::swap(ra, rb);
      parent[rb] = ra;
      csize[ra] += csize[rb];
      core = int(ra);
    }
    for (auto [a, b] : edges) {
      unsigned ra = find(a), rb = find(b);
      if (ra == rb || csize[ra] + csize[rb] > cap)
        continue;
      if (fns[rb]->getName() < fns[ra]->getName())
        std::swap(ra, rb); // the root is the member with the smallest name
      parent[rb] = ra;
      csize[ra] += csize[rb];
    }
    std::vector<unsigned> roots;
    DenseMap<unsigned, SmallVector<unsigned, 8>> members;
    for (unsigned i = 0; i < nf; ++i) {
      unsigned r = find(i);
      auto &v = members[r];
      if (v.empty())
        roots.push_back(r);
      v.push_back(i);
    }
    llvm::sort(roots, [&](unsigned a, unsigned b) {
      return csize[a] != csize[b] ? csize[a] > csize[b] : fns[a]->getName() < fns[b]->getName();
    });
    std::vector<uint64_t> load(k, 0);
    for (unsigned r : roots) {
      unsigned g = unsigned(std::min_element(load.begin(), load.end()) - load.begin());
      load[g] += csize[r];
      for (unsigned i : members[r])
        cluster[fns[i]] = g;
    }
  }
  // Small callees of each group's functions, two levels deep.
  std::vector<DenseSet<const GlobalValue *>> imports(k);
  for (Function &f : m) {
    if (f.isDeclaration() || copyable(f))
      continue;
    unsigned g = groupOf(f);
    SmallVector<const Function *, 16> work{&f};
    for (unsigned depth = 0; depth < 2 && !work.empty(); ++depth) {
      SmallVector<const Function *, 16> next;
      for (const Function *w : work)
        for (const BasicBlock &bb : *w)
          for (const Instruction &inst : bb)
            if (auto *cb = dyn_cast<CallBase>(&inst))
              if (auto *c = cb->getCalledFunction();
                  c && small(*c) && !copyable(*c) && groupOf(*c) != g &&
                  imports[g].insert(c).second)
                next.push_back(c);
      work = std::move(next);
    }
  }
  // Split reach (on by default, MARMOT_SPLIT_REACH=0 turns it off): the copyable (linkonce, weak,
  // available_externally) definitions each group reaches from what it
  // defines and imports, through code, initializers and other copyable
  // definitions. Only those are cloned into the group; without the switch
  // every group gets all of them (tuios -release: 19% of the optimizer's
  // input instructions). Weak definitions cannot be dropped, so group 0
  // keeps every one; it also holds the appending arrays and what they list.
  // A comdat goes whole.
  // byCalls: a symbol that was local and that nothing outside its group
  // uses (no user in another group, no imported or copyable user, not
  // imported itself) becomes internal again in its group. As a hidden
  // external symbol the inliner treated it as callable from elsewhere: a
  // single-caller callee lost the last-call bonus, and runtime.chanrecv no
  // longer inlined chanrecvBuf although both were in one group.
  DenseSet<const GlobalValue *> keepLocal;
  if (byCalls) {
    DenseSet<const GlobalValue *> imported;
    for (const auto &s : imports)
      for (const GlobalValue *gv : s)
        imported.insert(gv);
    for (const GlobalValue *gv : wasLocal) {
      if (copyable(*gv) || imported.contains(gv))
        continue;
      unsigned home = groupOf(*gv);
      bool ok = true;
      SmallVector<const User *, 16> work(gv->user_begin(), gv->user_end());
      DenseSet<const User *> seenUser;
      while (ok && !work.empty()) {
        const User *u = work.pop_back_val();
        if (!seenUser.insert(u).second)
          continue;
        const GlobalValue *owner = nullptr;
        if (auto *inst = dyn_cast<Instruction>(u))
          owner = inst->getFunction();
        else if (auto *ug = dyn_cast<GlobalValue>(u))
          owner = ug;
        else if (isa<Constant>(u)) {
          for (const User *uu : u->users())
            work.push_back(uu);
          continue;
        }
        auto *ov = dyn_cast_or_null<GlobalVariable>(owner);
        if (!owner || isa<GlobalAlias>(owner) || copyable(*owner) || imported.contains(owner) ||
            (ov && ov->hasAppendingLinkage()) || groupOf(*owner) != home)
          ok = false;
      }
      if (ok)
        keepLocal.insert(gv);
    }
  }
  // byCalls: a group gets only the copyable definitions it reaches, as with
  // MARMOT_SPLIT_REACH (the runtime's available_externally bodies are
  // linked in before the split, and each group needs few of them).
  const bool byReach = splitReachOn() || byCalls;
  DenseMap<const GlobalValue *, SmallVector<const GlobalValue *, 4>> refs;
  if (byReach) {
    DenseSet<const Constant *> seen;
    SmallVector<const GlobalValue *, 4> *cur = nullptr;
    std::function<void(const Value *)> walk = [&](const Value *v) {
      if (auto *gv = dyn_cast<GlobalValue>(v)) {
        cur->push_back(gv);
        return;
      }
      auto *c = dyn_cast<Constant>(v);
      if (!c || isa<ConstantData>(c) || !seen.insert(c).second)
        return;
      for (const Use &u : c->operands())
        walk(u.get());
    };
    for (const GlobalValue &gv : m.global_values()) {
      if (gv.isDeclaration())
        continue;
      seen.clear();
      cur = &refs[&gv];
      if (auto *f = dyn_cast<Function>(&gv)) {
        for (const BasicBlock &bb : *f)
          for (const Instruction &inst : bb)
            for (const Use &u : inst.operands())
              walk(u.get());
        if (f->hasPersonalityFn())
          walk(f->getPersonalityFn());
        if (f->hasPrefixData())
          walk(f->getPrefixData());
        if (f->hasPrologueData())
          walk(f->getPrologueData());
      } else if (auto *v = dyn_cast<GlobalVariable>(&gv)) {
        if (v->hasInitializer())
          walk(v->getInitializer());
      } else if (auto *a = dyn_cast<GlobalAlias>(&gv)) {
        walk(a->getAliasee());
      }
    }
  }
  DenseMap<const Comdat *, SmallVector<const GlobalValue *, 2>> comdats;
  for (const GlobalValue &gv : m.global_values())
    if (byReach && !gv.isDeclaration() && copyable(gv))
      if (const Comdat *c = gv.getComdat())
        comdats[c].push_back(&gv);
  std::vector<DenseSet<const GlobalValue *>> reach(k);
  for (unsigned g = 0; byReach && g < k; ++g) {
    SmallVector<const GlobalValue *, 64> work;
    auto add = [&](const GlobalValue *gv) {
      if (!gv->isDeclaration() && copyable(*gv) && reach[g].insert(gv).second)
        work.push_back(gv);
    };
    for (const GlobalValue &gv : m.global_values()) {
      if (gv.isDeclaration())
        continue;
      auto *v = dyn_cast<GlobalVariable>(&gv);
      bool appending = v && v->hasAppendingLinkage();
      if (appending ? g == 0 : !copyable(gv) && groupOf(gv) == g)
        for (const GlobalValue *r : refs[&gv])
          add(r);
      if (g == 0 && gv.hasWeakLinkage())
        add(&gv);
    }
    for (const GlobalValue *gv : imports[g])
      for (const GlobalValue *r : refs[gv])
        add(r);
    while (!work.empty()) {
      const GlobalValue *gv = work.pop_back_val();
      for (const GlobalValue *r : refs[gv])
        add(r);
      if (const Comdat *c = gv->getComdat())
        for (const GlobalValue *o : comdats[c])
          add(o);
    }
  }
  std::vector<std::string> out(k);
  for (unsigned g = 0; g < k; ++g) {
    ValueToValueMapTy vmap;
    // The appending arrays (llvm.used, llvm.compiler.used, llvm.global_ctors)
    // go whole to group 0, beside every linkonce copy: by its name's hash a
    // used list landed in another group, where it is dropped below, and the
    // linkonce_odr functions only it kept (thunks the front end lists there)
    // were deleted from every group.
    if (groupCopies && groupCopies->size() < k)
      groupCopies->resize(k, 0);
    std::unique_ptr<Module> part = CloneModule(m, vmap, [&](const GlobalValue *gv) {
      if (auto *v = dyn_cast<GlobalVariable>(gv); v && v->hasAppendingLinkage())
        return g == 0;
      if (copyable(*gv))
        return !byReach || reach[g].contains(gv);
      return groupOf(*gv) == g || imports[g].contains(gv);
    });
    for (const GlobalValue *gv : imports[g])
      if (auto *f = dyn_cast<Function>(vmap[gv]); f && !f->isDeclaration()) {
        if (groupCopies && !f->hasAvailableExternallyLinkage())
          (*groupCopies)[g] += f->getInstructionCount();
        f->setLinkage(GlobalValue::AvailableExternallyLinkage);
        f->setVisibility(GlobalValue::DefaultVisibility);
      }
    for (const GlobalValue *gv : keepLocal)
      if (groupOf(*gv) == g)
        if (auto *ng = dyn_cast_or_null<GlobalValue>(vmap.lookup(gv)); ng && !ng->isDeclaration()) {
          ng->setVisibility(GlobalValue::DefaultVisibility);
          ng->setLinkage(GlobalValue::InternalLinkage);
        }
    if (g != 0)
      for (GlobalVariable &v : make_early_inc_range(part->globals()))
        if (v.hasAppendingLinkage())
          v.eraseFromParent();
    // The key of a group is its bitcode: no temporary paths in it.
    // Declarations nothing in the group uses would make every group depend
    // on every function of the module (a new function changes all keys).
    for (Function &f : make_early_inc_range(*part))
      if (f.isDeclaration() && f.use_empty() && !f.isIntrinsic())
        f.eraseFromParent();
    for (GlobalVariable &v : make_early_inc_range(part->globals()))
      if (v.isDeclaration() && v.use_empty())
        v.eraseFromParent();
    // An association whose target this group does not define (a copyable
    // target, or one the group lost) is dropped: the record then stays
    // whatever --gc-sections does with its section, as without the metadata.
    for (GlobalVariable &v : part->globals())
      if (MDNode *md = v.getMetadata(LLVMContext::MD_associated)) {
        auto *vam = md->getNumOperands() == 1 ? dyn_cast_or_null<ValueAsMetadata>(md->getOperand(0)) : nullptr;
        auto *t = vam ? dyn_cast<GlobalObject>(vam->getValue()->stripPointerCasts()) : nullptr;
        if (!t || t->isDeclaration())
          v.setMetadata(LLVMContext::MD_associated, nullptr);
      }
    if (owners)
      owners->push_back(ownerDefs(*part));
    part->setModuleIdentifier("");
    part->setSourceFileName("");
    raw_string_ostream os(out[g]);
    WriteBitcodeToFile(*part, os);
  }
  return out;
}

// -tier0 (dev): each module on its own, in one pass, started as its job
// arrives. tier0 compiles what it supports into OUT; LLVM -O0 compiles the
// functions it leaves into OUT.1.o (both listed in OUT.parts). No escape
// rounds, summaries, bitcode or splitting: at -O0 none of them changes the
// code.
// hasGpuKernel: a kernel func of a -gpu build (internal/codegen/gpukernel.go)
// is in m. lowerGpuKernels works on LLVM IR, so tier0 leaves such a module to
// LLVM -O0.
static bool hasGpuKernel(mlir::ModuleOp m) {
  bool found = false;
  m.walk([&](mlir::LLVM::LLVMFuncOp f) {
    if (mlir::ArrayAttr pass = f.getPassthroughAttr())
      for (mlir::Attribute a : pass)
        if (auto kv = mlir::dyn_cast<mlir::ArrayAttr>(a); kv && !kv.empty())
          if (auto s = mlir::dyn_cast<mlir::StringAttr>(kv[0]); s && s.getValue() == "marmot-gpu-kernel")
            found = true;
    return found ? mlir::WalkResult::interrupt() : mlir::WalkResult::advance();
  });
  return found;
}

bool compileTier0(const std::function<bool(WpoJob &)> &next, const CompileOptions &opts,
                  unsigned threads, const std::string &cacheDir, PhaseTimes &total,
                  WpoStats &stats, raw_ostream &errs) {
  Cache cache(cacheDir);
  struct EvictAtEnd {
    Cache &c;
    ~EvictAtEnd() { c.evict(); }
  } evictAtEnd{cache};
  bool cacheObjects = cache.enabled() && opts.emit == Emit::Obj;
  const std::string fp = fingerprint(opts);
  std::mutex mu;
  bool ok = true;
  // The pc table fragment of an object made by LLVM: OUT.pcln, cached with
  // the object. A failure only costs the table lines of the object.
  auto fragment = [&](const std::string &out, StringRef obj, const std::string &key) {
    if (!opts.pclnFragments || opts.prepareOnly || opts.emit != Emit::Obj)
      return;
    std::optional<std::string> f = cacheObjects ? cache.get(key, "pcln") : std::nullopt;
    if (!f) {
      std::string text, err;
      if (!pcln::makeFragment(MemoryBufferRef(obj, out), 3, text, err)) {
        std::lock_guard<std::mutex> lock(mu);
        errs << "marmot-backend: warning: " << out << ": no pc table fragment: " << err << "\n";
        return;
      }
      if (cacheObjects)
        cache.put(key, "pcln", text);
      f = std::move(text);
    }
    if (!writeFile(out + ".pcln", *f)) {
      std::lock_guard<std::mutex> lock(mu);
      errs << "marmot-backend: warning: " << out << ".pcln: cannot write\n";
    }
  };
  // Memory: a parsed and lowered module peaks at 8 to 14 times its text
  // (measured), plus what the allocator keeps across threads, and largest
  // first starts the biggest modules together (11 at once passed 3 GB on
  // cmd/marmot). A job parses only when the text of the jobs in flight plus
  // its own fits in a thirty-second of the memory limit; one job always
  // runs.
  uint64_t textBudget = 3072ull << 20;
  if (const char *e = std::getenv("MARMOT_MAX_MEM_MB"))
    textBudget = std::strtoull(e, nullptr, 10) << 20;
  textBudget = textBudget ? textBudget / 32 : UINT64_MAX;
  std::mutex admitMu;
  std::condition_variable admitCv;
  uint64_t inFlight = 0;
  struct Admit {
    std::mutex &mu;
    std::condition_variable &cv;
    uint64_t &inFlight;
    uint64_t n;
    Admit(std::mutex &mu, std::condition_variable &cv, uint64_t &inFlight, uint64_t n,
          uint64_t budget)
        : mu(mu), cv(cv), inFlight(inFlight), n(n) {
      std::unique_lock<std::mutex> l(mu);
      cv.wait(l, [&] { return inFlight == 0 || inFlight + n <= budget; });
      inFlight += n;
    }
    ~Admit() {
      {
        std::lock_guard<std::mutex> l(mu);
        inFlight -= n;
      }
      cv.notify_all();
    }
  };
  // A large module parses with the threads of the budget (opts.parseThreads
  // or the pool) that no other job parsing uses: a deep edit recompiles a
  // few modules, one of them large. At most 4 (parseFile).
  // MARMOT_PARSE_THREADS caps them; 1 parses every module serially.
  unsigned parseCap = 4;
  if (const char *e = std::getenv("MARMOT_PARSE_THREADS"))
    parseCap = std::max(1, std::atoi(e));
  std::atomic<unsigned> busy{0};
  // Background tier 1: every module compiled here (with tier1SpoolCached,
  // also every module that has only tier0 objects in the cache) is linked
  // (copied if that fails) into the spool as KEY.mlir with KEY.fp: the hash of the
  // options it was compiled with, a space, and the hash of the module text.
  // The text hash makes the spool self-checking: a module whose bytes
  // changed after the spool (a flipped byte that still parses) would give a
  // wrong object with no error, so compileOne drops it instead. At most
  // kTier1SpoolMax entries wait.
  const bool tier1 = cacheObjects && !opts.tier1Spool.empty();
  int spoolRoom = -1; // entries the spool takes; counted on first use
  const std::string fpHash = hashHex(fp);
  auto spoolTier1 = [&](const std::string &in, const std::string &t1Key,
                        StringRef inHash, StringRef digest) {
    // The worker cannot admit a pair over the budget, or optimize a
    // pair that failed with these exact inputs and compiler options.
    // Recheck the budget on every build: a larger limit can admit it.
    if (!digest.empty() && cache.has(t1Key, "t1failed"))
      return;
    {
      std::lock_guard<std::mutex> lock(mu);
      if (spoolRoom < 0) {
        sys::fs::create_directories(opts.tier1Spool);
        spoolRoom = kTier1SpoolMax - int(tier1Spooled(opts.tier1Spool).size());
      }
      if (spoolRoom <= 0)
        return;
      --spoolRoom;
    }
    SmallString<256> base(opts.tier1Spool);
    sys::path::append(base, t1Key);
    std::string mlir = (base + ".mlir").str(), tmp = (base + ".tmp").str();
    if (sys::fs::exists(mlir))
      return;
    auto text = MemoryBuffer::getFile(in);
    if (text && !digest.empty()) {
      // Pinning preserves basenames. Publish both texts as one job so a
      // worker cannot consume the source before its importer. MLIR text
      // escapes NUL. The checksum covers both inputs and the separator.
      SmallString<256> path(sys::path::parent_path(in));
      sys::path::append(path, "instances-" + digest + ".mlir");
      uint64_t size;
      if (sys::fs::file_size(path, size) || size >= textBudget ||
          (*text)->getBufferSize() >= textBudget - size)
        return; // include the separator
      auto extra = MemoryBuffer::getFileAsStream(path);
      if (!extra || instanceDigest((*extra)->getBuffer()) != digest)
        return;
      std::string pair = (*text)->getBuffer().str();
      pair.push_back('\0');
      pair += (*extra)->getBuffer();
      auto check = (fpHash + " " + inHash + " " + hashHex(pair)).str();
      SmallString<256> unique;
      if (!writeFile((base + ".fp").str(), check) ||
          sys::fs::createUniqueFile(tmp + "%%%%%%", unique))
        return;
      if (!writeFile(unique.str().str(), pair) || sys::fs::rename(unique, mlir))
        sys::fs::remove(unique);
      return;
    }
    if (!text || !writeFile((base + ".fp").str(), fpHash + " " + hashHex((*text)->getBuffer())))
      return;
    sys::fs::remove(tmp);
    if (sys::fs::create_hard_link(in, tmp) && sys::fs::copy_file(in, tmp))
      return;
    sys::fs::rename(tmp, mlir);
  };
  auto compileJob = [&](const WpoJob &j, raw_ostream &es, PhaseTimes &t) {
    auto t0 = std::chrono::steady_clock::now();
    std::string inHash;
    StringRef inputKey(j.key), digest;
    auto fields = inputKey.rsplit("+instances-");
    if (!fields.first.empty() && fields.second.size() == 64 &&
        llvm::all_of(fields.second, isHexDigit)) {
      inputKey = fields.first;
      digest = fields.second;
    }
    if (!inputKey.empty()) {
      inHash = hashHex(("key|" + inputKey).str());
    } else {
      auto buf = MemoryBuffer::getFile(j.in);
      if (!buf) {
        es << j.in << ": " << buf.getError().message() << "\n";
        return;
      }
      inHash = hashHex((*buf)->getBuffer());
    }
    t.parse += msSince(t0);
    const std::string key = hashHex(inHash + "|t0|" + fp);
    const std::string restKey = hashHex(key + "|rest");
    const std::string rest = j.out + ".1.o";
    // Background tier 1 (opts.tier1Spool): the -O2 object of the same
    // input, made after the build by runTier1, replaces the tier0 ones.
    std::string t1Key;
    if (tier1)
      t1Key = digest.empty() ? hashHex(inHash + "|t1|" + fp) : importKey(inHash, digest, fpHash);
    auto writeOut = [&](const std::string &path, StringRef obj) {
      if (!opts.prepareOnly && !writeFile(path, obj))
        es << path << ": cannot write\n";
    };
    auto writeParts = [&](bool two) {
      if (opts.prepareOnly)
        return;
      if (!two) {
        sys::fs::remove(j.out + ".parts");
        return;
      }
      if (!writeFile(j.out + ".parts", j.out + "\n" + rest + "\n"))
        es << j.out << ".parts: cannot write\n";
    };
    if (tier1) {
      if (auto obj = cache.get(t1Key, "o")) {
        writeOut(j.out, *obj);
        fragment(j.out, *obj, t1Key);
        writeParts(false);
        ++stats.tier1Hits;
        return;
      }
    }
    if (cacheObjects) {
      auto obj = cache.get(key, "o");
      auto parts = obj ? cache.get(key, "t0parts") : std::nullopt;
      auto obj2 = parts && *parts == "2" ? cache.get(restKey, "o") : std::nullopt;
      // The object's pc table fragment came from the tier0 emitter, and
      // pcln::makeFragment of the object gives other text: an object whose
      // fragment entry is missing or damaged (evicted alone, cut short) is
      // a miss, so the output is the one a clean build gives.
      const bool wantPcln = opts.pclnFragments && !opts.prepareOnly && opts.emit == Emit::Obj;
      auto pc = obj && wantPcln ? cache.get(key, "pcln") : std::nullopt;
      auto pc2 = obj2 && wantPcln ? cache.get(restKey, "pcln") : std::nullopt;
      if (obj && parts && (*parts == "1" || obj2) && (!wantPcln || (pc && (!obj2 || pc2)))) {
        auto writePcln = [&](const std::string &out, const std::optional<std::string> &f) {
          if (f && !writeFile(out + ".pcln", *f))
            es << out << ".pcln: cannot write\n";
        };
        writeOut(j.out, *obj);
        writePcln(j.out, pc);
        if (obj2) {
          writeOut(rest, *obj2);
          writePcln(rest, pc2);
        }
        writeParts(bool(obj2));
        // Retry a dropped pair on an ordinary build, even on a tier 0 hit.
        if (tier1 && (opts.tier1SpoolCached || !digest.empty()) && !opts.prepareOnly)
          spoolTier1(j.in, t1Key, inHash, digest);
        return;
      }
    }
    if (tier1 && !opts.prepareOnly)
      spoolTier1(j.in, t1Key, inHash, digest);
    uint64_t textSize = 0;
    sys::fs::file_size(j.in, textSize);
    Admit admit(admitMu, admitCv, inFlight, textSize, textBudget);
    ParsedModulePtr pm;
    {
      unsigned others = busy++;
      auto tp = std::chrono::steady_clock::now();
      CompileOptions po = opts;
      po.parseThreads = std::clamp(int(std::max(threads, opts.parseThreads)) - int(others), 1,
                                   int(parseCap));
      pm = parseFile(j.in, po, es);
      busy--;
      t.parse += msSince(tp);
    }
    if (!pm)
      return;
    std::string err;
    auto tm = createTargetMachine(opts, err);
    if (!tm) {
      es << j.in << ": " << err << "\n";
      return;
    }
    if (!lowerModule(*pm, j.in, opts, *tm, t, es))
      return;
    mlir::ModuleOp module = mlir::ModuleOp::getFromOpaquePointer(parsedModuleOp(*pm));
    const std::string out0 = opts.prepareOnly ? j.out + ".prepare.tmp" : j.out;
    std::string frag;
    std::vector<std::string> fallback, reasons;
    tier0::Stats st;
    // tier0's targets: arm64 Mach-O and x86-64 ELF. Any other target, and a
    // module with a kernel func, gets the whole module from LLVM -O0 in OUT.
    const Triple &tt = tm->getTargetTriple();
    std::optional<tier0::Target> target;
    if (tt.isAArch64() && tt.isOSBinFormatMachO())
      target = tier0::Target::Arm64MachO;
    else if (tt.getArch() == Triple::x86_64 && tt.isOSBinFormatELF())
      target = tier0::Target::X64Elf;
    if (!target || (!opts.gpuArch.empty() && hasGpuKernel(module))) {
      LLVMContext ctx;
      auto lm = translateLowered(*pm, j.in, opts, *tm, ctx, t, es);
      if (!lm || !optimizeAndEmit(*lm, *tm, j.in, out0, opts, t, es))
        return;
      pm = nullptr;
      auto o0 = MemoryBuffer::getFile(out0);
      if (!o0) {
        es << j.out << ": cannot read the object back\n";
        return;
      }
      ++stats.compiled;
      fragment(j.out, (*o0)->getBuffer(), key);
      if (cacheObjects) {
        cache.put(key, "o", (*o0)->getBuffer());
        cache.put(key, "t0parts", "1");
      }
      if (opts.prepareOnly)
        sys::fs::remove(out0);
      writeParts(false);
      return;
    }
    auto tc = std::chrono::steady_clock::now();
    // The functions on the threads other jobs leave (all of them in a leaf
    // edit, where the main module is the only job: 46 ms serial on
    // cmd/marmot's).
    unsigned others = busy++;
    unsigned cgThreads = unsigned(std::max(1, int(threads) - int(others)));
    bool emitted =
        tier0::emit(module, key.substr(0, 16), out0, frag, fallback, reasons, st, err, *target, cgThreads,
                    &parsedLean(*pm));
    busy--;
    if (!emitted) {
      es << j.in << ": tier0: " << err << "\n";
      return;
    }
    t.codegen += msSince(tc);
    // LLVM gets the module when tier0 left a function or anything that is
    // not a function or global (constructors, aliases).
    bool needRest = !fallback.empty();
    for (mlir::Operation &op : module.getBody()->getOperations())
      if (!isa<mlir::LLVM::LLVMFuncOp, mlir::LLVM::GlobalOp>(op))
        needRest = true;
    {
      std::lock_guard<std::mutex> lock(mu);
      stats.tier0Functions += st.functions;
      stats.tier0Fallbacks += st.fallbacks;
      stats.tier0Rest += needRest;
      for (const std::string &r : reasons)
        ++stats.tier0Reasons[r];
    }
    ++stats.compiled;
    const std::string out1 = opts.prepareOnly ? rest + ".prepare.tmp" : rest;
    if (needRest) {
      if (!completeForLLVM(*pm, j.in, opts, es))
        return;
      // Functions tier0 compiled are declarations now; a declaration
      // must not carry its subprogram (LLVM's verifier rejects it).
      module.walk([](mlir::LLVM::LLVMFuncOp f) {
        if (!f.isExternal())
          return;
        if (auto fl = dyn_cast<mlir::FusedLoc>(f.getLoc()))
          if (fl.getMetadata() && isa<mlir::LLVM::DISubprogramAttr>(fl.getMetadata()))
            f->setLoc(mlir::FusedLoc::get(fl.getLocations(), mlir::Attribute(), f->getContext()));
      });
      LLVMContext ctx;
      auto lm = translateLowered(*pm, j.in, opts, *tm, ctx, t, es);
      if (!lm || !optimizeAndEmit(*lm, *tm, j.in, out1, opts, t, es))
        return;
    }
    pm = nullptr;
    auto o0 = MemoryBuffer::getFile(out0);
    auto o1 = needRest ? MemoryBuffer::getFile(out1) : nullptr;
    if (!o0 || (needRest && !o1)) {
      es << j.out << ": cannot read the object back\n";
      return;
    }
    if (!frag.empty() && !opts.prepareOnly && opts.pclnFragments) {
      if (!writeFile(j.out + ".pcln", frag))
        es << j.out << ".pcln: cannot write\n";
      if (cacheObjects)
        cache.put(key, "pcln", frag);
    } else {
      fragment(j.out, (*o0)->getBuffer(), key);
    }
    if (needRest)
      fragment(rest, (*o1)->getBuffer(), restKey);
    if (cacheObjects) {
      cache.put(key, "o", (*o0)->getBuffer());
      if (needRest)
        cache.put(restKey, "o", (*o1)->getBuffer());
      cache.put(key, "t0parts", needRest ? "2" : "1");
    }
    if (opts.prepareOnly) {
      sys::fs::remove(out0);
      if (needRest)
        sys::fs::remove(out1);
    }
    writeParts(needRest);
  };
  DefaultThreadPool pool(hardware_concurrency(threads));
  std::vector<std::pair<std::string, PhaseTimes>> perJob;
  WpoJob job;
  while (next(job))
    pool.async([&, j = job] {
      watchdogBegin(j.in);
      std::string msgs;
      raw_string_ostream es(msgs);
      PhaseTimes t;
      compileJob(j, es, t);
      watchdogEnd(j.in);
      std::lock_guard<std::mutex> lock(mu);
      errs << msgs;
      if (!msgs.empty())
        ok = false;
      total.add(t);
      perJob.push_back({j.in, t});
    });
  pool.wait();
  stats.cacheHits = cache.hits;
  stats.cacheMisses = cache.misses;
  if (opts.timePhases)
    for (auto &[in, t] : perJob)
      t.print(errs, sys::path::filename(in).str());
  return ok;
}

// The stable module may also own strong user functions. Keep their bodies
// for transitive calls. LinkOnlyNeeded selects the ones part zero needs.
static bool importInstances(Module &main, std::unique_ptr<Module> src,
                            raw_ostream &es, StringRef in) {
  std::map<unsigned, std::set<std::string>> imports;
  for (Function &f : *src) {
    if (f.isDeclaration())
      continue;
    if (f.hasLocalLinkage())
      return true; // importBodies would drop the private definition
    Function *dest = main.getFunction(f.getName());
    if (f.hasExternalLinkage() && (!dest || dest->isDeclaration()))
      imports[0].insert(f.getName().str());
    if (dest && dest->isDeclaration() && f.hasLinkOnceODRLinkage()) {
      // The linker also copies needed linkonce definitions outside this
      // set. Keep that linkage for a function whose address part zero
      // takes: its local copy (e.g. a func value adapter) can inline its
      // target here. Part zero precedes the instance object at link time.
      auto &available = imports[0];
      if (!dest->hasAddressTaken())
        available.insert(f.getName().str());
    }
  }
  if (imports.empty())
    return true;
  // Paired imports have no summary to exclude alias-dependent helpers.
  if (!src->alias_empty())
    return true;
  for (GlobalVariable &v : src->globals())
    if (needsHomeStorage(v))
      return true;
  return linkImports(main, imports, es, in, [&](unsigned) { return std::move(src); });
}

bool runTier1(const CompileOptions &opts, const std::string &cacheDir, raw_ostream &errs) {
  if (opts.tier1Spool.empty() || cacheDir.empty() || opts.emit != Emit::Obj)
    return true;
  sys::fs::create_directories(opts.tier1Spool);
  // One runner at a time; a second one leaves the spool to the first.
  SmallString<256> lockPath(opts.tier1Spool);
  sys::path::append(lockPath, ".lock");
  int lockFd;
  if (sys::fs::openFileForWrite(lockPath, lockFd, sys::fs::CD_OpenAlways))
    return true;
  struct CloseFd {
    int fd;
    ~CloseFd() { sys::Process::SafelyCloseFileDescriptor(fd); }
  } closeLock{lockFd};
  if (sys::fs::tryLockFile(lockFd))
    return true;
  Cache cache(cacheDir);
  struct EvictAtEnd {
    Cache &c;
    ~EvictAtEnd() { c.evict(); }
  } evictAtEnd{cache};
  const std::string fpHash = hashHex(fingerprint(opts));
  // The lowering is the tier0 batch's (same MLIR passes, so the object
  // links with tier0 objects as its LLVM fallback does); LLVM optimizes and
  // emits at -O2.
  CompileOptions o2 = opts;
  o2.tier0 = false;
  o2.optLevel = '2';
  o2.parseThreads = 1;
  // A module whose text passes a thirty-second of the memory limit waits
  // for a build to compile it (same rule as the tier0 batch).
  uint64_t textBudget = 3072ull << 20;
  if (const char *e = std::getenv("MARMOT_MAX_MEM_MB"))
    textBudget = std::strtoull(e, nullptr, 10) << 20;
  textBudget = textBudget ? textBudget / 32 : UINT64_MAX;
  std::atomic<bool> ok{true};
  std::atomic<bool> changed{false}; // cached an object or need to retry a pair
  std::mutex mu; // errs, the cache and the admission count
  std::condition_variable cv;
  // Jobs run on every core (the process runs at idle priority, so only on
  // cores nothing else wants); the modules in flight are bounded by their
  // text at the -O2 compile cost (30 times text, as in the batch), within
  // two thirds of the memory limit. One job always runs.
  uint64_t memLimit = 3072ull << 20;
  if (const char *e = std::getenv("MARMOT_MAX_MEM_MB"))
    memLimit = std::strtoull(e, nullptr, 10) << 20;
  const uint64_t inFlightBudget = memLimit ? memLimit / 3 * 2 / 30 : UINT64_MAX;
  uint64_t inFlight = 0;
  auto compileOne = [&](const std::string &k) {
    SmallString<256> base(opts.tier1Spool);
    sys::path::append(base, k);
    const std::string in = (base + ".mlir").str(), fpFile = (base + ".fp").str();
    auto drop = [&] {
      sys::fs::remove(in);
      sys::fs::remove(fpFile);
    };
    auto fpBuf = MemoryBuffer::getFile(fpFile);
    uint64_t size = 0;
    sys::fs::file_size(in, size);
    const bool paired = StringRef(k).ends_with("-i");
    bool have;
    {
      std::lock_guard<std::mutex> l(mu);
      have = paired ? cache.has(k, "t1failed") || bool(cache.get(k, "o")) : cache.has(k, "o");
    }
    // A dropped pair also invalidates the executable stamp. Otherwise
    // that cache can keep returning tier 0 without trying the job again.
    auto damaged = [&] {
      if (paired)
        changed = true;
      drop();
    };
    // The .fp line: the options' hash, a space, the module text's hash
    // (spoolTier1). An entry from an older marmot has no text hash and is
    // dropped, as is one whose text changed.
    StringRef fpLine = fpBuf ? (*fpBuf)->getBuffer() : StringRef();
    if (size > textBudget || have) {
      drop();
      return;
    }
    if (!fpLine.consume_front(fpHash) || !fpLine.consume_front(" ")) {
      damaged();
      return;
    }
    {
      std::unique_lock<std::mutex> l(mu);
      cv.wait(l, [&] { return inFlight == 0 || inFlight + size <= inFlightBudget; });
      inFlight += size;
    }
    auto release = make_scope_exit([&] {
      {
        std::lock_guard<std::mutex> l(mu);
        inFlight -= size;
      }
      cv.notify_all();
    });
    // Read only after admission. A spool entry may be a hard link, so
    // take an owned copy rather than mapping mutable pages. The parser
    // takes this exact buffer even if the path is replaced after the read.
    auto snapshot = MemoryBuffer::getFileAsStream(in);
    StringRef importer;
    if (paired) {
      std::tie(importer, fpLine) = fpLine.split(' ');
      if (importer.size() != 32) {
        damaged();
        return;
      }
    }
    if (snapshot && (*snapshot)->getBufferSize() > textBudget) {
      drop();
      return;
    }
    if (!snapshot || hashHex((*snapshot)->getBuffer()) != fpLine) {
      damaged();
      return;
    }
    // Paired entries have an extra field in .fp. Recompute their key as
    // well: even an intact older pair and its check file must not serve
    // a different instance set. Both buffers borrow the owned snapshot.
    std::unique_ptr<MemoryBuffer> input, extra;
    const std::string source = in + ".instances";
    if (paired) {
      auto [first, second] = (*snapshot)->getBuffer().split('\0');
      if (first.empty() || second.empty() ||
          importKey(importer, instanceDigest(second), fpHash) != k) {
        damaged();
        return;
      }
      input = MemoryBuffer::getMemBuffer(first, in);
      extra = MemoryBuffer::getMemBuffer(second, source);
    } else {
      input = std::move(*snapshot);
    }
    std::string msgs;
    raw_string_ostream es(msgs);
    PhaseTimes t;
    std::string err, obj;
    auto tm = createTargetMachine(o2, err);
    ParsedModulePtr pm = tm ? parseFile(in, opts, es, nullptr, std::move(input)) : nullptr;
    bool outputError = false;
    bool good = pm && lowerModule(*pm, in, opts, *tm, t, es);
    if (good) {
      LLVMContext ctx;
      auto lm = translateLowered(*pm, in, opts, *tm, ctx, t, es);
      pm = nullptr;
      const std::string out = (base + ".o").str();
      good = bool(lm);
      if (good && extra) {
        pm = parseFile(source, opts, es, nullptr, std::move(extra));
        good = pm && lowerModule(*pm, source, opts, *tm, t, es);
        if (good) {
          auto src = translateLowered(*pm, source, opts, *tm, ctx, t, es);
          pm = nullptr;
          good = src && importInstances(*lm, std::move(src), es, in);
        }
      }
      good = good && optimizeAndEmit(*lm, *tm, in, out, o2, t, es, &outputError);
      if (good) {
        auto buf = MemoryBuffer::getFile(out);
        if (!buf) {
          es << out << ": " << buf.getError().message();
          outputError = true;
          good = false;
        } else {
          obj = (*buf)->getBuffer().str();
        }
      }
      sys::fs::remove(out);
    }
    pm = nullptr;
    std::string text;
    if (good && opts.pclnFragments && !pcln::makeFragment(MemoryBufferRef(obj, in), 3, text, err)) {
      es << err;
      good = false;
    }
    {
      std::lock_guard<std::mutex> l(mu);
      if (good) {
        // The fragment first: a build that finds the object finds its table.
        if ((opts.pclnFragments && !cache.put(k, "pcln", text)) || !cache.put(k, "o", obj)) {
          es << "could not cache the optimized object";
          outputError = true;
          good = false;
        }
        changed = true;
      }
      if (!good) {
        // Only a compile failure of a verified pair survives across builds.
        // Retry transient I/O failures, including a failed marker write.
        if (paired && (outputError || !cache.put(k, "t1failed", "1")))
          changed = true;
        ok = false;
        errs << "marmot-backend: tier1: " << in << ": " << (tm ? msgs : err) << "\n";
      }
    }
    drop();
  };
  // The driver hashes the epoch file into a build's stamp: after a round
  // the next build links newly cached objects or retries rejected pairs.
  auto touchEpoch = [&] {
    SmallString<256> epoch(opts.tier1Spool);
    sys::path::append(epoch, "epoch");
    writeFile(epoch.str().str(), std::to_string(std::chrono::system_clock::now().time_since_epoch().count()));
  };
  // Newest first: the module edited last is the one the next build needs.
  // Entries that arrive while this runs are taken in the next round.
  for (;;) {
    std::vector<std::string> keys = tier1Spooled(opts.tier1Spool);
    if (keys.empty())
      break;
    std::atomic<size_t> next{0};
    DefaultThreadPool pool(hardware_concurrency());
    unsigned workers = std::max(1u, std::min<unsigned>(pool.getMaxConcurrency(), keys.size()));
    for (unsigned w = 0; w < workers; ++w)
      pool.async([&] {
        for (size_t i; (i = next++) < keys.size();)
          compileOne(keys[i]);
      });
    pool.wait();
    if (changed.exchange(false))
      touchEpoch();
  }
  return ok;
}

bool compileWholeProgram(const std::vector<WpoJob> &jobs, const CompileOptions &opts,
                         unsigned threads, bool wpo, const std::string &cacheDir,
                         PhaseTimes &total, WpoStats &stats, raw_ostream &errs) {
  std::vector<ModuleInfo> mods(jobs.size());
  std::vector<PhaseTimes> perJob(jobs.size());
  Cache cache(cacheDir);
  struct EvictAtEnd {
    Cache &c;
    ~EvictAtEnd() { c.evict(); }
  } evictAtEnd{cache};
  // Objects are cached only for -emit=obj.
  bool cacheObjects = cache.enabled() && opts.emit == Emit::Obj;
  const std::string fp = fingerprint(opts);
  std::mutex mu;
  bool ok = true;
  auto report = [&](unsigned i, const std::string &msgs, const PhaseTimes &t) {
    std::lock_guard<std::mutex> lock(mu);
    errs << msgs;
    if (!msgs.empty())
      ok = false;
    total.add(t);
    perJob[i].add(t);
  };

  // The pc table fragment of an object: OUT.pcln,
  // cached with the object. A failure only costs the table lines of the
  // object, so it is a warning.
  auto fragment = [&](const std::string &out, StringRef obj, const std::string &key) {
    if (!opts.pclnFragments || opts.prepareOnly || opts.emit != Emit::Obj)
      return;
    std::optional<std::string> f =
        cacheObjects && !key.empty() ? cache.get(key, "pcln") : std::nullopt;
    if (!f) {
      std::string text, err;
      if (!pcln::makeFragment(MemoryBufferRef(obj, out), 3, text, err)) {
        std::lock_guard<std::mutex> lock(mu);
        errs << "marmot-backend: warning: " << out << ": no pc table fragment: " << err << "\n";
        return;
      }
      if (cacheObjects && !key.empty())
        cache.put(key, "pcln", text);
      f = std::move(text);
    }
    if (!writeFile(out + ".pcln", *f)) {
      std::lock_guard<std::mutex> lock(mu);
      errs << "marmot-backend: warning: " << out << ".pcln: cannot write\n";
    }
  };

  // Largest first, so a big module does not start last.
  std::vector<uint64_t> inputSize(jobs.size(), 0);
  std::vector<unsigned> order(jobs.size());
  for (unsigned i = 0; i < order.size(); ++i)
    order[i] = i;
  {
    for (unsigned i = 0; i < jobs.size(); ++i)
      sys::fs::file_size(jobs[i].in, inputSize[i]);
    std::stable_sort(order.begin(), order.end(),
                     [&](unsigned a, unsigned b) { return inputSize[a] > inputSize[b]; });
    // The default time limit grows by a second per 10 MB of input text.
    uint64_t text = 0;
    for (uint64_t sz : inputSize)
      text += sz;
    watchdogAddTime(text / (10ull << 20));
  }
  // Memory follows input text: a module of tuios with 31 MB of text peaked
  // at 927 MB compiling alone at -O 2 (30 times), and a 58 MB module took
  // 703 MB parsed with its Go passes run (12 times). The two budgets below keep their estimate
  // under two thirds of MARMOT_MAX_MEM_MB (0: no limit; four fifths
  // peaked at 3.5 GB on a cold -O 2 build of tuios).
  // The phases that compile nothing cost less: on a -release build of tuios (610
  // MB of text) the parsed modules together took 5.4 times their text, and the
  // jobs that translate or split them less than 4 times. At the compile cost
  // its two modules of 110 MB ran nearly alone in both phases.
  constexpr uint64_t kCompileCost = 30, kParseCost = 6, kTranslateCost = 4, kSplitCost = 4;
  uint64_t memLimit = 3072ull << 20;
  if (const char *e = std::getenv("MARMOT_MAX_MEM_MB"))
    memLimit = std::strtoull(e, nullptr, 10) << 20;
  const uint64_t memBudget = memLimit ? memLimit / 3 * 2 : UINT64_MAX;
  // Jobs in flight: a job starts when the input text of the jobs running
  // plus its own fits in the memory budget (one job always runs), so a
  // program of a few very large modules does not parse and optimize them
  // all at once (tuios: 19 modules of about 30 MB of text in one package).
  // Kept parses give way to them (releaseParsed).
  uint64_t admitBudget = memLimit ? memBudget / kCompileCost : UINT64_MAX;
  // What a job of the current phase costs per byte of text: parse and
  // analysis before translation, a compile from translation on.
  uint64_t jobCost = kParseCost;
  if (const char *e = std::getenv("MARMOT_ADMIT_MB"))
    admitBudget = std::strtoull(e, nullptr, 10) << 20;
  std::mutex admitMu;
  std::condition_variable admitCv;
  uint64_t admitted = 0;
  // For the groups of split modules (their own pools): wait until n more
  // bytes of text fit, and give them back.
  // A job of n bytes of text fits when the jobs in flight and it fit the
  // admission budget and the process memory now, plus its own estimate,
  // stays under 75% of the limit (what the budgets do not count, such as
  // the bitcode and summaries of every module, grows with the program; one
  // job always runs). Called with admitMu held.
  // Live memory when the current phase began: what its jobs did not take.
  uint64_t phaseBase = 0;
  auto fits = [&](uint64_t n) {
    if (admitted == 0)
      return true;
    // The text in flight: the budget at the current phase's cost (or
    // MARMOT_ADMIT_MB).
    uint64_t limit = std::getenv("MARMOT_ADMIT_MB") || !memLimit ? admitBudget : memBudget / jobCost;
    if (admitted + n > limit)
      return false;
    // The jobs in flight count at their whole estimate: one admitted just
    // before has not grown yet (two jobs started together passed 3 GB). What
    // they took already is in the memory now too, so the estimate goes on top
    // of what the phase began with.
    const uint64_t room = memLimit / 100 * 75, need = (admitted + n) * jobCost;
    if (!memLimit)
      return true;
    if (need > room)
      return false;
    return !liveMemoryOver(room - need) ||
           (phaseBase + need <= room && !liveMemoryOver(room - n * jobCost));
  };
  auto beginPhase = [&] { phaseBase = memLimit ? liveMemory() : 0; };
  auto admitWait = [&](uint64_t n) {
    std::unique_lock<std::mutex> l(admitMu);
    admitCv.wait(l, [&] { return fits(n); });
    admitted += n;
  };
  auto admitDone = [&](uint64_t n) {
    {
      std::lock_guard<std::mutex> l(admitMu);
      admitted -= n;
    }
    admitCv.notify_all();
  };
  // Each thread takes the first job, largest first, that fits the
  // admission budget, so small jobs run beside a large one instead of
  // waiting behind the next large one.
  // MARMOT_MEMLOG=FILE: one line per job appended to FILE: phase (count of
  // parallel phases), the job's input text, process memory, and the text
  // admitted and kept parsed, in MB; for sizing the budgets above.
  std::unique_ptr<raw_fd_ostream> memLog;
  if (const char *e = std::getenv("MARMOT_MEMLOG")) {
    std::error_code ec;
    memLog = std::make_unique<raw_fd_ostream>(e, ec, sys::fs::OF_Append);
    if (ec)
      memLog.reset();
  }
  unsigned phaseNo = 0;
  std::atomic<uint64_t> parsedBytes{0}; // input text of the modules kept parsed
  std::function<void(unsigned)> releaseHook; // releaseParsed(i, false), set below
  std::vector<char> running(mods.size(), 0); // jobs in flight, under admitMu
  std::vector<unsigned> parses(mods.size(), 0); // times module i was parsed (memlog)
  // Reparses of module i that skipped verify and the tier0 reader (memlog).
  std::vector<unsigned> verifySkips(mods.size(), 0), fastSkips(mods.size(), 0);
  // Reparses of module i from its bytecode, and bytecode that did not read
  // (MARMOT_REPARSE_BC, memlog).
  std::vector<unsigned> bcParses(mods.size(), 0), bcFails(mods.size(), 0);
  std::atomic<uint64_t> keptBc{0}; // bytes of the kept bytecode strings
  auto logStart = std::chrono::steady_clock::now();
  auto parallel = [&](auto fn) {
    ++phaseNo;
    beginPhase();
    std::vector<unsigned> pending(order.begin(), order.end());
    DefaultThreadPool pool(hardware_concurrency(threads));
    unsigned workers = std::max(1u, std::min<unsigned>(pool.getMaxConcurrency(), pending.size()));
    for (unsigned w = 0; w < workers; ++w)
      pool.async([&] {
        for (;;) {
          unsigned i = 0;
          uint64_t n = 0;
          {
            std::unique_lock<std::mutex> l(admitMu);
            auto pick = [&] {
              for (size_t k = 0; k < pending.size(); ++k)
                if (fits(inputSize[pending[k]]))
                  return k;
              return pending.size();
            };
            size_t k;
            admitCv.wait(l, [&] { return pending.empty() || (k = pick()) < pending.size(); });
            if (pending.empty())
              return;
            i = pending[k];
            pending.erase(pending.begin() + k);
            n = inputSize[i];
            admitted += n;
            running[i] = 1;
          }
          watchdogBegin(jobs[i].in);
          std::string msgs;
          raw_string_ostream es(msgs);
          PhaseTimes t;
          double jobStart = msSince(logStart), cpu0 = memLog ? threadCpuMs() : 0;
          unsigned parses0 = parses[i], vskip0 = verifySkips[i], fskip0 = fastSkips[i];
          unsigned bcp0 = bcParses[i], bcf0 = bcFails[i];
          fn(i, es, t);
          double jobWall = msSince(logStart) - jobStart, jobCpu = memLog ? threadCpuMs() - cpu0 : 0;
          watchdogEnd(jobs[i].in);
          // Every job, hit or miss, gives its kept parse back when the
          // kept parses pass the budget (a module parsed in one phase and
          // cached in the next ones stayed parsed: 548 MB of text on a
          // cold tuios -O 2 build, 4.4 GB).
          if (releaseHook)
            releaseHook(i);
          // Only after a large job: malloc_trim takes every arena's lock, and
          // after each of 330 small jobs it slowed cmd/marmot -O 2 from 65 to
          // 80 s on the host (4.9 of 8 cores busy instead of 5.9).
          if (n >= (2u << 20))
            releaseFreed();
          if (memLog) {
            std::lock_guard<std::mutex> l(admitMu);
            auto [inUse, held] = recentHeapStats();
            *memLog << format("memlog phase %u job %u text %.1f mem %llu admitted %.1f kept %.1f"
                              " start %.0f wall %.0f cpu %.0f parsed %u parse %.0f mlir %.0f translate %.0f"
                              " wpo %.0f opt %.0f codegen %.0f write %.0f heap %llu held %llu"
                              " sum %.0f hash %.0f bc %.0f put %.0f load %.0f import %.0f devirt %.0f split %.0f"
                              " own %llu imp %llu rt %llu noverify %u nofast %u bcparse %u bcfail %u keptbc %.1f\n",
                           phaseNo, i, n / 1e6, (unsigned long long)(processMemory() >> 20), admitted / 1e6,
                           parsedBytes.load() / 1e6, jobStart, jobWall, jobCpu, parses[i] - parses0,
                           t.parse, t.mlirPasses, t.translate, t.link, t.opt, t.codegen, t.write,
                           (unsigned long long)(inUse >> 20), (unsigned long long)(held >> 20),
                           t.detail.sum, t.detail.hash, t.detail.bc, t.detail.put, t.detail.load,
                           t.detail.import, t.detail.devirt, t.detail.split, t.detail.own, t.detail.imp,
                           t.detail.rt, verifySkips[i] - vskip0, fastSkips[i] - fskip0,
                           bcParses[i] - bcp0, bcFails[i] - bcf0, keptBc.load() / 1e6);
            memLog->flush(); // the watchdog may end the process
          }
          {
            std::lock_guard<std::mutex> l(admitMu);
            admitted -= n;
            running[i] = 0;
          }
          admitCv.notify_all();
          report(i, msgs, t);
        }
      });
    pool.wait();
  };
  // A reparse of a module skips its verify (MARMOT_REPARSE_NOVERIFY=1) and
  // the tier0 reader where that gave up before (MARMOT_REPARSE_NOFAST=1):
  // the input file is the same, so the parse gives the same module.
  // Read once per process (static): a test that sets them in-process after
  // the first build does not see the change.
  auto on = [](const char *n) {
    const char *v = getenv(n);
    return v && *v && *v != '0';
  };
  // NOFAST is on by default (MARMOT_REPARSE_NOFAST=0 turns it off): the
  // tier0 reader gives up on almost every -release module, and its retries
  // were 15-20 s of parse CPU on a cold tuios -release, with the same
  // binaries. NOVERIFY stays opt-in: the verify guards against a bad parse.
  static const bool noVerify = on("MARMOT_REPARSE_NOVERIFY"), noFast = [] {
    const char *v = getenv("MARMOT_REPARSE_NOFAST");
    return !v || !*v || strcmp(v, "0") != 0;
  }();
  std::vector<ParseHints> parseSeen(mods.size()); // what module i's parses showed
  // MARMOT_REPARSE_BC=1: the first parse of module i also writes the module
  // as MLIR bytecode (in memory, this build only), and a reparse reads that
  // (a quarter to a third of the text parse). =check also parses the text on
  // each reparse and fails the build unless the modules are equal. The
  // strings are kept up to a quarter of the budget; past it a module
  // reparses from text. Freed when module i's phase 7 job ends.
  static const int bcMode = [] {
    const char *v = getenv("MARMOT_REPARSE_BC");
    if (!v || !*v || !strcmp(v, "0"))
      return 0;
    return strcmp(v, "check") ? 1 : 2;
  }();
  // MARMOT_REPARSE_BC_MB=N sets the cap (tests of the text fallback).
  const uint64_t bcCap = [&]() -> uint64_t {
    if (const char *e = getenv("MARMOT_REPARSE_BC_MB"))
      return std::strtoull(e, nullptr, 10) << 20;
    return memBudget == UINT64_MAX ? UINT64_MAX : memBudget / 4;
  }();
  std::vector<std::string> bcText(mods.size());
  auto freeBc = [&](unsigned i) {
    if (bcText[i].empty())
      return;
    keptBc -= bcText[i].size();
    std::string().swap(bcText[i]);
  };
  // Parses module i if not parsed yet.
  auto ensureParsed = [&](unsigned i, raw_ostream &es, PhaseTimes &t) -> bool {
    if (mods[i].parsed)
      return true;
    auto t0 = std::chrono::steady_clock::now();
    ParseHints h;
    if (bcMode && !bcText[i].empty()) {
      h.bytecode = &bcText[i];
      h.checkBytecode = bcMode == 2;
    } else if (bcMode && parses[i] == 0 && keptBc.load() < bcCap) {
      h.wantBytecode = true;
    }
    h.skipFast = noFast && (parseSeen[i].fastFailed || parseSeen[i].fastRejected);
    h.skipVerify = noVerify && parseSeen[i].verified && (!parseSeen[i].fastRejected || h.skipFast);
    mods[i].parsed = parseFile(jobs[i].in, opts, es, &h);
    if (mods[i].parsed) {
      parseSeen[i].verified |= h.verified;
      parseSeen[i].fastFailed |= h.fastFailed;
      parseSeen[i].fastRejected |= h.fastRejected;
      verifySkips[i] += h.verifySkipped;
      fastSkips[i] += h.fastSkipped;
      bcParses[i] += h.fromBytecode;
      if (!h.bytecodeOut.empty() && keptBc.load() + h.bytecodeOut.size() <= bcCap) {
        keptBc += h.bytecodeOut.size();
        bcText[i] = std::move(h.bytecodeOut);
      }
    }
    if (h.bytecodeFailed) {
      ++bcFails[i];
      freeBc(i);
    }
    ++parses[i];
    t.parse += msSince(t0);
    if (mods[i].parsed)
      parsedBytes += inputSize[i];
    return bool(mods[i].parsed);
  };
  // Parsed modules are kept between phases (escape rounds, translation)
  // only while they and the jobs in flight fit the memory budget (keeping
  // all of a large program's modules took more than 3 GB); module i's parse
  // is freed at the end of its job otherwise, and a later miss parses it
  // again.
  auto releaseParsed = [&](unsigned i, bool always) {
    if (!mods[i].parsed)
      return;
    uint64_t others;
    {
      std::lock_guard<std::mutex> l(admitMu);
      others = admitted - std::min(admitted, inputSize[i]);
    }
    // Parses are kept in the phases before translation, whose jobs parse
    // and analyze: they count at the parse cost too.
    // Also when the process passes 60% of the limit, whatever the estimate.
    if (always || (memLimit && ((parsedBytes.load() + others) * kParseCost > memBudget ||
                                liveMemoryOver(memLimit / 100 * 60)))) {
      mods[i].parsed = nullptr;
      parsedBytes -= inputSize[i];
    }
  };
  // Over the budget, the kept parses of modules whose jobs are not running
  // go too, largest first (they are parsed again when their job comes):
  // otherwise the parses kept for the next phase stayed until each
  // module's own job, and a cold tuios -O 2 build passed 3 GB translating.
  auto shedParsed = [&] {
    if (!memLimit)
      return;
    std::vector<ParsedModulePtr> drop; // freed outside the lock
    {
      std::lock_guard<std::mutex> l(admitMu);
      uint64_t kept = parsedBytes.load(), est = (kept + admitted) * kParseCost;
      uint64_t soft = memLimit / 100 * 60, mem = liveMemoryOver(soft) ? liveMemory() : 0;
      uint64_t excess = 0;
      if (est > memBudget)
        excess = (est - memBudget) / kParseCost;
      if (mem > soft)
        excess = std::max(excess, (mem - soft) / kParseCost);
      if (!excess)
        return;
      std::vector<unsigned> cand;
      for (unsigned j = 0; j < mods.size(); ++j)
        if (mods[j].parsed && !running[j])
          cand.push_back(j);
      llvm::sort(cand, [&](unsigned a, unsigned b) { return inputSize[a] > inputSize[b]; });
      uint64_t freed = 0;
      for (unsigned j : cand) {
        if (freed >= excess)
          break;
        drop.push_back(std::move(mods[j].parsed));
        parsedBytes -= inputSize[j];
        freed += inputSize[j];
      }
    }
    if (drop.empty())
      return;
    drop.clear();
    // malloc keeps freed memory (glibc in its heaps, macOS as held pages),
    // so the process memory the limit and the checks above read would not
    // fall: give it back.
    releaseFreed();
  };
  releaseHook = [&](unsigned i) {
    releaseParsed(i, false);
    shedParsed();
  };
  auto moduleOp = [&](unsigned i) {
    return mlir::ModuleOp::getFromOpaquePointer(parsedModuleOp(*mods[i].parsed));
  };

  if (opts.tier0 && !wpo) {
    size_t k = 0;
    return compileTier0(
        [&](WpoJob &j) {
          if (k == order.size())
            return false;
          j = jobs[order[k++]];
          return true;
        },
        opts, threads, cacheDir, total, stats, errs);
  }

  const char *graphMode = getenv("MARMOT_ESCAPE_GRAPH");
  const bool useGraph = opts.escape && opts.optLevel != '0' && (!graphMode || strcmp(graphMode, "0"));
  const bool checkGraph = useGraph && graphMode && !strcmp(graphMode, "check");
  struct GraphState {
    std::optional<go::EscapeGraph> graph;
    std::string input;
    unsigned evaluations = 0, reused = 0;
  };
  std::vector<GraphState> graphs(useGraph ? mods.size() : 0);

  // Phase 1a: hash inputs; declared functions (cached by input hash).
  parallel([&](unsigned i, raw_ostream &es, PhaseTimes &t) {
    ModuleInfo &m = mods[i];
    m.job = jobs[i];
    auto t0 = std::chrono::steady_clock::now();
    if (!jobs[i].key.empty()) {
      // The caller's key stands for the contents: no read of a 20 MB text
      // whose every result is cached.
      m.mlirHash = hashHex("key|" + jobs[i].key);
    } else {
      auto buf = MemoryBuffer::getFile(jobs[i].in);
      if (!buf) {
        es << jobs[i].in << ": " << buf.getError().message() << "\n";
        return;
      }
      m.mlirHash = hashHex((*buf)->getBuffer());
    }
    t.parse += msSince(t0);
    std::optional<std::string> decls = cache.get(m.mlirHash, "decls");
    if (!decls) {
      if (!ensureParsed(i, es, t))
        return;
      std::string text;
      moduleOp(i).walk([&](mlir::LLVM::LLVMFuncOp f) {
        if (f.isExternal())
          text += f.getSymName().str() + "\t" + std::to_string(f.getNumArguments()) + "\n";
      });
      cache.put(m.mlirHash, "decls", text);
      decls = text;
      if (useGraph)
        graphs[i].graph.emplace(moduleOp(i));
      releaseParsed(i, false);
    }
    SmallVector<StringRef, 0> lines;
    StringRef(*decls).split(lines, '\n', -1, false);
    for (StringRef l : lines) {
      auto [n, c] = l.split('\t');
      unsigned nargs = 0;
      c.getAsInteger(10, nargs);
      m.decls.push_back({n.str(), nargs});
    }
  });
  if (!ok)
    return false;

  // Phase 1b: escape summaries across modules. Each round recomputes every
  // module's summaries given the table from the previous round, starting
  // from "everything escapes"; every round is sound and the facts only grow.
  // Go's import graph has no cycles, so this ends after about as many rounds
  // as the import depth. A round of a module is cached by its input hash and
  // the part of the table it declares.
  EscapeTable table;
  if (opts.escape && opts.optLevel != '0') {
    auto t0 = std::chrono::steady_clock::now();
    // MARMOT_ESCAPE_ROUNDS caps the rounds (every round is sound; fewer
    // rounds find fewer non-escaping parameters).
    unsigned maxRounds = 16;
    if (const char *e = std::getenv("MARMOT_ESCAPE_ROUNDS"))
      maxRounds = std::max(1, std::atoi(e));
    std::vector<std::string> found(mods.size());
    for (unsigned round = 0; round < maxRounds; ++round) {
      parallel([&](unsigned i, raw_ostream &es, PhaseTimes &t) {
        std::string in = restrictTable(table, mods[i]);
        if (useGraph && round && graphs[i].input == in) {
          ++graphs[i].reused;
          return;
        }
        std::string key = hashHex(mods[i].mlirHash + (useGraph ? "|escgraph|" : "|esc|") + in);
        if (useGraph)
          graphs[i].input = in;
        if (!checkGraph) {
          if (auto hit = cache.get(key, "esc")) {
            found[i] = std::move(*hit);
            return;
          }
        }
        if (useGraph) {
          GraphState &state = graphs[i];
          if (!state.graph) {
            if (!ensureParsed(i, es, t))
              return;
            state.graph.emplace(moduleOp(i));
          }
          found[i] = state.graph->summarize(table);
          ++state.evaluations;
        }
        if (!useGraph || checkGraph) {
          if (!ensureParsed(i, es, t))
            return;
          applyTable(moduleOp(i), in);
          std::string summary = escapeSummaries(moduleOp(i));
          if (checkGraph && found[i] != summary) {
            es << jobs[i].in << ": escape summaries differ in round " << round + 1
               << ". Set MARMOT_ESCAPE_GRAPH=0 and retry.\n";
            return;
          }
          found[i] = std::move(summary);
        }
        cache.put(key, "esc", found[i]);
        releaseParsed(i, false);
      });
      if (!ok)
        return false;
      // A name defined in several modules (linkonce) gets the intersection.
      EscapeTable next;
      for (const std::string &text : found) {
        SmallVector<StringRef, 0> lines;
        StringRef(text).split(lines, '\n', -1, false);
        for (StringRef l : lines) {
          auto [n, bits] = l.split('\t');
          std::vector<bool> v;
          for (char c : bits)
            v.push_back(c == '1');
          auto [it, fresh] = next.try_emplace(n, v);
          if (!fresh)
            for (size_t a = 0; a < it->second.size() && a < v.size(); ++a)
              it->second[a] = it->second[a] && v[a];
        }
      }
      bool same = next.size() == table.size();
      for (auto &e : next) {
        if (!same)
          break;
        auto it = table.find(e.getKey());
        same = it != table.end() && it->second == e.getValue();
      }
      table = std::move(next);
      stats.escapeRounds = round + 1;
      if (same)
        break;
    }
    if (useGraph && memLog) {
      unsigned built = 0, evaluated = 0, reused = 0;
      for (const GraphState &state : graphs) {
        built += state.graph.has_value();
        evaluated += state.evaluations;
        reused += state.reused;
      }
      *memLog << "memlog escape-graph " << built << " modules " << evaluated
              << " evaluations " << reused << " reused " << (checkGraph ? evaluated : 0)
              << " checked\n";
    }
    graphs.clear();
    for (auto &e : table)
      for (bool b : e.getValue())
        stats.noEscapeParams += b;
    total.link += msSince(t0);
  }

  // Phase 1c: go passes, lowering, translation, summary, bitcode (cached).
  jobCost = kTranslateCost;
  std::atomic<unsigned> noHashChecked{0};
  // On by default (MARMOT_WPO_NOHASH=0 turns it off): the summaries of
  // -release keep no body hashes, which took most of phase 1c (bodyHash 62
  // to 76 s CPU of 98 to 118 s on a cold tuios -release), with the same
  // binaries.
  const bool noHash = wpo && [] {
    const char *v = getenv("MARMOT_WPO_NOHASH");
    return !v || !*v || strcmp(v, "0") != 0;
  }();
  // MARMOT_WPO_NOHASH=check also makes the full summary and fails the build
  // unless the hashless one is that summary without its H lines.
  const bool noHashCheck = [] {
    const char *v = getenv("MARMOT_WPO_NOHASH");
    return v && !strcmp(v, "check");
  }() && noHash;
  parallel([&](unsigned i, raw_ostream &es, PhaseTimes &t) {
    ModuleInfo &m = mods[i];
    m.declTable = restrictTable(table, m);
    m.keyB = hashHex(m.mlirHash + "|bc|" + m.declTable + "|" + fp);
    auto bc = cache.get(m.keyB, "bc");
    // With MARMOT_WPO_NOHASH=1 the summary has no body hashes and is cached
    // as "sumnh", which a dev build never reads (keyB has no wpo bit, and a
    // dev importer keyed by empty hashes would miss a callee edit). A full
    // "sum" is a superset, so it serves too.
    std::optional<std::string> sum;
    if (bc && noHash)
      sum = cache.get(m.keyB, "sumnh");
    if (bc && !sum)
      sum = cache.get(m.keyB, "sum");
    if (bc && sum) {
      m.bitcode = std::move(*bc);
      loadSummary(*sum, i, m);
      releaseParsed(i, true);
      freeBc(i);
      m.ok = true;
      return;
    }
    if (!ensureParsed(i, es, t))
      return;
    applyTable(moduleOp(i), m.declTable);
    std::string pkg;
    if (auto a = moduleOp(i)->getAttrOfType<mlir::StringAttr>("marmot.package"))
      pkg = a.getValue().str();
    std::string err;
    auto tm = createTargetMachine(opts, err);
    if (!tm) {
      es << jobs[i].in << ": " << err << "\n";
      return;
    }
    LLVMContext ctx;
    auto lm = lowerAndTranslate(*m.parsed, jobs[i].in, opts, *tm, ctx, t, es);
    releaseParsed(i, true);
    freeBc(i);
    if (!lm)
      return;
    auto t0 = std::chrono::steady_clock::now();
    foldConstantBranches(*lm);
    if (opts.optLevel != '0')
      simplifyImportCandidates(*lm, *tm, kImportLimit, kImportSimplifyLimit);
    std::string summary = summarize(*lm, pkg, &t.detail.hash, noHash);
    if (noHashCheck) {
      std::string full = summarize(*lm, pkg), stripped;
      SmallVector<StringRef, 0> lines;
      StringRef(full).split(lines, '\n', -1, false);
      for (StringRef l : lines)
        if (!l.starts_with("H\t"))
          stripped += (l + "\n").str();
      if (stripped != summary) {
        es << jobs[i].in << ": MARMOT_WPO_NOHASH=check: the summary without hashes differs\n";
        return;
      }
      ++noHashChecked;
    }
    loadSummary(summary, i, m);
    double t1 = msSince(t0);
    {
      raw_string_ostream os(m.bitcode);
      WriteBitcodeToFile(*lm, os);
    }
    double t2 = msSince(t0);
    cache.put(m.keyB, "bc", m.bitcode);
    cache.put(m.keyB, noHash ? "sumnh" : "sum", summary);
    m.ok = true;
    t.write += msSince(t0);
    t.detail.sum += t1 - t.detail.hash;
    t.detail.bc += t2 - t1;
    t.detail.put += msSince(t0) - t2;
  });
  jobCost = kCompileCost;
  if (!ok)
    return false;
  // The driver shows backend output only on failure: the count goes to the
  // memlog (MARMOT_MEMLOG).
  if (noHashCheck && memLog) {
    *memLog << "memlog nohash-check " << noHashChecked.load() << " summaries checked\n";
    memLog->flush();
  }

  // -prepare-only with -wpo: the program dependent part is not cacheable
  // ahead of time; phase 1 (escape rounds, bitcode, summaries) is done.
  if (wpo && opts.prepareOnly) {
    stats.cacheHits = cache.hits;
    stats.cacheMisses = cache.misses;
    return ok;
  }

  // The import sources (importSource), made on first use and cached.
  std::vector<std::string> importSrc(mods.size());
  std::vector<std::once_flag> importSrcOnce(mods.size());
  // The bitcode of a module goes when its last reader ends: with that of every
  // module kept to the end, a -release build of tuios held 1 GB more and the
  // last jobs of phase 3 waited for memory one by one. bcReaders counts the
  // jobs that read module si, its own job included (-wpo; dev mode keeps all).
  std::vector<unsigned> bcReaders(mods.size(), 1);
  std::vector<char> ownJobDone(mods.size(), 0), importSrcMade(mods.size(), 0);
  std::mutex bcMu;
  auto trimBitcode = [&](unsigned si) { // bcMu held
    if (bcReaders[si] == 0)
      std::string().swap(importSrc[si]);
    if (bcReaders[si] == 0 || (ownJobDone[si] && importSrcMade[si] && !importSrc[si].empty()))
      std::string().swap(mods[si].bitcode);
  };
  auto source = [&](unsigned si) -> StringRef {
    std::call_once(importSrcOnce[si], [&] {
      ModuleInfo &m = mods[si];
      std::string key = hashHex(m.keyB + "|import-source"), src;
      if (auto c = cache.get(key, "bc")) {
        src = std::move(*c);
      } else {
        StringSet<> importable;
        for (const Def &d : m.defs)
          if (d.importable)
            importable.insert(d.qname);
        src = importSource(m.bitcode, m.job.in, importable);
        if (!src.empty())
          cache.put(key, "bc", src);
      }
      std::lock_guard<std::mutex> l(bcMu);
      importSrc[si] = std::move(src);
      importSrcMade[si] = 1;
      trimBitcode(si);
    });
    return importSrc[si].empty() ? StringRef(mods[si].bitcode) : StringRef(importSrc[si]);
  };

  // Dev mode: every module on its own, plus available_externally copies of
  // small functions from other modules of the same Go package (the frontend
  // splits a package into one module per source file). The object's cache key
  // includes requested bodies and sources of incidental weak definitions.
  if (!wpo) {
    std::vector<std::map<unsigned, std::set<std::string>>> imports(mods.size());
    std::vector<std::string> importKey(mods.size());
    if (opts.wpoImport && opts.optLevel != '0') {
      StringMap<std::pair<unsigned, unsigned>> byName;
      StringSet<> dup;
      for (unsigned mi = 0; mi < mods.size(); ++mi)
        for (unsigned di = 0; di < mods[mi].defs.size(); ++di) {
          const Def &d = mods[mi].defs[di];
          if (d.isFunc && !d.local && !byName.try_emplace(d.qname, mi, di).second)
            dup.insert(d.qname);
        }
      constexpr unsigned kDevImportBudget = 200;
      for (unsigned i = 0; i < mods.size(); ++i) {
        if (mods[i].pkg.empty())
          continue;
        SmallVector<const std::string *, 64> work;
        for (const Def &d : mods[i].defs)
          if (d.isFunc)
            for (const std::string &r : d.refs)
              work.push_back(&r);
        unsigned count = 0;
        std::map<std::string, std::string> taken; // name -> body hash
        while (!work.empty() && count < kDevImportBudget) {
          const std::string &r = *work.pop_back_val();
          auto it = byName.find(r);
          if (it == byName.end() || dup.contains(r))
            continue;
          auto [si, sj] = it->second;
          const Def &callee = mods[si].defs[sj];
          if (si == i || !callee.importable || mods[si].pkg != mods[i].pkg)
            continue;
          if (!imports[i][si].insert(r).second)
            continue;
          ++count;
          ++stats.imported;
          taken[r] = callee.hash;
          for (const std::string &rr : callee.refs)
            work.push_back(&rr);
        }
        for (auto &[n, h] : taken)
          importKey[i] += n + "=" + h + "\n";
        // LinkOnlyNeeded can also resolve a declaration in the caller
        // with a weak or linkonce definition. Its body and dependencies
        // (including a change to home-only) have no requested body hash.
        for (const auto &[si, names] : imports[i])
          if (llvm::any_of(mods[si].defs, [](const Def &d) { return d.copyable; }))
            importKey[i] += "source:" + mods[si].keyB + "\n";
      }
    }
    // Groups of split modules still to compile: (job, group, bitcode, key).
    struct Group {
      unsigned job, index;
      std::string bitcode, key;
    };
    std::vector<Group> groups;
    auto partPath = [&](unsigned i, unsigned g) {
      return g == 0 ? jobs[i].out : jobs[i].out + "." + std::to_string(g) + ".o";
    };
    // OUT.parts lists the objects of a split job.
    auto writeParts = [&](unsigned i, unsigned k, raw_ostream &es) {
      std::string list;
      for (unsigned g = 0; g < k; ++g)
        list += partPath(i, g) + "\n";
      if (!opts.prepareOnly && !writeFile(jobs[i].out + ".parts", list))
        es << jobs[i].out << ".parts: cannot write\n";
    };
    parallel([&](unsigned i, raw_ostream &es, PhaseTimes &t) {
      ModuleInfo &m = mods[i];
      // Output "-": the module is part of the program (its summaries and
      // bodies serve the others) but its own output is not wanted, as for
      // every module but main's with marmot build -emit llvm.
      if (m.job.out == "-")
        return;
      std::string key = hashHex(m.keyB + "|obj|" + importKey[i]);
      if (!opts.prepareOnly)
        sys::fs::remove(m.job.out + ".parts");
      if (cacheObjects) {
        if (auto obj = cache.get(key, "o")) {
          if (!opts.prepareOnly && !writeFile(m.job.out, *obj))
            es << m.job.out << ": cannot write\n";
          fragment(m.job.out, *obj, key);
          return;
        }
        // A split module: the list of its group keys (only when splitting).
        if (auto list = opts.splitInstrs ? cache.get(key, "parts") : std::nullopt) {
          SmallVector<StringRef, 16> keys;
          StringRef(*list).split(keys, '\n', -1, false);
          std::vector<std::string> objs;
          for (StringRef gk : keys)
            if (auto obj = cache.get(gk.str(), "o"))
              objs.push_back(std::move(*obj));
          if (objs.size() == keys.size()) {
            for (unsigned g = 0; g < objs.size() && !opts.prepareOnly; ++g) {
              if (!writeFile(partPath(i, g), objs[g]))
                es << partPath(i, g) << ": cannot write\n";
              fragment(partPath(i, g), objs[g], keys[g].str());
            }
            writeParts(i, objs.size(), es);
            return;
          }
        }
      }
      std::string err;
      auto tm = createTargetMachine(opts, err);
      LLVMContext ctx;
      auto mOr = parseBitcodeFile(MemoryBufferRef(m.bitcode, m.job.in), ctx);
      if (!tm || !mOr) {
        es << m.job.in << ": " << (tm ? toString(mOr.takeError()) : err) << "\n";
        return;
      }
      if (!imports[i].empty() && !importBodies(**mOr, imports[i], mods, ctx, es, m.job.in, source))
        return;
      // Large module: split into groups, compiled below in parallel.
      if (opts.splitInstrs && opts.emit == Emit::Obj && opts.optLevel != '0') {
        unsigned n = 0, nfuncs = 0;
        for (Function &f : **mOr) {
          n += f.getInstructionCount();
          nfuncs += !f.isDeclaration();
        }
        if (n > opts.splitInstrs) {
          auto t0 = std::chrono::steady_clock::now();
          unsigned half = std::max(1u, opts.splitInstrs / 2);
          unsigned k = std::min({16u, nfuncs, (n + half - 1) / half});
          auto bcs = splitModule(**mOr, k, m.keyB, false, m.pkg);
          std::string list;
          std::lock_guard<std::mutex> lock(mu);
          for (unsigned g = 0; g < k; ++g) {
            if (const char *d = getenv("MARMOT_SPLIT_DUMP")) // debugging aid
              writeFile((Twine(d) + "/" + sys::path::filename(m.job.in) + "." + Twine(g) + ".bc").str(),
                        bcs[g]);
            std::string gk = hashHex(fp + "|group|" + bcs[g]);
            list += gk + "\n";
            groups.push_back({i, g, std::move(bcs[g]), gk});
          }
          ++stats.splitModules;
          stats.groups += k;
          if (cacheObjects)
            cache.put(key, "parts", list);
          t.link += msSince(t0);
          return;
        }
      }
      std::string out = m.job.out;
      if (opts.prepareOnly) // the object goes to the cache only
        out = m.job.out + ".prepare.tmp";
      if (!optimizeAndEmit(**mOr, *tm, m.job.in, out, opts, t, es))
        return;
      ++stats.compiled;
      if (auto obj = MemoryBuffer::getFile(out, false, false)) {
        if (cacheObjects)
          cache.put(key, "o", (*obj)->getBuffer());
        fragment(out, (*obj)->getBuffer(), key);
      }
      if (opts.prepareOnly)
        sys::fs::remove(out);
    });
    // The groups, largest first, all threads.
    if (!groups.empty()) {
      llvm::stable_sort(groups, [](const Group &a, const Group &b) {
        return a.bitcode.size() > b.bitcode.size();
      });
      std::vector<unsigned> nparts(jobs.size(), 0);
      for (const Group &g : groups)
        nparts[g.job] = std::max(nparts[g.job], g.index + 1);
      DefaultThreadPool pool(hardware_concurrency(threads));
      beginPhase();
      for (Group &g : groups)
        pool.async([&, gp = &g] {
          // A group weighs its bitcode (with the declarations and imported
          // bodies it carries): on tuios a group of 12 MB of bitcode used
          // about 330 MB compiling, 27 times, close to the 30 of text.
          uint64_t gn = gp->bitcode.size();
          admitWait(gn);
          std::string name = jobs[gp->job].in + "#" + std::to_string(gp->index);
          watchdogBegin(name);
          double gStart = msSince(logStart), gCpu0 = memLog ? threadCpuMs() : 0;
          std::string msgs;
          raw_string_ostream es(msgs);
          PhaseTimes t;
          std::string out = partPath(gp->job, gp->index);
          if (opts.prepareOnly)
            out += ".prepare.tmp";
          bool done = false;
          if (cacheObjects)
            if (auto obj = cache.get(gp->key, "o")) {
              if (!opts.prepareOnly && !writeFile(out, *obj))
                es << out << ": cannot write\n";
              fragment(out, *obj, gp->key);
              done = true;
            }
          if (!done) {
            std::string err;
            auto tm = createTargetMachine(opts, err);
            LLVMContext ctx;
            auto mOr = parseBitcodeFile(MemoryBufferRef(gp->bitcode, name), ctx);
            if (!tm || !mOr) {
              es << name << ": " << (tm ? toString(mOr.takeError()) : err) << "\n";
            } else if (optimizeAndEmit(**mOr, *tm, name, out, opts, t, es)) {
              ++stats.compiled;
              if (auto obj = MemoryBuffer::getFile(out, false, false)) {
                if (cacheObjects)
                  cache.put(gp->key, "o", (*obj)->getBuffer());
                fragment(out, (*obj)->getBuffer(), gp->key);
              }
            }
            if (opts.prepareOnly)
              sys::fs::remove(out);
          }
          watchdogEnd(name);
          releaseFreed();
          if (memLog) {
            std::lock_guard<std::mutex> l(admitMu);
            auto [inUse, held] = recentHeapStats();
            *memLog << format("memlog group %u.%u text %.1f mem %llu admitted %.1f bitcode %.1f start %.0f wall %.0f"
                              " cpu %.0f opt %.0f codegen %.0f heap %llu held %llu load %.0f own %llu imp %llu rt %llu\n",
                              gp->job, gp->index, gn / 1e6, (unsigned long long)(processMemory() >> 20),
                              admitted / 1e6, gp->bitcode.size() / 1e6, gStart, msSince(logStart) - gStart,
                              threadCpuMs() - gCpu0, t.opt, t.codegen, (unsigned long long)(inUse >> 20),
                              (unsigned long long)(held >> 20), t.detail.load, t.detail.own, t.detail.imp,
                              t.detail.rt);
            memLog->flush();
          }
          admitDone(gn);
          report(gp->job, msgs, t);
        });
      pool.wait();
      for (unsigned i = 0; i < jobs.size(); ++i)
        if (nparts[i]) {
          std::string msgs;
          raw_string_ostream es(msgs);
          writeParts(i, nparts[i], es);
          report(i, msgs, PhaseTimes());
        }
    }
    stats.cacheHits = cache.hits;
    stats.cacheMisses = cache.misses;
    if (opts.timePhases)
      for (unsigned i = 0; i < jobs.size(); ++i)
        perJob[i].print(errs, jobs[i].in);
    return ok;
  }

  // Phase 2: definitions by name, roots, reachability. Names are interned
  // to ids first, so the sets below are bit vectors and the maps vectors
  // (string sets and maps took most of the 0.37 s plan of cmd/marmot).
  auto t2 = std::chrono::steady_clock::now();
  StringMap<unsigned> nameId;
  std::vector<StringRef> nameOf; // keys of nameId, which stay put
  auto intern = [&](StringRef n) {
    auto [it, inserted] = nameId.try_emplace(n, unsigned(nameOf.size()));
    if (inserted)
      nameOf.push_back(it->getKey());
    return it->second;
  };
  struct DefIds {
    unsigned name;
    std::vector<unsigned> refs, typeUses;
  };
  std::vector<std::vector<DefIds>> ids(mods.size());
  std::vector<std::vector<unsigned>> addrIds(mods.size());
  std::vector<unsigned> rootIds;
  {
    // Each module interns its names on its own (in parallel), then its
    // distinct names are interned once and its ids mapped.
    struct Local {
      StringMap<unsigned> id;
      std::vector<StringRef> names;
      std::vector<unsigned> global;
    };
    std::vector<Local> local(mods.size());
    auto each = [&](auto fn) {
      DefaultThreadPool pool(hardware_concurrency(threads));
      for (unsigned i : order)
        pool.async([&, i] { fn(i); });
      pool.wait();
    };
    each([&](unsigned i) {
      Local &l = local[i];
      auto lid = [&](StringRef n) {
        auto [it, inserted] = l.id.try_emplace(n, unsigned(l.names.size()));
        if (inserted)
          l.names.push_back(it->getKey());
        return it->second;
      };
      ids[i].resize(mods[i].defs.size());
      for (unsigned j = 0; j < mods[i].defs.size(); ++j) {
        const Def &d = mods[i].defs[j];
        DefIds &x = ids[i][j];
        x.name = lid(d.qname);
        x.refs.reserve(d.refs.size());
        for (const std::string &r : d.refs)
          x.refs.push_back(lid(r));
        for (const std::string &u : d.typeUses)
          x.typeUses.push_back(lid(u));
      }
      for (auto &[name, type] : mods[i].addrTaken)
        addrIds[i].push_back(lid(name));
    });
    for (unsigned i = 0; i < mods.size(); ++i) {
      Local &l = local[i];
      l.global.reserve(l.names.size());
      for (StringRef n : l.names)
        l.global.push_back(intern(n));
      for (const std::string &r : mods[i].extraRoots)
        rootIds.push_back(intern(r));
    }
    each([&](unsigned i) {
      const std::vector<unsigned> &g = local[i].global;
      for (DefIds &x : ids[i]) {
        x.name = g[x.name];
        for (unsigned &r : x.refs)
          r = g[r];
        for (unsigned &u : x.typeUses)
          u = g[u];
      }
      for (unsigned &n : addrIds[i])
        n = g[n];
      local[i] = Local();
    });
  }
  rootIds.push_back(intern("main"));
  rootIds.push_back(intern("marmot_main"));
  if (opts.rtBitcode) {
    std::string err;
    const RuntimeLib *rt = opts.rtBitcode->get(err);
    if (!rt) {
      errs << "marmot-backend: " << err << "\n";
      return false;
    }
    for (const auto &e : rt->referenced)
      rootIds.push_back(intern(e.getKey()));
  }
  const unsigned nnames = nameOf.size();
  std::vector<SmallVector<std::pair<unsigned, unsigned>, 1>> defsOf(nnames);
  for (unsigned i = 0; i < mods.size(); ++i)
    for (unsigned j = 0; j < ids[i].size(); ++j)
      defsOf[ids[i][j].name].push_back({i, j});

  BitVector isRoot(nnames);
  for (unsigned r : rootIds)
    isRoot.set(r);
  for (unsigned n = 0; n < nnames; ++n)
    if (!defsOf[n].empty() && isCName(nameOf[n]))
      isRoot.set(n);

  BitVector live(nnames);
  std::vector<unsigned> work;
  auto mark = [&](unsigned n) {
    if (!live.test(n)) {
      live.set(n);
      work.push_back(n);
    }
  };
  for (unsigned n : isRoot.set_bits())
    mark(n);
  while (!work.empty()) {
    unsigned n = work.back();
    work.pop_back();
    for (auto [mi, di] : defsOf[n])
      for (unsigned r : ids[mi][di].refs)
        mark(r);
  }
  // Phase 3 asks by name.
  auto isLive = [&](StringRef n) {
    auto it = nameId.find(n);
    return it != nameId.end() && live.test(it->second);
  };

  // Imports: a live function in module T calling an importable function
  // defined only in another module S.
  std::vector<std::map<unsigned, std::set<std::string>>> imports(mods.size());
  // The module whose (live or imported) code references a name: -1 none,
  // -2 more than one.
  std::vector<int> usedBy(nnames, -1);
  auto use = [&](unsigned n, unsigned i) {
    int &u = usedBy[n];
    if (u == -1)
      u = int(i);
    else if (u != int(i))
      u = -2;
  };
  // The plan is transitive: an imported body's callees are candidates too
  // (so runtime.slicecopy imported into main brings runtime.memmove along),
  // up to opts.wpoImportBudget imported functions per module (with
  // -import-direct only the callees of the module's own code).
  const unsigned kImportBudget = opts.wpoImportBudget;
  for (unsigned i = 0; i < mods.size(); ++i) {
    SmallVector<unsigned, 64> work;
    DenseSet<unsigned> taken;
    for (unsigned j = 0; j < ids[i].size(); ++j) {
      if (!live.test(ids[i][j].name))
        continue;
      bool isFunc = mods[i].defs[j].isFunc;
      for (unsigned r : ids[i][j].refs) {
        use(r, i);
        if (isFunc)
          work.push_back(r);
      }
    }
    unsigned count = 0;
    while (!work.empty() && opts.wpoImport && opts.optLevel != '0') {
      unsigned r = work.pop_back_val();
      if (defsOf[r].size() != 1)
        continue;
      auto [si, sj] = defsOf[r].front();
      const Def &callee = mods[si].defs[sj];
      if (si == i || !callee.isFunc || !callee.importable || count >= kImportBudget)
        continue;
      if (!taken.insert(r).second)
        continue;
      imports[i][si].insert(nameOf[r].str());
      ++count;
      ++stats.imported;
      for (unsigned rr : ids[si][sj].refs) {
        use(rr, i);
        if (opts.wpoImportTransitive)
          work.push_back(rr);
      }
    }
  }
  for (unsigned i = 0; i < mods.size(); ++i)
    for (unsigned j = 0; j < ids[i].size(); ++j) {
      bool isFunc = mods[i].defs[j].isFunc;
      stats.functions += isFunc;
      stats.liveFunctions += isFunc && live.test(ids[i][j].name);
    }
  // A linkonce or weak definition (type descriptor, itab, generic instance,
  // wrapper) may be copied into any module, and LLVM may fold its constant
  // contents there (an itab slot becomes a direct call). What it references
  // is therefore used everywhere.
  BitVector shared(nnames);
  for (unsigned i = 0; i < mods.size(); ++i)
    for (unsigned j = 0; j < ids[i].size(); ++j)
      if (mods[i].defs[j].copyable && live.test(ids[i][j].name))
        for (unsigned r : ids[i][j].refs)
          shared.set(r);

  // Reflection tables: with no reflect, reflectlite or
  // rtabi code live, a type whose descriptor is used only to allocate needs
  // neither its fields table (typehash, typeequal) nor its methods table
  // (getitab).
  StringSet<> prunable;
  {
    bool reflectLive = false;
    BitVector keep(nnames);
    for (unsigned i = 0; i < mods.size(); ++i)
      for (unsigned j = 0; j < ids[i].size(); ++j) {
        if (!live.test(ids[i][j].name))
          continue;
        const Def &d = mods[i].defs[j];
        StringRef n = d.qname;
        if (d.isFunc && (n.starts_with("reflect.") || n.starts_with("internal/reflectlite.") ||
                         n.starts_with("internal/rtabi.")))
          reflectLive = true;
        for (unsigned u : ids[i][j].typeUses)
          keep.set(u);
      }
    if (!reflectLive && opts.wpoPruneTypes)
      for (unsigned i = 0; i < mods.size(); ++i)
        for (unsigned j = 0; j < ids[i].size(); ++j) {
          const Def &d = mods[i].defs[j];
          unsigned n = ids[i][j].name;
          if (!d.isFunc && live.test(n) && !keep.test(n) && isDescriptor(d.qname))
            prunable.insert(d.qname);
        }
    stats.prunedTypes = prunable.size();
  }

  // Indirect call candidates: address-taken functions by LLVM type.
  // A dead function cannot be the target of a live call. A linkonce or weak
  // candidate may be dropped by its defining module, so another module must
  // not start referencing it; such a candidate counts (keeping the call
  // indirect elsewhere) but is promoted only where it is defined.
  std::map<std::string, std::set<std::string>> byType;
  StringSet<> copyableCand;
  for (unsigned i = 0; i < mods.size(); ++i)
    for (unsigned k = 0; k < addrIds[i].size(); ++k) {
      auto &[name, type] = mods[i].addrTaken[k];
      unsigned n = addrIds[i][k];
      if (!defsOf[n].empty()) {
        if (!live.test(n))
          continue;
        for (auto [mi, di] : defsOf[n])
          if (mods[mi].defs[di].copyable)
            copyableCand.insert(name);
      }
      byType[type].insert(name);
    }
  // An address-taken function is called directly from other modules after
  // promotion, so it must stay global.
  for (auto &[type, names] : byType)
    if (names.size() <= 2)
      for (const std::string &n : names)
        shared.set(nameId.find(n)->second);

  // The whole-program facts phase 3 reads for module i, restricted to what
  // it reads, for its object key (a hash of all of them made every module
  // miss whenever any address-taken function or prunable type changed):
  // - devirtualization reads byType and copyableCand for each LLVM type
  //   called indirectly in i, in the bodies it imports, or in the linkonce
  //   and weak definitions an import may bring along: per type, no
  //   candidate, more than two, or the candidates with their copyable bit
  //   (a local candidate of another module by that module's keyB);
  // - the reflection table drop reads prunable for i's own descriptors.
  // Whether i defines a candidate follows from keyB, the live definitions
  // and the imports, which the key holds too. backend/test/driver/
  // wpo-objkey.mlir checks both directions: a hit when an unrelated
  // address-taken function appears, a miss when a candidate of a type i
  // calls appears.
  auto objKeyFacts = [&](unsigned i) {
    std::set<std::string> types;
    for (const Def &d : mods[i].defs)
      types.insert(d.callTypes.begin(), d.callTypes.end());
    for (auto &[si, names] : imports[i])
      for (const Def &d : mods[si].defs)
        if (d.copyable || names.count(d.qname))
          types.insert(d.callTypes.begin(), d.callTypes.end());
    std::string k = "dv:";
    const std::string self = std::to_string(i);
    for (const std::string &ty : types) {
      k += ty + "=";
      auto it = byType.find(ty);
      if (it == byType.end()) {
        k += "-";
      } else if (it->second.size() > 2) {
        k += ">2";
      } else {
        for (const std::string &q : it->second) {
          StringRef name = q;
          if (name.contains(':')) {
            auto [mod, local] = name.split(':');
            unsigned mi = 0;
            if (mod == self)
              k += "@:";
            else if (!mod.getAsInteger(10, mi) && mi < mods.size())
              k += mods[mi].keyB + ":";
            else
              k += mod.str() + ":";
            k += local.str();
          } else {
            k += q;
          }
          k += copyableCand.contains(q) ? "+o," : ",";
        }
      }
      k += "\n";
    }
    k += "|pr:";
    if (!prunable.empty())
      for (const Def &d : mods[i].defs) {
        StringRef n = d.qname;
        StringRef desc = n.ends_with(".uncommon") ? n.drop_back(strlen(".uncommon")) : n;
        if (!d.isFunc && prunable.contains(desc))
          k += n.str() + "\n";
      }
    return hashHex(k);
  };

  // Functions each module internalizes: live, external, defined only there,
  // used by no other module, not referenced by copyable definitions, not
  // roots.
  std::vector<std::vector<std::string>> internal(mods.size());
  for (unsigned i = 0; i < mods.size(); ++i) {
    for (unsigned j = 0; j < ids[i].size(); ++j) {
      const Def &d = mods[i].defs[j];
      unsigned n = ids[i][j].name;
      if (!d.isFunc || d.local || !live.test(n) || isRoot.test(n) || shared.test(n))
        continue;
      if (defsOf[n].size() != 1)
        continue;
      int u = usedBy[n];
      if (u == -2 || (u >= 0 && u != int(i)))
        continue;
      internal[i].push_back(d.qname);
    }
    llvm::sort(internal[i]);
  }
  total.link += msSince(t2);

  // -split-adapt: the program's bitcode size, rounded down to a quarter
  // octave so that most edits keep the value (it is part of every module's
  // key). It depends only on the program, not on the job count, so the
  // groups and the output are the same on every machine.
  uint64_t adaptBytes = 0;
  if (opts.splitAdapt && opts.splitInstrs) {
    uint64_t sum = 0;
    for (const ModuleInfo &m : mods)
      sum += m.bitcode.size();
    if (sum) {
      unsigned q = unsigned(std::floor(std::log2(double(sum)) * 4));
      adaptBytes = uint64_t(std::exp2(q / 4.0));
    }
  }
  // The split threshold of a module of n instructions and bytes of bitcode:
  // the program's instructions (estimated at this module's density) over
  // 16, about two groups for each of 8 jobs, within [2000, splitInstrs].
  // Without -split-adapt, splitInstrs.
  auto splitThreshold = [&](uint64_t n, uint64_t bytes) -> unsigned {
    if (!adaptBytes || !bytes)
      return opts.splitInstrs;
    uint64_t est = n * adaptBytes / bytes / 16;
    return unsigned(std::clamp<uint64_t>(est, std::min(2000u, opts.splitInstrs), opts.splitInstrs));
  };

  const bool oneOwner = opts.emit == Emit::Obj && opts.optLevel != '0' &&
                        oneOwnerOn(opts, opts.timePhases ? &errs : nullptr);
  // Phase 3, largest live code first.
  std::stable_sort(order.begin(), order.end(), [&](unsigned a, unsigned b) {
    return mods[a].bitcode.size() > mods[b].bitcode.size();
  });
  std::atomic<unsigned> internalized{0};
  // Large modules are split into groups after the whole-program rewrite
  // (as in dev mode, splitModule): the groups compile in parallel and are
  // cached by their bitcode, so an edit recompiles the groups it changed.
  // The main module of cmd/marmot (4.3 MB of MLIR) took 3.1 s on one
  // thread after every edit.
  struct Group {
    unsigned job, index;
    std::string bitcode, key;
    bool rtLinked = false; // the runtime bitcode is linked in already (-split-adapt)
    unsigned long long grpCopies = 0; // MARMOT_MEMLOG: instructions copied from other groups
    std::vector<OwnerDef> defs;
    uint64_t offset = 0, stored = 0;
    uint64_t size() const { return stored ? stored : bitcode.size(); }

    Expected<std::unique_ptr<Module>> read(int fd, StringRef name, LLVMContext &ctx) const {
      if (!stored)
        return parseBitcodeFile(MemoryBufferRef(bitcode, name), ctx);
      auto slice = MemoryBuffer::getOpenFileSlice(fd, name, stored, offset);
      if (!slice)
        return errorCodeToError(slice.getError());
      return parseBitcodeFile((*slice)->getMemBufferRef(), ctx);
    }

    // Cache the inputs to the election, never its outcome. A nearby edit
    // can change the owner without changing this module's imports or split.
    // All fields are length-prefixed, including bitcode and LLVM names.
    void save(raw_ostream &os) const {
      auto field = [&](StringRef s) { os << s.size() << ':' << s; };
      os << (rtLinked ? '1' : '0');
      field(key);
      field(bitcode);
      os << defs.size() << ':';
      for (const OwnerDef &d : defs) {
        os << (d.needsBody ? '1' : '0');
        field(d.name);
        field(d.contract);
      }
    }
    bool load(StringRef &in) {
      auto count = [&](size_t &n) {
        return !in.consumeInteger(10, n) && in.consume_front(":") && n <= in.size();
      };
      auto field = [&](std::string &s) {
        size_t n;
        if (!count(n))
          return false;
        s = in.take_front(n).str();
        in = in.drop_front(n);
        return true;
      };
      rtLinked = in.consume_front("1");
      size_t n;
      if ((!rtLinked && !in.consume_front("0")) || !field(key) || !field(bitcode) || !count(n))
        return false;
      for (size_t i = 0; i < n; ++i) {
        OwnerDef &d = defs.emplace_back();
        d.needsBody = in.consume_front("1");
        if ((!d.needsBody && !in.consume_front("0")) || !field(d.name) || !field(d.contract))
          return false;
      }
      return true;
    }
  };
  std::vector<Group> groups;
  // Only the names and contracts need to wait in memory for the election.
  // One unlinked scratch file holds the bitcode, including in uncached
  // builds. Keep it independent of cache eviction. Writes run under mu,
  // then workers read disjoint slices only on object misses.
  int pendingFD = -1;
  std::unique_ptr<raw_fd_ostream> pending;
  if (oneOwner && !jobs.empty()) {
    SmallString<256> model(cacheDir.empty() ? sys::path::parent_path(jobs.front().out)
                                            : StringRef(cacheDir));
    sys::path::append(model, "wpo-%%%%%%");
    SmallString<256> path;
    if (!sys::fs::createUniqueFile(model, pendingFD, path, sys::fs::OF_None, 0600)) {
      pending = std::make_unique<raw_fd_ostream>(pendingFD, true, true);
      sys::fs::remove(path);
    }
  }
  bool canStore = bool(pending);
  auto enqueue = [&](Group &g) {
    if (canStore) {
      g.offset = pending->tell();
      *pending << g.bitcode;
      if (!pending->has_error()) {
        g.stored = g.bitcode.size();
        std::string().swap(g.bitcode);
      } else {
        // Keep this and subsequent groups in memory on a short write.
        pending->clear_error();
        canStore = false;
      }
    }
    groups.push_back(std::move(g));
  };
  auto partPath = [&](unsigned i, unsigned g) {
    return g == 0 ? jobs[i].out : jobs[i].out + "." + std::to_string(g) + ".o";
  };
  auto writeParts = [&](unsigned i, unsigned k, raw_ostream &es) {
    std::string list;
    for (unsigned g = 0; g < k; ++g)
      list += partPath(i, g) + "\n";
    if (!writeFile(jobs[i].out + ".parts", list))
      es << jobs[i].out << ".parts: cannot write\n";
  };
  // With one owner every module goes to the groups below, split or whole.
  if (oneOwner)
    jobCost = kSplitCost;
  for (const auto &from : imports)
    for (const auto &[si, names] : from)
      ++bcReaders[si];
  parallel([&](unsigned i, raw_ostream &es, PhaseTimes &t) {
    ModuleInfo &info = mods[i];
    auto readDone = make_scope_exit([&] {
      std::lock_guard<std::mutex> l(bcMu);
      ownJobDone[i] = 1;
      --bcReaders[i];
      trimBitcode(i);
      for (const auto &[si, names] : imports[i]) {
        --bcReaders[si];
        trimBitcode(si);
      }
    });
    if (info.job.out == "-") // no output wanted (as in dev mode)
      return;
    auto t0 = std::chrono::steady_clock::now();
    sys::fs::remove(info.job.out + ".parts");
    // The key: this module's bitcode, which of its definitions are live, what
    // it internalizes, and the bitcode of every module it imports from.
    std::string key;
    // With one owner, even cached groups participate in the election.
    // Object lookup waits until we know which names this group owns.
    if (cacheObjects) {
      // Whole-program data enters only as far as this module reads it
      // (objKeyFacts): one hash of the whole program here made every module
      // miss when any address-taken function or prunable type changed.
      std::string k = info.keyB + "|wpo|" + objKeyFacts(i) + "|";
      if (adaptBytes)
        k += "adapt-calls8" + std::to_string(adaptBytes) + "|";
      std::vector<std::string> liveDefs;
      for (const Def &d : info.defs)
        if (isLive(d.qname))
          liveDefs.push_back(d.local ? "@:" + d.qname.substr(d.qname.find(':') + 1)
                                     : d.qname);
      llvm::sort(liveDefs);
      for (const std::string &n : liveDefs)
        k += n + "\n";
      k += "|int|";
      for (const std::string &n : internal[i])
        k += n + "\n";
      k += "|imp|";
      for (auto &[si, names] : imports[i]) {
        k += mods[si].keyB + ":";
        for (const std::string &n : names)
          k += n + ",";
        k += "\n";
      }
      key = hashHex(k);
      if (oneOwner) {
        if (auto saved = cache.getPrepared(key)) {
          StringRef in = *saved;
          std::vector<Group> ready;
          while (!in.empty()) {
            Group g{i, unsigned(ready.size()), {}, {}, false, 0, {}};
            if (!g.load(in)) {
              ready.clear();
              break;
            }
            ready.push_back(std::move(g));
          }
          if (!ready.empty()) {
            std::lock_guard<std::mutex> lock(mu);
            if (ready.size() > 1) {
              ++stats.splitModules;
              stats.groups += ready.size();
            }
            for (Group &g : ready)
              enqueue(g);
            internalized += internal[i].size();
            t.link += msSince(t0);
            return;
          }
        }
      } else if (auto obj = cache.get(key, "o")) {
        if (!writeFile(info.job.out, *obj))
          es << info.job.out << ": cannot write\n";
        fragment(info.job.out, *obj, key);
        internalized += internal[i].size();
        t.link += msSince(t0);
        return;
      }
      // A split module whose groups are all cached.
      if (auto list = !oneOwner && opts.splitInstrs ? cache.get(key, "parts") : std::nullopt) {
        SmallVector<StringRef, 16> keys;
        StringRef(*list).split(keys, '\n', -1, false);
        std::vector<std::string> objs;
        for (StringRef gk : keys)
          if (auto obj = cache.get(gk.str(), "o"))
            objs.push_back(std::move(*obj));
        if (objs.size() == keys.size()) {
          for (unsigned g = 0; g < objs.size(); ++g) {
            if (!writeFile(partPath(i, g), objs[g]))
              es << partPath(i, g) << ": cannot write\n";
            fragment(partPath(i, g), objs[g], keys[g].str());
          }
          writeParts(i, objs.size(), es);
          internalized += internal[i].size();
          t.link += msSince(t0);
          return;
        }
      }
    }
    std::string err;
    auto tLoad = std::chrono::steady_clock::now();
    auto tm = createTargetMachine(opts, err);
    LLVMContext ctx;
    auto mOr = getLazyBitcodeModule(MemoryBufferRef(info.bitcode, info.job.in), ctx);
    if (!tm || !mOr) {
      es << info.job.in << ": " << (tm ? toString(mOr.takeError()) : err) << "\n";
      return;
    }
    std::unique_ptr<Module> m = std::move(*mOr);
    // Dead definitions become declarations, never parsed.
    SmallVector<GlobalValue *, 64> deadLocal;
    for (Function &f : *m)
      if (!f.isDeclaration() && !isLive(qualify(f, i))) {
        f.deleteBody();
        f.setComdat(nullptr);
        if (f.hasLocalLinkage())
          deadLocal.push_back(&f);
      }
    for (GlobalVariable &v : m->globals())
      if (!v.isDeclaration() && !v.hasAppendingLinkage() && !isLive(qualify(v, i))) {
        v.setInitializer(nullptr);
        v.setComdat(nullptr);
        if (v.hasLocalLinkage())
          deadLocal.push_back(&v);
        else
          v.setLinkage(GlobalValue::ExternalLinkage);
      }
    for (GlobalValue *gv : deadLocal) {
      if (gv->use_empty()) {
        gv->eraseFromParent();
      } else {
        gv->setLinkage(GlobalValue::ExternalLinkage);
        gv->setVisibility(GlobalValue::DefaultVisibility);
      }
    }
    // Internalize functions only this module uses. Never variables: a Go
    // package variable is a GC root even if nothing reads it (its object's
    // finalizer must not run), and LLVM deletes internal globals that are
    // only stored to.
    for (const std::string &n : internal[i])
      if (Function *f = m->getFunction(n); f && !f->isDeclaration()) {
        f->setLinkage(GlobalValue::InternalLinkage);
        ++internalized;
      }
    if (Error e = m->materializeAll()) {
      es << info.job.in << ": " << toString(std::move(e)) << "\n";
      return;
    }
    // Drop the fields and methods tables of prunable types: null the
    // pointer and zero the count that follows it, in the descriptor
    // (structtype.fields, nfields) and its uncommon part (methods, mcount,
    // xcount). Every copy of a linkonce descriptor gets the same rewrite.
    if (!prunable.empty())
      for (GlobalVariable &v : m->globals()) {
        if (!v.hasInitializer() || !v.getName().starts_with("type:"))
          continue;
        StringRef n = v.getName();
        bool isUncommon = n.ends_with(".uncommon");
        StringRef desc = isUncommon ? n.drop_back(strlen(".uncommon")) : n;
        if (!prunable.contains(desc))
          continue;
        std::string table = (desc + (isUncommon ? ".methods" : ".fields")).str();
        auto *cs = dyn_cast<ConstantStruct>(v.getInitializer());
        if (!cs)
          continue;
        SmallVector<Constant *, 8> elems;
        for (unsigned e = 0; e < cs->getNumOperands(); ++e)
          elems.push_back(cs->getOperand(e));
        bool changed = false;
        for (unsigned e = 0; e < elems.size(); ++e) {
          auto *g = dyn_cast<GlobalValue>(elems[e]->stripPointerCasts());
          if (!g || g->getName() != table)
            continue;
          elems[e] = Constant::getNullValue(elems[e]->getType());
          unsigned counts = isUncommon ? 2 : 1;
          for (unsigned c = 1; c <= counts && e + c < elems.size(); ++c)
            if (elems[e + c]->getType()->isIntegerTy())
              elems[e + c] = Constant::getNullValue(elems[e + c]->getType());
          changed = true;
        }
        if (changed)
          v.setInitializer(ConstantStruct::get(cs->getType(), elems));
      }

    // Imports.
    t.detail.load += msSince(tLoad);
    auto tImport = std::chrono::steady_clock::now();
    if (!importBodies(*m, imports[i], mods, ctx, es, info.job.in, source))
      return;
    t.detail.import += msSince(tImport);
    auto tDevirt = std::chrono::steady_clock::now();
    // Guarded devirtualization of indirect calls (func values, interface
    // methods): when at most two address-taken functions in the program have
    // the call's type, call them directly behind a pointer compare; the
    // original indirect call stays on the fallback path.
    if (opts.optLevel != '0') {
      SmallVector<CallBase *, 64> indirect;
      for (Function &f : *m)
        if (!f.isDeclaration())
          for (BasicBlock &bb : f)
            for (Instruction &inst : bb)
              if (auto *cb = dyn_cast<CallBase>(&inst);
                  cb && cb->isIndirectCall() && !cb->isInlineAsm())
                indirect.push_back(cb);
      for (CallBase *cb : indirect) {
        auto it = byType.find(typeString(cb->getFunctionType()));
        if (it == byType.end() || it->second.size() > 2)
          continue;
        SmallVector<Function *, 2> targets;
        for (const std::string &q : it->second) {
          StringRef name = q;
          if (name.contains(':')) { // local symbol: only from its own module
            auto [mod, local] = name.split(':');
            if (mod != std::to_string(i))
              break;
            name = local;
          }
          Function *f = m->getFunction(name);
          if (copyableCand.contains(q) && (!f || f->isDeclaration()))
            break; // not defined here: may not exist at link time
          if (!f)
            f = Function::Create(cb->getFunctionType(), GlobalValue::ExternalLinkage, name,
                                 m.get());
          if (f->getFunctionType() != cb->getFunctionType())
            break;
          targets.push_back(f);
        }
        if (targets.size() != it->second.size())
          continue;
        CallBase *cur = cb;
        unsigned promoted = 0;
        for (Function *f : targets) {
          if (!isLegalToPromote(*cur, f))
            break;
          MDNode *w = MDBuilder(ctx).createBranchWeights(1000, 1);
          promoteCallWithIfThenElse(*cur, f, w);
          ++promoted;
          ++stats.devirtualized;
          // promoteCallWithIfThenElse leaves cur as the indirect fallback.
        }
        // Closed world: every Go func value and itab entry points at an
        // address-taken function of the program, so with all candidates
        // promoted the fallback cannot run. A trap there (instead of the
        // indirect call) frees the hot path from an unknown call that
        // clobbers memory; if the assumption were ever wrong it fails loudly.
        if (promoted == targets.size() && opts.wpoClosedWorld) {
          IRBuilder<> ib(cur);
          ib.CreateIntrinsic(Intrinsic::trap, ArrayRef<Type *>{}, ArrayRef<Value *>{});
          if (!cur->getType()->isVoidTy())
            cur->replaceAllUsesWith(PoisonValue::get(cur->getType()));
          cur->eraseFromParent();
        }
      }
    }
    t.detail.devirt += msSince(tDevirt);
    if (opts.splitInstrs && opts.emit == Emit::Obj && opts.optLevel != '0') {
      auto tSplit = std::chrono::steady_clock::now();
      unsigned n = 0, nfuncs = 0;
      for (Function &f : *m) {
        n += f.getInstructionCount();
        nfuncs += !f.isDeclaration();
      }
      unsigned limit = splitThreshold(n, info.bitcode.size());
      // -split-adapt keeps the runtime module whole when it holds the
      // channel core (runtime.chanrecv live): split, it lost a scheduler-
      // heavy program's interprocedural optimization and code locality
      // (pingpong -release 7% slower; a third of that was link order). A
      // program without channels (hello) still splits it.
      if (adaptBytes)
        if (Function *rf = m->getFunction("runtime.chanrecv"); rf && !rf->isDeclaration())
          limit = opts.splitInstrs;
      if (n > limit) {
        // -split-adapt: the runtime bitcode is linked in before the split,
        // so its internal helpers (lock_slow and the like, which the runtime
        // archive keeps as local symbols) are cut like the module's own
        // locals: one definition in one group, the other groups call it.
        // Linked in each group instead, every group carried its own copy
        // (pingpong -release: lock_slow in 5 objects, 5% slower).
        bool rtLinked = false;
        if (adaptBytes && opts.rtBitcode) {
          std::string rterr;
          const RuntimeLib *rt = opts.rtBitcode->get(rterr);
          if (!rt || !linkRuntimeBitcode(*m, *rt, rterr)) {
            es << info.job.in << ": " << rterr << "\n";
            return;
          }
          rtLinked = true;
        }
        unsigned half = std::max(1u, limit / 2);
        unsigned k = std::min({16u, nfuncs, (n + half - 1) / half});
        std::vector<unsigned long long> grp;
        std::vector<std::vector<OwnerDef>> defs;
        auto bcs = splitModule(*m, k, info.keyB, adaptBytes != 0, info.pkg,
                               memLog ? &grp : nullptr, oneOwner ? &defs : nullptr);
        std::string list;
        raw_string_ostream os(list);
        std::vector<Group> ready;
        for (unsigned g = 0; g < k; ++g) {
          std::string gk = hashHex(fp + "|wpo-group|" + bcs[g]);
          ready.push_back({i, g, std::move(bcs[g]), gk, rtLinked, g < grp.size() ? grp[g] : 0, {}});
          if (oneOwner) {
            ready.back().defs = std::move(defs[g]);
            if (cacheObjects)
              ready.back().save(os);
          } else {
            os << gk << "\n";
          }
        }
        if (cacheObjects && !key.empty()) {
          if (oneOwner)
            cache.putPrepared(key, list);
          else
            cache.put(key, "parts", list);
        }
        std::lock_guard<std::mutex> lock(mu);
        for (Group &g : ready)
          enqueue(g);
        ++stats.splitModules;
        stats.groups += k;
        t.detail.split += msSince(tSplit);
        t.link += msSince(t0);
        return;
      }
      t.detail.split += msSince(tSplit);
    }
    if (oneOwner) {
      // An unsplit module also competes with copies in split groups.
      Group g{i, 0, {}, {}, false, 0, ownerDefs(*m)};
      {
        raw_string_ostream os(g.bitcode);
        WriteBitcodeToFile(*m, os);
      }
      g.key = hashHex(fp + "|wpo-single|" + g.bitcode);
      if (cacheObjects) {
        std::string data;
        raw_string_ostream saved(data);
        g.save(saved);
        cache.putPrepared(key, data);
      }
      std::lock_guard<std::mutex> lock(mu);
      enqueue(g);
      t.link += msSince(t0);
      return;
    }
    t.link += msSince(t0);
    if (!optimizeAndEmit(*m, *tm, info.job.in, info.job.out, opts, t, es))
      return;
    ++stats.compiled;
    if (auto obj = MemoryBuffer::getFile(info.job.out, false, false)) {
      if (cacheObjects)
        cache.put(key, "o", (*obj)->getBuffer());
      fragment(info.job.out, (*obj)->getBuffer(), key);
    }
  });
  jobCost = kCompileCost;
  // The groups need none of the summaries.
  for (ModuleInfo &m : mods)
    std::vector<Def>().swap(m.defs);
  // D: the groups, largest first, on all threads.
  if (!groups.empty()) {
    if (oneOwner) {
      OwnerPlan plan;
      llvm::sort(groups, [](const Group &a, const Group &b) {
        return std::tie(a.job, a.index) < std::tie(b.job, b.index);
      });
      for (const Group &g : groups)
        plan.add(g.defs);
      for (Group &g : groups)
        g.key = plan.assign(g.key, g.defs);
    }
    CompileOptions noRt = opts; // for groups with the runtime linked in
    noRt.rtBitcode = nullptr;
    llvm::stable_sort(groups, [](const Group &a, const Group &b) {
      return a.size() > b.size();
    });
    std::vector<unsigned> nparts(jobs.size(), 0);
    for (const Group &g : groups)
      nparts[g.job] = std::max(nparts[g.job], g.index + 1);
    DefaultThreadPool pool(hardware_concurrency(threads));
    beginPhase();
    for (Group &g : groups)
      pool.async([&, gp = &g] {
        // A group weighs its bitcode (with the declarations and imported
        // bodies it carries): on tuios a group of 12 MB of bitcode used
        // about 330 MB compiling, 27 times, close to the 30 of text.
        uint64_t gn = gp->size();
        admitWait(gn);
        std::string name = jobs[gp->job].in + "#" + std::to_string(gp->index);
        watchdogBegin(name);
          double gStart = msSince(logStart), gCpu0 = memLog ? threadCpuMs() : 0;
        std::string msgs;
        raw_string_ostream es(msgs);
        PhaseTimes t;
        std::string out = partPath(gp->job, gp->index);
        bool done = false;
        if (cacheObjects)
          if (auto obj = cache.get(gp->key, "o")) {
            if (!writeFile(out, *obj))
              es << out << ": cannot write\n";
            fragment(out, *obj, gp->key);
            done = true;
          }
        if (!done) {
          std::string err;
          auto tm = createTargetMachine(opts, err);
          LLVMContext ctx;
          auto tLoad = std::chrono::steady_clock::now();
          auto mOr = gp->read(pendingFD, name, ctx);
          t.detail.load += msSince(tLoad);
          if (!tm || !mOr) {
            es << name << ": " << (tm ? toString(mOr.takeError()) : err) << "\n";
          } else {
            if (oneOwner)
              OwnerPlan::apply(**mOr, gp->defs);
            if (optimizeAndEmit(**mOr, *tm, name, out, gp->rtLinked ? noRt : opts, t, es)) {
              ++stats.compiled;
              if (auto obj = MemoryBuffer::getFile(out, false, false)) {
                if (cacheObjects)
                  cache.put(gp->key, "o", (*obj)->getBuffer());
                fragment(out, (*obj)->getBuffer(), gp->key);
              }
            }
          }
        }
        watchdogEnd(name);
        releaseFreed();
        if (memLog) {
          std::lock_guard<std::mutex> l(admitMu);
          auto [inUse, held] = recentHeapStats();
            *memLog << format("memlog group %u.%u text %.1f mem %llu admitted %.1f bitcode %.1f start %.0f wall %.0f"
                              " cpu %.0f opt %.0f codegen %.0f heap %llu held %llu load %.0f own %llu imp %llu grp %llu rt %llu\n",
                              gp->job, gp->index, gn / 1e6, (unsigned long long)(processMemory() >> 20),
                              admitted / 1e6, gn / 1e6, gStart, msSince(logStart) - gStart,
                              threadCpuMs() - gCpu0, t.opt, t.codegen, (unsigned long long)(inUse >> 20),
                              (unsigned long long)(held >> 20), t.detail.load, t.detail.own,
                              t.detail.imp - std::min(t.detail.imp, gp->grpCopies), gp->grpCopies,
                              t.detail.rt);
          memLog->flush();
        }
        admitDone(gn);
        report(gp->job, msgs, t);
      });
    pool.wait();
    for (unsigned i = 0; i < jobs.size(); ++i)
      if (nparts[i] && (!oneOwner || nparts[i] > 1)) {
        std::string msgs;
        raw_string_ostream es(msgs);
        writeParts(i, nparts[i], es);
        report(i, msgs, PhaseTimes());
      }
  }
  stats.internalized = internalized;
  stats.cacheHits = cache.hits;
  stats.cacheMisses = cache.misses;
  if (opts.timePhases)
    for (unsigned i = 0; i < jobs.size(); ++i)
      perJob[i].print(errs, jobs[i].in);
  return ok;
}

} // namespace marmot
