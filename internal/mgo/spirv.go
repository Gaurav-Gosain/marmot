package mgo

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

// A SPIR-V module builder for the Vulkan printer (spirv_kir.go). It writes
// the binary words and, beside them, one line of text per instruction for
// the goldens. Types and constants are made once and found by a key.

type spvID uint32

// spvLit is a literal word operand.
type spvLit uint32

// spvInst is one instruction: its operands are spvID, spvLit or string.
type spvInst struct {
	op     uint16
	result spvID // 0: none
	rtype  spvID // 0: none
	args   []any
}

// spvSection is a list of instructions of one part of the module.
type spvSection []spvInst

func (s *spvSection) add(op uint16, rtype, result spvID, args ...any) {
	*s = append(*s, spvInst{op, result, rtype, args})
}

type spvModule struct {
	bound    spvID
	caps     spvSection
	exts     spvSection
	imports  spvSection
	model    spvSection
	entry    spvSection
	modes    spvSection
	names    spvSection
	decos    spvSection
	globals  spvSection // types, constants and global variables
	funcs    spvSection
	cache    map[string]spvID
	glsl     spvID
	textName map[spvID]string // names for the text form
}

func newSpvModule() *spvModule {
	m := &spvModule{bound: 1, cache: map[string]spvID{}, textName: map[spvID]string{}}
	return m
}

func (m *spvModule) id() spvID {
	m.bound++
	return m.bound - 1
}

// once returns the id of key, made by mk the first time.
func (m *spvModule) once(key string, mk func(id spvID)) spvID {
	if id, ok := m.cache[key]; ok {
		return id
	}
	id := m.id()
	m.cache[key] = id
	mk(id)
	return id
}

func (m *spvModule) name(id spvID, s string) {
	m.names.add(opName, 0, 0, id, s)
	m.textName[id] = s
}

func (m *spvModule) tVoid() spvID {
	return m.once("void", func(id spvID) { m.globals.add(opTypeVoid, 0, id) })
}

func (m *spvModule) tBool() spvID {
	return m.once("bool", func(id spvID) { m.globals.add(opTypeBool, 0, id) })
}

func (m *spvModule) tInt(signed bool) spvID {
	s := spvLit(0)
	if signed {
		s = 1
	}
	return m.once(fmt.Sprint("int", s), func(id spvID) { m.globals.add(opTypeInt, 0, id, spvLit(32), s) })
}

func (m *spvModule) tF32() spvID {
	return m.once("f32", func(id spvID) { m.globals.add(opTypeFloat, 0, id, spvLit(32)) })
}

func (m *spvModule) tVec3u() spvID {
	u := m.tInt(false)
	return m.once("vec3u", func(id spvID) { m.globals.add(opTypeVector, 0, id, u, spvLit(3)) })
}

// scalar is the type of s.
func (m *spvModule) scalar(s kScalar) spvID {
	switch s {
	case kI32:
		return m.tInt(true)
	case kU32:
		return m.tInt(false)
	case kF32:
		return m.tF32()
	case kBool:
		return m.tBool()
	case kU64:
		return m.tU64()
	}
	panic("spirv: no type")
}

// tU64 is the type of a uint64: two 32-bit words in a uvec2, the low word
// first. 64-bit integers (the Int64 capability, shaderInt64) are missing on
// some Vulkan devices and slow on others: on Intel UHD 630 package kmath's
// Sin ran 2.5 times slower with them than WGSL's word pairs on the same GPU.
// spvGen lowers each uint64 operation to word operations (binop64, shift64).
func (m *spvModule) tU64() spvID {
	u := m.tInt(false)
	return m.once("u64", func(id spvID) { m.globals.add(opTypeVector, 0, id, u, spvLit(2)) })
}

// tBool2 is a vector of 2 bools, the result of comparing two uint64 words.
func (m *spvModule) tBool2() spvID {
	b := m.tBool()
	return m.once("bool2", func(id spvID) { m.globals.add(opTypeVector, 0, id, b, spvLit(2)) })
}

// tWords is the struct {low, high or carry} of OpIAddCarry, OpISubBorrow
// and OpUMulExtended.
func (m *spvModule) tWords() spvID {
	u := m.tInt(false)
	return m.once("words", func(id spvID) { m.globals.add(opTypeStruct, 0, id, u, u) })
}

// constU64 is the uint64 constant v.
func (m *spvModule) constU64(v uint64) spvID {
	t := m.tU64()
	lo, hi := m.constU(uint32(v)), m.constU(uint32(v>>32))
	return m.once(fmt.Sprint("u64 ", v), func(id spvID) { m.globals.add(opConstantComposite, t, id, lo, hi) })
}

