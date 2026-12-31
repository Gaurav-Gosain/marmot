// marmot-backend: compiles MLIR modules produced by the marmot frontend to
// object files.
//
//   marmot-backend [-O2] [-emit=obj|asm|llvm|bc|mlir] [-rt-bitcode path] -o out in.mlir
//   marmot-backend -batch jobs.txt -j N      (one "in out" pair per line; out "-":
//                                            the module takes part, no output)
#include "marmot/Driver/Pipeline.h"
#include "marmot/Driver/RuntimeBitcode.h"
#include "marmot/Driver/Watchdog.h"
#include "marmot/Driver/WholeProgram.h"

#include "llvm/ADT/StringExtras.h"
#if MARMOT_PLAY_TOOLS
#include "llvm/CodeGen/CommandFlags.h"
#endif
#include "llvm/Support/CommandLine.h"
#include "llvm/Support/JSON.h"
#include "llvm/Support/InitLLVM.h"
#include "llvm/Support/MemoryBuffer.h"
#include "llvm/Support/ThreadPool.h"
#include "llvm/Support/Threading.h"
#include "llvm/Support/Format.h"
#include "llvm/Support/raw_ostream.h"

#include <algorithm>
#include <atomic>
#include <cstdlib>
#include <iostream>
#include <thread>

#if defined(__unix__) || defined(__APPLE__)
#include <sched.h>
#include <sys/resource.h>
#endif
#include <chrono>
#include <mutex>

using namespace llvm;

static cl::OptionCategory cat("marmot-backend options");

static cl::opt<std::string> inputFile(cl::Positional, cl::desc("<input.mlir>"),
                                      cl::cat(cat));
static cl::opt<std::string> outputFile("o", cl::desc("Output file"),
                                       cl::value_desc("path"), cl::cat(cat));
static cl::opt<std::string> optLevel("O", cl::desc("Optimization level: 0,1,2,3,s,z"),
                                     cl::Prefix, cl::init("2"), cl::cat(cat));
static cl::opt<marmot::Emit> emitKind(
    "emit", cl::desc("Output kind"), cl::init(marmot::Emit::Obj),
    cl::values(clEnumValN(marmot::Emit::Obj, "obj", "object file"),
               clEnumValN(marmot::Emit::Asm, "asm", "assembly"),
               clEnumValN(marmot::Emit::LLVM, "llvm", "LLVM IR text"),
               clEnumValN(marmot::Emit::BC, "bc", "LLVM bitcode"),
               clEnumValN(marmot::Emit::MLIR, "mlir", "MLIR after lowering")),
    cl::cat(cat));
static cl::opt<std::string> rtBitcode("rt-bitcode",
                                      cl::desc("Runtime core bitcode to import from"),
                                      cl::value_desc("path"), cl::cat(cat));
static cl::opt<std::string> targetTriple("target", cl::desc("Target triple (default: host)"),
                                         cl::cat(cat));
#if MARMOT_PLAY_TOOLS
// lld in the same module registers LLVM's codegen flags (-mcpu, -mattr, ...);
// a second -mcpu or -mattr aborts at start, so read those flags instead.
static std::string targetCPUValue() { return llvm::codegen::getMCPU(); }
static std::string targetAttrsValue() { return llvm::join(llvm::codegen::getMAttrs(), ","); }
#else
static cl::opt<std::string> targetCPU("mcpu", cl::desc("Target CPU (default: x86-64 (v1) on x86-64, generic on arm64, apple-m1 on darwin/arm64; native: the host CPU and its features)"),
                                      cl::cat(cat));
static cl::opt<std::string> targetAttrs("mattr", cl::desc("Target features"),
                                        cl::cat(cat));
static std::string targetCPUValue() { return targetCPU; }
static std::string targetAttrsValue() { return targetAttrs; }
#endif
static cl::opt<std::string> batchFile("batch",
                                      cl::desc("File with one \"in out\" pair per line"),
                                      cl::value_desc("path"), cl::cat(cat));
static cl::opt<unsigned> jobs("j", cl::desc("Parallel jobs in batch mode (0: all cores, "
                                             "capped by MARMOT_MAX_JOBS when set)"),
                              cl::init(0), cl::cat(cat));
