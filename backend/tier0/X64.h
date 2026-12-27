// X64.h: x86-64 instruction encoders for tier0 (x86-64-v2: SSE4.2, POPCNT;
// no BMI, LZCNT or FMA). Each appends to a byte buffer. Memory operands are
// [base + disp]; general registers 0-15 (rax..r15), xmm 0-15.
#ifndef MARMOT_TIER0_X64_H
#define MARMOT_TIER0_X64_H

#include <cstdint>
#include <vector>

namespace marmot {
namespace tier0 {
namespace x64 {

enum : unsigned { RAX = 0, RCX, RDX, RBX, RSP, RBP, RSI, RDI, R8, R9, R10, R11, R12, R13, R14, R15 };

// Condition codes (the low nibble of Jcc / SETcc / CMOVcc).
enum CC : uint8_t { O = 0, NO, B, AE, E, NE, BE, A, S, NS, P, NP, L, GE, LE, G };

class Asm {
public:
  explicit Asm(std::vector<uint8_t> &out) : b(out) {}
  size_t here() const { return b.size(); }

  // --- encoding helpers ---
  void u8(uint8_t v) { b.push_back(v); }
  void u32(uint32_t v) {
    for (int i = 0; i < 4; i++) b.push_back(uint8_t(v >> (8 * i)));
  }
  void u64(uint64_t v) {
    for (int i = 0; i < 8; i++) b.push_back(uint8_t(v >> (8 * i)));
  }
  // REX prefix: w (64-bit), r (reg high bit), x, b (rm/base high bit).
  // force: emit even when empty (byte registers sil/dil/spl/bpl).
  void rex(bool w, unsigned reg, unsigned rm, bool force = false) {
    uint8_t r = uint8_t(0x40 | (w ? 8 : 0) | ((reg >> 3) & 1) << 2 | ((rm >> 3) & 1));
    if (r != 0x40 || force) u8(r);
  }
  // An index for the next memory operands ([base + index * 2^scale + disp]),
  // until noIndex(). Not rsp; scale 0..3. Only rm() forms read it.
  void index(unsigned r, unsigned scale) {
    ix = int(r);
    ixScale = scale;
  }
  void noIndex() { ix = -1; }
  void modrmReg(unsigned reg, unsigned rm) { u8(uint8_t(0xC0 | (reg & 7) << 3 | (rm & 7))); }
  // [base + disp] with the shortest displacement: none (except for base
  // rbp/r13, which needs one), 8 bits or 32 bits.
  void modrmMem(unsigned reg, unsigned base, int32_t disp) {
    unsigned mod = disp == 0 && (base & 7) != RBP ? 0 : disp >= -128 && disp <= 127 ? 1 : 2;
    if (ix >= 0) {  // [base + index * 2^scale + disp]: SIB
      u8(uint8_t(mod << 6 | (reg & 7) << 3 | 4));
      u8(uint8_t(ixScale << 6 | (unsigned(ix) & 7) << 3 | (base & 7)));
    } else {
      u8(uint8_t(mod << 6 | (reg & 7) << 3 | (base & 7)));
      if ((base & 7) == RSP) u8(0x24);  // SIB: no index, base rsp/r12
    }
    if (mod == 1)
      u8(uint8_t(int8_t(disp)));
    else if (mod == 2)
      u32(uint32_t(disp));
  }
  // op r, r/m (register form): opcode bytes then modrm.
  void rr(bool w, std::initializer_list<uint8_t> op, unsigned reg, unsigned rm, bool byteRegs = false) {
    rex(w, reg, rm, byteRegs && (reg >= 4 || rm >= 4));
    for (uint8_t o : op) u8(o);
    modrmReg(reg, rm);
  }
  void rm(bool w, std::initializer_list<uint8_t> op, unsigned reg, unsigned base, int32_t disp,
          bool byteReg = false) {
    if (ix >= 0) {  // REX.X for an index of r8-r15
      uint8_t r = uint8_t(0x40 | (w ? 8 : 0) | ((reg >> 3) & 1) << 2 | ((unsigned(ix) >> 3) & 1) << 1 | ((base >> 3) & 1));
      if (r != 0x40 || (byteReg && reg >= 4)) u8(r);
    } else {
      rex(w, reg, base, byteReg && reg >= 4);
    }
    for (uint8_t o : op) u8(o);
    modrmMem(reg, base, disp);
  }
  // SSE: prefix, REX, 0F op.
  void sse(uint8_t prefix, bool w, uint8_t op, unsigned reg, unsigned rmReg) {
    if (prefix) u8(prefix);
    rex(w, reg, rmReg);
    u8(0x0F);
    u8(op);
    modrmReg(reg, rmReg);
  }

