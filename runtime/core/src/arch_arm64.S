// arch_arm64.S: context switch and setjmp/longjmp for arm64 (darwin tested, linux untested).
// x18 is the platform register on darwin and is never touched.

#if defined(__aarch64__)

#if defined(__APPLE__)
#define SYM(x) _##x
#define FUNC(x) .globl SYM(x) %% .private_extern SYM(x) %% .p2align 2 %% SYM(x):
#define PUBFUNC(x) .globl SYM(x) %% .p2align 2 %% SYM(x):
#else
#define SYM(x) x
#define FUNC(x) .globl x ; .hidden x ; .type x, %function ; .p2align 2 ; x:
#define PUBFUNC(x) .globl x ; .type x, %function ; .p2align 2 ; x:
#endif

.text

// void rt_ctx_switch(void **save, void *to)
FUNC(rt_ctx_switch)
  sub sp, sp, #160
  stp x19, x20, [sp, #0]
  stp x21, x22, [sp, #16]
  stp x23, x24, [sp, #32]
  stp x25, x26, [sp, #48]
  stp x27, x28, [sp, #64]
  stp x29, x30, [sp, #80]
  stp d8, d9, [sp, #96]
  stp d10, d11, [sp, #112]
  stp d12, d13, [sp, #128]
  stp d14, d15, [sp, #144]
  mov x9, sp
  str x9, [x0]
  mov sp, x1
  ldp x19, x20, [sp, #0]
  ldp x21, x22, [sp, #16]
  ldp x23, x24, [sp, #32]
  ldp x25, x26, [sp, #48]
  ldp x27, x28, [sp, #64]
  ldp x29, x30, [sp, #80]
  ldp d8, d9, [sp, #96]
  ldp d10, d11, [sp, #112]
  ldp d12, d13, [sp, #128]
  ldp d14, d15, [sp, #144]
  add sp, sp, #160
  ret

#if defined(__linux__)
// intptr_t rt_vfork_raw(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3,
//                       void *save, uintptr_t top)
// As in arch_amd64.S: a clone that shares the memory. The parent puts back all
// bytes from sp to top. Both are multiples of 16. The
// kernel keeps every register of the parent but x0.
FUNC(rt_vfork_raw)
  mov x8, x0
  mov x9, sp
  sub x5, x5, x9
  mov x0, #-38  // -ENOSYS: fall back to a private stack
  cbz x5, 3f
  cmp x5, #16384  // VFORK_STACK
  b.hi 3f
  mov x10, x4
  mov x11, x5
1:
  ldp x12, x13, [x9], #16
  stp x12, x13, [x10], #16
  subs x11, x11, #16
  b.ne 1b
  mov x14, x4
  mov x15, x5
  mov x0, x1
  mov x1, x2
  mov x2, x3
  mov x3, #0
  mov x4, #0
  mov x5, #0
  svc #0
  cbz x0, 3f
  mov x9, sp
2:
  ldp x12, x13, [x14], #16
  stp x12, x13, [x9], #16
  subs x15, x15, #16
  b.ne 2b
3:
  ret
#endif

// void *rt_ctx_init(void *top, void (*fn)(void *), void *arg)
// Frame matches rt_ctx_switch: x19 = fn, x20 = arg, x29 = 0, x30 = ctx_start.
FUNC(rt_ctx_init)
  sub x0, x0, #160
  stp x1, x2, [x0, #0]
  stp xzr, xzr, [x0, #16]
  stp xzr, xzr, [x0, #32]
  stp xzr, xzr, [x0, #48]
  stp xzr, xzr, [x0, #64]
  adr x9, Lctx_start
  stp xzr, x9, [x0, #80]
  stp xzr, xzr, [x0, #96]
  stp xzr, xzr, [x0, #112]
  stp xzr, xzr, [x0, #128]
  stp xzr, xzr, [x0, #144]
  ret

Lctx_start:
  mov x0, x20
  mov x29, xzr
  blr x19
  brk #0x1

// void *rt_spill_regs(void *buf): store callee-saved registers, return sp.
FUNC(rt_spill_regs)
  stp x19, x20, [x0, #0]
  stp x21, x22, [x0, #16]
  stp x23, x24, [x0, #32]
  stp x25, x26, [x0, #48]
  stp x27, x28, [x0, #64]
  stp x29, x30, [x0, #80]
  stp d8, d9, [x0, #96]
  stp d10, d11, [x0, #112]
  stp d12, d13, [x0, #128]
  stp d14, d15, [x0, #144]
  mov x0, sp
  ret

// int32_t rt_setjmp(void *buf)
// buf: x19..x28, x29, x30, sp, d8..d15 (21 words of RT_JMPBUF_WORDS).
PUBFUNC(rt_setjmp)
  stp x19, x20, [x0, #0]
  stp x21, x22, [x0, #16]
  stp x23, x24, [x0, #32]
  stp x25, x26, [x0, #48]
  stp x27, x28, [x0, #64]
  stp x29, x30, [x0, #80]
  mov x9, sp
  str x9, [x0, #96]
  stp d8, d9, [x0, #104]
  stp d10, d11, [x0, #120]
  stp d12, d13, [x0, #136]
  stp d14, d15, [x0, #152]
  mov w0, #0
  ret

// void rt_longjmp(void *buf, int32_t val)
PUBFUNC(rt_longjmp)
  ldp x19, x20, [x0, #0]
  ldp x21, x22, [x0, #16]
  ldp x23, x24, [x0, #32]
  ldp x25, x26, [x0, #48]
  ldp x27, x28, [x0, #64]
  ldp x29, x30, [x0, #80]
  ldr x9, [x0, #96]
  mov sp, x9
  ldp d8, d9, [x0, #104]
  ldp d10, d11, [x0, #120]
  ldp d12, d13, [x0, #136]
  ldp d14, d15, [x0, #152]
  cmp w1, #0
  csinc w0, w1, wzr, ne
  ret


// void rt_async_preempt(void): asynchronous preemption (preempt.c). The
// SIGURG handler made the thread return here with sp = S and every other
// register as the interrupted code had them (x30 too). S+0 holds the
// interrupted x29, S+8 its pc, S+16 its sp. Saves x0 to x30, nzcv, fpsr,
// fpcr and q0 to q31, calls rt_preempt_park, restores them, sets sp back to S
// and executes brk: the SIGTRAP handler (preempt_trap) loads pc and sp from
// the header, and the kernel restores every other register as they are.
FUNC(rt_async_preempt)
  sub sp, sp, #784
  stp x0, x1, [sp, #0]
  stp x2, x3, [sp, #16]
  stp x4, x5, [sp, #32]
  stp x6, x7, [sp, #48]
  stp x8, x9, [sp, #64]
  stp x10, x11, [sp, #80]
  stp x12, x13, [sp, #96]
  stp x14, x15, [sp, #112]
  stp x16, x17, [sp, #128]
#if defined(__APPLE__)
  str x19, [sp, #152]           // x18 is the platform register: left alone
#else
  stp x18, x19, [sp, #144]
#endif
  stp x20, x21, [sp, #160]
  stp x22, x23, [sp, #176]
  stp x24, x25, [sp, #192]
  stp x26, x27, [sp, #208]
  stp x28, x29, [sp, #224]
  str x30, [sp, #240]
  mrs x0, nzcv
  mrs x1, fpsr
  stp x0, x1, [sp, #248]
  mrs x0, fpcr
  str x0, [sp, #264]
  stp q0, q1, [sp, #272]
  stp q2, q3, [sp, #304]
  stp q4, q5, [sp, #336]
  stp q6, q7, [sp, #368]
  stp q8, q9, [sp, #400]
  stp q10, q11, [sp, #432]
  stp q12, q13, [sp, #464]
  stp q14, q15, [sp, #496]
  stp q16, q17, [sp, #528]
  stp q18, q19, [sp, #560]
  stp q20, q21, [sp, #592]
  stp q22, q23, [sp, #624]
  stp q24, q25, [sp, #656]
  stp q26, q27, [sp, #688]
  stp q28, q29, [sp, #720]
  stp q30, q31, [sp, #752]
  add x29, sp, #784             // the frame record at S, for stack walks
  bl SYM(rt_preempt_park)
#if !defined(__APPLE__)
  bl SYM(rt_preempt_resume_arm)
  str x0, [sp, #808]            // S+24: 1 when a SIGURG is pending for the resume
#endif
  ldp q0, q1, [sp, #272]
  ldp q2, q3, [sp, #304]
  ldp q4, q5, [sp, #336]
  ldp q6, q7, [sp, #368]
  ldp q8, q9, [sp, #400]
  ldp q10, q11, [sp, #432]
  ldp q12, q13, [sp, #464]
  ldp q14, q15, [sp, #496]
  ldp q16, q17, [sp, #528]
  ldp q18, q19, [sp, #560]
  ldp q20, q21, [sp, #592]
  ldp q22, q23, [sp, #624]
  ldp q24, q25, [sp, #656]
  ldp q26, q27, [sp, #688]
  ldp q28, q29, [sp, #720]
  ldp q30, q31, [sp, #752]
  ldr x0, [sp, #264]
  msr fpcr, x0
  ldp x0, x1, [sp, #248]
  msr nzcv, x0
  msr fpsr, x1
#if !defined(__APPLE__)
  // linux: resume without a trap when rt_preempt_resume_arm made a SIGURG
  // pending with SIGURG blocked (S+24 nonzero). Every register but x0 to x3
  // and x8 is restored here; the rt_sigprocmask that unblocks SIGURG uses
  // those, and the signal arrives on the return from svc, at
  // rt_async_preempt_resume: the handler (preempt_resume) restores them
  // from this save area and jumps to the interrupted pc and sp. Neither
  // cbz nor the loads set the flags.
  ldr x0, [sp, #808]
  cbz x0, 2f
  ldp x4, x5, [sp, #32]
  ldp x6, x7, [sp, #48]
  ldr x9, [sp, #72]
  ldp x10, x11, [sp, #80]
  ldp x12, x13, [sp, #96]
  ldp x14, x15, [sp, #112]
  ldp x16, x17, [sp, #128]
  ldp x18, x19, [sp, #144]
  ldp x20, x21, [sp, #160]
  ldp x22, x23, [sp, #176]
  ldp x24, x25, [sp, #192]
  ldp x26, x27, [sp, #208]
  ldp x28, x29, [sp, #224]
  ldr x30, [sp, #240]
  mov x0, #1                    // SIG_UNBLOCK
  adr x1, 3f                    // the set: SIGURG
  mov x2, #0
  mov x3, #8
  mov x8, #135                  // rt_sigprocmask
  svc #0
  .globl rt_async_preempt_resume ; .hidden rt_async_preempt_resume
rt_async_preempt_resume:
  udf #0                        // not reached: the signal arrives first
  .p2align 3
3:
  .quad 1 << (23 - 1)           // SIGURG
2:
#endif
  ldp x0, x1, [sp, #0]
  ldp x2, x3, [sp, #16]
  ldp x4, x5, [sp, #32]
  ldp x6, x7, [sp, #48]
  ldp x8, x9, [sp, #64]
  ldp x10, x11, [sp, #80]
  ldp x12, x13, [sp, #96]
  ldp x14, x15, [sp, #112]
  ldp x16, x17, [sp, #128]
#if defined(__APPLE__)
  ldr x19, [sp, #152]
#else
  ldp x18, x19, [sp, #144]
#endif
  ldp x20, x21, [sp, #160]
  ldp x22, x23, [sp, #176]
  ldp x24, x25, [sp, #192]
  ldp x26, x27, [sp, #208]
  ldp x28, x29, [sp, #224]
  ldr x30, [sp, #240]
  add sp, sp, #784              // sp = S; add does not set the flags
#if defined(__APPLE__)
  .globl SYM(rt_async_preempt_brk) %% .private_extern SYM(rt_async_preempt_brk)
#else
  .globl rt_async_preempt_brk ; .hidden rt_async_preempt_brk
#endif
SYM(rt_async_preempt_brk):
  brk #0x6d71

#endif
