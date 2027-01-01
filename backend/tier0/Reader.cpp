// Reader.cpp: see Reader.h. A recursive descent reader over the text with
// caches keyed by the text of types, attribute dictionaries and locations.
// Operations are built with their ODS builders, so properties and their
// defaults are those the custom parsers set; the differential mode in the
// pipeline (MARMOT_PARSE_CHECK=1) compares the result with the parser's.

#include "tier0/Reader.h"
#include "tier0/Common.h"

#ifdef MARMOT_GO_DIALECT
#include "marmot/Dialect/Go/GoDialect.h"
#endif

#include "mlir/AsmParser/AsmParser.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/Dialect/LLVMIR/LLVMTypes.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/BuiltinAttributes.h"
#include "mlir/IR/BuiltinTypes.h"
#include "llvm/ADT/DenseMap.h"
#include "llvm/ADT/StringMap.h"
#include "llvm/ADT/StringExtras.h"
#include "llvm/ADT/StringSwitch.h"

#include <array>
#include <atomic>
#include <cstdint>
#include <cstring>
#include <mutex>
#include <thread>

using namespace mlir;
namespace LL = mlir::LLVM;

namespace marmot {
namespace tier0 {
namespace {

struct Fail {
  std::string why;
};

// The number of a name such as %v12 (sigil, prefix, digits), or -1. A number
// with leading zeros is a name of its own, not a number.
int numbered(StringRef n, size_t prefix) {
  size_t k = n.size() - prefix;
  if (n.size() <= prefix || k > 7 || (n[prefix] == '0' && k > 1)) return -1;
  int v = 0;
  for (char c : n.drop_front(prefix)) {
    if (c < '0' || c > '9') return -1;
    v = v * 10 + (c - '0');
  }
  return v;
}

// Values by number, emptied in one step: an entry counts only in the round
// that wrote it.
template <typename T> class Numbered {
  struct Slot {
    uint32_t round = 0;
    T v{};
  };
  std::vector<Slot> slots;
  uint32_t round = 1;

public:
  void clear() { ++round; }
  T *find(int n) {
    return size_t(n) < slots.size() && slots[size_t(n)].round == round ? &slots[size_t(n)].v : nullptr;
  }
  // The entry of n, and whether it is new.
  std::pair<T *, bool> insert(int n) {
    if (size_t(n) >= slots.size()) slots.resize(std::max(size_t(n) + 1, slots.size() * 2));
    Slot &s = slots[size_t(n)];
    bool fresh = s.round != round;
    if (fresh) s = {round, T{}};
    return {&s.v, fresh};
  }
};

class Reader {
public:
  Reader(MLIRContext *ctx, StringRef text, StringRef name)
      : ctx(ctx), b(ctx), p(text.begin()), start(text.begin()), end(text.end()),
        lineStart(text.begin()), file(StringAttr::get(ctx, name)), i1(b.getI1Type()), i8(b.getI8Type()),
        i32(b.getI32Type()), i64(b.getI64Type()), ptrTy(LL::LLVMPointerType::get(ctx)),
        globalName(LL::GlobalOp::getOperationName(), ctx), noAttrs(DictionaryAttr::get(ctx)),
        goInit(StringAttr::get(ctx, "go.init")) {}

  OwningOpRef<ModuleOp> run();
  // Function bodies to read on several threads (threads > 1).
  unsigned threads = 1;
  // A body reader shares its parent's alias tables.
  const Reader *parent = nullptr;
  Lean *lean = nullptr;
  LocationAttr leanLoc, leanArgLoc;
  bool inlineLoc = false;  // a location of the front end outside the aliases
  bool goOps = false;      // an operation or an attribute of the go dialect that a pass lowers
  struct Body {
    LL::LLVMFuncOp fn;
    const char *b, *e;  // after '{', at the matching '}'
    unsigned line;
    const char *lineStart;
    SmallVector<std::pair<StringRef, Type>> args;
    SmallVector<Location> argLocs;
    bool wide = false;
  };
  std::vector<Body> bodies;
  void readBodies();
  // From '{' (consumed) to the matching '}' (consumed), skipping strings
  // and comments; the body is recorded, not read.
  void skipBody(Body &bd);

private:
  MLIRContext *ctx;
  OpBuilder b;
  const char *p, *start, *end, *lineStart;
  unsigned line = 1;
  StringAttr file;
  Location unknownLoc = UnknownLoc::get(ctx);
  Type i1, i8, i32, i64, ptrTy;
  OperationName globalName;
  DictionaryAttr noAttrs;
  StringAttr goInit;

  // ---- building operations ----
  // The operations that make up nearly all of a module are created from
  // their properties. The builders of the dialect look up the name of the
  // operation and unique each attribute again, for each operation.
  std::vector<std::optional<OperationName>> names;
  static size_t nextName() {
    static std::atomic<size_t> n{0};
    return n++;
  }
  template <typename OpT> OperationName nameOf() {
    static const size_t slot = nextName();
    if (slot >= names.size()) names.resize(slot + 8);
    if (!names[slot]) names[slot] = OperationName(OpT::getOperationName(), ctx);
    return *names[slot];
  }
  template <typename OpT, typename P = EmptyProperties>
  Operation *make(TypeRange types, ValueRange operands, P pr = {}, BlockRange succs = {},
                  DictionaryAttr attrs = nullptr, unsigned regions = 0) {
    OpaqueProperties op(nullptr);
    if constexpr (!std::is_same_v<P, EmptyProperties>) op = OpaqueProperties(&pr);
    return b.insert(
        Operation::create(unknownLoc, nameOf<OpT>(), types, operands, attrs ? attrs : noAttrs, op, succs, regions));
  }
  struct SymRef {
    FlatSymbolRefAttr attr;
    unsigned body = 0;  // the last function that used it
  };
  llvm::DenseMap<StringRef, SymRef> symRefs;
  FlatSymbolRefAttr symRef(StringRef name) {
    SymRef &s = symRefs[name];
    if (!s.attr) s.attr = FlatSymbolRefAttr::get(ctx, name);
    if (s.body != body) {
      s.body = body;
      symbols.push_back(s.attr.getAttr());
    }
    return s.attr;
  }
  // For Lean::refs: the function being read, and the symbols its operations
  // name, unless an operation may name one in another way (otherRefs).
  unsigned body = 0;
  std::vector<StringAttr> symbols;
  bool otherRefs = false;
  // Reads the body of fn and lists its symbols and wide values.
  void funcBody(LL::LLVMFuncOp fn, ArrayRef<std::pair<StringRef, Type>> args, ArrayRef<Location> argLocs) {
    ++body;
    otherRefs = false;
    size_t from = symbols.size();
    region(fn.getBody(), args, argLocs);
    if (!otherRefs) refs.push_back({fn, {uint32_t(from), uint32_t(symbols.size())}});
  }
  std::vector<std::pair<Operation *, std::pair<uint32_t, uint32_t>>> refs;
  // Moves the lists of r (this reader or one of its threads) into lean.
  void giveRefs(Reader &r) {
    uint32_t base = uint32_t(lean->symbols.size());
    lean->symbols.insert(lean->symbols.end(), r.symbols.begin(), r.symbols.end());
    for (auto &[f, range] : r.refs) lean->refs[f] = {base + range.first, base + range.second};
  }
  llvm::DenseMap<Type, TypeAttr> typeAttrs;
  TypeAttr typeAttr(Type t) {
    TypeAttr &a = typeAttrs[t];
    if (!a) a = TypeAttr::get(t);
    return a;
  }
  // Small numbers: constants of the common integer types, and the constant
  // positions of getelementptr (n, and 0 then n), extractvalue and insertvalue.
  static constexpr int64_t kSmall = 256;
  IntegerAttr smallInts[5][kSmall] = {};
  DenseI32ArrayAttr smallGeps[2][kSmall] = {};
  DenseI64ArrayAttr smallPos[kSmall] = {};
  IntegerAttr intAttr(Type t, int64_t n) {
    int k = t == i64 ? 0 : t == i32 ? 1 : t == i8 ? 2 : t == i1 ? 3 : -1;
    if (k < 0 || n < 0 || n >= (k == 3 ? 2 : k == 2 ? 128 : kSmall)) return nullptr;
    IntegerAttr &a = smallInts[k][n];
    if (!a) a = IntegerAttr::get(t, n);
    return a;
  }
  DenseI32ArrayAttr gepIndices(ArrayRef<int32_t> idx) {
    bool two = idx.size() == 2 && idx[0] == 0;
    if ((!two && idx.size() != 1) || idx.back() < 0 || idx.back() >= kSmall) return DenseI32ArrayAttr::get(ctx, idx);
    DenseI32ArrayAttr &a = smallGeps[two][idx.back()];
    if (!a) a = DenseI32ArrayAttr::get(ctx, idx);
    return a;
  }
  DenseI64ArrayAttr position(ArrayRef<int64_t> pos) {
    if (pos.size() != 1 || pos[0] < 0 || pos[0] >= kSmall) return DenseI64ArrayAttr::get(ctx, pos);
    DenseI64ArrayAttr &a = smallPos[pos[0]];
    if (!a) a = DenseI64ArrayAttr::get(ctx, pos);
    return a;
  }
  LL::AtomicOrderingAttr notAtomic;
  LL::AtomicOrderingAttr ordering(LL::AtomicOrdering o) {
    if (o != LL::AtomicOrdering::not_atomic) return LL::AtomicOrderingAttr::get(ctx, o);
    if (!notAtomic) notAtomic = LL::AtomicOrderingAttr::get(ctx, o);
    return notAtomic;
  }
  LL::ICmpPredicateAttr predicates[10] = {};
  // The attributes a call always has.
  LL::CConvAttr ccc;
  LL::TailCallKindAttr noTail;
  LL::FastmathFlagsAttr noFast;
  DenseI32ArrayAttr noBundles;
  LL::CallOp::Properties callProps() {
    if (!ccc) {
      ccc = LL::CConvAttr::get(ctx, LL::CConv::C);
      noTail = LL::TailCallKindAttr::get(ctx, LL::TailCallKind::None);
      noFast = LL::FastmathFlagsAttr::get(ctx, LL::FastmathFlags::none);
    }
    LL::CallOp::Properties pr{};
    pr.CConv = ccc;
    pr.TailCallKind = noTail;
    pr.fastmathFlags = noFast;
    if (!noBundles) noBundles = DenseI32ArrayAttr::get(ctx, {});
    pr.op_bundle_sizes = noBundles;
    return pr;
  }
  DictionaryAttr goUnsafe;
  DictionaryAttr unsafeAttrs() {
    if (!goUnsafe) goUnsafe = DictionaryAttr::get(ctx, NamedAttribute("go.unsafe", UnitAttr::get(ctx)));
    return goUnsafe;
  }
  Type elementType(Type t, ArrayRef<int64_t> pos);
  // Functions repeat the same few attribute lists. The first function with a
  // list is made by the builder of the dialect; the next ones copy its
  // properties and set the name and the type.
  struct FuncProto {
    LL::LLVMFuncOp::Properties props;
    DictionaryAttr discardable;
  };
  llvm::DenseMap<std::pair<Attribute, unsigned>, std::unique_ptr<FuncProto>> funcProtos;