static cl::opt<bool> timePhases("time", cl::desc("Report time per phase"), cl::cat(cat));
static cl::opt<bool> initOptNone(
    "init-optnone", cl::init(true),
    cl::desc("Do not optimize Go package init functions (they run once)"), cl::cat(cat));
static cl::opt<bool> noEscape("no-escape", cl::desc("Disable the go-escape pass"),
                              cl::cat(cat));
static cl::opt<bool> noDevirt("no-devirt", cl::desc("Disable the go-devirt pass"),
                              cl::cat(cat));
static cl::opt<bool> noOpenDefers("no-open-defers",
                                  cl::desc("Disable the go-open-defers pass"), cl::cat(cat));
static cl::opt<bool> noStrings("no-strings", cl::desc("Disable the go-strings pass"),
                               cl::cat(cat));
static cl::opt<bool> noBoolPack("no-bool-pack", cl::desc("Disable the go-bool-pack pass"),
                                cl::cat(cat));
static cl::opt<bool> noBCE("no-bce", cl::desc("Disable the go-bce pass"), cl::cat(cat));
static cl::opt<bool> wpo("wpo",
                         cl::desc("Batch mode: compile the jobs as one program (drop "
                                  "unreachable code, internalize, import across modules)"),
                         cl::cat(cat));
static cl::opt<std::string> cacheDir(
    "cache-dir", cl::desc("Batch mode: cache directory for summaries, bitcode and objects"),
    cl::value_desc("dir"), cl::cat(cat));
static cl::opt<bool> noClosedWorld(
    "no-closed-world",
    cl::desc("-wpo: keep the indirect fallback of devirtualized calls"), cl::cat(cat));
static cl::opt<bool> noPruneTypes(
    "no-prune-types", cl::desc("-wpo: keep every type's fields and methods tables"),
    cl::cat(cat));
static cl::opt<unsigned> splitLarge(
    "split-large",
    cl::desc("Batch without -wpo: split modules above N instructions into function groups "
             "compiled in parallel; writes OUT.parts (0: off)"),
    cl::init(0));
static cl::opt<bool> splitAdapt(
    "split-adapt",
    cl::desc("With -wpo and -split-large: split a module above about a sixteenth of the "
             "program's instructions, at least 2000, at most the -split-large value"),
    cl::init(false));
static cl::opt<bool> pclnFrags(
    "pcln-frags", cl::desc("Batch: write a pc table fragment OUT.pcln next to each object"));
static cl::opt<bool> mergeFunctions(
    "merge-functions",
    cl::desc("MergeFunctions at -Os/-Oz (off by default: merged defer thunks break recover)"));
static cl::opt<bool> race(
    "race",
    cl::desc("instrument functions marked sanitize_thread with ThreadSanitizer (the race detector)"),
    cl::init(false));
static cl::opt<bool> serve(
    "serve", cl::desc("Serve batch requests: one JSON object per line on stdin "
                      "({\"batch\":FILE,\"threads\":N,\"cache\":DIR}), one reply line "
                      "on stdout ({\"ok\":true} or {\"ok\":false,\"error\":TEXT,\"exit\":N}); "
                      "the options of the command line apply to every request"));
static cl::opt<bool> tier0(
    "tier0", cl::desc("Batch: compile with the tier0 code generator, LLVM -O0 for the functions "
                      "it leaves (implies -O 0)"));
static cl::opt<std::string> tier1Spool(
    "tier1-spool",
    cl::desc("-tier0 batch: spool the modules it compiles in DIR for background tier 1 and use "
             "the -O2 objects tier 1 cached (needs -cache-dir)"),
    cl::value_desc("DIR"));
static cl::opt<bool> tier1SpoolCached(
    "tier1-spool-cached",
    cl::desc("-tier1-spool: also spool the modules whose tier0 objects come from the cache and that "
             "have no -O2 object yet"));
static cl::opt<bool> tier1Run(
    "tier1-run",
    cl::desc("Background tier 1: compile the modules of -tier1-spool at -O2 into -cache-dir, at "
             "the lowest priority, with the options of the tier0 batch (no -batch)"));
static cl::opt<bool> keepCallSites(
    "keep-call-sites",
    cl::desc("No tail merging of calls, so runtime.Caller sees every inlined frame (dev builds, "
             "-trace=full)"));