  // --- moves ---
  void mov(unsigned d, unsigned s) { rr(true, {0x89}, s, d); }           // mov d, s
  void mov32(unsigned d, unsigned s) { rr(false, {0x89}, s, d); }        // zero extends
  void movImm(unsigned d, uint64_t v) {
    if (v <= 0xFFFFFFFFu) {  // mov r32, imm32 (zero extends)
      rex(false, 0, d);
      u8(uint8_t(0xB8 | (d & 7)));
      u32(uint32_t(v));
    } else if (int64_t(v) >= INT32_MIN && int64_t(v) < 0) {  // mov r64, simm32
      rex(true, 0, d);
      u8(0xC7);
      modrmReg(0, d);
      u32(uint32_t(v));
    } else {
      rex(true, 0, d);
      u8(uint8_t(0xB8 | (d & 7)));
      u64(v);
    }
  }
  // Loads zero extended to 64 bits, of 1, 2, 4 or 8 bytes.
  void load(unsigned d, unsigned base, int32_t disp, unsigned size) {
    switch (size) {
    case 1: rm(false, {0x0F, 0xB6}, d, base, disp); break;  // movzx r32, m8
    case 2: rm(false, {0x0F, 0xB7}, d, base, disp); break;  // movzx r32, m16
    case 4: rm(false, {0x8B}, d, base, disp); break;
    default: rm(true, {0x8B}, d, base, disp); break;
    }
  }
  void loadSigned(unsigned d, unsigned base, int32_t disp, unsigned size) {
    switch (size) {
    case 1: rm(true, {0x0F, 0xBE}, d, base, disp); break;
    case 2: rm(true, {0x0F, 0xBF}, d, base, disp); break;
    case 4: rm(true, {0x63}, d, base, disp); break;  // movsxd
    default: rm(true, {0x8B}, d, base, disp); break;
    }
  }
  void store(unsigned s, unsigned base, int32_t disp, unsigned size) {
    switch (size) {
    case 1: rm(false, {0x88}, s, base, disp, true); break;
    case 2: u8(0x66); rm(false, {0x89}, s, base, disp); break;
    case 4: rm(false, {0x89}, s, base, disp); break;
    default: rm(true, {0x89}, s, base, disp); break;
    }
  }
  void lea(unsigned d, unsigned base, int32_t disp) { rm(true, {0x8D}, d, base, disp); }
  // lea d, [rip + disp32]: returns the offset of disp32 (for a relocation).
  size_t leaRip(unsigned d) {
    rex(true, d, 0);
    u8(0x8D);
    u8(uint8_t(0x05 | (d & 7) << 3));
    size_t at = here();
    u32(0);
    return at;
  }
  // mov d, [rip + disp32] (a GOT load): returns the offset of disp32.
  size_t loadRip(unsigned d) {
    rex(true, d, 0);
    u8(0x8B);
    u8(uint8_t(0x05 | (d & 7) << 3));
    size_t at = here();
    u32(0);
    return at;
  }
  // Zero / sign extension in a register.
  void movzx8(unsigned d, unsigned s) { rr(false, {0x0F, 0xB6}, d, s, true); }
  void movzx16(unsigned d, unsigned s) { rr(false, {0x0F, 0xB7}, d, s); }
  void movsx8(unsigned d, unsigned s) { rr(true, {0x0F, 0xBE}, d, s, true); }
  void movsx16(unsigned d, unsigned s) { rr(true, {0x0F, 0xBF}, d, s); }
  void movsx32(unsigned d, unsigned s) { rr(true, {0x63}, d, s); }

