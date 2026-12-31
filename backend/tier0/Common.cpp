// Common.cpp: see Common.h.
#include "Common.h"

namespace marmot {
namespace tier0 {

[[noreturn]] void unsupported(const std::string &why) { throw Unsupported{why}; }

thread_local bool elfNames = false;
std::mutex opBytesMu;
std::map<std::string, uint64_t> opBytesAll;
const bool opStatsOn = getenv("TIER0_OPSTATS") != nullptr;

struct StructLayout {
  uint64_t size = 0, align = 1;
  SmallVector<uint64_t, 4> offsets;
};
struct LayoutCache {
  unsigned scopes = 0;
  llvm::DenseMap<Type, std::unique_ptr<StructLayout>> structs;
  llvm::DenseMap<Type, std::unique_ptr<Flat>> flat;
};
static thread_local LayoutCache layoutCache;
LayoutScope::LayoutScope() { ++layoutCache.scopes; }
LayoutScope::~LayoutScope() {
  if (--layoutCache.scopes) return;
  layoutCache.structs.clear();
  layoutCache.flat.clear();
}

static std::pair<uint64_t, uint64_t> layoutOf(Type t);

static StructLayout structLayout(LL::LLVMStructType s) {
  StructLayout l;
  bool packed = s.isPacked();
  for (Type f : s.getBody()) {
    auto [size, a] = layoutOf(f);
    if (packed) a = 1;
    uint64_t off = (l.size + a - 1) & ~(a - 1);
    l.offsets.push_back(off);
    l.size = off + size;
    l.align = std::max(l.align, a);
  }
  l.size = (l.size + l.align - 1) & ~(l.align - 1);
  return l;
}

// fn of the layout of s, kept while the thread has a LayoutScope.
template <typename Fn>
static auto withLayout(LL::LLVMStructType s, Fn &&fn) {
  if (!layoutCache.scopes) return fn(structLayout(s));
  if (auto it = layoutCache.structs.find(s); it != layoutCache.structs.end()) return fn(*it->second);
  auto made = std::make_unique<StructLayout>(structLayout(s));
  const StructLayout &l = *made;
  layoutCache.structs.try_emplace(s, std::move(made));
  return fn(l);
}

// Size and alignment.
static std::pair<uint64_t, uint64_t> layoutOf(Type t) {
  if (auto s = dyn_cast<LL::LLVMStructType>(t))
    return withLayout(s, [](const StructLayout &l) { return std::pair(l.size, l.align); });
  if (auto a = dyn_cast<LL::LLVMArrayType>(t)) {
    auto [size, align] = layoutOf(a.getElementType());
    return {size * a.getNumElements(), align};
  }
  uint64_t size = sizeOf(t);
  return {size, size};
}

uint64_t sizeOf(Type t) {
  if (auto i = dyn_cast<IntegerType>(t)) {
    unsigned w = i.getWidth();
    if (w == 128) return 16;
    if (w > 64) unsupported("integer wider than 64 bits");
    return w <= 8 ? 1 : w <= 16 ? 2 : w <= 32 ? 4 : 8;
  }
  if (isa<LL::LLVMPointerType>(t)) return 8;
  if (t.isF32()) return 4;
  if (t.isF64()) return 8;
  if (isa<LL::LLVMStructType, LL::LLVMArrayType>(t)) return layoutOf(t).first;
  unsupported("type");
}

uint64_t alignOf(Type t) { return layoutOf(t).second; }

uint64_t fieldOffset(LL::LLVMStructType s, unsigned idx) {
  return withLayout(s, [&](const StructLayout &l) { return idx < l.offsets.size() ? l.offsets[idx] : l.size; });
}

ArrayRef<uint64_t> fieldOffsets(LL::LLVMStructType s) {
  assert(layoutCache.scopes && "the offsets live in a LayoutScope");
  return withLayout(s, [](const StructLayout &l) { return ArrayRef<uint64_t>(l.offsets); });
}

std::pair<uint64_t, Type> elementAt(Type t, ArrayRef<int64_t> pos) {
  uint64_t off = 0;
  for (int64_t p : pos) {
    if (auto s = dyn_cast<LL::LLVMStructType>(t)) {
      off += fieldOffset(s, unsigned(p));
      t = s.getBody()[p];
    } else if (auto a = dyn_cast<LL::LLVMArrayType>(t)) {
      off += uint64_t(p) * sizeOf(a.getElementType());
      t = a.getElementType();
    } else {
      unsupported("aggregate position");
    }
  }
  return {off, t};
}

void flatten(Type t, uint64_t base, std::vector<std::pair<uint64_t, Type>> &out) {
  if (auto s = dyn_cast<LL::LLVMStructType>(t)) {
    auto body = s.getBody();
    for (unsigned i = 0; i < body.size(); i++) flatten(body[i], base + fieldOffset(s, i), out);
    return;
  }
  if (auto a = dyn_cast<LL::LLVMArrayType>(t)) {
    uint64_t es = sizeOf(a.getElementType());
    for (unsigned i = 0; i < a.getNumElements(); i++) flatten(a.getElementType(), base + i * es, out);
    return;
  }
  if (sizeOf(t) > 8) unsupported("i128 in a call or aggregate value");  // also rejects unsupported scalars
  out.push_back({base, t});
}

const Flat &flatOf(Type t) {
  assert(layoutCache.scopes && "the pieces live in a LayoutScope");
  if (auto it = layoutCache.flat.find(t); it != layoutCache.flat.end()) return *it->second;
  auto made = std::make_unique<Flat>();
  flatten(t, 0, made->parts);
  for (auto &p : made->parts) (isFloat(p.second) ? made->fp : made->gp)++;
  return *layoutCache.flat.try_emplace(t, std::move(made)).first->second;
}

bool scalarConst(Value v, uint64_t &bits) {
  Operation *d = v.getDefiningOp();
  if (!d || isAggregate(v.getType()) || sizeOf(v.getType()) > 8) return false;
  if (isa<LL::ZeroOp, LL::UndefOp, LL::PoisonOp>(d)) {
    bits = 0;
    return true;
  }
  auto c = dyn_cast<LL::ConstantOp>(d);
  if (!c) return false;
  if (auto i = dyn_cast<IntegerAttr>(c.getValue()))
    bits = i.getValue().getZExtValue();
  else if (auto f = dyn_cast<FloatAttr>(c.getValue()))
    bits = f.getValue().bitcastToAPInt().getZExtValue();
  else
    return false;
  unsigned wdt = isFloat(v.getType()) ? unsigned(8 * sizeOf(v.getType())) : intWidth(v.getType());
  if (wdt < 64) bits &= (uint64_t(1) << wdt) - 1;
  return true;
}

bool isSignedPred(LL::ICmpPredicate p) {
  return p == LL::ICmpPredicate::slt || p == LL::ICmpPredicate::sle || p == LL::ICmpPredicate::sgt ||
         p == LL::ICmpPredicate::sge;
}

std::optional<std::pair<StringRef, unsigned>> lineOf(Location l) {
  if (auto f = dyn_cast<FileLineColLoc>(l)) {
    // Line 0, and positions in the input module itself (ops the front end
    // gave no location, before the backend renames them).
    StringRef n = f.getFilename().getValue();
    if (f.getLine() == 0 || n.ends_with(".mlir") || n.ends_with(".mlirbc")) return std::nullopt;
    return std::make_pair(f.getFilename().getValue(), f.getLine());
  }
  if (auto n = dyn_cast<NameLoc>(l)) return lineOf(n.getChildLoc());
  if (auto c = dyn_cast<CallSiteLoc>(l)) {
    if (auto r = lineOf(c.getCallee())) return r;
    return lineOf(c.getCaller());
  }
  if (auto f = dyn_cast<FusedLoc>(l))
    for (Location s : f.getLocations())
      if (auto r = lineOf(s)) return r;
  return std::nullopt;
}

} // namespace tier0
} // namespace marmot