  // Whether the MLIR passes have work in what was read since the last clear:
  // a value of at least kWide bytes (AggregateCopies). Goes with Lean::wide.
  static constexpr uint64_t kWide = 256;
  bool wide = false;
  llvm::DenseMap<Type, bool> wideTypes;
  void noteType(Type t) {
    if (wide || !isa<LL::LLVMStructType, LL::LLVMArrayType>(t)) return;
    auto [it, fresh] = wideTypes.try_emplace(t, true);
    if (fresh) {
      try {
        it->second = sizeOf(t) >= kWide;
      } catch (const Unsupported &) {
      }
    }
    wide = it->second;
  }

  std::vector<Type> numberedTypes;           // !mtN
  std::vector<LocationAttr> numberedLocs;    // #locN
  llvm::StringMap<Type> typeAliases;         // the others
  llvm::StringMap<Location> locAliases;
  template <typename T> static bool addNumbered(std::vector<T> &v, int n, T x) {
    if (size_t(n) >= v.size()) v.resize(size_t(n) + 1);
    if (v[size_t(n)]) return false;
    v[size_t(n)] = x;
    return true;
  }
  llvm::StringMap<Type> typeCache;        // type text -> type
  llvm::StringMap<Attribute> attrCache;   // attribute text -> attribute
  // Per function (or global initializer) scope.
  Numbered<Value> numberedValues[3];  // %vN, %aN, %cN
  Numbered<Block *> numberedBlocks;   // ^bbN
  llvm::DenseMap<StringRef, Value> values;
  llvm::DenseMap<StringRef, Block *> blocks;
  Numbered<Value> *valueTable(StringRef n, int &k) {
    char c = n[1];
    if (c != 'v' && c != 'a' && c != 'c') return nullptr;
    k = numbered(n, 2);
    return k < 0 ? nullptr : &numberedValues[c == 'v' ? 0 : c == 'a' ? 1 : 2];
  }
  llvm::SmallVector<Block *> pendingBlocks;  // referenced, not defined yet

  [[noreturn]] void fail(const std::string &why) {
    throw Fail{why + " at line " + std::to_string(line)};
  }

  // ---- lexing ----
  void skipSpace() {
    while (p < end) {
      char c = *p;
      if (c == '\n') {
        ++line;
        lineStart = ++p;
      } else if (c == ' ' || c == '\t' || c == '\r') {
        ++p;
      } else if (c == '/' && p + 1 < end && p[1] == '/') {
        while (p < end && *p != '\n') ++p;
      } else {
        break;
      }
    }
  }
  bool peek(char c) {
    skipSpace();
    return p < end && *p == c;
  }
  bool consume(char c) {
    if (!peek(c)) return false;
    ++p;
    return true;
  }
  void expect(char c) {
    if (!consume(c)) fail(std::string("expected '") + c + "'");
  }
  // A keyword followed by a non identifier character.
  bool consumeWord(StringRef w) {
    skipSpace();
    if (size_t(end - p) < w.size() || StringRef(p, w.size()) != w) return false;
    const char *q = p + w.size();
    if (q < end && wordChar(*q)) return false;
    p = q;
    return true;
  }
  void expectWord(StringRef w) {
    if (!consumeWord(w)) fail("expected " + w.str());
  }
  static bool wordChar(char c) {
    static constexpr auto table = [] {
      std::array<bool, 256> t{};
      for (int c = 0; c < 256; c++)
        t[size_t(c)] = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '.' || c == '$';
      return t;
    }();
    return table[(unsigned char)c];
  }
  static bool identChar(char c) { return wordChar(c) || c == '-'; }
  StringRef bareWord() {
    skipSpace();
    const char *s = p;
    while (p < end && wordChar(*p)) ++p;
    if (p == s) fail("expected a word before " + StringRef(p, std::min<size_t>(size_t(end - p), 12)).split('\n').first.str());
    return StringRef(s, p - s);
  }
  // %name, ^name, @name, #name, !name: the text after the sigil.
  StringRef sigilName(char sigil) {
    skipSpace();
    if (p >= end || *p != sigil) fail(std::string("expected '") + sigil + "'");
    const char *s = p++;
    while (p < end && identChar(*p)) ++p;
    if (p == s + 1) fail("empty name");
    return StringRef(s, p - s);
  }
  // @name or @"name" (without escapes): the name.
  StringRef symName() {
    skipSpace();
    if (p + 1 < end && p[0] == '@' && p[1] == '"') {
      ++p;
      StringRef q = rawString().drop_front().drop_back();
      if (!q.contains('\\')) return q;
      // MLIR string escapes: \\, \", \n, \t and \XX (hex byte).
      std::string d;
      for (size_t i = 0; i < q.size(); i++) {
        char c = q[i];
        if (c != '\\') {
          d.push_back(c);
          continue;
        }
        if (++i >= q.size()) fail("bad escape");
        char e = q[i];
        if (e == '\\' || e == '"') d.push_back(e);
        else if (e == 'n') d.push_back('\n');
        else if (e == 't') d.push_back('\t');
        else if (isxdigit(e) && i + 1 < q.size() && isxdigit(q[i + 1])) {
          d.push_back(char(llvm::hexDigitValue(e) * 16 + llvm::hexDigitValue(q[i + 1])));
          ++i;
        } else fail("bad escape");
      }
      return StringAttr::get(ctx, d).getValue();
    }
    return sigilName('@').drop_front();
  }
  int64_t integer() {
    skipSpace();
    bool neg = false;
    if (p < end && *p == '-') {
      neg = true;
      ++p;
    }
    if (p >= end || !isdigit(*p)) fail("expected an integer");
    if (*p == '0' && p + 1 < end && (p[1] == 'x' || p[1] == 'X')) fail("hex integer");
    uint64_t v = 0;
    while (p < end && isdigit(*p)) {
      uint64_t d = uint64_t(*p - '0');
      if (v > (UINT64_MAX - d) / 10) fail("integer overflow");
      v = v * 10 + d;
      ++p;
    }
    // Negate in uint64_t: -9223372036854775808 (INT64_MIN) is common, and
    // negating it as int64_t overflows.
    return int64_t(neg ? 0 - v : v);
  }
  // A string literal with its quotes; escapes are kept (callers that need
  // the value give it to the MLIR attribute parser).
  StringRef rawString() {
    skipSpace();
    if (p >= end || *p != '"') fail("expected a string");
    const char *s = p++;
    if (auto *q = static_cast<const char *>(std::memchr(p, '"', size_t(end - p)));
        q && !std::memchr(p, '\\', size_t(q - p)) && !std::memchr(p, '\n', size_t(q - p))) {
      p = q + 1;
      return StringRef(s, size_t(p - s));
    }
    while (p < end && *p != '"') {
      if (*p == '\\') ++p;
      if (*p == '\n') fail("newline in string");
      ++p;
    }
    if (p >= end) fail("unterminated string");
    ++p;
    return StringRef(s, p - s);
  }
  // The text of a balanced construct starting at p (brackets, parens,
  // braces and angle brackets, skipping strings), for the MLIR parser.
  StringRef balanced() {
    skipSpace();
    const char *s = p;
    int depth = 0;
    while (p < end) {
      char c = *p;
      if (c == '"') {
        rawString();
        continue;
      }
      if (c == '\n') fail("newline in attribute");
      if (c == '(' || c == '[' || c == '{' || c == '<') ++depth;
      if (c == ')' || c == ']' || c == '}' || c == '>') {
        if (c == '>' && p > s && p[-1] == '-') {  // "->" inside a function type
          ++p;
          continue;
        }
        --depth;
      }
      ++p;
      if (depth == 0) break;
    }
    if (depth != 0) fail("unbalanced");
    return StringRef(s, p - s);
  }

  Location here(const char *at) {
    if (lean) return Location(leanLoc);
    // The parser's location for an operation without one: 1-based line and
    // column of its first token.
    return FileLineColLoc::get(file, line, unsigned(at - lineStart) + 1);
  }

