// tier0 stack maps of MIR functions (MARMOT_STACKMAPS=1): @f keeps 14
// pointers over the first call to @gc, more than the callee saved registers
// hold, so some live in spill slots; all are dead at the second call to @gc,
// whose map leaves those slots out. Every MIR function with a stale slot at
// a call gets a site (S) and its map (M) in the pc table fragment. The older
// emitters (MARMOT_TIER0_MIR=0) map only functions with a loop: none here.
// @h has no spill slot that matters but a 512-byte buffer that the first
// call to @gc runs before: nothing has touched it, so that call's map leaves
// it out and @h gets a site.
// @k stores a pointer in a buffer whose address does not escape and reads it
// back before its calls: after that read nothing touches the buffer, so the
// maps of both calls leave it out and @k gets a site.
// @g calls setjmp, so every value lives in a slot and a longjmp returns to
// the call with the slots of another point: it gets no map at all.
// RUN: rm -rf %t && mkdir -p %t/x %t/a %t/old
// RUN: printf '%s %t/x/f.o\n' > %t/x/jobs && printf '%s %t/a/f.o\n' > %t/a/jobs && printf '%s %t/old/f.o\n' > %t/old/jobs
// RUN: env MARMOT_STACKMAPS=1 %backend -tier0 --target=x86_64-unknown-linux-gnu -batch %t/x/jobs -pcln-frags -cache-dir %t/x/cache -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %FileCheck %s < %t/x/f.o.pcln
// RUN: %FileCheck %s --check-prefix=SJ < %t/x/f.o.pcln
// RUN: %FileCheck %s --check-prefix=H < %t/x/f.o.pcln
// RUN: %FileCheck %s --check-prefix=K < %t/x/f.o.pcln
// RUN: env MARMOT_STACKMAPS=1 %backend -tier0 -target arm64-apple-macosx14.0 -batch %t/a/jobs -pcln-frags -cache-dir %t/a/cache
// RUN: %FileCheck %s < %t/a/f.o.pcln
// RUN: %FileCheck %s --check-prefix=SJ < %t/a/f.o.pcln
// RUN: %FileCheck %s --check-prefix=H < %t/a/f.o.pcln
// RUN: %FileCheck %s --check-prefix=K < %t/a/f.o.pcln
// RUN: env MARMOT_STACKMAPS=1 MARMOT_TIER0_MIR=0 %backend -tier0 --target=x86_64-unknown-linux-gnu -batch %t/old/jobs -pcln-frags -cache-dir %t/old/cache
// RUN: %FileCheck %s --check-prefix=OLD --allow-empty < %t/old/f.o.pcln
// STATS: tier0: 4 functions, 0 fallbacks
// CHECK: F	{{[0-9]+}}	f
// CHECK: M	{{[0-9]+}}	{{[0-9a-f]+}}
// CHECK: S	{{[0-9]+}}	0
// H: F	{{[0-9]+}}	h
// H: {{^}}S{{	}}
// H: F	{{[0-9]+}}	g
// K: F	{{[0-9]+}}	k
// K: {{^}}S{{	}}
// K: F	{{[0-9]+}}	g
// SJ: F	{{[0-9]+}}	g
// SJ-NOT: {{^}}S{{	}}
// OLD-NOT: S	{{[0-9]+}}
module {
  llvm.func @mk() -> !llvm.ptr
  llvm.func @use(!llvm.ptr)
  llvm.func @gc()
  llvm.func @rt_setjmp(!llvm.ptr) -> i32
  llvm.func @f() {
    %p0 = llvm.call @mk() : () -> !llvm.ptr
    %p1 = llvm.call @mk() : () -> !llvm.ptr
    %p2 = llvm.call @mk() : () -> !llvm.ptr
    %p3 = llvm.call @mk() : () -> !llvm.ptr
    %p4 = llvm.call @mk() : () -> !llvm.ptr
    %p5 = llvm.call @mk() : () -> !llvm.ptr
    %p6 = llvm.call @mk() : () -> !llvm.ptr
    %p7 = llvm.call @mk() : () -> !llvm.ptr
    %p8 = llvm.call @mk() : () -> !llvm.ptr
    %p9 = llvm.call @mk() : () -> !llvm.ptr
    %p10 = llvm.call @mk() : () -> !llvm.ptr
    %p11 = llvm.call @mk() : () -> !llvm.ptr
    %p12 = llvm.call @mk() : () -> !llvm.ptr
    %p13 = llvm.call @mk() : () -> !llvm.ptr
    llvm.call @gc() : () -> ()
    llvm.call @use(%p0) : (!llvm.ptr) -> ()
    llvm.call @use(%p1) : (!llvm.ptr) -> ()
    llvm.call @use(%p2) : (!llvm.ptr) -> ()
    llvm.call @use(%p3) : (!llvm.ptr) -> ()
    llvm.call @use(%p4) : (!llvm.ptr) -> ()
    llvm.call @use(%p5) : (!llvm.ptr) -> ()
    llvm.call @use(%p6) : (!llvm.ptr) -> ()
    llvm.call @use(%p7) : (!llvm.ptr) -> ()
    llvm.call @use(%p8) : (!llvm.ptr) -> ()
    llvm.call @use(%p9) : (!llvm.ptr) -> ()
    llvm.call @use(%p10) : (!llvm.ptr) -> ()
    llvm.call @use(%p11) : (!llvm.ptr) -> ()
    llvm.call @use(%p12) : (!llvm.ptr) -> ()
    llvm.call @use(%p13) : (!llvm.ptr) -> ()
    llvm.call @gc() : () -> ()
    llvm.return
  }
  llvm.func @h() {
    %one = llvm.mlir.constant(1 : i64) : i64
    %buf = llvm.alloca %one x !llvm.array<64 x i64> : (i64) -> !llvm.ptr
    llvm.call @gc() : () -> ()
    %p = llvm.call @mk() : () -> !llvm.ptr
    llvm.store %p, %buf : !llvm.ptr, !llvm.ptr
    llvm.call @use(%buf) : (!llvm.ptr) -> ()
    llvm.call @gc() : () -> ()
    llvm.return
  }
  llvm.func @k() {
    %one = llvm.mlir.constant(1 : i64) : i64
    %buf = llvm.alloca %one x !llvm.array<64 x i64> : (i64) -> !llvm.ptr
    %p = llvm.call @mk() : () -> !llvm.ptr
    llvm.store %p, %buf : !llvm.ptr, !llvm.ptr
    %q = llvm.load %buf : !llvm.ptr -> !llvm.ptr
    llvm.call @use(%q) : (!llvm.ptr) -> ()
    llvm.call @gc() : () -> ()
    llvm.return
  }
  llvm.func @g() {
    %one = llvm.mlir.constant(1 : i64) : i64
    %buf = llvm.alloca %one x !llvm.array<32 x i64> : (i64) -> !llvm.ptr
    %sj = llvm.call @rt_setjmp(%buf) : (!llvm.ptr) -> i32
    %p0 = llvm.call @mk() : () -> !llvm.ptr
    %p1 = llvm.call @mk() : () -> !llvm.ptr
    %p2 = llvm.call @mk() : () -> !llvm.ptr
    %p3 = llvm.call @mk() : () -> !llvm.ptr
    %p4 = llvm.call @mk() : () -> !llvm.ptr
    %p5 = llvm.call @mk() : () -> !llvm.ptr
    %p6 = llvm.call @mk() : () -> !llvm.ptr
    %p7 = llvm.call @mk() : () -> !llvm.ptr
    %p8 = llvm.call @mk() : () -> !llvm.ptr
    %p9 = llvm.call @mk() : () -> !llvm.ptr
    %p10 = llvm.call @mk() : () -> !llvm.ptr
    %p11 = llvm.call @mk() : () -> !llvm.ptr
    %p12 = llvm.call @mk() : () -> !llvm.ptr
    %p13 = llvm.call @mk() : () -> !llvm.ptr
    llvm.call @gc() : () -> ()
    llvm.call @use(%p0) : (!llvm.ptr) -> ()
    llvm.call @use(%p1) : (!llvm.ptr) -> ()
    llvm.call @use(%p2) : (!llvm.ptr) -> ()
    llvm.call @use(%p3) : (!llvm.ptr) -> ()
    llvm.call @use(%p4) : (!llvm.ptr) -> ()
    llvm.call @use(%p5) : (!llvm.ptr) -> ()
    llvm.call @use(%p6) : (!llvm.ptr) -> ()
    llvm.call @use(%p7) : (!llvm.ptr) -> ()
    llvm.call @use(%p8) : (!llvm.ptr) -> ()
    llvm.call @use(%p9) : (!llvm.ptr) -> ()
    llvm.call @use(%p10) : (!llvm.ptr) -> ()
    llvm.call @use(%p11) : (!llvm.ptr) -> ()
    llvm.call @use(%p12) : (!llvm.ptr) -> ()
    llvm.call @use(%p13) : (!llvm.ptr) -> ()
    llvm.call @gc() : () -> ()
    llvm.return
  }
}