  // --- integer arithmetic (64-bit unless noted): d = d op s ---
  // w false: the 32-bit form, which zero extends its result to 64 bits.
  void add(unsigned d, unsigned s, bool w = true) { rr(w, {0x01}, s, d); }
  void sub(unsigned d, unsigned s, bool w = true) { rr(w, {0x29}, s, d); }
  void and_(unsigned d, unsigned s, bool w = true) { rr(w, {0x21}, s, d); }
  void or_(unsigned d, unsigned s, bool w = true) { rr(w, {0x09}, s, d); }
  void xor_(unsigned d, unsigned s, bool w = true) { rr(w, {0x31}, s, d); }
  void cmp(unsigned a, unsigned c, bool w = true) { rr(w, {0x39}, c, a); }  // flags of a - c
  void test(unsigned a, unsigned c) { rr(true, {0x85}, c, a); }
  void adc(unsigned d, unsigned s) { rr(true, {0x11}, s, d); }
  void sbb(unsigned d, unsigned s) { rr(true, {0x19}, s, d); }
  void imul(unsigned d, unsigned s, bool w = true) { rr(w, {0x0F, 0xAF}, d, s); }
  void imulImm(unsigned d, unsigned s, int32_t k, bool w) {
    if (k >= -128 && k <= 127) {
      rr(w, {0x6B}, d, s);
      u8(uint8_t(k));
    } else {
      rr(w, {0x69}, d, s);
      u32(uint32_t(k));
    }
  }
  void neg(unsigned d) { rr(true, {0xF7}, 3, d); }
  void not_(unsigned d) { rr(true, {0xF7}, 2, d); }
  void mulRdx(unsigned s) { rr(true, {0xF7}, 4, s); }  // rdx:rax = rax * s (unsigned)
  void imulRdx(unsigned s) { rr(true, {0xF7}, 5, s); } // rdx:rax = rax * s (signed)
  void div(unsigned s) { rr(true, {0xF7}, 6, s); }     // rdx:rax / s
  void divMem(unsigned base, int32_t disp) { rm(true, {0xF7}, 6, base, disp); }  // rdx:rax / [base + disp]
  void xchgRR(unsigned x, unsigned y) { rr(true, {0x87}, x, y); }
  void idiv(unsigned s) { rr(true, {0xF7}, 7, s); }
  void cqo() { u8(0x48); u8(0x99); }
  // Shifts by cl: kind 4 shl, 5 shr, 7 sar.
  void shiftCl(unsigned kind, unsigned d) { rr(true, {0xD3}, kind, d); }
  void shiftImm(unsigned kind, unsigned d, uint8_t n) {
    rr(true, {0xC1}, kind, d);
    u8(n);
  }
  // Group 1 with an immediate (kind 0 add, 1 or, 4 and, 5 sub, 6 xor, 7
  // cmp): simm8 when it fits, else simm32.
  void aluImm(unsigned kind, unsigned d, int32_t v, bool w = true) {
    if (v >= -128 && v <= 127) {
      rr(w, {0x83}, kind, d);
      u8(uint8_t(int8_t(v)));
    } else {
      rr(w, {0x81}, kind, d);
      u32(uint32_t(v));
    }
  }
  void addImm(unsigned d, int32_t v) { aluImm(0, d, v); }
  void subImm(unsigned d, int32_t v) { aluImm(5, d, v); }
  void cmpImm(unsigned d, int32_t v) { aluImm(7, d, v); }
  void andImm(unsigned d, int32_t v) { aluImm(4, d, v); }
  // mov [base + disp], imm (size 1, 2, 4, or 8 with a sign extended imm32).
  void storeImm(unsigned base, int32_t disp, unsigned size, int32_t v) {
    switch (size) {
    case 1: rm(false, {0xC6}, 0, base, disp); u8(uint8_t(v)); break;
    case 2: u8(0x66); rm(false, {0xC7}, 0, base, disp); u8(uint8_t(v)); u8(uint8_t(v >> 8)); break;
    case 4: rm(false, {0xC7}, 0, base, disp); u32(uint32_t(v)); break;
    default: rm(true, {0xC7}, 0, base, disp); u32(uint32_t(v)); break;
    }
  }
  // test byte [base + disp], imm8.
  void testMem8(unsigned base, int32_t disp, uint8_t v) {
    rm(false, {0xF6}, 0, base, disp);
    u8(v);
  }
  void setcc(CC c, unsigned d) { rr(false, {0x0F, uint8_t(0x90 | c)}, 0, d, true); }
  void cmov(CC c, unsigned d, unsigned s) { rr(true, {0x0F, uint8_t(0x40 | c)}, d, s); }
  void bsr(unsigned d, unsigned s) { rr(true, {0x0F, 0xBD}, d, s); }
  void bsf(unsigned d, unsigned s) { rr(true, {0x0F, 0xBC}, d, s); }
  void popcnt(unsigned d, unsigned s) {
    u8(0xF3);
    rr(true, {0x0F, 0xB8}, d, s);
  }
  void bswap(unsigned d) {
    rex(true, 0, d);
    u8(0x0F);
    u8(uint8_t(0xC8 | (d & 7)));
  }
  // shld d, s, cl / shrd d, s, cl.
  void shldCl(unsigned d, unsigned s) { rr(true, {0x0F, 0xA5}, s, d); }
  void shrdCl(unsigned d, unsigned s) { rr(true, {0x0F, 0xAD}, s, d); }