  // ---- types ----
  Type type() {
    skipSpace();
    // Aggregate types repeat: cache them by their text.
    if (p < end && (*p == '!' || *p == 's' || *p == 'a') && !(p + 3 < end && StringRef(p, 3) == "!mt") &&
        !(p + 8 < end && StringRef(p, 9) == "!llvm.ptr")) {
      const char *s0 = p;
      const char *q = p;
      while (q < end && *q != '<' && (wordChar(*q) || *q == '!')) ++q;
      if (q < end && *q == '<') {
        int depth = 0;
        const char *e = q;
        for (; e < end; ++e) {
          if (*e == '<') ++depth;
          else if (*e == '>' && e[-1] != '-' && --depth == 0) break;
          else if (*e == '\n' || *e == '"') { e = end; break; }
        }
        if (e < end) {
          StringRef key(s0, size_t(e + 1 - s0));
          auto it = typeCache.find(key);
          if (it != typeCache.end()) {
            p = e + 1;
            return it->second;
          }
          Type t = typeUncached();
          if (p == e + 1) typeCache[key] = t;
          return t;
        }
      }
    }
    return typeUncached();
  }
  Type typeUncached() {
    skipSpace();
    const char *s = p;
    if (p + 3 < end && p[0] == 'i') {
      Type t;
      size_t n = 0;
      if (p[1] == '6' && p[2] == '4') t = i64, n = 3;
      else if (p[1] == '3' && p[2] == '2') t = i32, n = 3;
      else if (p[1] == '8') t = i8, n = 2;
      else if (p[1] == '1') t = i1, n = 2;
      if (n && !isdigit(p[n])) {
        p += n;
        return t;
      }
    }
    if (size_t(end - p) > 9 && std::memcmp(p, "!llvm.ptr", 9) == 0 && p[9] != '<' && !wordChar(p[9])) {
      p += 9;
      return ptrTy;
    }
    if (consumeWord("ptr") || consumeWord("!llvm.ptr")) {
      // ptr<N>: an address space (MARMOT_GCPTR marks GC pointers ptr<1>).
      unsigned as = 0;
      if (p < end && *p == '<') {
        ++p;
        int64_t n = integer();
        if (n < 0 || n > 0xffffff) fail("address space");
        expect('>');
        as = unsigned(n);
      }
      return as ? Type(LL::LLVMPointerType::get(ctx, as)) : ptrTy;
    }
    if (p < end && *p == 'i' && p + 1 < end && isdigit(p[1])) {
      ++p;
      int64_t w = integer();
      if (w < 1 || w > 128) fail("integer width");
      return IntegerType::get(ctx, unsigned(w));
    }
    if (consumeWord("f64")) return Float64Type::get(ctx);
    if (consumeWord("f32")) return Float32Type::get(ctx);
    if (p + 3 < end && StringRef(p, 3) == "!mt") {
      StringRef n = sigilName('!');
      const Reader &r = parent ? *parent : *this;
      if (int k = numbered(n, 3); k >= 0) {
        if (size_t(k) >= r.numberedTypes.size() || !r.numberedTypes[size_t(k)]) fail("unknown type alias");
        return r.numberedTypes[size_t(k)];
      }
      const auto &ta = r.typeAliases;
      auto it = ta.find(n);
      if (it == ta.end()) fail("unknown type alias");
      return it->second;
    }
    bool llvmPrefix = consumeWord("!llvm.struct") || (p = s, consumeWord("struct"));
    if (llvmPrefix) {
      expect('<');
      bool packed = consumeWord("packed");
      if (peek('"')) fail("identified struct");
      expect('(');
      SmallVector<Type> elems;
      if (!consume(')')) {
        do elems.push_back(type());
        while (consume(','));
        expect(')');
      }
      expect('>');
      return LL::LLVMStructType::getLiteral(ctx, elems, packed);
    }
    p = s;
    if (consumeWord("!llvm.array") || (p = s, consumeWord("array"))) {
      expect('<');
      int64_t n = integer();
      skipSpace();
      if (p >= end || *p != 'x') fail("expected x");
      ++p;
      Type e = type();
      expect('>');
      return LL::LLVMArrayType::get(e, unsigned(n));
    }
    p = s;
    fail("unknown type");
  }

  // ---- attributes ----
  // An attribute dictionary or other attribute through the MLIR parser,
  // cached by its text (most are the same few strings).
  Attribute parsedAttr(StringRef text) {
    auto [it, fresh] = attrCache.try_emplace(text, Attribute());
    if (fresh) {
      size_t n = 0;
      Attribute a = parseAttribute(text, ctx, Type(), &n, /*isKnownNullTerminated=*/false);
      if (!a || n != text.size()) {
        attrCache.erase(text);
        fail("attribute " + text.str());
      }
      it->second = a;
    }
    return it->second;
  }
  static constexpr StringRef goInitText = ", go.init = \"";
  // The dictionary whose text up to its go.init entry is head.
  llvm::StringMap<DictionaryAttr> headCache;
  DictionaryAttr attrsWithoutInit(StringRef head) {
    DictionaryAttr &d = headCache[head];
    if (!d) d = dyn_cast<DictionaryAttr>(parsedAttr((head + "}").str()));
    if (!d) fail("expected a dictionary");
    return d;
  }
  DictionaryAttr dict() {
    StringRef t = balanced();
    auto d = dyn_cast<DictionaryAttr>(parsedAttr(t));
    if (!d) fail("expected a dictionary");
    return d;
  }

  // {loop_annotation = ...} after a branch, the one attribute codegen gives it.
  void loopAnnotation(Operation *op) {
    if (!peek('{')) return;
    for (NamedAttribute na : dict()) {
      if (na.getName() != "loop_annotation" || !isa<LL::LoopAnnotationAttr>(na.getValue())) fail("branch attribute");
      op->setAttr(na.getName(), na.getValue());
    }
  }

  // ---- values and blocks ----
  Value use() {
    StringRef n = sigilName('%');
    int k;
    if (auto *t = valueTable(n, k)) {
      Value *v = t->find(k);
      if (!v) fail("forward reference " + n.str());
      return *v;
    }
    auto it = values.find(n);
    if (it == values.end()) fail("forward reference " + n.str());
    return it->second;
  }
  void def(StringRef n, Value v) {
    int k;
    if (auto *t = valueTable(n, k)) {
      auto [slot, fresh] = t->insert(k);
      if (!fresh) fail("redefinition " + n.str());
      *slot = v;
      return;
    }
    if (!values.try_emplace(n, v).second) fail("redefinition " + n.str());
  }
  Block *&blockSlot(StringRef n) {
    if (n.starts_with("^bb"))
      if (int k = numbered(n, 3); k >= 0) return *numberedBlocks.insert(k).first;
    return blocks[n];
  }
  Block *blockRef() {
    Block *&blk = blockSlot(sigilName('^'));
    if (!blk) {
      blk = new Block();
      pendingBlocks.push_back(blk);
    }
    return blk;
  }
  // ^bb(%a, %b : T, U) operands, or none.
  SmallVector<Value> succOperands() {
    SmallVector<Value> vs;
    if (!consume('(')) return vs;
    do vs.push_back(use());
    while (consume(','));
    expect(':');
    for (size_t i = 0; i < vs.size(); i++) {
      if (i) expect(',');
      if (type() != vs[i].getType()) fail("successor operand type");
    }
    expect(')');
    return vs;
  }
  void checkType(Value v, Type t) {
    if (v.getType() != t) fail("operand type");
  }

  // Optional trailing loc(#locN) or loc("file":l:c).
  Location trailingLoc(Location dflt) {
    skipSpace();
    if (!consumeWord("loc")) return dflt;
    expect('(');
    Location l = locBody();
    expect(')');
    return l;
  }
  Location locBody() {
    skipSpace();
    if (peek('#')) {
      StringRef n = sigilName('#');
      const Reader &r = parent ? *parent : *this;
      if (n.starts_with("#loc"))
        if (int k = numbered(n, 4); k >= 0) {
          if (size_t(k) >= r.numberedLocs.size() || !r.numberedLocs[size_t(k)]) fail("unknown location alias");
          return r.numberedLocs[size_t(k)];
        }
      const auto &la = r.locAliases;
      auto it = la.find(n);
      if (it == la.end()) fail("unknown location alias");
      return it->second;
    }
    if (peek('"')) {
      StringRef s = rawString();
      if (s.contains('\\')) fail("escaped file name");
      expect(':');
      int64_t l = integer();
      expect(':');
      int64_t c = integer();
      inlineLoc = true;
      s = s.drop_front().drop_back();
      if (!lastFile || lastFile.getValue() != s) lastFile = StringAttr::get(ctx, s);
      return FileLineColLoc::get(lastFile, unsigned(l), unsigned(c));
    }
    fail("location");
  }

  StringAttr lastFile;

