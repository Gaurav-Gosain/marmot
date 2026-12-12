// metal.c: kernels of package gpu on Apple GPUs through Metal, loaded at run
// time.
//
// Nothing links against Metal or Foundation: the first call dlopens the
// Metal framework and the Objective-C runtime and sends messages through
// objc_msgSend, cast to the exact type of each method (arm64 passes
// variadic arguments differently, so a variadic cast would be wrong).
// MARMOT_GPU=0 turns the device off.
//
// The kernels are Metal Shading Language source (marmot gen writes it from
// the kernel IR) compiled at run time with fast math off: Go's float
// semantics hold (no reassociation, NaN and infinities kept). Buffers use
// shared storage: on Apple silicon the CPU and the GPU see the same memory,
// so a copy in or out is a memcpy into the buffer's contents.

#include "../src/internal.h"

#if defined(__APPLE__)

#include <dlfcn.h>
#include <string.h>

typedef void *id;
typedef void *SEL;
typedef unsigned long NSUInteger;
typedef struct {
  NSUInteger width, height, depth;
} MTLSize;

static struct {
  void *msgSend; // objc_msgSend, cast per call
  id (*getClass)(const char *);
  SEL (*registerName)(const char *);
  void *(*poolPush)(void);
  void (*poolPop)(void *);
  id (*createDevice)(void);
} objc;

static int metal_state; // 0 not tried, 1 ready, 2 unavailable, 3 in progress
static id device, queue;

// MSG(ret, args...) is objc_msgSend as a function of (id, SEL, args...).
#define MSG(ret, ...) ((ret (*)(id, SEL, ##__VA_ARGS__))objc.msgSend)
#define SELN(name) objc.registerName(name)

static bool metal_init(void) {
  const char *e = rt_getenv("MARMOT_GPU");
  if (e && e[0] == '0')
    return false;
  void *rt = dlopen("/usr/lib/libobjc.A.dylib", RTLD_NOW | RTLD_LOCAL);
  void *mtl = dlopen("/System/Library/Frameworks/Metal.framework/Metal",
                     RTLD_NOW | RTLD_LOCAL);
  if (!rt || !mtl)
    return false;
  dlopen("/System/Library/Frameworks/Foundation.framework/Foundation",
         RTLD_NOW | RTLD_LOCAL);
  objc.msgSend = dlsym(rt, "objc_msgSend");
  *(void **)&objc.getClass = dlsym(rt, "objc_getClass");
  *(void **)&objc.registerName = dlsym(rt, "sel_registerName");
  *(void **)&objc.poolPush = dlsym(rt, "objc_autoreleasePoolPush");
  *(void **)&objc.poolPop = dlsym(rt, "objc_autoreleasePoolPop");
  *(void **)&objc.createDevice = dlsym(mtl, "MTLCreateSystemDefaultDevice");
  if (!objc.msgSend || !objc.getClass || !objc.registerName || !objc.poolPush ||
      !objc.poolPop || !objc.createDevice)
    return false;
  void *pool = objc.poolPush();
  device = objc.createDevice();
  if (device)
    queue = MSG(id)(device, SELN("newCommandQueue"));
  objc.poolPop(pool);
  return device && queue;
}

static bool metal_enter(void) {
  int s = __atomic_load_n(&metal_state, __ATOMIC_ACQUIRE);
  if (s == 0) {
    int z = 0;
    if (__atomic_compare_exchange_n(&metal_state, &z, 3, false,
                                    __ATOMIC_ACQ_REL, __ATOMIC_ACQUIRE)) {
      rt_entersyscall();
      bool ok = metal_init();
      rt_exitsyscall();
      __atomic_store_n(&metal_state, ok ? 1 : 2, __ATOMIC_RELEASE);
    }
  }
  if (__atomic_load_n(&metal_state, __ATOMIC_ACQUIRE) == 3) {
    rt_entersyscall();
    while (__atomic_load_n(&metal_state, __ATOMIC_ACQUIRE) == 3)
      os_usleep(200);
    rt_exitsyscall();
  }
  return __atomic_load_n(&metal_state, __ATOMIC_ACQUIRE) == 1;
}

// describe copies the localizedDescription of the NSError err into buf.
static void describe(id err, char *buf, int32_t n, const char *fallback) {
  if (!buf || n <= 0)
    return;
  const char *s = fallback;
  if (err) {
    id d = MSG(id)(err, SELN("localizedDescription"));
    if (d)
      s = MSG(const char *)(d, SELN("UTF8String"));
  }
  if (!s)
    s = fallback;
  size_t l = strlen(s);
  if (l >= (size_t)n)
    l = (size_t)n - 1;
  memcpy(buf, s, l);
  buf[l] = 0;
}

RT_API int32_t rt_metal_available(void) { return metal_enter() ? 1 : 0; }