  // --- control flow; the rel32 helpers return the offset of the field ---
  size_t call() {
    u8(0xE8);
    size_t at = here();
    u32(0);
    return at;
  }
  void callReg(unsigned r) { rr(false, {0xFF}, 2, r); }
  size_t jmp() {
    u8(0xE9);
    size_t at = here();
    u32(0);
    return at;
  }
  size_t jcc(CC c) {
    u8(0x0F);
    u8(uint8_t(0x80 | c));
    size_t at = here();
    u32(0);
    return at;
  }
  void ret() { u8(0xC3); }
  void leave() { u8(0xC9); }
  void push(unsigned r) {
    rex(false, 0, r);
    u8(uint8_t(0x50 | (r & 7)));
  }
  void pop(unsigned r) {
    rex(false, 0, r);
    u8(uint8_t(0x58 | (r & 7)));
  }
  void ud2() { u8(0x0F); u8(0x0B); }
  // x87: fld / fstp of a 4 or 8 byte float in memory.
  void fld(unsigned base, int32_t disp, bool dbl) { rm(false, {uint8_t(dbl ? 0xDD : 0xD9)}, 0, base, disp); }
  void fstp(unsigned base, int32_t disp, bool dbl) { rm(false, {uint8_t(dbl ? 0xDD : 0xD9)}, 3, base, disp); }
  void mfence() { u8(0x0F); u8(0xAE); u8(0xF0); }
  void pause() { u8(0xF3); u8(0x90); }

  // --- atomics: lock prefixed, [base + disp] ---
  // Every caller passes the displacement: a form that took [base + 0] only
  // got a folded frame address (rsp + offset) and wrote [rsp].
  void lockXadd(unsigned s, unsigned base, int32_t disp, unsigned size) { lockOp({0x0F, size == 1 ? uint8_t(0xC0) : uint8_t(0xC1)}, s, base, disp, size); }
  void xchg(unsigned s, unsigned base, int32_t disp, unsigned size) { plainOp({size == 1 ? uint8_t(0x86) : uint8_t(0x87)}, s, base, disp, size); }
  void lockCmpxchg(unsigned s, unsigned base, int32_t disp, unsigned size) { lockOp({0x0F, size == 1 ? uint8_t(0xB0) : uint8_t(0xB1)}, s, base, disp, size); }