// typ is the type of t: arrays without a stride (Function and Workgroup
// storage).
func (m *spvModule) typ(t kType) spvID {
	id := m.scalar(t.scalar)
	for i := len(t.dims) - 1; i >= 0; i-- {
		n := m.constU(uint32(t.dims[i]))
		elem := id
		id = m.once(fmt.Sprintf("array %d %d", elem, n), func(a spvID) { m.globals.add(opTypeArray, 0, a, elem, n) })
	}
	return id
}

func (m *spvModule) ptr(class uint32, t spvID) spvID {
	return m.once(fmt.Sprintf("ptr %d %d", class, t), func(id spvID) { m.globals.add(opTypePointer, 0, id, spvLit(class), t) })
}

func (m *spvModule) tFunc(ret spvID, params ...spvID) spvID {
	key := fmt.Sprint("fn ", ret, params)
	return m.once(key, func(id spvID) {
		args := []any{ret}
		for _, p := range params {
			args = append(args, p)
		}
		m.globals.add(opTypeFunction, 0, id, args...)
	})
}

func (m *spvModule) constU(v uint32) spvID {
	t := m.tInt(false)
	return m.once(fmt.Sprint("u ", v), func(id spvID) { m.globals.add(opConstant, t, id, spvLit(v)) })
}

func (m *spvModule) constI(v int32) spvID {
	t := m.tInt(true)
	return m.once(fmt.Sprint("i ", v), func(id spvID) { m.globals.add(opConstant, t, id, spvLit(uint32(v))) })
}

func (m *spvModule) constF(bits uint32) spvID {
	t := m.tF32()
	return m.once(fmt.Sprint("f ", bits), func(id spvID) { m.globals.add(opConstant, t, id, spvLit(bits)) })
}

func (m *spvModule) constBool(v bool) spvID {
	t := m.tBool()
	if v {
		return m.once("true", func(id spvID) { m.globals.add(opConstantTrue, t, id) })
	}
	return m.once("false", func(id spvID) { m.globals.add(opConstantFalse, t, id) })
}

// constOf is the constant of type s with the 32 bits v.
func (m *spvModule) constOf(s kScalar, v uint32) spvID {
	switch s {
	case kI32:
		return m.constI(int32(v))
	case kF32:
		return m.constF(v)
	case kBool:
		return m.constBool(v != 0)
	}
	return m.constU(v)
}

func (m *spvModule) null(t spvID) spvID {
	return m.once(fmt.Sprint("null ", t), func(id spvID) { m.globals.add(opConstantNull, t, id) })
}

// words is the binary module.
func (m *spvModule) words() []uint32 {
	w := []uint32{0x07230203, 0x00010400, 0, uint32(m.bound), 0}
	for _, s := range m.sections() {
		for _, in := range s {
			var ops []uint32
			if in.rtype != 0 {
				ops = append(ops, uint32(in.rtype))
			}
			if in.result != 0 {
				ops = append(ops, uint32(in.result))
			}
			for _, a := range in.args {
				switch a := a.(type) {
				case spvID:
					ops = append(ops, uint32(a))
				case spvLit:
					ops = append(ops, uint32(a))
				case string:
					b := append([]byte(a), 0)
					for len(b)%4 != 0 {
						b = append(b, 0)
					}
					for i := 0; i < len(b); i += 4 {
						ops = append(ops, binary.LittleEndian.Uint32(b[i:]))
					}
				default:
					panic(fmt.Sprintf("spirv: operand %T", a))
				}
			}
			w = append(w, uint32(len(ops)+1)<<16|uint32(in.op))
			w = append(w, ops...)
		}
	}
	return w
}

func (m *spvModule) sections() []spvSection {
	return []spvSection{m.caps, m.exts, m.imports, m.model, m.entry, m.modes, m.names, m.decos, m.globals, m.funcs}
}