static cl::opt<bool> stringsNoCopy(
    "strings-nocopy", cl::desc("go-strings rule S3: no-copy string(b) for transient uses"));
static cl::opt<bool> noImport("no-import", cl::desc("-wpo without cross-module imports"),
                              cl::cat(cat));
static cl::opt<unsigned> importBudget("import-budget",
                                     cl::desc("-wpo: imported functions per module at most"),
                                     cl::init(400), cl::cat(cat));
static cl::opt<bool> importDirect("import-direct",
                                  cl::desc("-wpo: import only callees of the module's own code, "
                                           "not the callees of imported bodies"),
                                  cl::cat(cat));
static cl::opt<bool> noLoops("no-loops", cl::desc("Disable the loop optimizer"), cl::cat(cat));
static cl::opt<bool> noPar("no-par", cl::desc("Loop optimizer: no parallel-for (the default)"),
                           cl::cat(cat));
// Parallel-for is opt-in until the miscompiles in parallelized versioned
// loops (tests/run/opt/sort_exact, std/exec/run, os.Environ) are fixed.
static cl::opt<bool> par("par", cl::desc("Loop optimizer: parallel-for (opt-in for now)"),
                         cl::cat(cat));
static cl::opt<bool> fastFP("ffast-fp",
                            cl::desc("Loop optimizer: allow reordering floating point "
                                     "reductions (changes results; opt-in)"),
                            cl::cat(cat));
static cl::opt<bool> loopsRemarks("loops-remarks",
                                  cl::desc("Loop optimizer: explain each loop decision"),
                                  cl::cat(cat));
static cl::opt<bool> noBCV("no-bcv", cl::desc("Loop optimizer: no bounds check versioning"),
                           cl::cat(cat));
static cl::opt<bool> typeAlias("type-alias",
                               cl::desc("Loop optimizer: alias metadata from Go type classes"),
                               cl::cat(cat));
static cl::opt<std::string> pgoUse("pgo",
                                   cl::desc("Optimize with this indexed profile "
                                            "(llvm-profdata merge -o FILE *.profraw)"),
                                   cl::value_desc("file"), cl::cat(cat));
static cl::opt<std::string> pgoGen(
    "pgo-gen", cl::ValueOptional,
    cl::desc("Instrument for profiling; the program writes PATTERN at exit "
             "(default default_%m.profraw)"),
    cl::value_desc("pattern"), cl::cat(cat));
static cl::opt<std::string> gpuArch(
    "gpu", cl::ValueOptional,
    cl::desc("Offload marked parallel loops to an NVIDIA GPU (PTX for ARCH, default sm_75)"),
    cl::value_desc("arch"), cl::cat(cat));
static cl::opt<bool> gpuStrict(
    "gpu-strict",
    cl::desc("With -gpu, fail the build when a kernel func cannot compile to PTX (by default it runs on the CPU, with a remark)"),
    cl::cat(cat));
static cl::opt<std::string> gpuLibdevice(
    "gpu-libdevice",
    cl::desc("With -gpu, run the math functions of package gpu with libdevice from this bitcode file (-gpu=fast)"),
    cl::value_desc("path"), cl::cat(cat));
static cl::opt<bool> keepTailCalls(
    "keep-tail-calls",
    cl::desc("Allow sibling calls in Go code with -g (frames then go missing from tracebacks)"));
static cl::opt<int> debugLevel(
    "g", cl::desc("Debug info from source locations: 0 none, 1 line tables (default), 2 full"),
    cl::init(1), cl::cat(cat));
static cl::opt<bool> prepareOnly(
    "prepare-only",
    cl::desc("Batch with -cache-dir: fill the cache (with -wpo: only the program "
             "independent first phase) and write no outputs"),
    cl::cat(cat));
static cl::opt<bool> verifyEach("verify-each",
                                cl::desc("Verify IR after every pass"), cl::cat(cat));