  // Scalar floats between memory and an xmm register (movsd / movss).
  void loadF(unsigned x, unsigned base, int32_t disp, bool dbl) {
    u8(dbl ? 0xF2 : 0xF3);
    rm(false, {0x0F, 0x10}, x, base, disp);
  }
  void storeF(unsigned x, unsigned base, int32_t disp, bool dbl) {
    u8(dbl ? 0xF2 : 0xF3);
    rm(false, {0x0F, 0x11}, x, base, disp);
  }
  // xmm to xmm, the whole register (movaps).
  void movaps(unsigned d, unsigned s) { sse(0, false, 0x28, d, s); }
  // 16 bytes between memory and an xmm register (no alignment needed).
  void movupsLoad(unsigned x, unsigned base, int32_t disp) { rm(false, {0x0F, 0x10}, x, base, disp); }
  void movupsStore(unsigned x, unsigned base, int32_t disp) { rm(false, {0x0F, 0x11}, x, base, disp); }

  // --- SSE scalar (dbl: sd, else ss) ---
  void movqToX(unsigned x, unsigned r) { u8(0x66); rex(true, x, r); u8(0x0F); u8(0x6E); modrmReg(x, r); }
  void movqFromX(unsigned r, unsigned x) { u8(0x66); rex(true, x, r); u8(0x0F); u8(0x7E); modrmReg(x, r); }
  void fop(uint8_t op, unsigned d, unsigned s, bool dbl) { sse(dbl ? 0xF2 : 0xF3, false, op, d, s); }
  void addsd(unsigned d, unsigned s, bool dbl) { fop(0x58, d, s, dbl); }
  void mulsd(unsigned d, unsigned s, bool dbl) { fop(0x59, d, s, dbl); }
  void subsd(unsigned d, unsigned s, bool dbl) { fop(0x5C, d, s, dbl); }
  void divsd(unsigned d, unsigned s, bool dbl) { fop(0x5E, d, s, dbl); }
  void sqrtsd(unsigned d, unsigned s, bool dbl) { fop(0x51, d, s, dbl); }
  void minsd(unsigned d, unsigned s, bool dbl) { fop(0x5D, d, s, dbl); }
  void maxsd(unsigned d, unsigned s, bool dbl) { fop(0x5F, d, s, dbl); }
  void ucomi(unsigned a, unsigned c, bool dbl) { sse(dbl ? 0x66 : 0, false, 0x2E, a, c); }
  void cvtsd2ss(unsigned d, unsigned s) { fop(0x5A, d, s, true); }
  void cvtss2sd(unsigned d, unsigned s) { fop(0x5A, d, s, false); }
  void cvtsi2f(unsigned x, unsigned r, bool dbl) { sse(dbl ? 0xF2 : 0xF3, true, 0x2A, x, r); }    // from int64
  void cvttf2si(unsigned r, unsigned x, bool dbl) { sse(dbl ? 0xF2 : 0xF3, true, 0x2C, r, x); }   // to int64

private:
  std::vector<uint8_t> &b;
  int ix = -1;  // index register of memory operands (index()), or -1
  unsigned ixScale = 0;
  void lockOp(std::initializer_list<uint8_t> op, unsigned s, unsigned base, int32_t disp, unsigned size) {
    u8(0xF0);
    plainOp(op, s, base, disp, size);
  }
  void plainOp(std::initializer_list<uint8_t> op, unsigned s, unsigned base, int32_t disp, unsigned size) {
    if (size == 2) u8(0x66);
    rm(size == 8, op, s, base, disp, size == 1);
  }
};

} // namespace x64
} // namespace tier0
} // namespace marmot

#endif