  // ---- operations ----
  void topLevel(ModuleOp m);
  void func(ModuleOp m, Location at);
  void global(ModuleOp m, Location at);
  void region(Region &r, ArrayRef<std::pair<StringRef, Type>> entryArgs, ArrayRef<Location> argLocs);
  void operation();
  Operation *genericOp(SmallVectorImpl<StringRef> &results, const char *at);
#ifdef MARMOT_GO_DIALECT
  // Operations of the go dialect, which the frontend writes for the inliner
  // of release builds. The syntax is that of GoOps.td.
  bool goLoaded = false;
  Operation *goOperation(StringRef name);
  UnitAttr flag(StringRef word) { return consumeWord(word) ? UnitAttr::get(ctx) : nullptr; }
  SmallVector<Value> operandList() {
    SmallVector<Value> vs;
    expect('(');
    if (consume(')')) return vs;
    do vs.push_back(use());
    while (consume(','));
    expect(')');
    return vs;
  }
  // : (types of vs) -> results
  SmallVector<Type, 1> functionalType(ArrayRef<Value> vs) {
    expect(':');
    expect('(');
    for (size_t i = 0; i < vs.size(); i++) {
      if (i) expect(',');
      checkType(vs[i], type());
    }
    expect(')');
    arrow();
    SmallVector<Type, 1> ts;
    if (!consume('(')) {
      ts.push_back(type());
      return ts;
    }
    if (consume(')')) return ts;
    do ts.push_back(type());
    while (consume(','));
    expect(')');
    return ts;
  }
  void arrow() {
    skipSpace();
    if (!(p + 1 < end && p[0] == '-' && p[1] == '>')) fail("expected ->");
    p += 2;
  }
#endif
  LL::Linkage linkage();
};

LL::Linkage Reader::linkage() {
  skipSpace();
  const char *s = p;
  if (p >= end || !isalpha(*p)) return LL::Linkage::External;
  StringRef w = bareWord();
  auto l = llvm::StringSwitch<std::optional<LL::Linkage>>(w)
               .Case("private", LL::Linkage::Private)
               .Case("internal", LL::Linkage::Internal)
               .Case("linkonce_odr", LL::Linkage::LinkonceODR)
               .Case("weak_odr", LL::Linkage::WeakODR)
               .Case("linkonce", LL::Linkage::Linkonce)
               .Case("weak", LL::Linkage::Weak)
               .Case("appending", LL::Linkage::Appending)
               .Case("external", LL::Linkage::External)
               .Case("extern_weak", LL::Linkage::ExternWeak)
               .Case("common", LL::Linkage::Common)
               .Case("available_externally", LL::Linkage::AvailableExternally)
               .Default(std::nullopt);
  if (!l) {
    p = s;
    return LL::Linkage::External;
  }
  return *l;
}

OwningOpRef<ModuleOp> Reader::run() {
  // Aliases and comments come before "module {".
  for (;;) {
    skipSpace();
    if (p >= end) fail("no module");
    if (*p == '!') {
      StringRef n = sigilName('!');
      expect('=');
      Type t = type();
      int k = n.starts_with("!mt") ? numbered(n, 3) : -1;
      if (k >= 0 ? !addNumbered(numberedTypes, k, t) : !typeAliases.try_emplace(n, t).second)
        fail("type alias redefined");
      continue;
    }
    if (*p == '#') {
      StringRef n = sigilName('#');
      expect('=');
      expectWord("loc");
      expect('(');
      Location l = locBody();
      expect(')');
      int k = n.starts_with("#loc") ? numbered(n, 4) : -1;
      if (k >= 0 ? !addNumbered(numberedLocs, k, LocationAttr(l)) : !locAliases.try_emplace(n, l).second)
        fail("location alias redefined");
      continue;
    }
    break;
  }
  const bool aliases = !numberedLocs.empty() || !locAliases.empty();
  inlineLoc = false;
  if (lean) {
    leanLoc = aliases ? FileLineColLoc::get(ctx, "<autogenerated>", 1, 0) : FileLineColLoc::get(file, 1, 1);
    leanArgLoc = aliases ? LocationAttr(unknownLoc) : leanLoc;
  }
  const char *at = p;
  expectWord("module");
  if (!peek('{')) fail("module attributes");
  OwningOpRef<ModuleOp> m(ModuleOp::create(here(at)));
  expect('{');
  b.setInsertionPointToEnd(m->getBody());
  while (!consume('}')) topLevel(*m);
  if (!bodies.empty()) readBodies();
  Location ml = trailingLoc(m->getLoc());
  m->getOperation()->setLoc(ml);
  if (lean) {
    if (inlineLoc && !aliases) fail("location of the front end without an alias");
    lean->frontendLocs = aliases;
    lean->goOps = goOps;
    giveRefs(*this);
    lean->read = true;
  }
  skipSpace();
  // Aliases may also follow the module.
  while (p < end) {
    if (*p != '#') fail("text after the module");
    StringRef n = sigilName('#');
    expect('=');
    expectWord("loc");
    expect('(');
    locBody();
    expect(')');
    (void)n;
    fail("location alias after the module");
  }
  return m;
}

void Reader::topLevel(ModuleOp m) {
  skipSpace();
  Location at = here(p);
  if (consumeWord("llvm.func")) return func(m, at);
  if (consumeWord("llvm.mlir.global")) return global(m, at);
  fail("top level operation");
}

void Reader::func(ModuleOp m, Location at) {
  LL::Linkage link = linkage();
  if (consumeWord("hidden") || consumeWord("protected") || consumeWord("dso_local") ||
      consumeWord("local_unnamed_addr") || consumeWord("unnamed_addr"))
    fail("function keyword");
  StringRef name = symName();
  expect('(');
  SmallVector<std::pair<StringRef, Type>> args;
  SmallVector<Location> argLocs;
  SmallVector<Type> argTypes;
  SmallVector<DictionaryAttr> argAttrs;
  bool anyArgAttr = false, named = false;
  if (!consume(')')) {
    do {
      skipSpace();
      if (peek('.')) fail("variadic function");
      StringRef an;
      const char *ap = p;
      if (peek('%')) {
        ap = p;
        an = sigilName('%');
        named = true;
        expect(':');
      }
      Type t = type();
      DictionaryAttr d;
      if (peek('{')) {
        d = dict();
        anyArgAttr = true;
      }
      if (peek('l')) fail("argument location");
      args.push_back({an, t});
      argLocs.push_back(lean ? Location(leanArgLoc) : here(ap));
      argTypes.push_back(t);
      argAttrs.push_back(d ? d : DictionaryAttr::get(ctx));
    } while (consume(','));
    expect(')');
  }
  Type result = LL::LLVMVoidType::get(ctx);
  DictionaryAttr resAttr;
  skipSpace();
  if (p + 1 < end && p[0] == '-' && p[1] == '>') {
    p += 2;
    if (consume('(')) {
      result = type();
      if (peek('{')) resAttr = dict();
      expect(')');
    } else {
      result = type();
    }
  }
  DictionaryAttr attrs;
  if (consumeWord("attributes")) attrs = dict();
  auto fty = LL::LLVMFunctionType::get(result, argTypes, false);
  b.setInsertionPointToEnd(m.getBody());
  LL::LLVMFuncOp fn;
  std::unique_ptr<FuncProto> &proto = funcProtos[{attrs ? attrs : noAttrs, unsigned(link)}];
  if (proto) {
    LL::LLVMFuncOp::Properties pr = proto->props;
    pr.sym_name = StringAttr::get(ctx, name);
    pr.function_type = TypeAttr::get(fty);
    fn = cast<LL::LLVMFuncOp>(make<LL::LLVMFuncOp>(TypeRange(), ValueRange(), pr, {}, proto->discardable, 1));
    fn->setLoc(at);
  } else {
    fn = LL::LLVMFuncOp::create(b, at, name, fty, link);
    fn.setUnnamedAddr(LL::UnnamedAddr::None);  // as the parser sets it
    if (attrs)
      for (NamedAttribute na : attrs) fn->setAttr(na.getName(), na.getValue());
    proto = std::make_unique<FuncProto>(FuncProto{fn.getProperties(), fn->getDiscardableAttrDictionary()});
  }
  if (anyArgAttr) {
    fn.setAllArgAttrs(argAttrs);
    for (DictionaryAttr d : argAttrs) goOps |= d.contains("go.noescape");
  }
  if (resAttr) fn.setResAttrsAttr(ArrayAttr::get(ctx, {resAttr}));
  wide = false;
  for (Type t : argTypes) noteType(t);
  if (peek('{')) {
    if (!named && !args.empty()) fail("unnamed arguments with a body");
    ++p;
    if (threads > 1) {
      Body bd{fn, nullptr, nullptr, 0, nullptr, {}, {}, wide};
      wide = false;  // readBodies lists the function
      bd.args.assign(args.begin(), args.end());
      bd.argLocs.assign(argLocs.begin(), argLocs.end());
      skipBody(bd);
      bodies.push_back(std::move(bd));
    } else {
      funcBody(fn, args, argLocs);
    }
    if (wide && lean) lean->wide.push_back(fn);
  } else if (named) {
    fail("named arguments without a body");
  }
  fn->setLoc(trailingLoc(fn.getLoc()));
  b.setInsertionPointToEnd(m.getBody());
}

void Reader::global(ModuleOp m, Location at) {
  LL::Linkage link = linkage();
  std::optional<LL::UnnamedAddr> ua;
  if (consumeWord("unnamed_addr")) ua = LL::UnnamedAddr::Global;
  else if (consumeWord("local_unnamed_addr")) ua = LL::UnnamedAddr::Local;
  if (consumeWord("thread_local") || consumeWord("dso_local") || consumeWord("hidden") ||
      consumeWord("externally_initialized"))
    fail("global keyword");
  bool constant = consumeWord("constant");
  StringRef name = symName();
  expect('(');
  Attribute value;
  if (!peek(')')) {
    if (!peek('"')) fail("global value");
    value = parsedAttr(rawString());
  }
  expect(')');
  DictionaryAttr attrs;
  std::optional<StringRef> init;
  if (peek('{')) {
    StringRef d = balanced();
    // The go.init string comes last and is different in every global: apart
    // from it, the attributes are a few texts that repeat. An unescaped quote
    // cannot be inside another string, so the text found is the attribute.
    if (size_t at = lean ? d.find(goInitText) : StringRef::npos; at != StringRef::npos && d.ends_with("\"}")) {
      init = d.slice(at + goInitText.size(), d.size() - 2);
      if (init->contains('"') || init->contains('\\')) init = std::nullopt;
      else attrs = attrsWithoutInit(d.take_front(at));
    }
    if (!attrs) {
      attrs = dyn_cast<DictionaryAttr>(parsedAttr(d));
      if (!attrs) fail("expected a dictionary");
    }
  }
  Type t;
  if (consume(':')) t = type();
  else if (auto s = dyn_cast_or_null<StringAttr>(value))
    t = LL::LLVMArrayType::get(IntegerType::get(ctx, 8), unsigned(s.getValue().size()));
  else
    fail("global without a type");
  b.setInsertionPointToEnd(m.getBody());
  LL::GlobalOp::Properties pr{};
  pr.global_type = TypeAttr::get(t);
  if (constant) pr.constant = UnitAttr::get(ctx);
  pr.linkage = LL::LinkageAttr::get(ctx, link);
  pr.sym_name = StringAttr::get(ctx, name);
  pr.unnamed_addr = LL::UnnamedAddrAttr::get(ctx, ua ? *ua : LL::UnnamedAddr::None);  // the parser always sets it
  pr.value = value;
  auto g = cast<LL::GlobalOp>(b.insert(Operation::create(at, globalName, TypeRange(), ValueRange(), noAttrs,
                                                         OpaqueProperties(&pr), BlockRange(), 1)));
  if (attrs)
    for (NamedAttribute na : attrs) {
      if (lean && na.getName() == goInit && isa<StringAttr>(na.getValue()))
        init = cast<StringAttr>(na.getValue()).getValue();
      else
        g->setAttr(na.getName(), na.getValue());
    }
  if (init) lean->inits[g] = *init;
  if (peek('{')) {
    ++p;
    region(g.getInitializerRegion(), {}, {});
  }
  g->setLoc(trailingLoc(g.getLoc()));
  b.setInsertionPointToEnd(m.getBody());
}

// The body after its '{', to the matching '}'.
void Reader::region(Region &r, ArrayRef<std::pair<StringRef, Type>> entryArgs, ArrayRef<Location> argLocs) {
  for (auto &t : numberedValues) t.clear();
  numberedBlocks.clear();
  if (!values.empty()) values.clear();
  if (!blocks.empty()) blocks.clear();
  pendingBlocks.clear();
  Block *entry = new Block();
  r.push_back(entry);
  for (size_t i = 0; i < entryArgs.size(); i++)
    def(entryArgs[i].first, entry->addArgument(entryArgs[i].second, argLocs[i]));
  b.setInsertionPointToEnd(entry);
  bool first = true;
  for (;;) {
    skipSpace();
    if (p >= end) fail("unterminated region");
    if (*p == '}') {
      ++p;
      break;
    }
    if (*p == '^') {
      Block *&blk = blockSlot(sigilName('^'));
      if (first && entry->empty() && entryArgs.empty() && !blk) {
        blk = entry;  // a labeled entry block
      } else {
        if (!blk) {
          blk = new Block();
        } else {
          auto it = llvm::find(pendingBlocks, blk);
          if (it == pendingBlocks.end()) fail("block redefined");
          pendingBlocks.erase(it);
        }
        r.push_back(blk);
      }
      if (consume('(')) {
        do {
          skipSpace();
          Location al = lean ? Location(leanArgLoc) : here(p);
          StringRef an = sigilName('%');
          expect(':');
          Type t = type();
          if (peek('l')) fail("block argument location");
          def(an, blk->addArgument(t, al));
        } while (consume(','));
        expect(')');
      }
      expect(':');
      b.setInsertionPointToEnd(blk);
      first = false;
      continue;
    }
    first = false;
    operation();
  }
  if (!pendingBlocks.empty()) fail("undefined block");
}

// Integer operations whose properties are flags the text cannot have here.
template <typename OpT>
constexpr bool isIntBin = llvm::is_one_of<OpT, LL::AddOp, LL::SubOp, LL::MulOp, LL::AndOp, LL::OrOp, LL::XOrOp, LL::ShlOp,
                                          LL::LShrOp, LL::AShrOp, LL::SDivOp, LL::UDivOp, LL::SRemOp, LL::URemOp>::value;

// The type at pos in an aggregate type.
Type Reader::elementType(Type t, ArrayRef<int64_t> pos) {
  for (int64_t n : pos) {
    if (auto s = dyn_cast<LL::LLVMStructType>(t); s && n >= 0 && size_t(n) < s.getBody().size()) t = s.getBody()[size_t(n)];
    else if (auto a = dyn_cast<LL::LLVMArrayType>(t); a && n >= 0 && uint64_t(n) < a.getNumElements()) t = a.getElementType();
    else fail("aggregate position");
  }
  return t;
}

static std::optional<LL::ICmpPredicate> icmpPred(StringRef s) { return LL::symbolizeICmpPredicate(s); }

void Reader::operation() {
  skipSpace();
  const char *at = p;
  SmallVector<StringRef, 1> results;
  if (peek('%')) {
    results.push_back(sigilName('%'));
    if (peek(':')) fail("result group");
    while (consume(',')) results.push_back(sigilName('%'));
    expect('=');
  }
  skipSpace();
  at = p;  // custom and generic operations get the location of their name
  unsigned atLine = line, atCol = unsigned(at - lineStart) + 1;
  Location loc0 = unknownLoc;
  Operation *op = nullptr;
  if (peek('"')) {
    op = genericOp(results, at);
  } else {
    StringRef name = bareWord();
    // A placeholder: nearly every operation has a trailing loc(...), so the
    // position location is made only when it has none (below).
    Location loc = unknownLoc;
    auto bin = [&](auto tag) {
      using OpT = decltype(tag);
      Value l = use();
      expect(',');
      Value r = use();
      expect(':');
      Type t = type();
      checkType(l, t);
      checkType(r, t);
      if constexpr (isIntBin<OpT>) return make<OpT>(t, {l, r}, typename OpT::Properties{});
      else return OpT::create(b, loc, l, r).getOperation();
    };
    auto cast = [&](auto tag) {
      using OpT = decltype(tag);
      Value v = use();
      expect(':');
      checkType(v, type());
      expectWord("to");
      Type t = type();
      return make<OpT>(t, v, typename OpT::Properties{});
    };
    auto fun = [&](auto tag) {
      using OpT = decltype(tag);
      expect('(');
      SmallVector<Value> as;
      if (!consume(')')) {
        do as.push_back(use());
        while (consume(','));
        expect(')');
      }
      expect(':');
      expect('(');
      for (size_t i = 0; i < as.size(); i++) {
        if (i) expect(',');
        checkType(as[i], type());
      }
      expect(')');
      skipSpace();
      if (!(p + 1 < end && p[0] == '-' && p[1] == '>')) fail("expected ->");
      p += 2;
      Type rt = type();
      return OpT::create(b, loc, rt, as).getOperation();
    };
    if (name == "llvm.mlir.constant") {
      expect('(');
      Attribute v;
      skipSpace();
      const char *vs = p;
      if (consumeWord("true") || consumeWord("false")) {
        bool tv = *vs == 't';
        expect(')');
        expect(':');
        Type t = type();
        if (t != IntegerType::get(ctx, 1)) fail("bool constant type");
        v = BoolAttr::get(ctx, tv);
        op = make<LL::ConstantOp>(t, {}, LL::ConstantOp::Properties{v});
      } else if (p < end && (isdigit(*p) || *p == '-') && !(p[0] == '0' && p + 1 < end && p[1] == 'x')) {
        int64_t n = integer();
        if (peek('.') || peek('e')) fail("float constant");
        expect(':');
        Type at2 = type();
        expect(')');
        expect(':');
        Type t = type();
        auto it = dyn_cast<IntegerType>(at2);
        if (!it || at2 != t) fail("constant type");
        if (IntegerAttr a = intAttr(t, n)) {
          op = make<LL::ConstantOp>(t, {}, LL::ConstantOp::Properties{a});
        } else {
          APInt ap(64, uint64_t(n), true);
          if (it.getWidth() < 64) {
            if (!ap.isSignedIntN(it.getWidth()) && !ap.isIntN(it.getWidth())) fail("constant width");
            ap = ap.trunc(it.getWidth());
          } else if (it.getWidth() > 64) {
            ap = ap.sext(it.getWidth());
          }
          op = make<LL::ConstantOp>(t, {}, LL::ConstantOp::Properties{IntegerAttr::get(t, ap)});
        }
      } else {
        p = vs - 1;  // back to '('
        StringRef inner = balanced();
        StringRef a = inner.drop_front().drop_back();
        expect(':');
        Type t = type();
        op = LL::ConstantOp::create(b, loc, t, parsedAttr(a.trim()));
      }
    } else if (name == "llvm.call") {
      skipSpace();
      Value fp;
      StringRef callee;
      if (peek('%')) fp = use();
      else callee = symName();
      expect('(');
      SmallVector<Value> as;
      if (!consume(')')) {
        do as.push_back(use());
        while (consume(','));
        expect(')');
      }
      DictionaryAttr attrs;
      if (peek('{')) attrs = dict();
      expect(':');
      if (fp) {
        checkType(fp, type());
        expect(',');
      }
      expect('(');
      SmallVector<Type> ats;
      for (size_t i = 0; i < as.size(); i++) {
        if (i) expect(',');
        ats.push_back(type());
        checkType(as[i], ats.back());
      }
      expect(')');
      skipSpace();
      if (!(p + 1 < end && p[0] == '-' && p[1] == '>')) fail("expected ->");
      p += 2;
      SmallVector<Type, 1> rts;
      if (consume('(')) {
        if (!consume(')')) fail("call results");
      } else {
        rts.push_back(type());
      }
      if ((rts.empty()) != results.empty()) fail("call result count");
      LL::CallOp c;
      if (fp) {
        SmallVector<Value> ops{fp};
        ops.append(as.begin(), as.end());
        auto fty = LL::LLVMFunctionType::get(rts.empty() ? Type(LL::LLVMVoidType::get(ctx)) : rts[0], ats, false);
        c = LL::CallOp::create(b, loc, fty, ops);
      } else {
        LL::CallOp::Properties pr = callProps();
        pr.callee = symRef(callee);
        pr.operandSegmentSizes = {int32_t(as.size()), 0};
        c = llvm::cast<LL::CallOp>(make<LL::CallOp>(rts, as, pr));
      }
      if (attrs)
        for (NamedAttribute na : attrs) {
          if (na.getName() != "no_inline" || !isa<UnitAttr>(na.getValue())) fail("call attribute");
          c.getProperties().no_inline = llvm::cast<UnitAttr>(na.getValue());
        }
      op = c;
    } else if (name == "llvm.insertvalue") {
      Value v = use();
      expect(',');
      Value c = use();
      expect('[');
      SmallVector<int64_t> pos;
      do pos.push_back(integer());
      while (consume(','));
      expect(']');
      expect(':');
      checkType(c, type());
      op = make<LL::InsertValueOp>(c.getType(), {c, v}, LL::InsertValueOp::Properties{position(pos)});
    } else if (name == "llvm.extractvalue") {
      Value c = use();
      expect('[');
      SmallVector<int64_t> pos;
      do pos.push_back(integer());
      while (consume(','));
      expect(']');
      expect(':');
      checkType(c, type());
      op = make<LL::ExtractValueOp>(elementType(c.getType(), pos), c, LL::ExtractValueOp::Properties{position(pos)});
    } else if (name == "llvm.cond_br") {
      Value c = use();
      std::optional<std::pair<uint32_t, uint32_t>> w;
      if (consumeWord("weights")) {
        expect('(');
        expect('[');
        int64_t a = integer();
        expect(',');
        int64_t bb = integer();
        expect(']');
        expect(')');
        w = {uint32_t(a), uint32_t(bb)};
      }
      expect(',');
      Block *t = blockRef();
      SmallVector<Value> to = succOperands();
      expect(',');
      Block *f = blockRef();
      SmallVector<Value> fo = succOperands();
      if (w) {
        op = LL::CondBrOp::create(b, loc, c, t, to, f, fo, w);
      } else {
        LL::CondBrOp::Properties pr{};
        pr.operandSegmentSizes = {1, int32_t(to.size()), int32_t(fo.size())};
        SmallVector<Value> os{c};
        os.append(to.begin(), to.end());
        os.append(fo.begin(), fo.end());
        op = make<LL::CondBrOp>(TypeRange(), os, pr, {t, f});
      }
      loopAnnotation(op);
    } else if (name == "llvm.br") {
      Block *d = blockRef();
      SmallVector<Value> os = succOperands();
      op = make<LL::BrOp>(TypeRange(), os, LL::BrOp::Properties{}, d);
      loopAnnotation(op);
    } else if (name == "llvm.icmp" || name == "llvm.fcmp") {
      StringRef ps = rawString().drop_front().drop_back();
      Value l = use();
      expect(',');
      Value r = use();
      expect(':');
      Type t = type();
      checkType(l, t);
      checkType(r, t);
      if (name == "llvm.icmp") {
        auto pr = icmpPred(ps);
        if (!pr) fail("icmp predicate");
        if (!isa<IntegerType, LL::LLVMPointerType>(t)) fail("icmp type");
        LL::ICmpPredicateAttr &pa = predicates[size_t(*pr)];
        if (!pa) pa = LL::ICmpPredicateAttr::get(ctx, *pr);
        op = make<LL::ICmpOp>(i1, {l, r}, LL::ICmpOp::Properties{pa});
      } else {
        auto pr = LL::symbolizeFCmpPredicate(ps);
        if (!pr) fail("fcmp predicate");
        op = LL::FCmpOp::create(b, loc, *pr, l, r);
      }
    } else if (name == "llvm.load") {
      bool vol = consumeWord("volatile");
      Value a = use();
      LL::AtomicOrdering ord = LL::AtomicOrdering::not_atomic;
      if (consumeWord("atomic")) {
        if (consumeWord("syncscope")) fail("syncscope");
        auto o = LL::symbolizeAtomicOrdering(bareWord());
        if (!o) fail("atomic ordering");
        ord = *o;
      }
      unsigned align = 0;
      bool unsafe = false;
      if (peek('{')) {
        for (NamedAttribute na : dict()) {
          if (na.getName() == "alignment") {
            auto ia = dyn_cast<IntegerAttr>(na.getValue());
            if (!ia || ia.getType() != IntegerType::get(ctx, 64)) fail("alignment");
            align = unsigned(ia.getInt());
          } else if (na.getName() == "go.unsafe" && isa<UnitAttr>(na.getValue())) {
            unsafe = true;
          } else {
            fail("load attribute");
          }
        }
      }
      expect(':');
      checkType(a, type());
      skipSpace();
      if (!(p + 1 < end && p[0] == '-' && p[1] == '>')) fail("expected ->");
      p += 2;
      Type t = type();
      LL::LoadOp::Properties pr{};
      if (align) pr.alignment = IntegerAttr::get(i64, align);
      if (vol) pr.volatile_ = UnitAttr::get(ctx);
      pr.ordering = ordering(ord);
      op = make<LL::LoadOp>(t, a, pr, {}, unsafe ? unsafeAttrs() : noAttrs);
    } else if (name == "llvm.store") {
      bool vol = consumeWord("volatile");
      Value v = use();
      expect(',');
      Value a = use();
      LL::AtomicOrdering ord = LL::AtomicOrdering::not_atomic;
      if (consumeWord("atomic")) {
        if (consumeWord("syncscope")) fail("syncscope");
        auto o = LL::symbolizeAtomicOrdering(bareWord());
        if (!o) fail("atomic ordering");
        ord = *o;
      }
      unsigned align = 0;
      bool unsafe = false;
      if (peek('{')) {
        for (NamedAttribute na : dict()) {
          if (na.getName() == "alignment") {
            auto ia = dyn_cast<IntegerAttr>(na.getValue());
            if (!ia || ia.getType() != IntegerType::get(ctx, 64)) fail("alignment");
            align = unsigned(ia.getInt());
          } else if (na.getName() == "go.unsafe" && isa<UnitAttr>(na.getValue())) {
            unsafe = true;
          } else {
            fail("store attribute");
          }
        }
      }
      expect(':');
      checkType(v, type());
      expect(',');
      checkType(a, type());
      LL::StoreOp::Properties pr{};
      if (align) pr.alignment = IntegerAttr::get(i64, align);
      if (vol) pr.volatile_ = UnitAttr::get(ctx);
      pr.ordering = ordering(ord);
      op = make<LL::StoreOp>(TypeRange(), {v, a}, pr, {}, unsafe ? unsafeAttrs() : noAttrs);
    } else if (name == "llvm.getelementptr") {
      LL::GEPNoWrapFlags flags = LL::GEPNoWrapFlags::none;
      if (consumeWord("inbounds")) flags = LL::GEPNoWrapFlags::inbounds;
      skipSpace();
      if (!peek('%')) fail("gep flags");
      Value base = use();
      expect('[');
      SmallVector<int32_t> idx;
      SmallVector<Value> dyn{base};
      do {
        skipSpace();
        if (peek('%')) {
          Value v = use();
          idx.push_back(LL::GEPOp::kDynamicIndex);
          dyn.push_back(v);
        } else {
          int64_t n = integer();
          if (n <= INT32_MIN || n > INT32_MAX) fail("gep index");
          idx.push_back(int32_t(n));
        }
      } while (consume(','));
      expect(']');
      expect(':');
      expect('(');
      checkType(base, type());
      for (Value v : ArrayRef(dyn).drop_front()) {
        expect(',');
        checkType(v, type());
      }
      expect(')');
      skipSpace();
      if (!(p + 1 < end && p[0] == '-' && p[1] == '>')) fail("expected ->");
      p += 2;
      Type rt = type();
      expect(',');
      Type et = type();
      LL::GEPOp::Properties pr{};
      pr.elem_type = typeAttr(et);
      pr.rawConstantIndices = gepIndices(idx);
      pr.noWrapFlags = flags;
      op = make<LL::GEPOp>(rt, dyn, pr);
    } else if (name == "llvm.mlir.addressof") {
      StringRef g = symName();
      expect(':');
      Type t = type();
      op = make<LL::AddressOfOp>(t, {}, LL::AddressOfOp::Properties{symRef(g)});
    } else if (name == "llvm.mlir.zero") {
      expect(':');
      op = make<LL::ZeroOp>(type(), {});
    } else if (name == "llvm.mlir.undef") {
      expect(':');
      op = make<LL::UndefOp>(type(), {});
    } else if (name == "llvm.unreachable") {
      op = make<LL::UnreachableOp>(TypeRange(), {});
    } else if (name == "llvm.return") {
      SmallVector<Value, 1> vs;
      skipSpace();
      if (peek('%')) {
        vs.push_back(use());
        expect(':');
        checkType(vs[0], type());
      }
      op = make<LL::ReturnOp>(TypeRange(), vs);
    } else if (name == "llvm.select") {
      Value c = use();
      expect(',');
      Value t = use();
      expect(',');
      Value f = use();
      expect(':');
      checkType(c, type());
      expect(',');
      Type ty = type();
      checkType(t, ty);
      checkType(f, ty);
      op = LL::SelectOp::create(b, loc, c, t, f);
    } else if (name == "llvm.alloca") {
      if (consumeWord("inalloca")) fail("inalloca");
      Value n = use();
      expectWord("x");
      Type et = type();
      unsigned align = 0;
      if (peek('{')) {
        for (NamedAttribute na : dict()) {
          auto ia = dyn_cast<IntegerAttr>(na.getValue());
          if (na.getName() != "alignment" || !ia || ia.getType() != IntegerType::get(ctx, 64))
            fail("alloca attribute");
          align = unsigned(ia.getInt());
        }
      }
      expect(':');
      expect('(');
      checkType(n, type());
      expect(')');
      skipSpace();
      if (!(p + 1 < end && p[0] == '-' && p[1] == '>')) fail("expected ->");
      p += 2;
      Type rt = type();
      op = LL::AllocaOp::create(b, loc, rt, et, n, align);
    } else if (name == "llvm.add") op = bin(LL::AddOp());
    else if (name == "llvm.sub") op = bin(LL::SubOp());
    else if (name == "llvm.mul") op = bin(LL::MulOp());
    else if (name == "llvm.and") op = bin(LL::AndOp());
    else if (name == "llvm.or") op = bin(LL::OrOp());
    else if (name == "llvm.xor") op = bin(LL::XOrOp());
    else if (name == "llvm.shl") op = bin(LL::ShlOp());
    else if (name == "llvm.lshr") op = bin(LL::LShrOp());
    else if (name == "llvm.ashr") op = bin(LL::AShrOp());
    else if (name == "llvm.sdiv") op = bin(LL::SDivOp());
    else if (name == "llvm.udiv") op = bin(LL::UDivOp());
    else if (name == "llvm.srem") op = bin(LL::SRemOp());
    else if (name == "llvm.urem") op = bin(LL::URemOp());
    else if (name == "llvm.fadd") op = bin(LL::FAddOp());
    else if (name == "llvm.fsub") op = bin(LL::FSubOp());
    else if (name == "llvm.fmul") op = bin(LL::FMulOp());
    else if (name == "llvm.fdiv") op = bin(LL::FDivOp());
    else if (name == "llvm.zext") op = cast(LL::ZExtOp());
    else if (name == "llvm.sext") op = cast(LL::SExtOp());
    else if (name == "llvm.trunc") op = cast(LL::TruncOp());
    else if (name == "llvm.ptrtoint") op = cast(LL::PtrToIntOp());
    else if (name == "llvm.inttoptr") op = cast(LL::IntToPtrOp());
    else if (name == "llvm.addrspacecast") op = cast(LL::AddrSpaceCastOp());
    else if (name == "llvm.sitofp") op = cast(LL::SIToFPOp());
    else if (name == "llvm.uitofp") op = cast(LL::UIToFPOp());
    else if (name == "llvm.fptrunc") op = cast(LL::FPTruncOp());
    else if (name == "llvm.fpext") op = cast(LL::FPExtOp());
    else if (name == "llvm.bitcast") op = cast(LL::BitcastOp());
    else if (name == "llvm.fneg") {
      Value v = use();
      expect(':');
      checkType(v, type());
      op = LL::FNegOp::create(b, loc, v);
    } else if (name == "llvm.intr.fma") op = fun(LL::FMAOp());
    else if (name == "llvm.intr.minimum") op = fun(LL::MinimumOp());
    else if (name == "llvm.intr.maximum") op = fun(LL::MaximumOp());
    else if (name == "llvm.call_intrinsic") {
      StringRef in = rawString();
      if (in.contains('\\')) fail("escaped intrinsic name");
      expect('(');
      SmallVector<Value> as;
      if (!consume(')')) {
        do as.push_back(use());
        while (consume(','));
        expect(')');
      }
      expect(':');
      expect('(');
      for (size_t i = 0; i < as.size(); i++) {
        if (i) expect(',');
        checkType(as[i], type());
      }
      expect(')');
      skipSpace();
      if (!(p + 1 < end && p[0] == '-' && p[1] == '>')) fail("expected ->");
      p += 2;
      SmallVector<Type, 1> rts;
      if (consume('(')) {
        if (!consume(')')) fail("intrinsic results");
      } else {
        rts.push_back(type());
      }
      StringAttr ia = StringAttr::get(ctx, in.drop_front().drop_back());
      op = rts.empty() ? LL::CallIntrinsicOp::create(b, loc, ia, as)
                       : LL::CallIntrinsicOp::create(b, loc, rts[0], ia, as);
    } else if (name == "llvm.atomicrmw") {
      if (consumeWord("volatile")) fail("volatile atomicrmw");
      auto bo = LL::symbolizeAtomicBinOp(bareWord());
      if (!bo) fail("atomicrmw op");
      Value a = use();
      expect(',');
      Value v = use();
      auto ord = LL::symbolizeAtomicOrdering(bareWord());
      if (!ord) fail("atomic ordering");
      expect(':');
      checkType(a, type());
      expect(',');
      checkType(v, type());
      op = LL::AtomicRMWOp::create(b, loc, *bo, a, v, *ord);
    } else if (name == "llvm.cmpxchg") {
      if (consumeWord("weak") || consumeWord("volatile")) fail("cmpxchg kind");
      Value a = use();
      expect(',');
      Value c = use();
      expect(',');
      Value v = use();
      auto so = LL::symbolizeAtomicOrdering(bareWord());
      auto fo = LL::symbolizeAtomicOrdering(bareWord());
      if (!so || !fo) fail("atomic ordering");
      expect(':');
      checkType(a, type());
      expect(',');
      Type t = type();
      checkType(c, t);
      checkType(v, t);
      op = LL::AtomicCmpXchgOp::create(b, loc, a, c, v, *so, *fo);
#ifdef MARMOT_GO_DIALECT
    } else if (name.starts_with("go.")) {
      op = goOperation(name);
#endif
    } else {
      fail("operation " + name.str());
    }
  }
  if (!op) fail("operation");
  if (op->getNumResults() != results.size()) fail("result count");
  for (size_t i = 0; i < results.size(); i++) {
    def(results[i], op->getResult(unsigned(i)));
    noteType(op->getResult(unsigned(i)).getType());
  }
  {
    skipSpace();
    if (p + 3 < end && StringRef(p, 4) == "loc(") op->setLoc(trailingLoc(loc0));
    else op->setLoc(lean ? Location(leanLoc) : Location(FileLineColLoc::get(file, atLine, atCol)));
  }
}

#ifdef MARMOT_GO_DIALECT
Operation *Reader::goOperation(StringRef name) {
  if (!goLoaded) {
    ctx->getOrLoadDialect<go::GoDialect>();
    goLoaded = true;
  }
  goOps = true;
  otherRefs = true;
  name = name.drop_front(3);
  auto none = [&](auto tag, ArrayRef<Value> operands = {}) {
    return make<decltype(tag)>(TypeRange(), operands);
  };
  if (name == "nil_check") return none(go::NilCheckOp(), use());
  if (name == "go") return none(go::GoOp(), use());
  if (name == "panic") return none(go::PanicOp(), use());
  if (name == "run_defers") return none(go::RunDefersOp());
  if (name == "recover") return make<go::RecoverOp>(go::ifaceType(ctx), {});
  if (name == "defer") {
    Value fn = use();
    go::DeferOp::Properties pr{};
    pr.wrapped = flag("wrapped");
    return make<go::DeferOp>(TypeRange(), fn, pr);
  }
  if (name == "defer_frame") {
    Block *normal = blockRef();
    expect(',');
    Block *recover = blockRef();
    go::DeferFrameOp::Properties pr{};
    pr.norecover = flag("norecover");
    return make<go::DeferFrameOp>(TypeRange(), {}, pr, {normal, recover});
  }
  if (name == "bounds_check") {
    Value i = use();
    expect(',');
    Value n = use();
    go::BoundsCheckOp::Properties pr{};
    pr.unsigned_index = flag("unsigned");
    expect(':');
    Type t = type();
    checkType(i, t);
    checkType(n, t);
    return make<go::BoundsCheckOp>(TypeRange(), {i, n}, pr);
  }
  if (name == "index") {
    Value base = use();
    expect('[');
    Value i = use();
    expect(']');
    expectWord("len");
    Value n = use();
    expect(',');
    go::IndexOp::Properties pr{};
    pr.elem_type = typeAttr(type());
    pr.unsigned_index = flag("unsigned");
    pr.nocheck = flag("nocheck");
    expect(':');
    Type t = type();
    checkType(i, t);
    checkType(n, t);
    return make<go::IndexOp>(ptrTy, {base, i, n}, pr);
  }
  if (name == "slice") {
    SmallVector<Value, 5> vs{use()};
    expect('[');
    vs.push_back(use());
    expect(':');
    vs.push_back(use());
    if (consume(':')) vs.push_back(use());
    expect(']');
    expectWord("cap");
    vs.push_back(use());
    expect(',');
    go::SliceOp::Properties pr{};
    pr.elem_type = typeAttr(type());
    pr.len_bound = flag("len_bound");
    pr.unsigned_index = flag("unsigned");
    expect(':');
    Type t = type();
    for (Value v : ArrayRef<Value>(vs).drop_front()) checkType(v, t);
    arrow();
    return make<go::SliceOp>(type(), vs, pr);
  }
  if (name == "new") {
    go::NewOp::Properties pr{};
    pr.desc = symRef(symName());
    expect(',');
    pr.elem_type = typeAttr(type());
    pr.stack = flag("stack");
    return make<go::NewOp>(ptrTy, {}, pr);
  }
  if (name == "make_slice") {
    go::MakeSliceOp::Properties pr{};
    pr.desc = symRef(symName());
    expect(',');
    pr.elem_type = typeAttr(type());
    expect('(');
    Value len = use();
    expect(',');
    Value cap = use();
    expect(')');
    pr.stack = flag("stack");
    expect(':');
    Type t = type();
    checkType(len, t);
    checkType(cap, t);
    return make<go::MakeSliceOp>(LL::LLVMStructType::getLiteral(ctx, {ptrTy, t, t}), {len, cap}, pr);
  }
  if (name == "make_closure") {
    go::MakeClosureOp::Properties pr{};
    pr.fn = symRef(symName());
    SmallVector<Value> captures = operandList();
    expect(',');
    pr.desc = symRef(symName());
    pr.stack = flag("stack");
    return make<go::MakeClosureOp>(functionalType(captures), captures, pr);
  }
  if (name == "box") {
    go::BoxOp::Properties pr{};
    pr.desc = symRef(symName());
    expect(',');
    Value v = use();
    pr.stack = flag("stack");
    expect(':');
    checkType(v, type());
    return make<go::BoxOp>(ptrTy, v, pr);
  }
  if (name == "make_iface") {
    go::MakeIfaceOp::Properties pr{};
    pr.tab = symRef(symName());
    expect(',');
    return make<go::MakeIfaceOp>(go::ifaceType(ctx), use(), pr);
  }
  if (name == "iface_call") {
    SmallVector<Value> vs{use()};
    expect('[');
    go::IfaceCallOp::Properties pr{};
    pr.method = b.getI64IntegerAttr(integer());
    expect(']');
    SmallVector<Value> args = operandList();
    SmallVector<Type, 1> results = functionalType(args);
    vs.append(args);
    return make<go::IfaceCallOp>(results, vs, pr);
  }
  if (name == "type_assert") {
    Value x = use();
    expect(',');
    go::TypeAssertOp::Properties pr{};
    pr.src = symRef(symName());
    arrow();
    pr.desc = symRef(symName());
    pr.from_iface = flag("from_iface");
    pr.to_iface = flag("to_iface");
    pr.to_any = flag("to_any");
    pr.commaok = flag("commaok");
    SmallVector<Type, 2> ts{pr.to_iface || pr.to_any ? Type(go::ifaceType(ctx)) : ptrTy};
    if (pr.commaok) ts.push_back(i1);
    return make<go::TypeAssertOp>(ts, x, pr);
  }
  if (name == "str_concat") {
    SmallVector<Value> parts;
    do parts.push_back(use());
    while (consume(','));
    return make<go::StrConcatOp>(go::stringType(ctx), parts);
  }
  if (name == "str_to_bytes") return make<go::StrToBytesOp>(go::sliceType(ctx), use());
  if (name == "bytes_to_str") {
    Value v = use();
    go::BytesToStrOp::Properties pr{};
    pr.nocopy = flag("nocopy");
    return make<go::BytesToStrOp>(go::stringType(ctx), v, pr);
  }
  if (name == "make_map") {
    go::MakeMapOp::Properties pr{};
    pr.desc = symRef(symName());
    expect(',');
    return make<go::MakeMapOp>(ptrTy, use(), pr);
  }
  if (name == "make_chan") {
    go::MakeChanOp::Properties pr{};
    pr.desc = symRef(symName());
    expect(',');
    return make<go::MakeChanOp>(ptrTy, use(), pr);
  }
  if (name == "map_lookup" || name == "map_update" || name == "map_delete") {
    Value m = use();
    expect('[');
    Value k = use();
    expect(']');
    if (name == "map_update") {
      expect('=');
      Value v = use();
      expect(',');
      go::MapUpdateOp::Properties pr{};
      pr.desc = symRef(symName());
      expect(':');
      checkType(k, type());
      expect(',');
      checkType(v, type());
      return make<go::MapUpdateOp>(TypeRange(), {m, k, v}, pr);
    }
    expect(',');
    FlatSymbolRefAttr desc = symRef(symName());
    if (name == "map_delete") {
      go::MapDeleteOp::Properties pr{};
      pr.desc = desc;
      expect(':');
      checkType(k, type());
      return make<go::MapDeleteOp>(TypeRange(), {m, k}, pr);
    }
    go::MapLookupOp::Properties pr{};
    pr.desc = desc;
    pr.commaok = flag("commaok");
    expect(':');
    checkType(k, type());
    arrow();
    SmallVector<Type, 2> ts{type()};
    pr.value_type = typeAttr(ts[0]);
    if (pr.commaok) ts.push_back(i1);
    return make<go::MapLookupOp>(ts, {m, k}, pr);
  }
  if (name == "chan_send") {
    Value c = use();
    expect(',');
    Value v = use();
    expect(':');
    checkType(v, type());
    return make<go::ChanSendOp>(TypeRange(), {c, v});
  }
  if (name == "chan_recv") {
    Value c = use();
    go::ChanRecvOp::Properties pr{};
    pr.commaok = flag("commaok");
    expect(':');
    SmallVector<Type, 2> ts{type()};
    pr.value_type = typeAttr(ts[0]);
    if (pr.commaok) ts.push_back(i1);
    return make<go::ChanRecvOp>(ts, c, pr);
  }
  fail("operation go." + name.str());
}
#endif

// "name"(operands) <{properties}> {attributes} : (types) -> (types)
Operation *Reader::genericOp(SmallVectorImpl<StringRef> &results, const char *at) {
  StringRef qn = rawString();
  if (qn.contains('\\')) fail("escaped operation name");
  StringRef name = qn.drop_front().drop_back();
  auto rn = RegisteredOperationName::lookup(name, ctx);
  if (!rn) fail("unregistered operation " + name.str());
  OperationState st(here(at), *rn);
  expect('(');
  if (!consume(')')) {
    do st.operands.push_back(use());
    while (consume(','));
    expect(')');
  }
  if (peek('[') || peek('(')) fail("generic successors or regions");
  skipSpace();
  if (p + 1 < end && p[0] == '<' && p[1] == '{') {
    ++p;  // '<'
    DictionaryAttr props = dict();
    expect('>');
    st.propertiesAttr = props;
  }
  if (peek('{')) st.addAttributes(dict().getValue());
  expect(':');
  expect('(');
  for (size_t i = 0; i < st.operands.size(); i++) {
    if (i) expect(',');
    checkType(st.operands[i], type());
  }
  expect(')');
  skipSpace();
  if (!(p + 1 < end && p[0] == '-' && p[1] == '>')) fail("expected ->");
  p += 2;
  if (consume('(')) {
    if (!consume(')')) {
      do st.types.push_back(type());
      while (consume(','));
      expect(')');
    }
  } else {
    st.types.push_back(type());
  }
  (void)results;
  Operation *op = Operation::create(st);
  if (!op) fail("generic operation");
  if (!name.starts_with("llvm.")) goOps = true;
  otherRefs = true;
  b.insert(op);
  return op;
}

} // namespace

void Reader::skipBody(Body &bd) {
  bd.b = p;
  bd.line = line;
  bd.lineStart = lineStart;
  int depth = 1;
  while (p < end) {
    char c = *p;
    if (c == '\n') {
      ++line;
      lineStart = ++p;
      continue;
    }
    if (c == '"') {
      rawString();
      continue;
    }
    if (c == '/' && p + 1 < end && p[1] == '/') {
      while (p < end && *p != '\n') ++p;
      continue;
    }
    if (c == '{') ++depth;
    if (c == '}' && --depth == 0) {
      bd.e = p;
      ++p;
      return;
    }
    ++p;
  }
  fail("unterminated function body");
}

// Each thread reads a contiguous run of bodies (balanced by text size) with
// its own reader: values, blocks, builder and caches of its own, the alias
// tables of this one. The context is multithreaded meanwhile (types and
// attributes are uniqued from several threads).
void Reader::readBodies() {
  size_t total = 0;
  for (Body &bd : bodies) total += size_t(bd.e - bd.b);
  unsigned n = std::min<unsigned>(threads, unsigned(bodies.size()));
  std::vector<std::pair<size_t, size_t>> ranges;
  size_t at = 0, acc = 0;
  for (unsigned k = 0; k < n; k++) {
    size_t lo = at, goal = total * (k + 1) / n;
    while (at < bodies.size() && (acc < goal || k == n - 1)) {
      acc += size_t(bodies[at].e - bodies[at].b);
      ++at;
    }
    ranges.push_back({lo, at});
  }
  // The threads share ctx: load every dialect first. A dialect loaded
  // lazily from a worker (parseAttribute of {go.unsafe} loads the Go
  // dialect) races with the others, and the backend crashed in
  // getOrLoadDialect on a 12k-line test (threads-dialects.mlir).
  ctx->loadAllAvailableDialects();
  bool threaded = ctx->isMultithreadingEnabled();
  if (!threaded) ctx->enableMultithreading();
  std::vector<std::string> errs(ranges.size());
  std::atomic<bool> inlineSeen{false}, goSeen{false};
  std::mutex refsMu;
  {
    std::vector<std::thread> ts;
    for (size_t k = 0; k < ranges.size(); k++)
      ts.emplace_back([&, k] {
        Reader sub(ctx, StringRef(start, size_t(end - start)), file.getValue());
        sub.parent = this;
        sub.lean = lean;
        sub.leanLoc = leanLoc;
        sub.leanArgLoc = leanArgLoc;
        try {
          for (size_t i = ranges[k].first; i < ranges[k].second; i++) {
            Body &bd = bodies[i];
            sub.p = bd.b;
            sub.end = bd.e + 1;  // the region reader stops at the '}'
            sub.line = bd.line;
            sub.lineStart = bd.lineStart;
            sub.wide = bd.wide;
            sub.funcBody(bd.fn, bd.args, bd.argLocs);
            bd.wide = sub.wide;
          }
        } catch (const Fail &f) {
          errs[k] = f.why;
        }
        if (lean && sub.inlineLoc) inlineSeen = true;
        if (sub.goOps) goSeen = true;
        if (lean) {
          std::lock_guard<std::mutex> l(refsMu);
          giveRefs(sub);
        }
      });
    for (std::thread &t : ts) t.join();
  }
  inlineLoc |= inlineSeen;
  goOps |= goSeen;
  if (lean)
    for (Body &bd : bodies)
      if (bd.wide) lean->wide.push_back(bd.fn);
  if (!threaded) ctx->disableMultithreading();
  for (const std::string &e : errs)
    if (!e.empty()) throw Fail{e};
}

OwningOpRef<ModuleOp> readModule(MLIRContext *ctx, StringRef text, StringRef name, std::string &why,
                                 unsigned threads, Lean *lean) {
  ctx->getOrLoadDialect<LL::LLVMDialect>();
  Reader r(ctx, text, name);
  r.lean = lean;
  r.threads = threads ? threads : 1;
  // Small modules are not worth the threads.
  if (text.size() < (1u << 20)) r.threads = 1;
  try {
    return r.run();
  } catch (const Fail &f) {
    why = f.why;
    return nullptr;
  }
}

} // namespace tier0
} // namespace marmot