namespace {

struct Job {
  std::string in, out, key;
};

// One line of a jobs list: 1 for a job, 0 for a blank or comment line, -1
// for a malformed line.
int parseJobLine(StringRef line, Job &job) {
  line = line.trim();
  if (line.empty() || line.starts_with("#"))
    return 0;
  SmallVector<StringRef, 3> fields;
  SplitString(line, fields);
  if (fields.size() != 2 && fields.size() != 3)
    return -1;
  job = {fields[0].str(), fields[1].str(), fields.size() == 3 ? fields[2].str() : ""};
  return 1;
}

bool readJobs(const std::string &path, std::vector<Job> &out, std::string &err) {
  auto buf = MemoryBuffer::getFileOrSTDIN(path);
  if (!buf) {
    err = path + ": " + buf.getError().message();
    return false;
  }
  SmallVector<StringRef, 0> lines;
  (*buf)->getBuffer().split(lines, '\n');
  unsigned lineNo = 0;
  for (StringRef line : lines) {
    ++lineNo;
    Job job;
    int r = parseJobLine(line, job);
    if (r < 0) {
      err = path + ":" + std::to_string(lineNo) + ": want \"in out [key]\"";
      return false;
    }
    if (r > 0)
      out.push_back(std::move(job));
  }
  return true;
}

} // namespace

// Background work (-tier1-run) runs on idle cores only: the idle
// scheduling class on Linux, background QoS on macOS (lowest CPU and I/O
// priority), nice 19 elsewhere.
static void lowestPriority() {
#if defined(__linux__)
  sched_param sp{};
  if (sched_setscheduler(0, SCHED_IDLE, &sp) != 0)
    (void)setpriority(PRIO_PROCESS, 0, 19);
#elif defined(__APPLE__)
  if (setpriority(PRIO_DARWIN_PROCESS, 0, PRIO_DARWIN_BG) != 0)
    (void)setpriority(PRIO_PROCESS, 0, 19);
#elif defined(__unix__)
  (void)setpriority(PRIO_PROCESS, 0, 19);
#endif
}

// Every option of this run that can change generated code, for the cache
// key: the command line and MARMOT_BACKEND_FLAGS as given, without the
// options that only say where files are or how many threads run. This covers
// options read directly by libraries (-loops-*, LLVM's own options), which
// CompileOptions does not name.
static std::string optionKey(int argc, char **argv) {
  SmallVector<std::string, 32> toks;
  for (int i = 1; i < argc; ++i)
    toks.push_back(argv[i]);
  if (const char *e = std::getenv("MARMOT_BACKEND_FLAGS")) {
    SmallVector<StringRef, 16> parts;
    StringRef(e).split(parts, ' ', -1, false);
    for (StringRef t : parts)
      toks.push_back(t.str());
  }
  // Options whose value is the next token when not written as -opt=value.
  auto takesValue = [](StringRef n) {
    return n == "j" || n == "batch" || n == "cache-dir" || n == "o" || n == "rt-bitcode" ||
           n == "tier1-spool";
  };
  std::string key;
  for (size_t i = 0; i < toks.size(); ++i) {
    StringRef t = toks[i];
    if (!t.starts_with("-")) // an input file
      continue;
    StringRef name = t.ltrim('-').split('=').first;
    if (takesValue(name) || name == "time" || name == "prepare-only" || name == "serve" ||
        name == "tier1-run" || name == "tier1-spool-cached") {
      if (takesValue(name) && !t.contains('=') && i + 1 < toks.size())
        ++i;
      continue;
    }
    key += t.str() + "\n";
  }
  return key;
}

