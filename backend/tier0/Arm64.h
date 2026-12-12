// Arm64.h: encoders for the arm64 instructions tier0 emits. Each function
// returns one 32-bit instruction word. Registers are numbers 0..31; 31 is
// sp or xzr depending on the instruction, as in the architecture.
#ifndef MARMOT_TIER0_ARM64_H
#define MARMOT_TIER0_ARM64_H

#include <cstdint>

namespace marmot {
namespace tier0 {
namespace a64 {

enum : unsigned { X0 = 0, X8 = 8, X16 = 16, X17 = 17, FP = 29, LR = 30, SP = 31, XZR = 31 };

// Condition codes.
enum Cond : unsigned { EQ = 0, NE, HS, LO, MI, PL, VS, VC, HI, LS, GE, LT, GT, LE, AL };

inline uint32_t sf(bool x64) { return x64 ? 1u << 31 : 0; }

// ADD/SUB (shifted register): rd = rn op rm.
inline uint32_t addReg(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x0B000000u | (rm << 16) | (rn << 5) | rd;
}
// rd = rn + (rm << sh), sh < 64.
inline uint32_t addLsl(unsigned rd, unsigned rn, unsigned rm, unsigned sh) {
  return 0x8B000000u | (rm << 16) | ((sh & 63) << 10) | (rn << 5) | rd;
}
inline uint32_t subReg(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x4B000000u | (rm << 16) | (rn << 5) | rd;
}
// SUBS with zero destination: compare.
inline uint32_t cmpReg(unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x6B000000u | (rm << 16) | (rn << 5) | XZR;
}
// ADD/SUB immediate (12 bits, optional << 12). Register 31 is sp here.
inline uint32_t addImm(unsigned rd, unsigned rn, uint32_t imm12, bool x64 = true, bool shift12 = false) {
  return sf(x64) | 0x11000000u | (shift12 ? 1u << 22 : 0) | ((imm12 & 0xFFF) << 10) | (rn << 5) | rd;
}
inline uint32_t subImm(unsigned rd, unsigned rn, uint32_t imm12, bool x64 = true, bool shift12 = false) {
  return sf(x64) | 0x51000000u | (shift12 ? 1u << 22 : 0) | ((imm12 & 0xFFF) << 10) | (rn << 5) | rd;
}
inline uint32_t cmpImm(unsigned rn, uint32_t imm12, bool x64 = true) {
  return sf(x64) | 0x71000000u | ((imm12 & 0xFFF) << 10) | (rn << 5) | XZR;
}
// Logical (shifted register).
inline uint32_t andReg(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x0A000000u | (rm << 16) | (rn << 5) | rd;
}
inline uint32_t orrReg(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x2A000000u | (rm << 16) | (rn << 5) | rd;
}
inline uint32_t eorReg(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x4A000000u | (rm << 16) | (rn << 5) | rd;
}
// MOV register (ORR with xzr). Not for sp.
inline uint32_t movReg(unsigned rd, unsigned rm, bool x64 = true) { return orrReg(rd, XZR, rm, x64); }
// MOV to or from sp (ADD #0).
inline uint32_t movSp(unsigned rd, unsigned rn) { return addImm(rd, rn, 0); }
// With carry: ADDS/ADC and SUBS/SBC (64-bit).
inline uint32_t adds(unsigned rd, unsigned rn, unsigned rm) { return 0xAB000000u | (rm << 16) | (rn << 5) | rd; }
inline uint32_t adc(unsigned rd, unsigned rn, unsigned rm) { return 0x9A000000u | (rm << 16) | (rn << 5) | rd; }
inline uint32_t subs(unsigned rd, unsigned rn, unsigned rm) { return 0xEB000000u | (rm << 16) | (rn << 5) | rd; }
inline uint32_t sbc(unsigned rd, unsigned rn, unsigned rm) { return 0xDA000000u | (rm << 16) | (rn << 5) | rd; }
// rd = rn * rm + ra, and the high 64 bits of an unsigned 64x64 product.
inline uint32_t madd(unsigned rd, unsigned rn, unsigned rm, unsigned ra) {
  return 0x9B000000u | (rm << 16) | (ra << 10) | (rn << 5) | rd;
}
inline uint32_t umulh(unsigned rd, unsigned rn, unsigned rm) { return 0x9BC07C00u | (rm << 16) | (rn << 5) | rd; }
// Multiply and divide.
inline uint32_t mul(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x1B007C00u | (rm << 16) | (rn << 5) | rd;  // MADD with xzr
}
inline uint32_t msub(unsigned rd, unsigned rn, unsigned rm, unsigned ra, bool x64 = true) {
  return sf(x64) | 0x1B008000u | (rm << 16) | (ra << 10) | (rn << 5) | rd;
}
inline uint32_t sdiv(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x1AC00C00u | (rm << 16) | (rn << 5) | rd;
}
inline uint32_t udiv(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x1AC00800u | (rm << 16) | (rn << 5) | rd;
}
// Variable shifts.
inline uint32_t lslv(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x1AC02000u | (rm << 16) | (rn << 5) | rd;
}
inline uint32_t lsrv(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x1AC02400u | (rm << 16) | (rn << 5) | rd;
}
inline uint32_t asrv(unsigned rd, unsigned rn, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x1AC02800u | (rm << 16) | (rn << 5) | rd;
}
// CSET rd, cond (CSINC rd, xzr, xzr, invert(cond)).
inline uint32_t cset(unsigned rd, Cond c, bool x64 = true) {
  return sf(x64) | 0x1A9F07E0u | ((unsigned(c) ^ 1u) << 12) | rd;
}
// CSEL rd, rn, rm, cond.
inline uint32_t csel(unsigned rd, unsigned rn, unsigned rm, Cond c, bool x64 = true) {
  return sf(x64) | 0x1A800000u | (rm << 16) | (unsigned(c) << 12) | (rn << 5) | rd;
}
// MOVZ/MOVK/MOVN: 16-bit chunk at hw*16.
inline uint32_t movz(unsigned rd, uint32_t imm16, unsigned hw, bool x64 = true) {
  return sf(x64) | 0x52800000u | (hw << 21) | ((imm16 & 0xFFFF) << 5) | rd;
}
inline uint32_t movk(unsigned rd, uint32_t imm16, unsigned hw, bool x64 = true) {
  return sf(x64) | 0x72800000u | (hw << 21) | ((imm16 & 0xFFFF) << 5) | rd;
}
inline uint32_t movn(unsigned rd, uint32_t imm16, unsigned hw, bool x64 = true) {
  return sf(x64) | 0x12800000u | (hw << 21) | ((imm16 & 0xFFFF) << 5) | rd;
}
// Sign and zero extension (SBFM/UBFM aliases).
inline uint32_t sxtb(unsigned rd, unsigned rn) { return 0x93401C00u | (rn << 5) | rd; }
inline uint32_t sxth(unsigned rd, unsigned rn) { return 0x93403C00u | (rn << 5) | rd; }
inline uint32_t sxtw(unsigned rd, unsigned rn) { return 0x93407C00u | (rn << 5) | rd; }
inline uint32_t uxtb(unsigned rd, unsigned rn) { return 0x53001C00u | (rn << 5) | rd; }  // 32-bit, zero extends
inline uint32_t uxth(unsigned rd, unsigned rn) { return 0x53003C00u | (rn << 5) | rd; }
inline uint32_t uxtw(unsigned rd, unsigned rn) { return movReg(rd, rn, false); }  // MOV w: clears the top half

// Loads and stores, unsigned scaled 12-bit offset (bytes = imm << size).
// size: 0 byte, 1 half, 2 word, 3 double word.
inline uint32_t ldrImm(unsigned rt, unsigned rn, uint32_t off, unsigned size) {
  return (size << 30) | 0x39400000u | (((off >> size) & 0xFFF) << 10) | (rn << 5) | rt;
}
inline uint32_t strImm(unsigned rt, unsigned rn, uint32_t off, unsigned size) {
  return (size << 30) | 0x39000000u | (((off >> size) & 0xFFF) << 10) | (rn << 5) | rt;
}
// Signed loads (to 64 bits): LDRSB/LDRSH/LDRSW.
inline uint32_t ldrsImm(unsigned rt, unsigned rn, uint32_t off, unsigned size) {
  return (size << 30) | 0x39800000u | (((off >> size) & 0xFFF) << 10) | (rn << 5) | rt;
}
// Unscaled 9-bit signed offset (LDUR/STUR).
inline uint32_t ldur(unsigned rt, unsigned rn, int32_t off, unsigned size) {
  return (size << 30) | 0x38400000u | ((uint32_t(off) & 0x1FF) << 12) | (rn << 5) | rt;
}
inline uint32_t stur(unsigned rt, unsigned rn, int32_t off, unsigned size) {
  return (size << 30) | 0x38000000u | ((uint32_t(off) & 0x1FF) << 12) | (rn << 5) | rt;
}
// Register offset: [rn, rm].
inline uint32_t ldrReg(unsigned rt, unsigned rn, unsigned rm, unsigned size) {
  return (size << 30) | 0x38606800u | (rm << 16) | (rn << 5) | rt;
}
inline uint32_t strReg(unsigned rt, unsigned rn, unsigned rm, unsigned size) {
  return (size << 30) | 0x38206800u | (rm << 16) | (rn << 5) | rt;
}
// SIMD&FP register offset: ldr/str s or d, [rn, rm] (size 2 or 3; | 1 << 12
// scales rm by the access size).
inline uint32_t ldrFReg(unsigned rt, unsigned rn, unsigned rm, unsigned size) {
  return (size << 30) | 0x3C606800u | (rm << 16) | (rn << 5) | rt;
}
inline uint32_t strFReg(unsigned rt, unsigned rn, unsigned rm, unsigned size) {
  return (size << 30) | 0x3C206800u | (rm << 16) | (rn << 5) | rt;
}
// STP/LDP of x registers, pre-index and post-index (offset in bytes, multiple of 8).
inline uint32_t stpPre(unsigned rt, unsigned rt2, unsigned rn, int32_t off) {
  return 0xA9800000u | ((uint32_t(off / 8) & 0x7F) << 15) | (rt2 << 10) | (rn << 5) | rt;
}
inline uint32_t ldpPost(unsigned rt, unsigned rt2, unsigned rn, int32_t off) {
  return 0xA8C00000u | ((uint32_t(off / 8) & 0x7F) << 15) | (rt2 << 10) | (rn << 5) | rt;
}
inline uint32_t stpOff(unsigned rt, unsigned rt2, unsigned rn, int32_t off) {
  return 0xA9000000u | ((uint32_t(off / 8) & 0x7F) << 15) | (rt2 << 10) | (rn << 5) | rt;
}
inline uint32_t ldpOff(unsigned rt, unsigned rt2, unsigned rn, int32_t off) {
  return 0xA9400000u | ((uint32_t(off / 8) & 0x7F) << 15) | (rt2 << 10) | (rn << 5) | rt;
}

// Branches. Offsets in bytes from this instruction.
inline uint32_t b(int32_t off) { return 0x14000000u | ((uint32_t(off) >> 2) & 0x3FFFFFF); }
inline uint32_t bl(int32_t off) { return 0x94000000u | ((uint32_t(off) >> 2) & 0x3FFFFFF); }
inline uint32_t bcond(Cond c, int32_t off) { return 0x54000000u | (((uint32_t(off) >> 2) & 0x7FFFF) << 5) | c; }
inline uint32_t cbz(unsigned rt, int32_t off, bool x64 = true) {
  return sf(x64) | 0x34000000u | (((uint32_t(off) >> 2) & 0x7FFFF) << 5) | rt;
}
inline uint32_t cbnz(unsigned rt, int32_t off, bool x64 = true) {
  return sf(x64) | 0x35000000u | (((uint32_t(off) >> 2) & 0x7FFFF) << 5) | rt;
}
inline uint32_t br(unsigned rn) { return 0xD61F0000u | (rn << 5); }
inline uint32_t blr(unsigned rn) { return 0xD63F0000u | (rn << 5); }
inline uint32_t ret() { return 0xD65F03C0u; }
inline uint32_t brk(uint32_t imm16) { return 0xD4200000u | ((imm16 & 0xFFFF) << 5); }
// ADRP rd, page (immediate set by a relocation); ADD/LDR use PAGEOFF12.
inline uint32_t adrp(unsigned rd) { return 0x90000000u | rd; }
inline uint32_t nop() { return 0xD503201Fu; }
inline uint32_t yield() { return 0xD503203Fu; }

// Bitfield moves: UBFM/SBFM with immr 0 keep bits [0, width) zero or sign
// extended (UXT/SXT and the width normalization of iN values).
inline uint32_t ubfx0(unsigned rd, unsigned rn, unsigned width) {
  return 0xD3400000u | ((width - 1) << 10) | (rn << 5) | rd;
}
// Logical immediates (64-bit): v as N:immr:imms when it is a repeated,
// rotated run of ones (not 0, not all ones).
inline bool logicalImm(uint64_t v, uint32_t &enc) {
  if (v == 0 || v == ~uint64_t(0)) return false;
  unsigned size = 64;
  while (size > 2) {
    unsigned half = size / 2;
    uint64_t mask = (uint64_t(1) << half) - 1;
    if ((v & mask) != ((v >> half) & mask)) break;
    size = half;
  }
  uint64_t mask = size == 64 ? ~uint64_t(0) : (uint64_t(1) << size) - 1;
  uint64_t e = v & mask;
  // Rotate e right until it is a run of ones starting at bit 0.
  unsigned rot = 0;
  auto rotr = [&](uint64_t x, unsigned r) { return r == 0 ? x : ((x >> r) | (x << (size - r))) & mask; };
  // Find a rotation where bit 0 is 1 and the top bit is 0.
  for (rot = 0; rot < size; rot++) {
    uint64_t x = rotr(e, rot);
    if ((x & 1) && !(x >> (size - 1) & 1)) {
      e = x;
      break;
    }
  }
  if (rot == size) return false;
  unsigned ones = 0;
  while (ones < size && (e >> ones & 1)) ones++;
  if (ones == size || (e >> ones) != 0) return false;
  unsigned immr = (size - rot) % size;
  unsigned N = size == 64 ? 1 : 0;
  unsigned imms = ((~(size - 1) << 1) & 0x3F) | (ones - 1);
  enc = (N << 12) | (immr << 6) | (imms & 0x3F);
  return true;
}
inline uint32_t logicalImmOp(uint32_t base, unsigned rd, unsigned rn, uint32_t enc) {
  return base | (((enc >> 12) & 1) << 22) | (((enc >> 6) & 0x3F) << 16) | ((enc & 0x3F) << 10) | (rn << 5) | rd;
}
inline uint32_t andImm(unsigned rd, unsigned rn, uint32_t enc) { return logicalImmOp(0x92000000u, rd, rn, enc); }
inline uint32_t orrImm(unsigned rd, unsigned rn, uint32_t enc) { return logicalImmOp(0xB2000000u, rd, rn, enc); }
inline uint32_t eorImm(unsigned rd, unsigned rn, uint32_t enc) { return logicalImmOp(0xD2000000u, rd, rn, enc); }
// Shifts by a constant (UBFM / SBFM aliases), 64-bit, s in [1, 63].
inline uint32_t lslImm(unsigned rd, unsigned rn, unsigned s) {
  return 0xD3400000u | (((64 - s) & 63) << 16) | ((63 - s) << 10) | (rn << 5) | rd;
}
inline uint32_t lsrImm(unsigned rd, unsigned rn, unsigned s) { return 0xD3400000u | (s << 16) | (63u << 10) | (rn << 5) | rd; }
inline uint32_t asrImm(unsigned rd, unsigned rn, unsigned s) { return 0x93400000u | (s << 16) | (63u << 10) | (rn << 5) | rd; }
inline uint32_t sbfx0(unsigned rd, unsigned rn, unsigned width) {
  return 0x93400000u | ((width - 1) << 10) | (rn << 5) | rd;
}
// Bit operations (data processing, one source).
inline uint32_t clz(unsigned rd, unsigned rn, bool x64 = true) { return sf(x64) | 0x5AC01000u | (rn << 5) | rd; }
inline uint32_t rbit(unsigned rd, unsigned rn, bool x64 = true) { return sf(x64) | 0x5AC00000u | (rn << 5) | rd; }
inline uint32_t rev(unsigned rd, unsigned rn) { return 0xDAC00C00u | (rn << 5) | rd; }  // 64-bit byte reverse
// Population count: CNT v.8B then ADDV b over the 8 bytes.
inline uint32_t cnt8b(unsigned d, unsigned n) { return 0x0E205800u | (n << 5) | d; }
inline uint32_t addv8b(unsigned d, unsigned n) { return 0x0E31B800u | (n << 5) | d; }
inline uint32_t neg(unsigned rd, unsigned rm, bool x64 = true) { return subReg(rd, XZR, rm, x64); }
inline uint32_t mvn(unsigned rd, unsigned rm, bool x64 = true) {
  return sf(x64) | 0x2A200000u | (rm << 16) | (XZR << 5) | rd;  // ORN
}

// Floating point (d: double, s: single). Registers are v0..v31.
// SIMD&FP loads and stores of s (size 2) and d (size 3) registers:
// unsigned scaled offset, or unscaled signed 9 bits.
inline uint32_t ldrFImm(unsigned rt, unsigned rn, uint32_t off, unsigned size) {
  return (size << 30) | 0x3D400000u | (((off >> size) & 0xFFF) << 10) | (rn << 5) | rt;
}
inline uint32_t strFImm(unsigned rt, unsigned rn, uint32_t off, unsigned size) {
  return (size << 30) | 0x3D000000u | (((off >> size) & 0xFFF) << 10) | (rn << 5) | rt;
}
inline uint32_t ldurF(unsigned rt, unsigned rn, int32_t off, unsigned size) {
  return (size << 30) | 0x3C400000u | ((uint32_t(off) & 0x1FF) << 12) | (rn << 5) | rt;
}
inline uint32_t sturF(unsigned rt, unsigned rn, int32_t off, unsigned size) {
  return (size << 30) | 0x3C000000u | ((uint32_t(off) & 0x1FF) << 12) | (rn << 5) | rt;
}
inline uint32_t fpType(bool dbl) { return dbl ? 0x00400000u : 0; }
inline uint32_t fadd(unsigned d, unsigned n, unsigned m, bool dbl) { return 0x1E202800u | fpType(dbl) | (m << 16) | (n << 5) | d; }
// FMAX/FMIN propagate NaN (llvm.maximum/minimum); FMAXNM/FMINNM prefer the number (maxnum/minnum).
inline uint32_t fmax(unsigned d, unsigned n, unsigned m, bool dbl) { return 0x1E204800u | fpType(dbl) | (m << 16) | (n << 5) | d; }
inline uint32_t fmin(unsigned d, unsigned n, unsigned m, bool dbl) { return 0x1E205800u | fpType(dbl) | (m << 16) | (n << 5) | d; }
inline uint32_t fmaxnm(unsigned d, unsigned n, unsigned m, bool dbl) { return 0x1E206800u | fpType(dbl) | (m << 16) | (n << 5) | d; }
inline uint32_t fminnm(unsigned d, unsigned n, unsigned m, bool dbl) { return 0x1E207800u | fpType(dbl) | (m << 16) | (n << 5) | d; }
inline uint32_t fsub(unsigned d, unsigned n, unsigned m, bool dbl) { return 0x1E203800u | fpType(dbl) | (m << 16) | (n << 5) | d; }
inline uint32_t fmul(unsigned d, unsigned n, unsigned m, bool dbl) { return 0x1E200800u | fpType(dbl) | (m << 16) | (n << 5) | d; }
inline uint32_t fdiv(unsigned d, unsigned n, unsigned m, bool dbl) { return 0x1E201800u | fpType(dbl) | (m << 16) | (n << 5) | d; }
inline uint32_t fmovReg(unsigned d, unsigned n, bool dbl) { return 0x1E204000u | fpType(dbl) | (n << 5) | d; }
inline uint32_t fcsel(unsigned d, unsigned n, unsigned m, Cond c, bool dbl) {
  return 0x1E200C00u | fpType(dbl) | (m << 16) | (unsigned(c) << 12) | (n << 5) | d;
}
inline uint32_t fneg(unsigned d, unsigned n, bool dbl) { return 0x1E214000u | fpType(dbl) | (n << 5) | d; }
inline uint32_t fabs_(unsigned d, unsigned n, bool dbl) { return 0x1E20C000u | fpType(dbl) | (n << 5) | d; }
inline uint32_t fsqrt(unsigned d, unsigned n, bool dbl) { return 0x1E21C000u | fpType(dbl) | (n << 5) | d; }
inline uint32_t fmadd(unsigned d, unsigned n, unsigned m, unsigned a, bool dbl) {
  return 0x1F000000u | fpType(dbl) | (m << 16) | (a << 10) | (n << 5) | d;
}
inline uint32_t fcmp(unsigned n, unsigned m, bool dbl) { return 0x1E202000u | fpType(dbl) | (m << 16) | (n << 5); }
inline uint32_t fcvtStoD(unsigned d, unsigned n) { return 0x1E22C000u | (n << 5) | d; }
inline uint32_t fcvtDtoS(unsigned d, unsigned n) { return 0x1E624000u | (n << 5) | d; }
// Integer (64-bit x) to float and back.
inline uint32_t scvtf(unsigned d, unsigned xn, bool dbl) { return 0x9E220000u | fpType(dbl) | (xn << 5) | d; }
inline uint32_t ucvtf(unsigned d, unsigned xn, bool dbl) { return 0x9E230000u | fpType(dbl) | (xn << 5) | d; }
inline uint32_t fcvtzs(unsigned xd, unsigned n, bool dbl) { return 0x9E380000u | fpType(dbl) | (n << 5) | xd; }
inline uint32_t fcvtzu(unsigned xd, unsigned n, bool dbl) { return 0x9E390000u | fpType(dbl) | (n << 5) | xd; }
// Bit moves between general and FP registers: FMOV x<-d, d<-x, w<-s, s<-w.
inline uint32_t fmovToGp(unsigned rd, unsigned vn, bool dbl) { return (dbl ? 0x9E660000u : 0x1E260000u) | (vn << 5) | rd; }
inline uint32_t fmovFromGp(unsigned vd, unsigned rn, bool dbl) { return (dbl ? 0x9E670000u : 0x1E270000u) | (rn << 5) | vd; }

// Acquire loads and release stores (size as for ldrImm), no offset.
inline uint32_t ldar(unsigned rt, unsigned rn, unsigned size) { return (size << 30) | 0x08DFFC00u | (rn << 5) | rt; }
inline uint32_t stlr(unsigned rt, unsigned rn, unsigned size) { return (size << 30) | 0x089FFC00u | (rn << 5) | rt; }
// LSE atomics with acquire and release semantics: rt = old value at [rn],
// memory = op(old, rs). size as for ldrImm.
inline uint32_t ldaddal(unsigned rs, unsigned rt, unsigned rn, unsigned size) { return (size << 30) | 0x38E00000u | (rs << 16) | (rn << 5) | rt; }
inline uint32_t ldclral(unsigned rs, unsigned rt, unsigned rn, unsigned size) { return (size << 30) | 0x38E01000u | (rs << 16) | (rn << 5) | rt; }
inline uint32_t ldeoral(unsigned rs, unsigned rt, unsigned rn, unsigned size) { return (size << 30) | 0x38E02000u | (rs << 16) | (rn << 5) | rt; }
inline uint32_t ldsetal(unsigned rs, unsigned rt, unsigned rn, unsigned size) { return (size << 30) | 0x38E03000u | (rs << 16) | (rn << 5) | rt; }
inline uint32_t swpal(unsigned rs, unsigned rt, unsigned rn, unsigned size) { return (size << 30) | 0x38E08000u | (rs << 16) | (rn << 5) | rt; }
// CASAL: compares [rn] with rs, stores rt if equal; rs receives the old value.
inline uint32_t casal(unsigned rs, unsigned rt, unsigned rn, unsigned size) { return (size << 30) | 0x08E0FC00u | (rs << 16) | (rn << 5) | rt; }
inline uint32_t dmbIsh() { return 0xD5033BBFu; }

} // namespace a64
} // namespace tier0
} // namespace marmot

#endif