// rt_metal_pipeline compiles the MSL source src (NUL-terminated) and returns
// the compute pipeline of its function mgo_kernel, or NULL with the
// compiler's message in err.
RT_API void *rt_metal_pipeline(const char *src, char *err, int32_t errlen) {
  if (!metal_enter()) {
    describe(NULL, err, errlen, "no Metal device");
    return NULL;
  }
  rt_entersyscall(); // the compiler takes milliseconds
  void *pool = objc.poolPush();
  id s = MSG(id, const char *)(objc.getClass("NSString"),
                               SELN("stringWithUTF8String:"), src);
  id opts = MSG(id)(objc.getClass("MTLCompileOptions"), SELN("new"));
  SEL mathMode = SELN("setMathMode:");
  if (MSG(signed char, SEL)(opts, SELN("respondsToSelector:"), mathMode))
    MSG(void, NSUInteger)(opts, mathMode, 0); // MTLMathModeSafe
  else
    MSG(void, signed char)(opts, SELN("setFastMathEnabled:"), 0);
  id e = NULL, pipe = NULL;
  id lib = MSG(id, id, id, id *)(
      device, SELN("newLibraryWithSource:options:error:"), s, opts, &e);
  if (lib) {
    id name = MSG(id, const char *)(
        objc.getClass("NSString"), SELN("stringWithUTF8String:"), "mgo_kernel");
    id fn = MSG(id, id)(lib, SELN("newFunctionWithName:"), name);
    if (fn) {
      pipe = MSG(id, id, id *)(
          device, SELN("newComputePipelineStateWithFunction:error:"), fn, &e);
      MSG(void)(fn, SELN("release"));
    }
    MSG(void)(lib, SELN("release"));
  }
  if (!pipe)
    describe(e, err, errlen, "the Metal compiler failed");
  MSG(void)(opts, SELN("release"));
  objc.poolPop(pool);
  rt_exitsyscall();
  return pipe;
}

// rt_metal_max_threads is the largest block (threads per threadgroup) the
// pipeline takes.
RT_API int64_t rt_metal_max_threads(void *pipe) {
  if (!pipe)
    return 0;
  return (int64_t)MSG(NSUInteger)(pipe, SELN("maxTotalThreadsPerThreadgroup"));
}

// rt_metal_buffer returns a zeroed buffer of at least bytes bytes in shared
// storage, or NULL.
RT_API void *rt_metal_buffer(uintptr_t bytes) {
  if (!metal_enter())
    return NULL;
  if (bytes < 4)
    bytes = 4;
  id b = MSG(id, NSUInteger, NSUInteger)(
      device, SELN("newBufferWithLength:options:"), bytes, 0);
  if (b)
    memset(MSG(void *)(b, SELN("contents")), 0, bytes);
  return b;
}

RT_API void *rt_metal_contents(void *buf) {
  return buf ? MSG(void *)(buf, SELN("contents")) : NULL;
}

RT_API void rt_metal_release(void *obj) {
  if (obj)
    MSG(void)(obj, SELN("release"));
}

// rt_metal_launch runs pipe on a grid of gx*gy*gz blocks of bx*by*bz threads,
// with bufs[i] at buffer index i (NULL: none), and waits for it. It returns
// 0, or -1 with the reason in err.
RT_API int32_t rt_metal_launch(void *pipe, uint32_t gx, uint32_t gy,
                               uint32_t gz, uint32_t bx, uint32_t by,
                               uint32_t bz, void *const *bufs, int32_t nbufs,
                               char *err, int32_t errlen) {
  if (!pipe || !metal_enter()) {
    describe(NULL, err, errlen, "no Metal device");
    return -1;
  }
  void *pool = objc.poolPush();
  id cb = MSG(id)(queue, SELN("commandBuffer"));
  id enc = cb ? MSG(id)(cb, SELN("computeCommandEncoder")) : NULL;
  if (!enc) {
    objc.poolPop(pool);
    describe(NULL, err, errlen, "no Metal command buffer");
    return -1;
  }
  MSG(void, id)(enc, SELN("setComputePipelineState:"), pipe);
  SEL setBuffer = SELN("setBuffer:offset:atIndex:");
  for (int32_t i = 0; i < nbufs; i++)
    if (bufs[i])
      MSG(void, id, NSUInteger, NSUInteger)(enc, setBuffer, bufs[i], 0,
                                            (NSUInteger)i);
  MTLSize g = {gx, gy, gz}, b = {bx, by, bz};
  MSG(void, MTLSize,
      MTLSize)(enc, SELN("dispatchThreadgroups:threadsPerThreadgroup:"), g, b);
  MSG(void)(enc, SELN("endEncoding"));
  MSG(void)(cb, SELN("commit"));
  rt_entersyscall();
  MSG(void)(cb, SELN("waitUntilCompleted"));
  rt_exitsyscall();
  int32_t r = 0;
  if (MSG(NSUInteger)(cb, SELN("status")) !=
      4) { // MTLCommandBufferStatusCompleted
    describe(MSG(id)(cb, SELN("error")), err, errlen,
             "the Metal kernel failed");
    r = -1;
  }
  objc.poolPop(pool);
  return r;
}

#else

typedef int rt_metal_unused; // Metal exists only on Apple platforms

#endif