#if MARMOT_PLAY_TOOLS || MARMOT_LINK_TOOLS
// play-tools.cpp or tools.cpp has main and runs a tool or this.
int marmot_backend_main(int argc, char **argv) {
#else
int main(int argc, char **argv) {
#endif
  InitLLVM init(argc, argv);
  // Before option parsing (the watchdog guards it too): the tier 1 runner
  // is known from its argument.
  bool background = false;
  for (int i = 1; i < argc; ++i)
    background |= StringRef(argv[i]).ltrim('-') == "tier1-run";
  marmot::startWatchdog(background);
#if MARMOT_PLAY_TOOLS
  // lld registers these per link (CommonLinkerContext); the backend path
  // never links, so it registers them once here for -mcpu and -mattr.
  static llvm::codegen::RegisterCodeGenFlags codeGenFlags;
#endif
  cl::HideUnrelatedOptions(cat);
  // Extra options from MARMOT_BACKEND_FLAGS, for example
  // MARMOT_BACKEND_FLAGS="-no-escape -no-bce" through the marmot driver.
  cl::ParseCommandLineOptions(argc, argv, "marmot MLIR backend\n", nullptr, nullptr,
                              "MARMOT_BACKEND_FLAGS");
  auto start = std::chrono::steady_clock::now();

  marmot::CompileOptions opts;
  if (!marmot::parseOptLevel(optLevel, opts.optLevel)) {
    errs() << "marmot-backend: bad -O level: " << optLevel << "\n";
    return 1;
  }
  if (tier0) {
    opts.tier0 = true;
    opts.optLevel = '0';
  }
  opts.emit = emitKind;
  opts.triple = targetTriple;
  opts.cpu = targetCPUValue();
  opts.features = targetAttrsValue();
  opts.verifyEach = verifyEach;
  opts.initOptNone = initOptNone;
  opts.wpoImport = !noImport;
  opts.wpoImportBudget = importBudget;
  opts.wpoImportTransitive = !importDirect;
  opts.splitInstrs = splitLarge;
  opts.splitAdapt = splitAdapt;
  opts.stringsNoCopy = stringsNoCopy;
  opts.keepCallSites = keepCallSites;
  opts.optionKey = optionKey(argc, argv);
  opts.mergeFunctions = mergeFunctions;
  opts.race = race;
  opts.pclnFragments = pclnFrags;
  opts.wpoClosedWorld = !noClosedWorld;
  opts.wpoPruneTypes = !noPruneTypes;
  opts.pgoUse = pgoUse;
  opts.debugLevel = debugLevel;
  opts.keepTailCalls = keepTailCalls;
  opts.prepareOnly = prepareOnly;
  if (tier0 && !cacheDir.empty())
    opts.tier1Spool = tier1Spool;
  opts.tier1SpoolCached = tier1SpoolCached;
  if (prepareOnly && (batchFile.empty() || cacheDir.empty())) {
    errs() << "marmot-backend: -prepare-only needs -batch and -cache-dir\n";
    return 1;
  }
  if (gpuArch.getNumOccurrences())
    opts.gpuArch = gpuArch.empty() ? "sm_75" : std::string(gpuArch);
  opts.loops.gpu = !opts.gpuArch.empty();
  opts.gpuStrict = gpuStrict;
  opts.gpuLibdevice = gpuLibdevice;

  if (pgoGen.getNumOccurrences())
    opts.pgoGen = pgoGen.empty() ? "default_%m.profraw" : std::string(pgoGen);
  if (!opts.pgoUse.empty() && !opts.pgoGen.empty()) {
    errs() << "marmot-backend: -pgo and -pgo-gen are exclusive\n";
    return 1;
  }
  opts.loops.enable = !noLoops;
  // GPU loops come from the parallel-loop analysis (their CPU fallback is
  // rt_parallel_for), so -gpu turns it on too.
  opts.loops.parallel = (par || gpuArch.getNumOccurrences()) && !noPar;
  opts.loops.fastFP = fastFP;
  opts.loops.remarks = loopsRemarks;
  opts.loops.versioning = !noBCV;
  if (const char *v = std::getenv("MARMOT_LOOPS_VERSION"))
    opts.loops.versionOnly = std::string(v) == "1";
  opts.loops.typeAlias = typeAlias;
  opts.escape = !noEscape;
  opts.bce = !noBCE;
  opts.boolPack = !noBoolPack;
  opts.devirt = !noDevirt;
  opts.strings = !noStrings;
  opts.openDefers = !noOpenDefers;
  opts.timePhases = timePhases;

  // Every option is set: the tier 1 runner's cache keys match the batch's.
  if (tier1Run) {
    if (!tier0 || opts.tier1Spool.empty() || !batchFile.empty()) {
      errs() << "marmot-backend: -tier1-run needs -tier0, -tier1-spool and -cache-dir, no -batch\n";
      return 1;
    }
    lowestPriority();
    return marmot::runTier1(opts, cacheDir, errs()) ? 0 : 1;
  }

  // Prepared on first use: a fully cached batch never parses it.
  std::unique_ptr<marmot::LazyRuntimeLib> rt;
  if (!rtBitcode.empty() && opts.optLevel != '0' && emitKind != marmot::Emit::MLIR) {
    rt = std::make_unique<marmot::LazyRuntimeLib>(rtBitcode);
    opts.rtBitcode = rt.get();
  }
  double prepMs = std::chrono::duration<double, std::milli>(
                      std::chrono::steady_clock::now() - start).count();

  // -j threads (default: every core), at most MARMOT_MAX_JOBS when set.
  unsigned cap = std::max(1u, std::thread::hardware_concurrency());
  if (const char *e = std::getenv("MARMOT_MAX_JOBS"))
    if (unsigned v = std::strtoul(e, nullptr, 10))
      cap = v;

  // A long-lived backend for a build server: every request is a batch with
  // the options of this command line; runtime bitcode and option parsing
  // are done once.
  if (serve) {
    if (emitKind == marmot::Emit::MLIR || !batchFile.empty() || !inputFile.empty()) {
      errs() << "marmot-backend: --serve takes no input, -batch or -emit=mlir\n";
      return 1;
    }
    marmot::CompileOptions o = opts;
    o.singleThreaded = true;
    auto reply = [](bool good, StringRef err, int exit) {
      json::Object r{{"ok", good}};
      if (!good) {
        r["error"] = err.str();
        r["exit"] = exit;
      }
      outs() << json::Value(std::move(r)) << "\n";
      outs().flush();
    };
    std::string line;
    while (std::getline(std::cin, line)) {
      if (StringRef(line).trim().empty())
        continue;
      Expected<json::Value> v = json::parse(line);
      const json::Object *req = v ? v->getAsObject() : nullptr;
      if (!req || !req->getString("batch")) {
        if (!v)
          consumeError(v.takeError());
        reply(false, "bad request: " + line, 1);
        continue;
      }
      std::string batch = req->getString("batch")->str();
      std::string cache = req->getString("cache") ? req->getString("cache")->str() : cacheDir;
      unsigned threads = req->getInteger("threads") ? unsigned(*req->getInteger("threads")) : cap;
      threads = std::max(1u, std::min(threads, cap));
      std::vector<Job> jobsOfRequest;
      std::string err;
      if (!readJobs(batch, jobsOfRequest, err)) {
        reply(false, err, 1);
        continue;
      }
      std::vector<marmot::WpoJob> wjobs;
      for (const Job &j : jobsOfRequest)
        wjobs.push_back({j.in, j.out, j.key});
      marmot::watchdogRequest(true);
      marmot::PhaseTimes total;
      marmot::WpoStats st;
      bool good = marmot::compileWholeProgram(wjobs, o, threads, wpo, cache, total, st, errs());
      marmot::watchdogRequest(false);
      if (opts.timePhases)
        total.print(errs(), "sum of jobs");
      errs().flush();
      reply(good, good ? "" : "compile failed", good ? 0 : 1);
    }
    return 0;
  }

  std::vector<Job> work;
  if (!batchFile.empty()) {
    if (!inputFile.empty() || !outputFile.empty()) {
      errs() << "marmot-backend: -batch does not take an input or -o\n";
      return 1;
    }
    std::string err;
    // -tier0 -batch=-: jobs are read from stdin as they come (below).
    if (!(tier0 && batchFile == "-") && !readJobs(batchFile, work, err)) {
      errs() << "marmot-backend: " << err << "\n";
      return 1;
    }
  } else {
    if (inputFile.empty() || outputFile.empty()) {
      errs() << "marmot-backend: need an input file and -o (or -batch)\n";
      return 1;
    }
    work.push_back({inputFile, outputFile});
  }

  std::mutex mu;
  std::atomic<bool> ok{true};
  marmot::PhaseTimes total;
  auto runJob = [&](const Job &job, bool singleThreaded) {
    marmot::CompileOptions o = opts;
    o.singleThreaded = singleThreaded;
    std::string msgs;
    raw_string_ostream es(msgs);
    marmot::PhaseTimes t;
    marmot::watchdogBegin(job.in);
    bool good = marmot::compileFile(job.in, job.out, o, t, es);
    marmot::watchdogEnd(job.in);
    std::lock_guard<std::mutex> lock(mu);
    if (!good)
      ok = false;
    errs() << msgs;
    if (opts.timePhases && work.size() > 1)
      t.print(errs(), job.in);
    total.add(t);
  };

  unsigned n = jobs ? unsigned(jobs) : std::thread::hardware_concurrency();
  // A split module (-split-large) has more groups than jobs: no job cap then.
  n = std::max(1u, splitLarge ? std::min(n, cap) : std::min({n, cap, unsigned(work.size())}));

  // Batch with more than one job (or -wpo or a cache): summaries cross
  // modules. Same objects as compiling each job alone, plus escape facts.
  // -tier0 -batch=-: each job line of stdin starts as soon as it is read;
  // EOF ends the batch.
  const bool stream = tier0 && batchFile == "-";
  size_t jobCount = work.size();
  if (wpo || (!batchFile.empty() && (work.size() > 1 || !cacheDir.empty() || tier0))) {
    if (emitKind == marmot::Emit::MLIR) {
      errs() << "marmot-backend: batch mode needs -emit=obj, asm, llvm or bc\n";
      return 1;
    }
    std::vector<marmot::WpoJob> wjobs;
    for (const Job &j : work)
      wjobs.push_back({j.in, j.out, j.key});
    marmot::CompileOptions o = opts;
    o.singleThreaded = true;
    // The thread budget (-j), also when fewer jobs than threads run: a
    // large module parses with the threads other jobs leave (tier0).
    o.parseThreads = std::max(1u, std::min(jobs ? unsigned(jobs) : std::thread::hardware_concurrency(), cap));
    marmot::WpoStats st;
    if (stream) {
      n = std::max(1u, std::min(jobs ? unsigned(jobs) : std::thread::hardware_concurrency(), cap));
      unsigned lineNo = 0;
      bool bad = false;
      auto next = [&](marmot::WpoJob &wj) {
        std::string line;
        while (std::getline(std::cin, line)) {
          ++lineNo;
          Job job;
          int r = parseJobLine(line, job);
          if (r < 0) {
            errs() << "marmot-backend: stdin:" << lineNo << ": want \"in out [key]\"\n";
            bad = true;
            return false;
          }
          if (r > 0) {
            wj = {job.in, job.out, job.key};
            ++jobCount;
            return true;
          }
        }
        return false;
      };
      ok = marmot::compileTier0(next, o, n, cacheDir, total, st, errs()) && !bad;
    } else {
      ok = marmot::compileWholeProgram(wjobs, o, n, wpo, cacheDir, total, st, errs());
    }
    if (opts.timePhases)
      errs() << format("batch: %u functions, %u live, %u internalized, %u imported, "
                       "%u no-escape params after %u escape rounds, %u calls devirtualized, "
                       "%u types without reflection tables, "
                       "cache %u hits %u misses, compiled %u of %zu objects, "
                       "%u modules split into %u groups\n",
                       st.functions, st.liveFunctions, st.internalized, st.imported,
                       st.noEscapeParams, st.escapeRounds, st.devirtualized.load(),
                       st.prunedTypes,
                       st.cacheHits, st.cacheMisses, st.compiled.load(), jobCount,
                       st.splitModules, st.groups);
    if (opts.timePhases && opts.tier0) {
      errs() << format("tier0: %u functions, %u fallbacks, %u modules need LLVM, "
                       "%u tier 1 objects\n",
                       st.tier0Functions, st.tier0Fallbacks, st.tier0Rest, st.tier1Hits.load());
      for (auto &[why, count] : st.tier0Reasons)
        errs() << format("tier0 fallback %u: ", count) << why << "\n";
    }
    if (opts.timePhases)
      for (auto &[why, count] : marmot::readerGaveUp())
        errs() << format("reader gave up %u: ", count) << why << "\n";
  } else if (work.size() == 1) {
    runJob(work[0], false);
  } else {
    DefaultThreadPool pool(hardware_concurrency(n));
    for (const Job &job : work)
      pool.async([&, job] { runJob(job, true); });
    pool.wait();
  }

  if (opts.timePhases) {
    double wall = std::chrono::duration<double, std::milli>(
                      std::chrono::steady_clock::now() - start).count();
    total.print(errs(), jobCount != 1 || work.empty() ? "sum of jobs" : work[0].in);
    errs() << format("startup %.2f ms, wall %.2f ms, %zu job(s)\n", prepMs,
                     wall, jobCount);
  }
  return ok ? 0 : 1;
}
