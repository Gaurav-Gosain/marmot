// EmitX64.cpp: the x86-64 function emitter (SysV, as LLVM lowers it); every
// value in a slot at rsp + offset or in its home register, integers zero
// extended in 64 bits.
#include "Abi.h"
#include "Middle.h"
#include "X64.h"

#include <cstring>

namespace marmot {
namespace tier0 {
namespace {

namespace X = marmot::tier0::x64;

class FuncGenX64 : public FuncPlan {
public:
  FuncGenX64(ModuleGen &mg, LL::LLVMFuncOp f) : FuncPlan(mg, f), w(mg.w), a(w.bytes(Sect::Text)) {}
  void run();

private:
  MachOWriter &w;
  X::Asm a;
  // Scratch: rax, rcx, rdx and r11 inside an operation; r10 holds an
  // indirect callee; argument registers only around calls (rsi, rdi, r8
  // and r9 also hold values that no call meets, see allocate).
  static constexpr unsigned T1 = X::RAX, T2 = X::RCX, T3 = X::RDX, T4 = X::R11, T5 = X::R10;
  static constexpr unsigned XF1 = 14, XF2 = 15;  // xmm14, xmm15

  uint64_t outgoingArgBytes(LL::CallOp c) override {
    uint64_t n = 0;
    bool mem = c.getNumResults() == 1 && returnsInMemoryX64(c.getResult().getType());
    assignArgsX64(c.getArgOperands().getTypes(), n, mem);
    return n;
  }
  bool resultInMemory(Type t) override { return returnsInMemoryX64(t); }

  Block *nextBlock = nullptr;
  llvm::DenseMap<Block *, uint64_t> blockStart;
  struct Fixup {
    size_t field;  // rel32 field, relative to the end of the field
    Block *dest;
  };
  std::vector<Fixup> fixups;
  int64_t epiAt = -1;  // offset of the shared epilogue, once emitted

  int32_t d32(uint64_t off) {
    if (off >= (uint64_t(1) << 31)) unsupported("frame larger than 2 GiB");
    return int32_t(off);
  }
  void ld(unsigned r, uint64_t off) { a.load(r, X::RSP, d32(off), 8); }
  void st(unsigned r, uint64_t off) { a.store(r, X::RSP, d32(off), 8); }
  void get(unsigned r, Value v) {
    if (sizeOf(v.getType()) > 8) unsupported("i128 operation");
    uint64_t bits;
    if (scalarConst(v, bits)) {
      a.movImm(r, bits);
      return;
    }
    if (auto h = home.find(v); h != home.end()) {
      if (h->second != r) a.mov(r, h->second);
      return;
    }
    ld(r, of(v));
  }
  unsigned src(Value v, unsigned scratch) {
    if (auto h = home.find(v); h != home.end()) return h->second;
    get(scratch, v);
    return scratch;
  }
  unsigned srcSigned(Value v, unsigned scratch) {
    if (intWidth(v.getType()) >= 64) return src(v, scratch);
    getSigned(scratch, v);
    return scratch;
  }
  unsigned dst(Value v, unsigned scratch) {
    if (auto h = home.find(v); h != home.end()) return h->second;
    return scratch;
  }
  void putRaw(unsigned r, Value v) {
    if (auto h = home.find(v); h != home.end()) {
      if (h->second != r) a.mov(h->second, r);
      return;
    }
    st(r, of(v));
  }
  void getSigned(unsigned r, Value v) {
    get(r, v);
    signExtend(r, intWidth(v.getType()));
  }
  void signExtend(unsigned r, unsigned wdt) {
    switch (wdt) {
    case 64: break;
    case 32: a.movsx32(r, r); break;
    case 16: a.movsx16(r, r); break;
    case 8: a.movsx8(r, r); break;
    default:
      a.shiftImm(4, r, uint8_t(64 - wdt));
      a.shiftImm(7, r, uint8_t(64 - wdt));
    }
  }
  void normalize(unsigned r, Type t) {
    unsigned wdt = intWidth(t);
    switch (wdt) {
    case 64: break;
    case 32: a.mov32(r, r); break;
    case 16: a.movzx16(r, r); break;
    case 8: a.movzx8(r, r); break;
    case 1: a.andImm(r, 1); break;
    default:
      a.shiftImm(4, r, uint8_t(64 - wdt));
      a.shiftImm(5, r, uint8_t(64 - wdt));
    }
  }
  void put(unsigned r, Value v) {
    if (sizeOf(v.getType()) > 8) unsupported("i128 operation");
    if (!isFloat(v.getType())) normalize(r, v.getType());
    putRaw(r, v);
  }
  void getF(unsigned x, Value v) { a.movqToX(x, src(v, T4)); }
  void putF(unsigned x, Value v) {
    unsigned d = dst(v, T4);
    a.movqFromX(d, x);
    if (v.getType().isF32()) a.mov32(d, d);
    putRaw(d, v);
  }
  // The address in v as a register plus *off (a folded GEP's offset).
  unsigned addrReg(Value v, unsigned scratch, uint64_t &off) {
    off = 0;
    if (Operation *d = v.getDefiningOp())
      if (auto it = foldGep.find(d); it != foldGep.end()) {
        off = it->second;
        return src(cast<LL::GEPOp>(d).getBase(), scratch);
      }
    return src(v, scratch);
  }
  // Where the bytes of an aggregate value are: its slot, or for a lazy load
  // the memory it reads (through scratch).
  std::pair<unsigned, uint64_t> aggAt(Value v, unsigned scratch) {
    if (auto lv = v.getDefiningOp<LL::LoadOp>(); lv && lazyLoad.count(lv)) {
      uint64_t ao;
      unsigned ar = addrReg(lv.getAddr(), scratch, ao);
      return {ar, ao};
    }
    return {X::RSP, of(v)};
  }
  // Copies n bytes from [sb + so] to [db + do_] through r11.
  void copyBytes(unsigned db, uint64_t do_, unsigned sb, uint64_t so, uint64_t n) {
    if (db == sb && do_ == so) return;
    uint64_t i = 0;
    for (; i + 8 <= n; i += 8) {
      a.load(T4, sb, d32(so + i), 8);
      a.store(T4, db, d32(do_ + i), 8);
    }
    for (unsigned sz = 4; sz >= 1; sz /= 2)
      for (; i + sz <= n; i += sz) {
        a.load(T4, sb, d32(so + i), sz);
        a.store(T4, db, d32(do_ + i), sz);
      }
  }
  // n zero bytes at [base + off].
  void zeroBytes(unsigned base, uint64_t off, uint64_t n) {
    uint64_t i = 0;
    if (n >= 16) {
      a.xor_(T4, T4);  // no flags are live between operations
      for (; i + 8 <= n; i += 8) a.store(T4, base, d32(off + i), 8);
    }
    for (unsigned sz = 8; sz >= 1; sz /= 2)
      for (; i + sz <= n; i += sz) a.storeImm(base, d32(off + i), sz, 0);
  }
  void callSym(const std::string &name) {
    size_t at = a.call();
    w.reloc(Sect::Text, at, Reloc::Call32, w.symbol(name));
  }
  void patch32(size_t field, int64_t target) {
    int32_t rel = int32_t(target - int64_t(field + 4));
    std::memcpy(&w.bytes(Sect::Text)[field], &rel, 4);
  }
  // A jump to a known (earlier) offset: rel8 when it reaches.
  void jmpBack(int64_t target) {
    int64_t rel = target - int64_t(a.here() + 2);
    if (rel >= -128) {
      a.u8(0xEB);
      a.u8(uint8_t(int8_t(rel)));
    } else {
      patch32(a.jmp(), target);
    }
  }
  void jccTo(X::CC cc, Block *dest) {
    if (auto it = blockStart.find(dest); it != blockStart.end()) {
      int64_t rel = int64_t(it->second) - int64_t(a.here() + 2);
      if (rel >= -128) {
        a.u8(uint8_t(0x70 | cc));
        a.u8(uint8_t(int8_t(rel)));
        return;
      }
    }
    fixups.push_back({a.jcc(cc), dest});
  }

