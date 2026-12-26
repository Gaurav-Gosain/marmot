// A returns_twice call, an indirect call, and eleven live pointers.
// The last function needs a spill slot on both targets.
module {
  llvm.func @rt_setjmp(!llvm.ptr) -> i32
  llvm.func @observe(!llvm.ptr)
  llvm.func @twice(%buf: !llvm.ptr, %a: i64, %b: i64) -> i64 {
    %c = llvm.add %a, %b : i64
    %s = llvm.call @rt_setjmp(%buf) : (!llvm.ptr) -> i32
    %v = llvm.zext %s : i32 to i64
    %r = llvm.add %c, %v : i64
    llvm.return %r : i64
  }
  llvm.func @indirect(%fn: !llvm.ptr, %x: i64, %y: i64) -> i64 {
    %t = llvm.call %fn(%x) : !llvm.ptr, (i64) -> i64
    %r = llvm.sub %y, %t : i64
    llvm.return %r : i64
  }
  llvm.func @roots(%p: !llvm.ptr, %q: !llvm.ptr, %r: !llvm.ptr, %s: !llvm.ptr, %t: !llvm.ptr, %u: !llvm.ptr, %v: !llvm.ptr, %w: !llvm.ptr, %x: !llvm.ptr, %y: !llvm.ptr, %z: !llvm.ptr) -> !llvm.ptr {
    llvm.call @observe(%p) : (!llvm.ptr) -> ()
    llvm.call @observe(%p) : (!llvm.ptr) -> ()
    llvm.call @observe(%q) : (!llvm.ptr) -> ()
    llvm.call @observe(%r) : (!llvm.ptr) -> ()
    llvm.call @observe(%s) : (!llvm.ptr) -> ()
    llvm.call @observe(%t) : (!llvm.ptr) -> ()
    llvm.call @observe(%u) : (!llvm.ptr) -> ()
    llvm.call @observe(%v) : (!llvm.ptr) -> ()
    llvm.call @observe(%w) : (!llvm.ptr) -> ()
    llvm.call @observe(%x) : (!llvm.ptr) -> ()
    llvm.call @observe(%y) : (!llvm.ptr) -> ()
    llvm.return %z : !llvm.ptr
  }
}