// text is the module as one instruction a line, for the goldens.
func (m *spvModule) text() string {
	var b strings.Builder
	id := func(x spvID) string {
		if n, ok := m.textName[x]; ok {
			return "%" + n
		}
		return "%" + strconv.Itoa(int(x))
	}
	for _, s := range m.sections() {
		for _, in := range s {
			if in.op == opLabel || in.op == opFunction || in.op == opFunctionEnd {
				b.WriteString("")
			} else {
				b.WriteString("  ")
			}
			if in.result != 0 {
				b.WriteString(id(in.result) + " = ")
			}
			b.WriteString(spvOpName[in.op])
			if in.rtype != 0 {
				b.WriteString(" " + id(in.rtype))
			}
			for _, a := range in.args {
				switch a := a.(type) {
				case spvID:
					b.WriteString(" " + id(a))
				case spvLit:
					if in.op == opConstant && in.rtype == m.cache["int1"] {
						b.WriteString(" " + strconv.Itoa(int(int32(a)))) // an int32 constant
						break
					}
					b.WriteString(" " + strconv.FormatUint(uint64(a), 10))
				case string:
					b.WriteString(" " + strconv.Quote(a))
				}
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// The opcodes the printer uses.
const (
	opName                  = 5
	opExtension             = 10
	opExtInstImport         = 11
	opExtInst               = 12
	opMemoryModel           = 14
	opEntryPoint            = 15
	opExecutionMode         = 16
	opCapability            = 17
	opTypeVoid              = 19
	opTypeBool              = 20
	opTypeInt               = 21
	opTypeFloat             = 22
	opTypeVector            = 23
	opTypeArray             = 28
	opTypeRuntimeArray      = 29
	opTypeStruct            = 30
	opTypePointer           = 32
	opTypeFunction          = 33
	opConstantTrue          = 41
	opConstantFalse         = 42
	opConstant              = 43
	opConstantComposite     = 44
	opConstantNull          = 46
	opSpecConstant          = 50
	opSpecConstantComposite = 51
	opFunction              = 54
	opFunctionParameter     = 55
	opFunctionEnd           = 56
	opFunctionCall          = 57
	opVariable              = 59
	opLoad                  = 61
	opStore                 = 62
	opAccessChain           = 65
	opDecorate              = 71
	opMemberDecorate        = 72
	opCompositeConstruct    = 80
	opCompositeExtract      = 81
	opConvertFToU           = 109
	opConvertFToS           = 110
	opConvertSToF           = 111
	opConvertUToF           = 112
	opUConvert              = 113
	opSConvert              = 114
	opBitcast               = 124
	opSNegate               = 126
	opFNegate               = 127
	opIAdd                  = 128
	opFAdd                  = 129
	opISub                  = 130
	opFSub                  = 131
	opIMul                  = 132
	opFMul                  = 133
	opUDiv                  = 134
	opSDiv                  = 135
	opFDiv                  = 136
	opUMod                  = 137
	opSRem                  = 138
	opIAddCarry             = 149
	opISubBorrow            = 150
	opUMulExtended          = 151
	opAny                   = 154
	opAll                   = 155
	opLogicalEqual          = 164
	opLogicalNotEqual       = 165
	opLogicalOr             = 166
	opLogicalAnd            = 167
	opLogicalNot            = 168
	opSelect                = 169
	opIEqual                = 170
	opINotEqual             = 171
	opUGreaterThan          = 172
	opSGreaterThan          = 173
	opUGreaterThanEqual     = 174
	opSGreaterThanEqual     = 175
	opULessThan             = 176
	opSLessThan             = 177
	opULessThanEqual        = 178
	opSLessThanEqual        = 179
	opFOrdEqual             = 180
	opFUnordNotEqual        = 183
	opFOrdLessThan          = 184
	opFOrdGreaterThan       = 186
	opFOrdLessThanEqual     = 188
	opFOrdGreaterThanEqual  = 190
	opShiftRightLogical     = 194
	opShiftRightArithmetic  = 195
	opShiftLeftLogical      = 196
	opBitwiseOr             = 197
	opBitwiseXor            = 198
	opBitwiseAnd            = 199
	opNot                   = 200
	opControlBarrier        = 224
	opAtomicLoad            = 227
	opAtomicStore           = 228
	opAtomicExchange        = 229
	opAtomicCompareExchange = 230
	opAtomicIAdd            = 234
	opAtomicSMin            = 236
	opAtomicUMin            = 237
	opAtomicSMax            = 238
	opAtomicUMax            = 239
	opAtomicAnd             = 240
	opAtomicOr              = 241
	opAtomicXor             = 242
	opPhi                   = 245
	opLoopMerge             = 246
	opSelectionMerge        = 247
	opLabel                 = 248
	opBranch                = 249
	opBranchConditional     = 250
	opReturn                = 253
	opReturnValue           = 254
	opUnreachable           = 255
)

var spvOpName = map[uint16]string{
	opName: "OpName", opExtension: "OpExtension", opExtInstImport: "OpExtInstImport", opExtInst: "OpExtInst",
	opMemoryModel: "OpMemoryModel", opEntryPoint: "OpEntryPoint", opExecutionMode: "OpExecutionMode",
	opCapability: "OpCapability", opTypeVoid: "OpTypeVoid", opTypeBool: "OpTypeBool", opTypeInt: "OpTypeInt",
	opTypeFloat: "OpTypeFloat", opTypeVector: "OpTypeVector", opTypeArray: "OpTypeArray",
	opTypeRuntimeArray: "OpTypeRuntimeArray", opTypeStruct: "OpTypeStruct", opTypePointer: "OpTypePointer",
	opTypeFunction: "OpTypeFunction", opConstantTrue: "OpConstantTrue", opConstantFalse: "OpConstantFalse",
	opConstant: "OpConstant", opConstantNull: "OpConstantNull", opSpecConstant: "OpSpecConstant",
	opSpecConstantComposite: "OpSpecConstantComposite", opFunction: "OpFunction",
	opFunctionParameter: "OpFunctionParameter", opFunctionEnd: "OpFunctionEnd", opFunctionCall: "OpFunctionCall",
	opVariable: "OpVariable", opLoad: "OpLoad", opStore: "OpStore", opAccessChain: "OpAccessChain",
	opDecorate: "OpDecorate", opMemberDecorate: "OpMemberDecorate", opCompositeExtract: "OpCompositeExtract",
	opConstantComposite: "OpConstantComposite", opCompositeConstruct: "OpCompositeConstruct",
	opIAddCarry: "OpIAddCarry", opISubBorrow: "OpISubBorrow", opUMulExtended: "OpUMulExtended", opAny: "OpAny", opAll: "OpAll",
	opConvertFToU: "OpConvertFToU", opConvertFToS: "OpConvertFToS", opConvertSToF: "OpConvertSToF",
	opConvertUToF: "OpConvertUToF", opUConvert: "OpUConvert", opSConvert: "OpSConvert", opBitcast: "OpBitcast", opSNegate: "OpSNegate", opFNegate: "OpFNegate",
	opIAdd: "OpIAdd", opFAdd: "OpFAdd", opISub: "OpISub", opFSub: "OpFSub", opIMul: "OpIMul", opFMul: "OpFMul",
	opUDiv: "OpUDiv", opSDiv: "OpSDiv", opFDiv: "OpFDiv", opUMod: "OpUMod", opSRem: "OpSRem",
	opLogicalEqual: "OpLogicalEqual", opLogicalNotEqual: "OpLogicalNotEqual", opLogicalOr: "OpLogicalOr",
	opLogicalAnd: "OpLogicalAnd", opLogicalNot: "OpLogicalNot", opSelect: "OpSelect", opIEqual: "OpIEqual",
	opINotEqual: "OpINotEqual", opUGreaterThan: "OpUGreaterThan", opSGreaterThan: "OpSGreaterThan",
	opUGreaterThanEqual: "OpUGreaterThanEqual", opSGreaterThanEqual: "OpSGreaterThanEqual",
	opULessThan: "OpULessThan", opSLessThan: "OpSLessThan", opULessThanEqual: "OpULessThanEqual",
	opSLessThanEqual: "OpSLessThanEqual", opFOrdEqual: "OpFOrdEqual", opFUnordNotEqual: "OpFUnordNotEqual",
	opFOrdLessThan: "OpFOrdLessThan", opFOrdGreaterThan: "OpFOrdGreaterThan",
	opFOrdLessThanEqual: "OpFOrdLessThanEqual", opFOrdGreaterThanEqual: "OpFOrdGreaterThanEqual",
	opShiftRightLogical: "OpShiftRightLogical", opShiftRightArithmetic: "OpShiftRightArithmetic",
	opShiftLeftLogical: "OpShiftLeftLogical", opBitwiseOr: "OpBitwiseOr", opBitwiseXor: "OpBitwiseXor",
	opBitwiseAnd: "OpBitwiseAnd", opNot: "OpNot", opControlBarrier: "OpControlBarrier",
	opAtomicLoad: "OpAtomicLoad", opAtomicStore: "OpAtomicStore", opAtomicExchange: "OpAtomicExchange",
	opAtomicCompareExchange: "OpAtomicCompareExchange", opAtomicIAdd: "OpAtomicIAdd",
	opAtomicSMin: "OpAtomicSMin", opAtomicUMin: "OpAtomicUMin", opAtomicSMax: "OpAtomicSMax",
	opAtomicUMax: "OpAtomicUMax", opAtomicAnd: "OpAtomicAnd", opAtomicOr: "OpAtomicOr", opAtomicXor: "OpAtomicXor",
	opPhi: "OpPhi", opLoopMerge: "OpLoopMerge", opSelectionMerge: "OpSelectionMerge", opLabel: "OpLabel",
	opBranch: "OpBranch", opBranchConditional: "OpBranchConditional", opReturn: "OpReturn",
	opReturnValue: "OpReturnValue", opUnreachable: "OpUnreachable",
}