  void allocate();
  void prologue();
  void epilogue();
  void cmpFlags(LL::ICmpOp c);
  void emitOp(Operation &op);
  bool emitWide(Operation &op);
  void emitCall(LL::CallOp call);
  void emitReturn(LL::ReturnOp ret);
  void emitIntrinsic(LL::CallIntrinsicOp c);
  void fminmax(Operation &op, bool max, bool num);
  void edgeMoves(Block *dest, OperandRange args);
  void branchTo(Block *dest) {
    if (auto it = blockStart.find(dest); it != blockStart.end()) {
      jmpBack(int64_t(it->second));
      return;
    }
    size_t f = a.jmp();
    fixups.push_back({f, dest});
  }
};

// Values in registers: the callee saved rbx and r12-r15, and first the
// argument registers rsi, rdi, r8 and r9 (no operation uses them as
// scratch) for values that no call meets: calls, memory intrinsics,
// returns, and fma (a call of rt_fma at x86-64-v2).
void FuncGenX64::allocate() {
  static const unsigned regs[] = {X::RBX, X::R12, X::R13, X::R14, X::R15};
  static const unsigned low[] = {X::RSI, X::RDI, X::R8, X::R9};
  home = linearScan(fn, regs, fusedCmp, mg.returnsTwice, low, [](Operation &op) { return isa<LL::FMAOp>(op); });
  for (auto [v, r] : home)
    if (r == X::RBX || r >= X::R12) calleeUsed |= 1u << r;
}

void FuncGenX64::prologue() {
  a.push(X::RBP);
  a.mov(X::RBP, X::RSP);
  if (frameSize) a.subImm(X::RSP, d32(frameSize));
  {
    uint64_t at = saveArea;
    for (unsigned r = 0; r < 16; r++)
      if (calleeUsed >> r & 1) {
        st(r, at);
        at += 8;
      }
  }
  if (sret) st(X::RDI, sretSlot);
  auto params = fn.getBody().front().getArguments();
  uint64_t stackSize = 0;
  for (const ArgLoc &l : assignArgsX64(TypeRange(fn.getFunctionType().getParams()), stackSize, sret)) {
    BlockArgument arg = params[l.arg];
    unsigned r;
    if (l.reg < 0) {
      a.load(T4, X::RBP, d32(16 + l.stack), unsigned(sizeOf(l.t)));  // the slot's high bytes are undefined
      r = T4;
    } else if (l.fp) {
      a.movqFromX(T4, unsigned(l.reg));
      if (l.t.isF32()) a.mov32(T4, T4);
      r = T4;
    } else {
      r = unsigned(l.reg);
    }
    if (isAggregate(arg.getType())) {
      if (!l.fp && intWidth(l.t) % 8) {
        if (r != T4) a.mov(T4, r);
        r = T4;
        normalize(r, l.t);
      }
      a.store(r, X::RSP, d32(of(arg) + l.off), unsigned(sizeOf(l.t)));
    } else {
      if (!l.fp && intWidth(l.t) < 64) {
        unsigned d = dst(arg, T4);
        if (r != d) a.mov(d, r);
        normalize(d, l.t);
        putRaw(d, arg);
      } else {
        putRaw(r, arg);
      }
    }
  }
}

// One epilogue per function when it restores registers: later returns jump
// to the first. Without saved registers it is two bytes (leave, ret).
void FuncGenX64::epilogue() {
  if (epiAt >= 0) {
    jmpBack(epiAt);
    return;
  }
  if (calleeUsed) epiAt = int64_t(a.here());
  uint64_t at = saveArea;
  for (unsigned r = 0; r < 16; r++)
    if (calleeUsed >> r & 1) {
      ld(r, at);
      at += 8;
    }
  if (frameSize)
    a.leave();
  else
    a.pop(X::RBP);
  a.ret();
}

void FuncGenX64::edgeMoves(Block *dest, OperandRange args) {
  if (args.empty()) return;
  if (args.size() == 1 && !isAggregate(args[0].getType())) {
    if (auto h = home.find(dest->getArgument(0)); h != home.end()) {
      get(h->second, args[0]);  // straight into the argument's register
      return;
    }
    putRaw(src(args[0], T1), dest->getArgument(0));
    return;
  }
  // When no source is one of dest's own arguments, nothing is overwritten
  // before it is read: move directly.
  bool direct = true;
  for (Value v : args)
    if (auto ba = dyn_cast<BlockArgument>(v); ba && ba.getOwner() == dest) direct = false;
  if (direct) {
    for (unsigned i = 0; i < args.size(); i++) {
      Value v = args[i];
      BlockArgument arg = dest->getArgument(i);
      if (isAggregate(arg.getType())) {
        copyBytes(X::RSP, of(arg), X::RSP, of(v), std::max<uint64_t>((sizeOf(arg.getType()) + 7) & ~uint64_t(7), 8));
      } else if (auto h = home.find(arg); h != home.end()) {
        get(h->second, v);
      } else {
        putRaw(src(v, T4), arg);
      }
    }
    return;
  }
  uint64_t t = tempArea;
  std::vector<uint64_t> tmp;
  for (Value v : args) {
    uint64_t sz = std::max<uint64_t>((sizeOf(v.getType()) + 7) & ~uint64_t(7), 8);
    if (isAggregate(v.getType())) {
      copyBytes(X::RSP, t, X::RSP, of(v), sz);
    } else {
      st(src(v, T4), t);
    }
    tmp.push_back(t);
    t += sz;
  }
  for (unsigned i = 0; i < args.size(); i++) {
    BlockArgument arg = dest->getArgument(i);
    uint64_t sz = std::max<uint64_t>((sizeOf(arg.getType()) + 7) & ~uint64_t(7), 8);
    if (isAggregate(arg.getType())) {
      copyBytes(X::RSP, of(arg), X::RSP, tmp[i], sz);
    } else {
      unsigned d = dst(arg, T4);
      ld(d, tmp[i]);
      putRaw(d, arg);
    }
  }
}

void FuncGenX64::emitCall(LL::CallOp call) {
  if (call.getVarCalleeType()) unsupported("variadic call");
  auto args = call.getArgOperands();
  bool memResult = call.getNumResults() == 1 && returnsInMemoryX64(call.getResult().getType());
  uint64_t stackSize = 0;
  std::vector<ArgLoc> locs = assignArgsX64(args.getTypes(), stackSize, memResult);
  // scratch: the register a lazy load's address may use (not an argument
  // register loaded before it).
  auto load = [&](unsigned r, const ArgLoc &l, unsigned scratch) {
    Value v = args[l.arg];
    if (auto la = lazyAgg.find(v); la != lazyAgg.end()) {
      auto f = la->second.find(l.off);
      if (f == la->second.end()) {
        a.movImm(r, 0);
      } else if (auto ao = f->second.getDefiningOp<LL::AddressOfOp>()) {
        unsigned sym = w.symbol(symName(ao.getGlobalName()));
        if (mg.isDefinedData(ao.getGlobalName()))
          w.reloc(Sect::Text, a.leaRip(r), Reloc::Pc32, sym);
        else
          w.reloc(Sect::Text, a.loadRip(r), Reloc::GotPc32, sym);
      } else {
        get(r, f->second);
      }
      return;
    }
    if (isAggregate(v.getType())) {
      auto [base, off] = aggAt(v, scratch);
      a.load(r, base, d32(off + l.off), unsigned(sizeOf(l.t)));
    } else if (mg.signExtArg(call, l.arg)) {
      getSigned(r, v);
    } else {
      get(r, v);
    }
  };
  // Stack and float pieces through r11, then the indirect callee into r10,
  // then the integer registers (rcx and rdx are arguments too; a lazy
  // load's address goes through rax, never an argument).
  for (const ArgLoc &l : locs) {
    if (l.reg >= 0 && !l.fp) continue;
    load(T4, l, T1);
    if (l.reg >= 0)
      a.movqToX(unsigned(l.reg), T4);
    else
      a.store(T4, X::RSP, d32(l.stack), 8);
  }
  bool indirect = !call.getCallee();
  if (indirect) get(T5, call.getCalleeOperands().front());
  for (const ArgLoc &l : locs)
    if (l.reg >= 0 && !l.fp) load(unsigned(l.reg), l, T1);
  if (memResult) a.lea(X::RDI, X::RSP, d32(of(call.getResult())));
  auto site = [&] {
    if (auto m = callMap.find(call.getOperation()); m != callMap.end())
      smSites.push_back({a.here() - fnStart, m->second});
  };
  if (indirect) {
    a.callReg(T5);
    site();
  } else {
    StringRef callee = *call.getCallee();
    if (callee == "marmot_gpu_for") {
      a.movImm(X::RAX, 0);
    } else {
      callSym(symName(callee));
      site();
    }
  }
  if (call.getNumResults() == 0 || memResult) return;
  Value r = call.getResult();
  std::vector<std::pair<uint64_t, Type>> parts;
  flatten(r.getType(), 0, parts);
  // Into r11 one at a time: the result registers overlap the scratch ones.
  std::vector<std::pair<uint64_t, Type>> gp, fp;
  for (auto &p : parts) (isFloat(p.second) ? fp : gp).push_back(p);
  auto store = [&](unsigned reg, uint64_t off, Type t) {
    if (isAggregate(r.getType())) {
      if (!isFloat(t) && intWidth(t) % 8) {  // i1: the register's other bits are undefined
        a.mov(T4, reg);
        normalize(T4, t);
        reg = T4;
      }
      a.store(reg, X::RSP, d32(of(r) + off), unsigned(sizeOf(t)));
    } else {
      unsigned d = dst(r, T4);
      if (d != reg) a.mov(d, reg);
      if (!isFloat(t)) normalize(d, t);
      putRaw(d, r);
    }
  };
  for (unsigned i = 0; i < gp.size(); i++) store(retGpr[i], gp[i].first, gp[i].second);
  for (unsigned i = 0; i < fp.size(); i++) {
    bool dbl = fp[i].second.isF64();
    if (i >= 2) {  // st0 then st1, popped through the temporary area
      a.fstp(X::RSP, d32(tempArea), dbl);
      a.load(X::RAX, X::RSP, d32(tempArea), dbl ? 8 : 4);
    } else {
      a.movqFromX(X::RAX, i);
      if (!dbl) a.mov32(X::RAX, X::RAX);
    }
    store(X::RAX, fp[i].first, fp[i].second);
  }
}

void FuncGenX64::emitReturn(LL::ReturnOp ret) {
  if (sret) {
    Value v = ret.getOperand(0);
    ld(T2, sretSlot);
    auto [base, off] = aggAt(v, T3);
    copyBytes(T2, 0, base, off, sizeOf(v.getType()));
    a.mov(X::RAX, T2);
  } else if (ret.getNumOperands() == 1) {
    Value v = ret.getOperand(0);
    std::vector<std::pair<uint64_t, Type>> parts;
    flatten(v.getType(), 0, parts);
    unsigned ngp = 0, nfp = 0;
    bool agg = isAggregate(v.getType());
    // The aggregate's bytes: its slot or a lazy load's memory, through r10
    // (not a result register).
    std::pair<unsigned, uint64_t> at = agg ? aggAt(v, T5) : std::pair<unsigned, uint64_t>{X::RSP, 0};
    // Floats first (through r11; the third and fourth on the x87 stack,
    // the fourth pushed first), then the integer registers.
    std::vector<std::pair<uint64_t, Type>> fps;
    for (auto &p : parts)
      if (isFloat(p.second)) fps.push_back(p);
    for (unsigned i = unsigned(fps.size()); i-- > 2;)
      a.fld(at.first, d32(agg ? at.second + fps[i].first : of(v)), fps[i].second.isF64());
    for (unsigned i = 0; i < fps.size() && i < 2; i++) {
      if (agg)
        a.load(T4, at.first, d32(at.second + fps[i].first), unsigned(sizeOf(fps[i].second)));
      else
        get(T4, v);
      a.movqToX(nfp++, T4);
    }
    for (auto [off, t] : parts) {
      if (isFloat(t)) continue;
      if (agg)
        a.load(retGpr[ngp++], at.first, d32(at.second + off), unsigned(sizeOf(t)));
      else if (ModuleGen::signExtResult(fn))
        getSigned(retGpr[ngp++], v);
      else
        get(retGpr[ngp++], v);
    }
  }
  epilogue();
}

static X::CC icmpCC(LL::ICmpPredicate p) {
  using P = LL::ICmpPredicate;
  switch (p) {
  case P::eq: return X::E;
  case P::ne: return X::NE;
  case P::slt: return X::L;
  case P::sle: return X::LE;
  case P::sgt: return X::G;
  case P::sge: return X::GE;
  case P::ult: return X::B;
  case P::ule: return X::BE;
  case P::ugt: return X::A;
  case P::uge: return X::AE;
  }
  return X::E;
}

// Sets the flags for c's predicate: a register or immediate compare (the
// immediate is sign extended from 32 bits, so it must equal the operand as
// the compare sees it).
void FuncGenX64::cmpFlags(LL::ICmpOp c) {
  bool sgn = isSignedPred(c.getPredicate());
  unsigned l = sgn ? srcSigned(c.getLhs(), T1) : src(c.getLhs(), T1);
  uint64_t bits;
  if (constBits(c.getRhs(), bits)) {
    unsigned wdt = intWidth(c.getRhs().getType());
    int64_t v = wdt < 64 && sgn ? int64_t(bits << (64 - wdt)) >> (64 - wdt) : int64_t(bits);
    if (sgn ? v == int64_t(int32_t(v)) : bits < (uint64_t(1) << 31)) {
      if (v == 0 && !sgn)
        a.test(l, l);
      else
        a.cmpImm(l, int32_t(v));
      return;
    }
  }
  unsigned r = sgn ? srcSigned(c.getRhs(), T2) : src(c.getRhs(), T2);
  a.cmp(l, r);
}

// llvm.maximum / minimum (NaN propagates, -0 < +0) and maxnum / minnum
// (a NaN operand gives the other one).
void FuncGenX64::fminmax(Operation &op, bool max, bool num) {
  bool dbl = op.getResult(0).getType().isF64();
  getF(XF1, op.getOperand(0));
  getF(XF2, op.getOperand(1));
  std::vector<size_t> toEnd;
  if (num) {
    a.ucomi(XF1, XF1, dbl);  // a NaN: result b
    size_t j = a.jcc(X::NP);
    a.movqFromX(T1, XF2);
    toEnd.push_back(a.jmp());
    patch32(j, int64_t(a.here()));
    a.ucomi(XF2, XF2, dbl);  // b NaN: result a
    j = a.jcc(X::NP);
    a.movqFromX(T1, XF1);
    toEnd.push_back(a.jmp());
    patch32(j, int64_t(a.here()));
  }
  a.ucomi(XF1, XF2, dbl);
  size_t unord = a.jcc(X::P);
  size_t ne = a.jcc(X::NE);
  // Equal (maybe +0 and -0): and of the bits for max, or for min.
  a.movqFromX(T1, XF1);
  a.movqFromX(T2, XF2);
  if (max)
    a.and_(T1, T2);
  else
    a.or_(T1, T2);
  toEnd.push_back(a.jmp());
  patch32(ne, int64_t(a.here()));
  if (max)
    a.maxsd(XF1, XF2, dbl);
  else
    a.minsd(XF1, XF2, dbl);
  a.movqFromX(T1, XF1);
  toEnd.push_back(a.jmp());
  patch32(unord, int64_t(a.here()));
  a.addsd(XF1, XF2, dbl);  // a NaN in, a NaN out
  a.movqFromX(T1, XF1);
  for (size_t j : toEnd) patch32(j, int64_t(a.here()));
  if (!dbl) a.mov32(T1, T1);
  putRaw(T1, op.getResult(0));
}

void FuncGenX64::emitOp(Operation &op) {
  if (emitWide(op)) return;
  auto bin = [&](auto f) {
    unsigned d = dst(op.getResult(0), T1);
    get(d, op.getOperand(0));
    f(d, src(op.getOperand(1), T2));
    put(d, op.getResult(0));
  };
  auto fbin = [&](auto f) {
    bool dbl = op.getResult(0).getType().isF64();
    getF(XF1, op.getOperand(0));
    getF(XF2, op.getOperand(1));
    f(XF1, XF2, dbl);
    putF(XF1, op.getResult(0));
  };
  auto shift = [&](unsigned kind, bool sgn) {
    if (sgn)
      getSigned(T1, op.getOperand(0));
    else
      get(T1, op.getOperand(0));
    get(T2, op.getOperand(1));  // rcx
    a.shiftCl(kind, T1);
    put(T1, op.getResult(0));
  };
  auto divide = [&](bool sgn, bool rem) {
    if (sgn) {
      getSigned(T1, op.getOperand(0));
      getSigned(T2, op.getOperand(1));
      a.cqo();
      a.idiv(T2);
    } else {
      get(T1, op.getOperand(0));
      get(T2, op.getOperand(1));
      a.xor_(T3, T3);
      a.div(T2);
    }
    put(rem ? T3 : T1, op.getResult(0));
  };
  llvm::TypeSwitch<Operation *>(&op)
      .Case<LL::ConstantOp>([&](auto c) {
        uint64_t bits = 0;
        if (auto i = dyn_cast<IntegerAttr>(c.getValue()))
          bits = i.getValue().getZExtValue();
        else if (auto f = dyn_cast<FloatAttr>(c.getValue()))
          bits = f.getValue().bitcastToAPInt().getZExtValue();
        else
          unsupported("constant kind");
        if (isAggregate(c.getType())) unsupported("aggregate constant");
        (void)bits;  // made at each use
      })
      .Case<LL::ZeroOp, LL::UndefOp, LL::PoisonOp>([&](auto z) {
        if (!isAggregate(z.getType()) && sizeOf(z.getType()) <= 8) return;  // made at each use
        if (lazyChainOps.count(z.getOperation())) return;  // made at the call
        if (!isa<LL::ZeroOp>(z.getOperation())) return;  // undef: any bits (as LLVM)
        if (storedZero(z.getResult())) return;  // each store writes the zeros
        zeroBytes(X::RSP, of(z.getResult()), std::max<uint64_t>((sizeOf(z.getType()) + 7) & ~uint64_t(7), 8));
      })
      .Case<LL::AddressOfOp>([&](auto ad) {
        if (lazyChainOps.count(ad.getOperation())) return;  // made at the call
        unsigned d = dst(ad.getResult(), T1);
        unsigned sym = w.symbol(symName(ad.getGlobalName()));
        if (mg.isDefinedData(ad.getGlobalName()))
          w.reloc(Sect::Text, a.leaRip(d), Reloc::Pc32, sym);
        else
          w.reloc(Sect::Text, a.loadRip(d), Reloc::GotPc32, sym);
        putRaw(d, ad.getResult());
      })
      .Case<LL::AddOp>([&](auto) { bin([&](unsigned d, unsigned s) { a.add(d, s); }); })
      .Case<LL::SubOp>([&](auto) { bin([&](unsigned d, unsigned s) { a.sub(d, s); }); })
      .Case<LL::MulOp>([&](auto) { bin([&](unsigned d, unsigned s) { a.imul(d, s); }); })
      .Case<LL::AndOp>([&](auto) { bin([&](unsigned d, unsigned s) { a.and_(d, s); }); })
      .Case<LL::OrOp>([&](auto) { bin([&](unsigned d, unsigned s) { a.or_(d, s); }); })
      .Case<LL::XOrOp>([&](auto) { bin([&](unsigned d, unsigned s) { a.xor_(d, s); }); })
      .Case<LL::ShlOp>([&](auto) { shift(4, false); })
      .Case<LL::LShrOp>([&](auto) { shift(5, false); })
      .Case<LL::AShrOp>([&](auto) { shift(7, true); })
      .Case<LL::UDivOp>([&](auto) { divide(false, false); })
      .Case<LL::SDivOp>([&](auto) { divide(true, false); })
      .Case<LL::URemOp>([&](auto) { divide(false, true); })
      .Case<LL::SRemOp>([&](auto) { divide(true, true); })
      .Case<LL::ICmpOp>([&](auto c) {
        if (fusedCmp.count(c.getOperation())) return;  // compared at the cond_br
        cmpFlags(c);
        unsigned d = dst(c.getResult(), T1);
        a.setcc(icmpCC(c.getPredicate()), d);
        a.movzx8(d, d);
        putRaw(d, c.getResult());
      })
      .Case<LL::SelectOp>([&](auto s) {
        Type t = s.getType();
        get(T3, s.getCondition());
        if (isAggregate(t)) {
          uint64_t sz = std::max<uint64_t>((sizeOf(t) + 7) & ~uint64_t(7), 8);
          a.test(T3, T3);
          size_t jz = a.jcc(X::E);
          copyBytes(X::RSP, of(s.getResult()), X::RSP, of(s.getTrueValue()), sz);
          size_t j = a.jmp();
          patch32(jz, int64_t(a.here()));
          copyBytes(X::RSP, of(s.getResult()), X::RSP, of(s.getFalseValue()), sz);
          patch32(j, int64_t(a.here()));
          return;
        }
        unsigned d = dst(s.getResult(), T1);
        get(d, s.getFalseValue());
        unsigned tv = src(s.getTrueValue(), T2);
        a.test(T3, T3);
        a.cmov(X::NE, d, tv);
        putRaw(d, s.getResult());
      })
      .Case<LL::ZExtOp, LL::TruncOp, LL::PtrToIntOp, LL::IntToPtrOp, LL::AddrSpaceCastOp>([&](auto c) {
        if (fusedCmp.count(c.getOperation())) return;  // tested at the cond_br
        unsigned d = dst(c.getResult(), T1);
        get(d, c.getArg());
        if (intWidth(c.getResult().getType()) < intWidth(c.getArg().getType()))
          put(d, c.getResult());  // trunc: keep the low bits
        else
          putRaw(d, c.getResult());  // zext and pointer casts: already canonical
      })
      .Case<LL::SExtOp>([&](auto c) {
        unsigned d = dst(c.getResult(), T1);
        get(d, c.getArg());
        signExtend(d, intWidth(c.getArg().getType()));
        put(d, c.getResult());
      })
      .Case<LL::BitcastOp>([&](auto c) {
        if (isAggregate(c.getType())) unsupported("aggregate bitcast");
        get(T1, c.getArg());
        putRaw(T1, c.getResult());
      })
      .Case<LL::FAddOp>([&](auto) { fbin([&](unsigned d, unsigned s, bool x) { a.addsd(d, s, x); }); })
      .Case<LL::FSubOp>([&](auto) { fbin([&](unsigned d, unsigned s, bool x) { a.subsd(d, s, x); }); })
      .Case<LL::FMulOp>([&](auto) { fbin([&](unsigned d, unsigned s, bool x) { a.mulsd(d, s, x); }); })
      .Case<LL::FDivOp>([&](auto) { fbin([&](unsigned d, unsigned s, bool x) { a.divsd(d, s, x); }); })
      .Case<LL::MaximumOp>([&](auto) { fminmax(op, true, false); })
      .Case<LL::MinimumOp>([&](auto) { fminmax(op, false, false); })
      .Case<LL::MaxNumOp>([&](auto) { fminmax(op, true, true); })
      .Case<LL::MinNumOp>([&](auto) { fminmax(op, false, true); })
      .Case<LL::FNegOp>([&](auto o) {
        get(T1, o.getOperand());
        a.movImm(T2, o.getType().isF64() ? uint64_t(1) << 63 : uint64_t(1) << 31);
        a.xor_(T1, T2);
        putRaw(T1, o.getResult());
      })
      .Case<LL::FCmpOp>([&](auto c) {
        bool dbl = c.getLhs().getType().isF64();
        getF(XF1, c.getLhs());
        getF(XF2, c.getRhs());
        using P = LL::FCmpPredicate;
        auto one = [&](bool swap, X::CC k) {
          swap ? a.ucomi(XF2, XF1, dbl) : a.ucomi(XF1, XF2, dbl);
          a.setcc(k, T1);
          a.movzx8(T1, T1);
        };
        auto two = [&](X::CC k1, X::CC k2, bool both) {
          a.ucomi(XF1, XF2, dbl);
          a.setcc(k1, T1);
          a.setcc(k2, T2);
          a.movzx8(T1, T1);
          a.movzx8(T2, T2);
          both ? a.and_(T1, T2) : a.or_(T1, T2);
        };
        switch (c.getPredicate()) {
        case P::_false: a.movImm(T1, 0); break;
        case P::_true: a.movImm(T1, 1); break;
        case P::oeq: two(X::E, X::NP, true); break;
        case P::ogt: one(false, X::A); break;
        case P::oge: one(false, X::AE); break;
        case P::olt: one(true, X::A); break;
        case P::ole: one(true, X::AE); break;
        case P::one: one(false, X::NE); break;
        case P::ord: one(false, X::NP); break;
        case P::ueq: one(false, X::E); break;
        case P::ugt: one(true, X::B); break;
        case P::uge: one(true, X::BE); break;
        case P::ult: one(false, X::B); break;
        case P::ule: one(false, X::BE); break;
        case P::une: two(X::NE, X::P, false); break;
        case P::uno: one(false, X::P); break;
        }
        put(T1, c.getResult());
      })
      .Case<LL::SIToFPOp>([&](auto c) {
        getSigned(T1, c.getArg());
        a.cvtsi2f(XF1, T1, c.getType().isF64());
        putF(XF1, c.getResult());
      })
      .Case<LL::UIToFPOp>([&](auto c) {
        bool dbl = c.getType().isF64();
        get(T1, c.getArg());
        // Below 2^63 a signed conversion; above, halve (keeping the low bit
        // for rounding), convert and double.
        a.test(T1, T1);
        size_t neg = a.jcc(X::S);
        a.cvtsi2f(XF1, T1, dbl);
        size_t j = a.jmp();
        patch32(neg, int64_t(a.here()));
        a.mov(T2, T1);
        a.shiftImm(5, T2, 1);
        a.movImm(T3, 1);
        a.and_(T1, T3);
        a.or_(T2, T1);
        a.cvtsi2f(XF1, T2, dbl);
        a.addsd(XF1, XF1, dbl);
        patch32(j, int64_t(a.here()));
        putF(XF1, c.getResult());
      })
      .Case<LL::FPToSIOp>([&](auto c) {
        getF(XF1, c.getArg());
        a.cvttf2si(T1, XF1, c.getArg().getType().isF64());
        put(T1, c.getResult());
      })
      .Case<LL::FPToUIOp>([&](auto c) {
        bool dbl = c.getArg().getType().isF64();
        getF(XF1, c.getArg());
        // At or above 2^63: subtract 2^63 first and set the top bit after.
        a.movImm(T2, dbl ? 0x43E0000000000000ull : 0x5F000000ull);
        a.movqToX(XF2, T2);
        a.ucomi(XF1, XF2, dbl);
        size_t big = a.jcc(X::AE);
        a.cvttf2si(T1, XF1, dbl);
        size_t j = a.jmp();
        patch32(big, int64_t(a.here()));
        a.subsd(XF1, XF2, dbl);
        a.cvttf2si(T1, XF1, dbl);
        a.movImm(T2, uint64_t(1) << 63);
        a.xor_(T1, T2);
        patch32(j, int64_t(a.here()));
        put(T1, c.getResult());
      })
      .Case<LL::FPExtOp>([&](auto c) {
        getF(XF1, c.getArg());
        a.cvtss2sd(XF1, XF1);
        putF(XF1, c.getResult());
      })
      .Case<LL::FPTruncOp>([&](auto c) {
        getF(XF1, c.getArg());
        a.cvtsd2ss(XF1, XF1);
        putF(XF1, c.getResult());
      })
      .Case<LL::LoadOp>([&](auto l) {
        if (lazyLoad.count(l.getOperation())) return;  // read at each use
        Type t = l.getType();
        uint64_t ao;
        unsigned ar = addrReg(l.getAddr(), T3, ao);
        if (isAggregate(t)) {
          copyBytes(X::RSP, of(l.getResult()), ar, ao, sizeOf(t));
          return;
        }
        unsigned d = dst(l.getResult(), T1);
        a.load(d, ar, d32(ao), unsigned(sizeOf(t)));  // atomic loads are plain loads on x86
        if (intWidth(t) == 1) a.andImm(d, 1);
        putRaw(d, l.getResult());
      })
      .Case<LL::StoreOp>([&](auto s) {
        Type t = s.getValue().getType();
        uint64_t so;
        unsigned ar = addrReg(s.getAddr(), T3, so);
        if (isAggregate(t)) {
          if (storedZero(s.getValue())) {
            zeroBytes(ar, so, sizeOf(t));
            return;
          }
          auto [vb, vo] = aggAt(s.getValue(), T2);
          copyBytes(ar, so, vb, vo, sizeOf(t));
          return;
        }
        unsigned sz = unsigned(sizeOf(t));
        uint64_t bits;
        if (s.getOrdering() == LL::AtomicOrdering::seq_cst) {
          // xchg writes the old value back to T1. The address is [ar + so];
          // so is 0 today, because Middle folds a GEP only into non-atomic accesses.
          get(T1, s.getValue());
          a.xchg(T1, ar, d32(so), sz);
        } else if (constBits(s.getValue(), bits) && (sz < 8 || int64_t(bits) == int64_t(int32_t(bits)))) {
          a.storeImm(ar, d32(so), sz, int32_t(bits));
        } else {
          a.store(src(s.getValue(), T1), ar, d32(so), sz);
        }
      })
      .Case<LL::AllocaOp>([&](auto al) {
        unsigned d = dst(al.getResult(), T1);
        a.lea(d, X::RSP, d32(allocaStorage[al.getOperation()]));
        putRaw(d, al.getResult());
      })
      .Case<LL::GEPOp>([&](auto g) {
        if (foldGep.count(g.getOperation())) return;  // folded into its loads and stores
        unsigned d = dst(g.getResult(), T1);
        get(d, g.getBase());
        Type et = g.getElemType();
        bool first = true;
        int64_t constOff = 0;
        for (auto idx : g.getIndices()) {
          uint64_t scale;
          if (first) {
            scale = sizeOf(et);
          } else if (auto s = dyn_cast<LL::LLVMStructType>(et)) {
            auto ia = llvm::dyn_cast_if_present<IntegerAttr>(idx);
            if (!ia) unsupported("dynamic struct index");
            constOff += int64_t(fieldOffset(s, unsigned(ia.getInt())));
            et = s.getBody()[ia.getInt()];
            continue;
          } else if (auto at = dyn_cast<LL::LLVMArrayType>(et)) {
            scale = sizeOf(at.getElementType());
            et = at.getElementType();
          } else {
            unsupported("gep into a scalar");
          }
          first = false;
          if (auto ia = llvm::dyn_cast_if_present<IntegerAttr>(idx)) {
            constOff += ia.getInt() * int64_t(scale);
          } else {
            unsigned ir = srcSigned(llvm::cast<Value>(idx), T2);
            if (scale == 0) continue;
            if (scale != 1) {
              if (ir != T2) a.mov(T2, ir);
              if (llvm::isPowerOf2_64(scale)) {
                a.shiftImm(4, T2, uint8_t(llvm::Log2_64(scale)));
              } else {
                a.movImm(T3, scale);
                a.imul(T2, T3);
              }
              ir = T2;
            }
            a.add(d, ir);
          }
        }
        if (constOff >= INT32_MIN && constOff <= INT32_MAX) {
          if (constOff) a.addImm(d, int32_t(constOff));
        } else {
          a.movImm(T2, uint64_t(constOff));
          a.add(d, T2);
        }
        putRaw(d, g.getResult());
      })
      .Case<LL::ExtractValueOp>([&](auto x) {
        auto [off, t] = elementAt(x.getContainer().getType(), x.getPosition());
        auto [base, at] = aggAt(x.getContainer(), T3);
        if (isAggregate(t)) {
          copyBytes(X::RSP, of(x.getResult()), base, at + off, std::max<uint64_t>((sizeOf(t) + 7) & ~uint64_t(7), 8));
          return;
        }
        unsigned d = dst(x.getResult(), T1);
        a.load(d, base, d32(at + off), unsigned(sizeOf(t)));
        putRaw(d, x.getResult());
      })
      .Case<LL::InsertValueOp>([&](auto ins) {
        if (lazyChainOps.count(ins.getOperation())) return;  // made at the call
        Type at = ins.getType();
        uint64_t sz = std::max<uint64_t>((sizeOf(at) + 7) & ~uint64_t(7), 8);
        copyBytes(X::RSP, of(ins.getResult()), X::RSP, of(ins.getContainer()), sz);  // nothing when updated in place (layout)
        auto [off, t] = elementAt(at, ins.getPosition());
        uint64_t dst = of(ins.getResult()) + off;
        if (isAggregate(t)) {
          copyBytes(X::RSP, dst, X::RSP, of(ins.getValue()), sizeOf(t));
          return;
        }
        uint64_t bits;
        unsigned sz1 = unsigned(sizeOf(t));
        if (constBits(ins.getValue(), bits) && (sz1 < 8 || int64_t(bits) == int64_t(int32_t(bits))))
          a.storeImm(X::RSP, d32(dst), sz1, int32_t(bits));
        else
          a.store(src(ins.getValue(), T1), X::RSP, d32(dst), sz1);
      })
      .Case<LL::CallOp>([&](auto c) { emitCall(c); })
      .Case<LL::MemcpyOp, LL::MemmoveOp>([&](auto m) {
        get(X::RDI, m.getDst());
        get(X::RSI, m.getSrc());
        get(X::RDX, m.getLen());
        callSym(symName("memmove"));
      })
      .Case<LL::MemsetOp>([&](auto m) {
        get(X::RDI, m.getDst());
        get(X::RSI, m.getVal());
        get(X::RDX, m.getLen());
        callSym(symName("memset"));
      })
      .Case<LL::FMAOp>([&](auto f) {
        // No FMA instruction at x86-64-v2: the runtime's rt_fma (fma.c;
        // builds do not link libm). The front end emits only the f64 form;
        // an f32 one goes through rt_fma on its operands widened to f64
        // (float32(math.FMA(float64(x), ...)) in Go), never fmaf.
        bool dbl = f.getType().isF64();
        getF(0, f.getA());
        getF(1, f.getB());
        getF(2, f.getC());
        if (!dbl)
          for (unsigned r = 0; r < 3; r++)
            a.cvtss2sd(r, r);
        callSym(symName("rt_fma"));
        if (!dbl)
          a.cvtsd2ss(0, 0);
        putF(0, f.getResult());
      })
      .Case<LL::FMulAddOp>([&](auto f) {
        bool dbl = f.getType().isF64();
        getF(XF1, f.getA());
        getF(XF2, f.getB());
        a.mulsd(XF1, XF2, dbl);
        getF(XF2, f.getC());
        a.addsd(XF1, XF2, dbl);
        putF(XF1, f.getResult());
      })
      .Case<LL::AtomicRMWOp>([&](auto r) {
        Type t = r.getVal().getType();
        unsigned sz = unsigned(sizeOf(t));
        get(T3, r.getPtr());
        get(T1, r.getVal());
        using B = LL::AtomicBinOp;
        switch (r.getBinOp()) {
        case B::sub: a.neg(T1); [[fallthrough]];
        case B::add: a.lockXadd(T1, T3, 0, sz); break;
        case B::xchg: a.xchg(T1, T3, 0, sz); break;
        case B::_and:
        case B::_or:
        case B::_xor: {
          // Compare-and-swap loop: rax old, r11 new, rcx the operand.
          a.mov(T2, T1);
          a.load(T1, T3, 0, sz);
          size_t loop = a.here();
          a.mov(T4, T1);
          if (r.getBinOp() == B::_and) a.and_(T4, T2);
          if (r.getBinOp() == B::_or) a.or_(T4, T2);
          if (r.getBinOp() == B::_xor) a.xor_(T4, T2);
          a.lockCmpxchg(T4, T3, 0, sz);
          patch32(a.jcc(X::NE), int64_t(loop));
          break;
        }
        default: unsupported("atomicrmw operation");
        }
        put(T1, r.getResult());
      })
      .Case<LL::AtomicCmpXchgOp>([&](auto x) {
        Type t = x.getVal().getType();
        unsigned sz = unsigned(sizeOf(t));
        get(T3, x.getPtr());
        get(T1, x.getCmp());
        get(T4, x.getVal());
        a.lockCmpxchg(T4, T3, 0, sz);  // rax <- old
        a.setcc(X::E, T2);
        a.movzx8(T2, T2);
        uint64_t res = of(x.getResult());
        auto stt = cast<LL::LLVMStructType>(x.getType());
        a.store(T1, X::RSP, d32(res + fieldOffset(stt, 0)), sz);
        a.store(T2, X::RSP, d32(res + fieldOffset(stt, 1)), 1);
      })
      .Case<LL::FenceOp>([&](auto) { a.mfence(); })
      .Case<LL::UnreachableOp>([&](auto) { a.ud2(); })
      .Case<LL::ReturnOp>([&](auto r) { emitReturn(r); })
      .Case<LL::BrOp>([&](auto b) {
        edgeMoves(b.getDest(), b.getDestOperands());
        if (b.getDest() != nextBlock) branchTo(b.getDest());
      })
      .Case<LL::CondBrOp>([&](auto c) {
        if (auto d = decidedBr.find(c.getOperation()); d != decidedBr.end()) {
          // A nil check of a pointer known to be non-nil here.
          if (d->second != nextBlock) branchTo(d->second);
          return;
        }
        X::CC cc = X::NE;
        if (auto ic = c.getCondition().template getDefiningOp<LL::ICmpOp>(); ic && fusedCmp.count(ic)) {
          cmpFlags(ic);
          cc = icmpCC(ic.getPredicate());
        } else if (auto tr = c.getCondition().template getDefiningOp<LL::TruncOp>(); tr && fusedCmp.count(tr)) {
          unsigned cr = src(tr.getArg(), T3);  // the bool byte itself (0 or 1)
          a.test(cr, cr);
        } else {
          unsigned cr = src(c.getCondition(), T3);
          a.test(cr, cr);
        }
        Block *t = c.getTrueDest(), *f = c.getFalseDest();
        if (c.getTrueDestOperands().empty() && c.getFalseDestOperands().empty() && t == nextBlock) {
          jccTo(X::CC(cc ^ 1), f);  // falls through into the true block
        } else if (c.getTrueDestOperands().empty()) {
          jccTo(cc, t);
          edgeMoves(f, c.getFalseDestOperands());
          if (f != nextBlock) branchTo(f);
        } else if (c.getFalseDestOperands().empty()) {
          jccTo(X::CC(cc ^ 1), f);
          edgeMoves(t, c.getTrueDestOperands());
          if (t != nextBlock) branchTo(t);
        } else {
          size_t jt = a.jcc(cc);
          edgeMoves(f, c.getFalseDestOperands());
          branchTo(f);
          patch32(jt, int64_t(a.here()));
          edgeMoves(t, c.getTrueDestOperands());
          if (t != nextBlock) branchTo(t);
        }
      })
      .Case<LL::SwitchOp>([&](auto s) {
        get(T3, s.getValue());
        auto cases = s.getCaseValues();
        if (cases) {
          unsigned wdt = intWidth(s.getValue().getType());
          unsigned i = 0;
          for (const APInt &v : cases->template getValues<APInt>()) {
            a.movImm(T4, v.getZExtValue() & (wdt == 64 ? ~uint64_t(0) : ((uint64_t(1) << wdt) - 1)));
            a.cmp(T3, T4);
            size_t jn = a.jcc(X::NE);
            edgeMoves(s.getCaseDestinations()[i], s.getCaseOperands(i));
            branchTo(s.getCaseDestinations()[i]);
            patch32(jn, int64_t(a.here()));
            i++;
          }
        }
        edgeMoves(s.getDefaultDestination(), s.getDefaultOperands());
        branchTo(s.getDefaultDestination());
      })
      .Case<LL::CallIntrinsicOp>([&](auto c) { emitIntrinsic(c); })
      .Default([&](Operation *o) { unsupported("op " + o->getName().getStringRef().str()); });
}

// i128 as two words in a 16-byte slot, as on arm64.
bool FuncGenX64::emitWide(Operation &op) {
  bool wide = false;
  for (Type t : op.getOperandTypes()) wide |= isWide(t);
  for (Type t : op.getResultTypes()) wide |= isWide(t);
  if (!wide) return false;
  auto lo = [&](unsigned r, Value v) {
    if (!isWide(v.getType())) return get(r, v);
    ld(r, of(v));
  };
  auto hi = [&](unsigned r, Value v) { ld(r, of(v) + 8); };
  auto store = [&](unsigned l, unsigned h, Value v) {
    st(l, of(v));
    st(h, of(v) + 8);
  };
  auto pair = [&](auto fl, auto fh) {
    lo(T1, op.getOperand(0));
    hi(T3, op.getOperand(0));
    lo(T2, op.getOperand(1));
    hi(T4, op.getOperand(1));
    fl(T1, T2);
    fh(T3, T4);
    store(T1, T3, op.getResult(0));
  };
  // a:b (rax low, rdx high) shifted by cl in [0, 128).
  auto shift = [&](unsigned kind) {
    lo(T1, op.getOperand(0));
    hi(T3, op.getOperand(0));
    lo(T2, op.getOperand(1));
    if (kind == 4) {  // shl
      a.shldCl(T3, T1);
      a.shiftCl(4, T1);
      a.xor_(T4, T4);
      a.cmpImm(T2, 64);  // by 64 or more: high = low, low = 0
      a.cmov(X::AE, T3, T1);
      a.cmov(X::AE, T1, T4);
    } else {
      a.shrdCl(T1, T3);
      a.mov(T4, T3);
      a.shiftCl(kind, T3);
      if (kind == 7)
        a.shiftImm(7, T4, 63);
      else
        a.xor_(T4, T4);
      a.cmpImm(T2, 64);  // low = high, high = fill
      a.cmov(X::AE, T1, T3);
      a.cmov(X::AE, T3, T4);
    }
    store(T1, T3, op.getResult(0));
  };
  llvm::TypeSwitch<Operation *>(&op)
      .Case<LL::ConstantOp>([&](auto c) {
        auto ia = dyn_cast<IntegerAttr>(c.getValue());
        if (!ia) unsupported("i128 constant");
        APInt v = ia.getValue().zextOrTrunc(128);
        a.movImm(T1, v.extractBitsAsZExtValue(64, 0));
        a.movImm(T2, v.extractBitsAsZExtValue(64, 64));
        store(T1, T2, c.getResult());
      })
      .Case<LL::ZExtOp>([&](auto c) {
        get(T1, c.getArg());
        a.xor_(T2, T2);
        store(T1, T2, c.getResult());
      })
      .Case<LL::SExtOp>([&](auto c) {
        getSigned(T1, c.getArg());
        a.mov(T2, T1);
        a.shiftImm(7, T2, 63);
        store(T1, T2, c.getResult());
      })
      .Case<LL::TruncOp>([&](auto c) {
        if (isWide(c.getResult().getType())) unsupported("i128 operation");
        lo(T1, c.getArg());
        put(T1, c.getResult());
      })
      .Case<LL::AddOp>([&](auto) {
        pair([&](unsigned d, unsigned s) { a.add(d, s); }, [&](unsigned d, unsigned s) { a.adc(d, s); });
      })
      .Case<LL::SubOp>([&](auto) {
        pair([&](unsigned d, unsigned s) { a.sub(d, s); }, [&](unsigned d, unsigned s) { a.sbb(d, s); });
      })
      .Case<LL::AndOp>([&](auto) {
        pair([&](unsigned d, unsigned s) { a.and_(d, s); }, [&](unsigned d, unsigned s) { a.and_(d, s); });
      })
      .Case<LL::OrOp>([&](auto) {
        pair([&](unsigned d, unsigned s) { a.or_(d, s); }, [&](unsigned d, unsigned s) { a.or_(d, s); });
      })
      .Case<LL::XOrOp>([&](auto) {
        pair([&](unsigned d, unsigned s) { a.xor_(d, s); }, [&](unsigned d, unsigned s) { a.xor_(d, s); });
      })
      .Case<LL::MulOp>([&](auto) {
        // (a1:a0) * (b1:b0) = a0*b0 + (a0*b1 + a1*b0) << 64.
        lo(T2, op.getOperand(0));
        hi(T4, op.getOperand(1));
        a.imul(T4, T2);  // a0 * b1
        hi(T5, op.getOperand(0));
        lo(T1, op.getOperand(1));
        a.imul(T5, T1);  // a1 * b0
        a.add(T4, T5);
        a.mulRdx(T2);  // rdx:rax = b0 * a0
        a.add(T3, T4);
        store(T1, T3, op.getResult(0));
      })
      .Case<LL::ShlOp>([&](auto) { shift(4); })
      .Case<LL::LShrOp>([&](auto) { shift(5); })
      .Case<LL::AShrOp>([&](auto) { shift(7); })
      .Default([&](Operation *o) { unsupported("i128 " + o->getName().getStringRef().str()); });
  return true;
}

void FuncGenX64::emitIntrinsic(LL::CallIntrinsicOp c) {
  StringRef name = c.getIntrin();
  auto args = c.getArgs();
  if (c.getNumResults() != 1) unsupported("intrinsic " + name.str());
  Value res = c.getResult(0);
  unsigned n = isa<IntegerType>(res.getType()) ? intWidth(res.getType()) : 64;
  auto shiftDown = [&](unsigned r) {
    if (n < 64) a.shiftImm(5, r, uint8_t(64 - n));
  };
  if (name.starts_with("llvm.ctlz.")) {
    get(T2, args[0]);
    a.movImm(T4, ~uint64_t(0));
    a.bsr(T1, T2);
    a.cmov(X::E, T1, T4);  // zero input: -1, so 63 - (-1) = 64
    a.movImm(T2, 63);
    a.sub(T2, T1);
    if (n < 64) a.subImm(T2, int32_t(64 - n));
    put(T2, res);
  } else if (name.starts_with("llvm.cttz.")) {
    get(T2, args[0]);
    if (n < 64) {
      a.movImm(T4, uint64_t(1) << n);
      a.or_(T2, T4);
    }
    a.movImm(T4, 64);
    a.bsf(T1, T2);
    a.cmov(X::E, T1, T4);
    put(T1, res);
  } else if (name.starts_with("llvm.ctpop.")) {
    get(T2, args[0]);
    a.popcnt(T1, T2);
    put(T1, res);
  } else if (name.starts_with("llvm.bswap.")) {
    get(T1, args[0]);
    a.bswap(T1);
    shiftDown(T1);
    put(T1, res);
  } else if (name.starts_with("llvm.bitreverse.")) {
    get(T1, args[0]);
    // Swap bits, pairs and nibbles within each byte, then the bytes.
    static const uint64_t masks[3] = {0x5555555555555555ull, 0x3333333333333333ull, 0x0F0F0F0F0F0F0F0Full};
    for (unsigned k = 0; k < 3; k++) {
      uint8_t s = uint8_t(1u << k);
      a.movImm(T4, masks[k]);
      a.mov(T2, T1);
      a.shiftImm(5, T2, s);
      a.and_(T2, T4);
      a.and_(T1, T4);
      a.shiftImm(4, T1, s);
      a.or_(T1, T2);
    }
    a.bswap(T1);
    shiftDown(T1);
    put(T1, res);
  } else if (name.starts_with("llvm.fshl.") || name.starts_with("llvm.fshr.")) {
    bool left = name.starts_with("llvm.fshl.");
    get(T1, args[0]);
    get(T3, args[1]);
    get(T2, args[2]);  // rcx
    if (n == 64) {
      if (left) {
        a.shldCl(T1, T3);
      } else {
        a.shrdCl(T3, T1);
        a.mov(T1, T3);
      }
    } else if (n <= 32) {
      // a:b in 64 bits, shifted by s mod n.
      a.shiftImm(4, T1, uint8_t(n));
      a.or_(T1, T3);
      a.mov(T4, T1);
      a.mov(T1, T2);
      a.movImm(T5, n);
      a.xor_(T3, T3);
      a.div(T5);  // rdx = s mod n
      a.mov(T2, T3);
      a.mov(T1, T4);
      if (left) {
        a.shiftCl(4, T1);
        a.shiftImm(5, T1, uint8_t(n));
      } else {
        a.shiftCl(5, T1);
      }
    } else {
      unsupported("intrinsic " + name.str());
    }
    put(T1, res);
  } else if (name.starts_with("llvm.fptosi.sat.i64.") || name.starts_with("llvm.fptoui.sat.i64.")) {
    bool dbl = args[0].getType().isF64();
    bool sgn = name.starts_with("llvm.fptosi");
    getF(XF1, args[0]);
    std::vector<size_t> toEnd;
    a.xor_(T1, T1);
    a.ucomi(XF1, XF1, dbl);
    toEnd.push_back(a.jcc(X::P));  // NaN: 0
    // Upper limit 2^63 (signed) or 2^64 (unsigned): the maximum.
    a.movImm(T2, sgn ? (dbl ? 0x43E0000000000000ull : 0x5F000000ull) : (dbl ? 0x43F0000000000000ull : 0x5F800000ull));
    a.movqToX(XF2, T2);
    a.movImm(T1, sgn ? uint64_t(INT64_MAX) : ~uint64_t(0));
    a.ucomi(XF1, XF2, dbl);
    toEnd.push_back(a.jcc(X::AE));
    if (sgn) {
      a.cvttf2si(T1, XF1, dbl);  // below -2^63 gives INT64_MIN, as saturation wants
    } else {
      a.xor_(T1, T1);
      a.xor_(T2, T2);
      a.movqToX(XF2, T2);
      a.ucomi(XF1, XF2, dbl);
      toEnd.push_back(a.jcc(X::BE));  // at or below zero: 0
      a.movImm(T2, dbl ? 0x43E0000000000000ull : 0x5F000000ull);
      a.movqToX(XF2, T2);
      a.ucomi(XF1, XF2, dbl);
      size_t big = a.jcc(X::AE);
      a.cvttf2si(T1, XF1, dbl);
      toEnd.push_back(a.jmp());
      patch32(big, int64_t(a.here()));
      a.subsd(XF1, XF2, dbl);
      a.cvttf2si(T1, XF1, dbl);
      a.movImm(T2, uint64_t(1) << 63);
      a.xor_(T1, T2);
    }
    for (size_t j : toEnd) patch32(j, int64_t(a.here()));
    put(T1, res);
  } else if (name == "llvm.frameaddress.p0") {
    auto k = args[0].getDefiningOp<LL::ConstantOp>();
    auto ia = k ? dyn_cast<IntegerAttr>(k.getValue()) : IntegerAttr();
    if (!ia || ia.getInt() != 0) unsupported("frameaddress above level 0");
    a.mov(T1, X::RBP);
    put(T1, res);
  } else {
    unsupported("intrinsic " + name.str());
  }
}

void FuncGenX64::run() {
  if (fn.isVarArg()) unsupported("variadic function");
  mg.checkFunction(fn);
  analyze();
  allocate();
  minTemp = 8;  // the x87 result spill
  layout();
  uint64_t start = a.here();
  fnStart = start;
  computeStackMaps();
  std::vector<ModuleGen::Row> rows;
  auto row = [&](Location l) {
    auto r = lineOf(l);
    if (!r) return;
    uint32_t file = mg.fileId(r->first);
    uint64_t at = a.here() - start;
    if (!rows.empty() && std::get<1>(rows.back()) == r->second && std::get<2>(rows.back()) == file) return;
    if (!rows.empty() && std::get<0>(rows.back()) == at) rows.pop_back();
    rows.push_back({at, r->second, file});
  };
  row(fn.getLoc());
  std::map<std::string, uint64_t> ob;
  uint64_t was = a.here();
  prologue();
  if (opStatsOn) ob["prologue"] += a.here() - was;
  for (Block &b : fn.getBody()) {
    if (deadBlock.count(&b)) continue;
    blockStart[&b] = a.here();
    nextBlock = b.getNextNode();
    while (nextBlock && deadBlock.count(nextBlock)) nextBlock = nextBlock->getNextNode();
    for (Operation &op : b) {
      row(op.getLoc());
      was = a.here();
      emitOp(op);
      if (opStatsOn) {
        bool agg = llvm::any_of(op.getResultTypes(), isAggregate) || llvm::any_of(op.getOperandTypes(), isAggregate);
        ob[op.getName().getStringRef().str() + (agg ? ".agg" : "")] += a.here() - was;
      }
    }
  }
  if (opStatsOn) {
    std::lock_guard<std::mutex> l(opBytesMu);
    for (auto &[k, v] : ob) opBytesAll[k] += v;
  }
  for (const Fixup &f : fixups) patch32(f.field, int64_t(blockStart[f.dest]));
  auto lk = fn.getLinkage();
  std::string sym = symName(fn.getSymName());
  w.define(sym, Sect::Text, start, !isLocalLinkage(lk), isWeakLinkage(lk), isHidden(fn));
  mg.lines.push_back({w.symbol(sym), a.here() - start, std::move(rows), std::move(smaps), std::move(smSites)});
}

} // namespace

void runX64(ModuleGen &mg, LL::LLVMFuncOp f) { FuncGenX64(mg, f).run(); }

} // namespace tier0
} // namespace marmot
