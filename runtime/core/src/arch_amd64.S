// arch_amd64.S: context switch and setjmp/longjmp for x86_64.
// UNTESTED: written for linux/amd64 and darwin/amd64, compile-checked only.

#if defined(__x86_64__)

#if defined(__APPLE__)
#define SYM(x) _##x
#define FUNC(x) .globl SYM(x) ; .private_extern SYM(x) ; .p2align 4 ; SYM(x):
#define PUBFUNC(x) .globl SYM(x) ; .p2align 4 ; SYM(x):
#else
#define SYM(x) x
#define FUNC(x) .globl x ; .hidden x ; .type x, @function ; .p2align 4 ; x:
#define PUBFUNC(x) .globl x ; .type x, @function ; .p2align 4 ; x:
#endif

.text

// void rt_ctx_switch(void **save, void *to)   rdi = save, rsi = to
// Frame (low to high): r15 r14 r13 r12 rbx rbp, return address.
FUNC(rt_ctx_switch)
  pushq %rbp
  pushq %rbx
  pushq %r12
  pushq %r13
  pushq %r14
  pushq %r15
  movq %rsp, (%rdi)
  movq %rsi, %rsp
  popq %r15
  popq %r14
  popq %r13
  popq %r12
  popq %rbx
  popq %rbp
  ret

// void *rt_ctx_init(void *top, void (*fn)(void *), void *arg)
// After the switch pops 6 registers and returns into ctx_start, rsp must be
// 16 byte aligned so the call inside ctx_start sees a standard frame.
FUNC(rt_ctx_init)
  movq %rdi, %rax
  andq $-16, %rax
  subq $8, %rax              // return slot at top-8, so rsp is aligned after ret
  leaq Lctx_start(%rip), %rcx
  movq %rcx, (%rax)          // return address
  subq $48, %rax
  movq $0, 0(%rax)           // r15
  movq $0, 8(%rax)           // r14
  movq $0, 16(%rax)          // r13
  movq %rdx, 24(%rax)        // r12 = arg
  movq %rsi, 32(%rax)        // rbx = fn
  movq $0, 40(%rax)          // rbp
  ret

Lctx_start:
  movq %r12, %rdi
  xorl %ebp, %ebp
  call *%rbx
  ud2

#if defined(__linux__)
// intptr_t rt_vfork_raw(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3,
//                       void *save, uintptr_t top)
// A clone with CLONE_VM and CLONE_VFORK: returns twice, first in the child, on
// the same stack. The child returns through the frames above and writes over
// them, while the kernel holds the parent. So all bytes from rsp to top are copied
// to save before the clone, and the parent puts them back before it touches
// its stack. The kernel keeps every register of the parent but rax, rcx, r11.
FUNC(rt_vfork_raw)
  pushq %r12
  pushq %r13
  movq %r8, %r12
  movq %r9, %r13
  subq %rsp, %r13
  movq $-38, %rax  // -ENOSYS: fall back to a private stack
  cmpq $16384, %r13  // VFORK_STACK
  ja 1f
  movq %rdi, %rax
  movq %rsi, %r10
  movq %rdx, %r11
  movq %rcx, %rdx
  movq %rsp, %rsi
  movq %r12, %rdi
  movq %r13, %rcx
  cld
  rep movsb
  movq %r10, %rdi
  movq %r11, %rsi
  xorl %r10d, %r10d
  xorl %r8d, %r8d
  xorl %r9d, %r9d
  syscall
  testq %rax, %rax
  je 1f
  movq %rax, %rdx
  movq %r12, %rsi
  movq %rsp, %rdi
  movq %r13, %rcx
  rep movsb
  movq %rdx, %rax
1:
  popq %r13
  popq %r12
  ret
#endif

// void *rt_spill_regs(void *buf)
FUNC(rt_spill_regs)
  movq %rbx, 0(%rdi)
  movq %rbp, 8(%rdi)
  movq %r12, 16(%rdi)
  movq %r13, 24(%rdi)
  movq %r14, 32(%rdi)
  movq %r15, 40(%rdi)
  leaq 8(%rsp), %rax
  ret

