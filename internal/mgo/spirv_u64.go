package mgo

import "go/token"

// The uint64 operations on word pairs (tU64): word 0 is the low word.

func (s *spvGen) word(x spvID, i uint32) spvID {
	return s.op(opCompositeExtract, s.m.tInt(false), x, spvLit(i))
}

func (s *spvGen) pair(lo, hi spvID) spvID {
	return s.op(opCompositeConstruct, s.m.tU64(), lo, hi)
}

// less64 is x < y for uint64 x and y.
func (s *spvGen) less64(x, y spvID) spvID {
	m := s.m
	b := m.tBool()
	xl, xh, yl, yh := s.word(x, 0), s.word(x, 1), s.word(y, 0), s.word(y, 1)
	low := s.op(opLogicalAnd, b, s.op(opIEqual, b, xh, yh), s.op(opULessThan, b, xl, yl))
	return s.op(opLogicalOr, b, s.op(opULessThan, b, xh, yh), low)
}

// binop64 is x op y for uint64 x and y. kir has no uint64 division.
func (s *spvGen) binop64(op token.Token, x, y spvID) (spvID, kType) {
	m := s.m
	u, t, b := m.tInt(false), m.tU64(), m.tBool()
	r := kType{scalar: kU64}
	bt := kType{scalar: kBool}
	field := func(v spvID, i uint32) spvID { return s.op(opCompositeExtract, u, v, spvLit(i)) }
	switch op {
	case token.ADD:
		w := s.op(opIAddCarry, m.tWords(), s.word(x, 0), s.word(y, 0))
		hi := s.op(opIAdd, u, s.op(opIAdd, u, s.word(x, 1), s.word(y, 1)), field(w, 1))
		return s.pair(field(w, 0), hi), r
	case token.SUB:
		w := s.op(opISubBorrow, m.tWords(), s.word(x, 0), s.word(y, 0))
		hi := s.op(opISub, u, s.op(opISub, u, s.word(x, 1), s.word(y, 1)), field(w, 1))
		return s.pair(field(w, 0), hi), r
	case token.MUL:
		xl, yl := s.word(x, 0), s.word(y, 0)
		w := s.op(opUMulExtended, m.tWords(), xl, yl)
		cross := s.op(opIAdd, u, s.op(opIMul, u, xl, s.word(y, 1)), s.op(opIMul, u, s.word(x, 1), yl))
		return s.pair(field(w, 0), s.op(opIAdd, u, field(w, 1), cross)), r
	case token.AND:
		return s.op(opBitwiseAnd, t, x, y), r
	case token.OR:
		return s.op(opBitwiseOr, t, x, y), r
	case token.XOR:
		return s.op(opBitwiseXor, t, x, y), r
	case token.AND_NOT:
		return s.op(opBitwiseAnd, t, x, s.op(opNot, t, y)), r
	case token.EQL:
		return s.op(opAll, b, s.op(opIEqual, m.tBool2(), x, y)), bt
	case token.NEQ:
		return s.op(opAny, b, s.op(opINotEqual, m.tBool2(), x, y)), bt
	case token.LSS:
		return s.less64(x, y), bt
	case token.GTR:
		return s.less64(y, x), bt
	case token.LEQ:
		return s.op(opLogicalNot, b, s.less64(y, x)), bt
	case token.GEQ:
		return s.op(opLogicalNot, b, s.less64(x, y)), bt
	}
	panic("spirv: uint64 operator " + op.String())
}

// shift64 is x << n or x >> n for a uint64 x and a uint32 n below 64.
func (s *spvGen) shift64(x, n spvID, right bool) spvID {
	m := s.m
	u, b := m.tInt(false), m.tBool()
	k := s.op(opBitwiseAnd, u, n, m.constU(31))
	big := s.op(opUGreaterThanEqual, b, n, m.constU(32))
	back := s.op(opBitwiseAnd, u, s.op(opISub, u, m.constU(32), k), m.constU(31)) // 32-k, for k > 0
	zero := s.op(opIEqual, b, k, m.constU(0))
	lo, hi := s.word(x, 0), s.word(x, 1)
	if right {
		h := s.op(opShiftRightLogical, u, hi, k)
		carry := s.op(opSelect, u, zero, m.constU(0), s.op(opShiftLeftLogical, u, hi, back))
		l := s.op(opBitwiseOr, u, s.op(opShiftRightLogical, u, lo, k), carry)
		return s.op(opSelect, m.tU64(), big, s.pair(h, m.constU(0)), s.pair(l, h))
	}
	l := s.op(opShiftLeftLogical, u, lo, k)
	carry := s.op(opSelect, u, zero, m.constU(0), s.op(opShiftRightLogical, u, lo, back))
	h := s.op(opBitwiseOr, u, s.op(opShiftLeftLogical, u, hi, k), carry)
	return s.op(opSelect, m.tU64(), big, s.pair(m.constU(0), l), s.pair(l, h))
}
