// Watchdog.cpp: see Watchdog.h.
//
// OS FILE: memory measurement and parent death detection are per OS
// (macOS and Linux below).
#include "marmot/Driver/Watchdog.h"

#include <algorithm>
#include <atomic>
#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <iterator>
#include <mutex>
#include <set>
#include <string>
#include <thread>
#include <vector>
#include <sys/resource.h>
#include <time.h>
#include <sys/stat.h>
#include <unistd.h>

#if defined(__APPLE__)
#include <mach/mach.h>
#include <malloc/malloc.h>
#include <sys/sysctl.h>
#elif defined(__linux__)
#include <csignal>
#include <pthread.h>
#include <time.h>
#include <fstream>
#include <sys/mman.h>
#include <sys/prctl.h>
#include <sys/syscall.h>
#endif

namespace marmot {

namespace {

std::mutex mu;
std::multiset<std::string> inFlight;
// The jobs in flight with their start and input size: the time limit is
// per job (MARMOT_MAX_SECONDS plus a second per 256 KB of the job's input),
// so a large program with many jobs never passes it and one stuck job does.
// The limits count CPU time, of the job's thread for a job and of the
// process between jobs: wall time runs on while a job is frozen (remote.sh
// freezes jobs during a bench) or waits for a core, CPU time does not.
// "Stuck" counts the watchdog's own 200 ms ticks, which stop while the
// process is frozen.
struct Job {
  std::string input;
  uint64_t bytes;
#if defined(__APPLE__)
  mach_port_t thread = MACH_PORT_NULL;
#elif defined(__linux__)
  clockid_t clock{};
  bool haveClock = false;
  long tid = 0;
#endif
  double startCpu = 0; // the thread's CPU at the start: pool threads run many jobs
  double startUser = 0; // and its user CPU, which the limit counts (jobUserCpu)
  double lastCpu = 0;
  uint64_t lastMoveTick = 0;
};
std::vector<Job> jobs;
// The last windows that closed, for the report of a time limit: a window
// that outlived its job, or CPU charged to a job that it did not spend,
// shows there and in the open windows.
struct Closed {
  std::string input;
  double used;
};
std::vector<Closed> recentClosed;
uint64_t bytesBegun = 0; // input of every job begun (the limit between jobs)
std::atomic<uint64_t> tick{0};

bool threadUserSys(long tid, double &user, double &sys);

double jobCpu(const Job &j) {
#if defined(__APPLE__)
  thread_basic_info_data_t info;
  mach_msg_type_number_t count = THREAD_BASIC_INFO_COUNT;
  if (j.thread == MACH_PORT_NULL ||
      thread_info(j.thread, THREAD_BASIC_INFO, reinterpret_cast<thread_info_t>(&info), &count) != KERN_SUCCESS)
    return -1;
  return info.user_time.seconds + info.system_time.seconds +
         (info.user_time.microseconds + info.system_time.microseconds) / 1e6;
#elif defined(__linux__)
  timespec ts;
  if (!j.haveClock || clock_gettime(j.clock, &ts) != 0)
    return -1;
  return ts.tv_sec + ts.tv_nsec / 1e9;
#else
  (void)j;
  return -1;
#endif
}

// The user CPU of a job's thread in seconds; -1 if not known. The time
// limit counts user CPU only: system CPU is what the kernel spends for the
// thread, and under a cgroup memory.high that is mostly memory reclaim the
// rest of the machine causes (a cold tuios build at the 8 GB cap passed the
// limit on its largest module). The stuck check and the report keep the
// total (jobCpu): reclaim is still progress.
double jobUserCpu(const Job &j) {
#if defined(__APPLE__)
  thread_basic_info_data_t info;
  mach_msg_type_number_t count = THREAD_BASIC_INFO_COUNT;
  if (j.thread == MACH_PORT_NULL ||
      thread_info(j.thread, THREAD_BASIC_INFO, reinterpret_cast<thread_info_t>(&info), &count) != KERN_SUCCESS)
    return -1;
  return info.user_time.seconds + info.user_time.microseconds / 1e6;
#elif defined(__linux__)
  double u, s;
  return threadUserSys(j.tid, u, s) ? u : -1;
#else
  (void)j;
  return -1;
#endif
}

uint64_t envLimit(const char *name, uint64_t def) {
  const char *v = std::getenv(name);
  if (!v || !*v)
    return def;
  char *end = nullptr;
  unsigned long long n = std::strtoull(v, &end, 10);
  return (end && *end == 0) ? n : def;
}

// The machine's physical memory in bytes; 0 if unknown.
uint64_t hostMemory() {
#if defined(__APPLE__)
  uint64_t mem = 0;
  size_t len = sizeof(mem);
  if (sysctlbyname("hw.memsize", &mem, &len, nullptr, 0) != 0)
    return 0;
  return mem;
#elif defined(__linux__)
  long pages = sysconf(_SC_PHYS_PAGES), size = sysconf(_SC_PAGESIZE);
  return pages > 0 && size > 0 ? uint64_t(pages) * uint64_t(size) : 0;
#else
  return 0;
#endif
}

// The memory limit in MB. MARMOT_MAX_MEM_MB when set (0: no limit).
// Otherwise a quarter of the machine's memory, at least 3072 and at most
// 8192. The admission budgets in WholeProgram.cpp still plan against
// 3072 MB, so the extra room above that only absorbs estimate errors: a
// cold -release build of tuios on an 18 GB Mac passed 3072 MB once with
// two large split groups in flight.
uint64_t memoryLimitMB() {
  if (const char *v = std::getenv("MARMOT_MAX_MEM_MB"); v && *v)
    return envLimit("MARMOT_MAX_MEM_MB", 3072);
  uint64_t quarter = (hostMemory() >> 20) / 4;
  return std::max<uint64_t>(3072, std::min<uint64_t>(quarter, 8192));
}

// Memory charged to this process in bytes: what would have to be in RAM if
// nothing were compressed or swapped.
uint64_t memoryInUse() {
#if defined(__APPLE__)
  task_vm_info_data_t info;
  mach_msg_type_number_t count = TASK_VM_INFO_COUNT;
  if (task_info(mach_task_self(), TASK_VM_INFO, reinterpret_cast<task_info_t>(&info),
                &count) != KERN_SUCCESS)
    return 0;
  return info.phys_footprint;
#elif defined(__linux__)
  std::ifstream f("/proc/self/status");
  std::string key;
  uint64_t total = 0;
  while (f >> key) {
    uint64_t kb = 0;
    if (key == "VmRSS:" || key == "VmSwap:") {
      f >> kb;
      total += kb * 1024;
    }
    f.ignore(1 << 20, '\n');
  }
  return total;
#else
  return 0;
#endif
}

[[noreturn]] void die(const char *what, uint64_t value, uint64_t limit, const char *unit,
                      const char *env) {
  std::string names;
  {
    std::lock_guard<std::mutex> lock(mu);
    for (const std::string &s : inFlight) {
      if (!names.empty())
        names += ", ";
      names += s;
    }
  }
  std::fprintf(stderr,
               "marmot-backend: %s limit exceeded: %llu %s > %llu %s (%s) while "
               "compiling %s\n",
               what, (unsigned long long)value, unit, (unsigned long long)limit, unit,
               env, names.empty() ? "(no module)" : names.c_str());
  std::fprintf(stderr,
               "marmot-backend: to allow more, set %s to a higher value (for example "
               "%s=%llu), or set %s=0 to remove the limit.\n",
               env, env, (unsigned long long)(limit * 2), env);
  std::fflush(stderr);
  _exit(3);
}

// Start of the current request in steady clock nanoseconds; 0 while idle.
std::atomic<int64_t> requestStart{-1};

} // namespace

// Seconds added to the default time limit for the size of the input
// (watchdogAddTime; per request in --serve); not when MARMOT_MAX_SECONDS
// is set.
std::atomic<uint64_t> extraSec{0};

void watchdogAddTime(uint64_t secs) { extraSec += secs; }

void watchdogRequest(bool active) {
  requestStart = active ? std::chrono::steady_clock::now().time_since_epoch().count() : 0;
  extraSec = 0;
}

void watchdogBegin(const std::string &input) {
  struct stat st;
  uint64_t bytes = ::stat(input.c_str(), &st) == 0 ? uint64_t(st.st_size) : 0;
  Job j;
  j.input = input;
  j.bytes = bytes;
#if defined(__APPLE__)
  j.thread = mach_thread_self();
#elif defined(__linux__)
  j.haveClock = pthread_getcpuclockid(pthread_self(), &j.clock) == 0;
  j.tid = syscall(SYS_gettid);
#endif
  j.startCpu = j.lastCpu = jobCpu(j);
  j.startUser = jobUserCpu(j);
  j.lastMoveTick = tick.load();
  {
    std::lock_guard<std::mutex> lock(mu);
    inFlight.insert(input);
    jobs.push_back(j);
    bytesBegun += bytes;
  }
  // MARMOT_DEBUG_WATCHDOG_SPIN=<name>:<ms>: the job of an input whose base
  // name is name (* for every job) spins (uses CPU) for ms first, and
  // MARMOT_DEBUG_WATCHDOG_SLEEP=<name>:<ms> sleeps (driver/watchdog-per-job.mlir).
  // Equal names, not a substring: b.mlir matched the test's work directory
  // watchdog-per-job.mlir.d, so the hooks hit every job.
  auto hook = [](const char *env) {
    const char *v = std::getenv(env);
    std::string s = v ? v : "";
    size_t c = s.rfind(':');
    if (c == std::string::npos)
      return std::pair<std::string, unsigned>{"", 0};
    return std::pair<std::string, unsigned>{s.substr(0, c), unsigned(std::atoi(s.c_str() + c + 1))};
  };
  static const std::pair<std::string, unsigned> spin = hook("MARMOT_DEBUG_WATCHDOG_SPIN"),
                                                sleep = hook("MARMOT_DEBUG_WATCHDOG_SLEEP"),
                                                sys = hook("MARMOT_DEBUG_WATCHDOG_SYS");
  auto matches = [&input](const std::string &name) {
    if (name == "*")
      return true;
    size_t slash = input.find_last_of('/');
    return input.compare(slash == std::string::npos ? 0 : slash + 1, std::string::npos, name) == 0;
  };
  if (spin.second && matches(spin.first)) {
    // Until the thread has used ms of CPU, not ms of wall time: on a loaded
    // machine a wall-time spin got less CPU than the limit and passed
    // (watchdog-per-job.mlir failed under load).
    auto cpu = [] {
      timespec ts;
      clock_gettime(CLOCK_THREAD_CPUTIME_ID, &ts);
      return ts.tv_sec * 1000.0 + ts.tv_nsec / 1e6;
    };
    // The thread CPU clock is a system call, not the vDSO: read it once per
    // million steps, or most of the spin is system CPU, which the limit does
    // not count (watchdog-user-cpu.mlir).
    double until = cpu() + spin.second;
    volatile uint64_t x = 0;
    while (cpu() < until)
      for (int k = 0; k < 1000000; ++k)
        x = x + 1;
  }
  if (sleep.second && matches(sleep.first))
    std::this_thread::sleep_for(std::chrono::milliseconds(sleep.second));
#if defined(__linux__)
  // MARMOT_DEBUG_WATCHDOG_SYS=<name>:<ms>: the job uses ms of system CPU
  // first, in page faults on fresh memory, as memory reclaim under a cgroup
  // memory.high charges the job's thread (driver/watchdog-user-cpu.mlir).
  if (sys.second && matches(sys.first)) {
    double u0, s0, u, s;
    if (threadUserSys(j.tid, u0, s0)) {
      constexpr size_t kSize = 8 << 20;
      do {
        void *p = mmap(nullptr, kSize, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
        if (p == MAP_FAILED)
          break;
        for (size_t off = 0; off < kSize; off += 4096)
          static_cast<volatile char *>(p)[off] = 1;
        munmap(p, kSize);
      } while (threadUserSys(j.tid, u, s) && (s - s0) * 1000 < sys.second);
    }
  }
#endif
}

void watchdogEnd(const std::string &input) {
  {
    std::lock_guard<std::mutex> lock(mu);
    auto it = inFlight.find(input);
    if (it != inFlight.end())
      inFlight.erase(it);
    for (size_t k = 0; k < jobs.size(); ++k)
      if (jobs[k].input == input) {
        double cpu = jobCpu(jobs[k]);
        if (recentClosed.size() == 8)
          recentClosed.erase(recentClosed.begin());
        recentClosed.push_back({input, cpu < 0 ? -1 : cpu - jobs[k].startCpu});
#if defined(__APPLE__)
        if (jobs[k].thread != MACH_PORT_NULL)
          mach_port_deallocate(mach_task_self(), jobs[k].thread);
#endif
        jobs.erase(jobs.begin() + k);
        break;
      }
  }
}



namespace {
// The per-job limit in CPU seconds: MARMOT_MAX_SECONDS plus 8 s per MB of
// the job's input. The largest job of a cold tuios -release (a 75.5 MB
// module, translation with body hashes) used 120.7 s of CPU, 1.6 s per MB;
// the limit is 5 times that.
uint64_t jobLimit(uint64_t maxSec, uint64_t bytes) { return maxSec + bytes * 8 / (1 << 20); }

// Between jobs (whole-program phases, links): MARMOT_MAX_SECONDS plus 1 s
// per MB of all input begun, in process CPU time.
uint64_t gapLimit(uint64_t maxSec, uint64_t bytes) { return maxSec + bytes / (1 << 20); }

// Ten minutes of watchdog ticks (200 ms each).
constexpr uint64_t kStuckTicks = 10 * 60 * 5;

// The user and system CPU of a thread in seconds, from /proc; false if not
// known. System time that grows with page faults points at memory reclaim.
bool threadUserSys(long tid, double &user, double &sys) {
#if defined(__linux__)
  std::ifstream f("/proc/self/task/" + std::to_string(tid) + "/stat");
  std::string s((std::istreambuf_iterator<char>(f)), std::istreambuf_iterator<char>());
  size_t p = s.rfind(')');
  if (p == std::string::npos)
    return false;
  // Fields after the name: state is field 3; utime and stime are 14 and 15.
  std::vector<std::string> fields;
  size_t i = p + 2;
  while (i < s.size() && fields.size() < 13) {
    size_t e = s.find(' ', i);
    if (e == std::string::npos)
      break;
    fields.push_back(s.substr(i, e - i));
    i = e + 1;
  }
  if (fields.size() < 13)
    return false;
  double hz = double(sysconf(_SC_CLK_TCK));
  user = std::atof(fields[11].c_str()) / hz;
  sys = std::atof(fields[12].c_str()) / hz;
  return true;
#else
  (void)tid, (void)user, (void)sys;
  return false;
#endif
}

// The state of every job window when a job passes its limit: the open
// windows with their thread and CPU, the last closed ones, and the page
// faults of the process. Called with mu held.
std::string windowReport() {
  std::string r;
  char line[512];
  for (const Job &j : jobs) {
    double cpu = jobCpu(j);
    std::snprintf(line, sizeof line, "marmot-backend: open window %s: %.3f s of CPU since its start", j.input.c_str(),
                  cpu < 0 ? -1.0 : cpu - j.startCpu);
    r += line;
#if defined(__linux__)
    double u, s;
    if (threadUserSys(j.tid, u, s)) {
      std::snprintf(line, sizeof line, ", thread %ld (user %.2f s, system %.2f s in all)", j.tid, u, s);
      r += line;
    }
#endif
    r += "\n";
  }
  for (const Closed &c : recentClosed) {
    std::snprintf(line, sizeof line, "marmot-backend: closed window %s: %.3f s of CPU\n", c.input.c_str(), c.used);
    r += line;
  }
  struct rusage ru;
  if (getrusage(RUSAGE_SELF, &ru) == 0) {
    std::snprintf(line, sizeof line, "marmot-backend: process page faults: %ld major, %ld minor\n", ru.ru_majflt,
                  ru.ru_minflt);
    r += line;
  }
  return r;
}

[[noreturn]] void dieTime(const char *what, const std::string &input, double secs, uint64_t limit,
                          const std::string &report = "") {
  std::fprintf(stderr,
               "marmot-backend: time limit exceeded: %.1f s of user CPU > %llu s %s %s\n",
               secs, (unsigned long long)limit, what, input.c_str());
  std::fprintf(stderr, "marmot-backend: set MARMOT_MAX_SECONDS to raise the limit (now %llu s, scaled by the input "
               "size), or to 0 to remove it.\n", (unsigned long long)limit);
  std::fputs(report.c_str(), stderr);
  std::fflush(stderr);
  _exit(3);
}

[[noreturn]] void dieStuck(const std::string &where) {
  std::fprintf(stderr,
               "marmot-backend: no progress for 10 minutes (%s used no CPU); the backend is stuck. "
               "Set MARMOT_MAX_SECONDS=0 to remove the check.\n",
               where.c_str());
  std::fflush(stderr);
  _exit(3);
}

// The user CPU of the process in seconds (the limit between jobs).
double processUserCpu() {
  struct rusage ru;
  if (getrusage(RUSAGE_SELF, &ru) != 0)
    return 0;
  return ru.ru_utime.tv_sec + ru.ru_utime.tv_usec / 1e6;
}

double processCpu() {
  struct rusage ru;
  if (getrusage(RUSAGE_SELF, &ru) != 0)
    return 0;
  return ru.ru_utime.tv_sec + ru.ru_stime.tv_sec + (ru.ru_utime.tv_usec + ru.ru_stime.tv_usec) / 1e6;
}

// One check of a batch (not --serve): each job against its CPU limit and
// for CPU that does not move; between jobs, the process.
void checkBatch(uint64_t maxSec) {
  uint64_t t = ++tick;
  static double gapStartCpu = -1, gapLastCpu = 0, gapStartUser = 0;
  static uint64_t gapLastMoveTick = 0;
  std::string over, stuck, report;
  double overCpu = 0;
  uint64_t overLimit = 0;
  bool idle;
  uint64_t begun;
  {
    std::lock_guard<std::mutex> lock(mu);
    idle = jobs.empty();
    begun = bytesBegun;
    for (Job &j : jobs) {
      double cpu = jobCpu(j);
      if (cpu < 0)
        continue;
      uint64_t limit = jobLimit(maxSec, j.bytes);
      // User CPU; the total if the thread's user CPU is not known.
      double user = jobUserCpu(j);
      double used = user >= 0 && j.startUser >= 0 ? user - j.startUser : cpu - j.startCpu;
      if (used > double(limit) && over.empty()) {
        over = j.input;
        overCpu = used;
        overLimit = limit;
      }
      if (cpu > j.lastCpu + 0.5) {
        j.lastCpu = cpu;
        j.lastMoveTick = t;
      } else if (t - j.lastMoveTick > kStuckTicks && stuck.empty()) {
        stuck = "the job of " + j.input;
      }
    }
    // MARMOT_DEBUG_WATCHDOG_REPORT=1: the error also names where the CPU went.
    if (!over.empty() && std::getenv("MARMOT_DEBUG_WATCHDOG_REPORT"))
      report = windowReport();
  }
  if (!over.empty())
    dieTime("while compiling", over, overCpu, overLimit, report);
  if (!stuck.empty())
    dieStuck(stuck);
  if (!idle) {
    gapStartCpu = -1;
    return;
  }
  double cpu = processCpu(), user = processUserCpu();
  if (gapStartCpu < 0) {
    gapStartCpu = gapLastCpu = cpu;
    gapStartUser = user;
    gapLastMoveTick = t;
    return;
  }
  uint64_t limit = gapLimit(maxSec, begun);
  if (user - gapStartUser > double(limit))
    dieTime("between jobs", "(no module)", user - gapStartUser, limit);
  if (cpu > gapLastCpu + 0.5) {
    gapLastCpu = cpu;
    gapLastMoveTick = t;
  } else if (t - gapLastMoveTick > kStuckTicks) {
    dieStuck("the process, between jobs,");
  }
}
} // namespace

void startWatchdog(bool background) {
#if defined(__EMSCRIPTEN__)
  // No threads in the browser build (std::thread throws there); the page
  // stops the worker on its own timeout.
  (void)background;
  return;
#endif
  uint64_t maxMB = memoryLimitMB();
  // A background run (the tier 1 runner) outlives the build that started it
  // and runs at idle priority as long as it takes: no time limit and no
  // parent check, only the memory limit.
  uint64_t maxSec = background ? 0 : envLimit("MARMOT_MAX_SECONDS", 300);
  const bool scaled = std::getenv("MARMOT_MAX_SECONDS") == nullptr;
  const pid_t parent = background ? 0 : getppid();
#if defined(__linux__)
  // The kernel kills us when the parent thread exits; the poll below covers
  // the race where the parent died before this call.
  if (!background)
    prctl(PR_SET_PDEATHSIG, SIGKILL);
#endif
  std::thread([=] {
    for (;;) {
      std::this_thread::sleep_for(std::chrono::milliseconds(200));
      if (parent && getppid() != parent)
        _exit(3); // parent died, we were reparented
      if (maxMB) {
        uint64_t mb = memoryInUse() >> 20;
#if defined(__APPLE__)
        // The footprint counts pages malloc holds from freed memory; give
        // them back before judging (glibc builds trim after each job).
        if (mb > maxMB) {
          malloc_zone_pressure_relief(nullptr, 0);
          mb = memoryInUse() >> 20;
        }
#endif
        if (mb > maxMB)
          die("memory", mb, maxMB, "MB", "MARMOT_MAX_MEM_MB");
      }
      int64_t rs = requestStart.load();
      auto now = std::chrono::steady_clock::now();
      if (maxSec && rs > 0) {
        // --serve: one request at a time, limited as a whole.
        auto from = std::chrono::steady_clock::time_point(std::chrono::steady_clock::duration(rs));
        auto secs = std::chrono::duration_cast<std::chrono::seconds>(now - from).count();
        uint64_t limit = maxSec + (scaled ? extraSec.load() : 0);
        if ((uint64_t)secs > limit)
          die("time", secs, limit, "s", "MARMOT_MAX_SECONDS");
      } else if (maxSec && rs < 0) {
        // A batch: limits per job and between jobs (checkBatch). Before, one
        // wall-clock limit covered the whole process (300 s plus 1 s per
        // 10 MB of all input), and a cold tuios -release, 330 s of backend
        // at two jobs, ran 5% from it.
        checkBatch(maxSec);
      }
    }
  }).detach();
}

uint64_t processMemory() { return memoryInUse(); }

} // namespace marmot