// int32_t rt_setjmp(void *buf): rbx rbp r12 r13 r14 r15 rsp rip
PUBFUNC(rt_setjmp)
  movq %rbx, 0(%rdi)
  movq %rbp, 8(%rdi)
  movq %r12, 16(%rdi)
  movq %r13, 24(%rdi)
  movq %r14, 32(%rdi)
  movq %r15, 40(%rdi)
  leaq 8(%rsp), %rdx
  movq %rdx, 48(%rdi)
  movq (%rsp), %rdx
  movq %rdx, 56(%rdi)
  xorl %eax, %eax
  ret

// void rt_longjmp(void *buf, int32_t val)
PUBFUNC(rt_longjmp)
  movl %esi, %eax
  testl %eax, %eax
  jnz 1f
  movl $1, %eax
1:
  movq 0(%rdi), %rbx
  movq 8(%rdi), %rbp
  movq 16(%rdi), %r12
  movq 24(%rdi), %r13
  movq 32(%rdi), %r14
  movq 40(%rdi), %r15
  movq 48(%rdi), %rsp
  jmpq *56(%rdi)


// void rt_async_preempt(void): asynchronous preemption (preempt.c). The
// SIGURG handler made the thread return here with rsp = S and every other
// register, and the flags, as the interrupted code had them. S+0 holds the
// interrupted rbp, S+8 its rip, S+16 its rsp; S is 16 byte aligned and below
// the interrupted red zone. Saves the flags, the general registers and the
// vector state (xsave with every enabled feature, or fxsave), calls
// rt_preempt_park, restores them, and resumes with iretq, which loads rip,
// rflags and rsp at once without touching the interrupted stack.
FUNC(rt_async_preempt)
  pushfq
  pushq %rax
  pushq %rcx
  pushq %rdx
  pushq %rbx
  pushq %rsi
  pushq %rdi
  pushq %rbp
  pushq %r8
  pushq %r9
  pushq %r10
  pushq %r11
  pushq %r12
  pushq %r13
  pushq %r14
  pushq %r15
  movq %rsp, %rbx               // S - 128: the saved registers
  leaq 128(%rbx), %rbp          // the frame record at S, for stack walks
  subq SYM(rt_preempt_xsize)(%rip), %rsp
  andq $-64, %rsp
  cmpq $0, SYM(rt_preempt_xsave)(%rip)
  je 1f
  xorl %eax, %eax               // xrstor needs a clean header
  movq %rax, 512(%rsp)
  movq %rax, 520(%rsp)
  movq %rax, 528(%rsp)
  movq %rax, 536(%rsp)
  movq %rax, 544(%rsp)
  movq %rax, 552(%rsp)
  movq %rax, 560(%rsp)
  movq %rax, 568(%rsp)
  movl $-1, %eax
  movl $-1, %edx
  xsave64 (%rsp)
  jmp 2f
1:
  fxsave64 (%rsp)
2:
  call SYM(rt_preempt_park)
  cmpq $0, SYM(rt_preempt_xsave)(%rip)
  je 3f
  movl $-1, %eax
  movl $-1, %edx
  xrstor64 (%rsp)
  jmp 4f
3:
  fxrstor64 (%rsp)
4:
  movq %rbx, %rsp
  popq %r15
  popq %r14
  popq %r13
  popq %r12
  popq %r11
  popq %r10
  popq %r9
  popq %r8
  popq %rbp
  popq %rdi
  popq %rsi
  popq %rbx
  popq %rdx
  popq %rcx
  popq %rax
  // rsp = S - 8: the saved rflags. The iretq frame: rip, cs, rflags, rsp, ss.
  pushq SYM(rt_preempt_ss)(%rip)
  pushq 32(%rsp)                // S + 16: the interrupted rsp
  pushq 16(%rsp)                // S - 8: the saved rflags
  pushq SYM(rt_preempt_cs)(%rip)
  pushq 48(%rsp)                // S + 8: the interrupted rip
  iretq

#endif
