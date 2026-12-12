/-
RangeLoop.lean: the range loop rule of tier0 (backend/tier0/MirBuild.cpp, atLeastMinus1 and
nonneg, MARMOT_TIER0_RANGELOOP).

A range loop keeps its counter p in a block parameter. The body computes i = p + 1 as a
wrapping 64-bit add, tests i < n (signed) and indexes with i, whose bounds check is the
unsigned i < len. The rule drops that check when i is nonnegative, which it derives from
p >= -1. The back edge passes i, from a block where i < n holds.

Words are integers in [-2^63, 2^63 - 1]; wrap is two's complement wrapping.

`body_nonneg`: with p in [-1, 2^63 - 2], i = p + 1 does not wrap and is nonnegative.
`step`: the invariant passes along the back edge: if p satisfies it and wrap (p + 1) < X for
a word X, then wrap (p + 1) satisfies it.
`entry_const`: an entry constant in [-1, 2^63 - 2] satisfies it.
`entry_guarded`: a nonnegative entry value that is signed less than some word on the edge satisfies it.
`entry_narrow`: a nonnegative entry value of at most 62 bits satisfies it; `narrow63_wrong`: 63 bits
do not, since their largest value is 2^63 - 1.
`add_guarded`: x + 1 with x nonnegative and signed less than some word does not wrap and is
nonnegative (the nonneg rule for an add outside a range loop counter).
`old_rule_wrong`: the rule as written accepts any entry constant of at least -1 (and any
nonnegative value). With p = 2^63 - 1 the counter wraps to -2^63: the signed test i < 3
passes, and as an unsigned number i is 2^63, so the bounds check it dropped would fail.
-/

namespace RangeLoop

/-- the largest signed 64-bit word -/
def M : Int := 9223372036854775807

/-- two's complement wrapping of an integer into a signed 64-bit word -/
def wrap (x : Int) : Int := (x + 9223372036854775808) % 18446744073709551616 - 9223372036854775808

/-- the counter invariant -/
def Inv (p : Int) : Prop := -1 ≤ p ∧ p ≤ M - 1

theorem body_nonneg (p : Int) (hp : Inv p) : wrap (p + 1) = p + 1 ∧ 0 ≤ wrap (p + 1) := by
  unfold Inv M at hp
  unfold wrap
  omega

theorem step (p X : Int) (hp : Inv p) (hX : X ≤ M) (hg : wrap (p + 1) < X) :
    Inv (wrap (p + 1)) := by
  unfold Inv M at *
  unfold wrap at *
  omega

theorem entry_const (c : Int) (h1 : -1 ≤ c) (h2 : c ≤ M - 1) : Inv c := ⟨h1, h2⟩

theorem entry_guarded (a X : Int) (h0 : 0 ≤ a) (hg : a < X) (hX : X ≤ M) : Inv a := by
  unfold Inv M at *
  omega

theorem entry_narrow (a : Int) (w : Nat) (h0 : 0 ≤ a) (h1 : a < ((2 ^ w : Nat) : Int))
    (hw : w ≤ 62) : Inv a := by
  have hp : 2 ^ w ≤ 2 ^ 62 := Nat.pow_le_pow_right (by decide) hw
  have h62 : (2 : Nat) ^ 62 = 4611686018427387904 := rfl
  rw [h62] at hp
  generalize 2 ^ w = t at h1 hp
  unfold Inv M
  omega

theorem add_guarded (x X : Int) (h0 : 0 ≤ x) (hg : x < X) (hX : X ≤ M) :
    wrap (x + 1) = x + 1 ∧ 0 ≤ wrap (x + 1) := by
  unfold M at hX
  unfold wrap
  omega

/-- The largest value of 63 bits, 2^63 - 1 = M, is outside the invariant. -/
theorem narrow63_wrong : (((2 ^ 63 : Nat) : Int) - 1 = M) ∧ ¬ Inv M := by
  have h63 : (2 : Nat) ^ 63 = 9223372036854775808 := rfl
  rw [h63]
  unfold Inv M
  omega

/-- The counterexample to the rule as written: the entry value M is accepted (it is at least
-1), the counter wraps to -2^63, the signed test against 3 passes, and the unsigned bounds
check against 3 (the word read as 2^64 + i) fails. -/
theorem old_rule_wrong :
    -1 ≤ M ∧ wrap (M + 1) = -9223372036854775808 ∧ wrap (M + 1) < 3 ∧
      ¬ (wrap (M + 1) + 18446744073709551616 < 3) := by
  unfold wrap M
  omega

end RangeLoop

#print axioms RangeLoop.body_nonneg
#print axioms RangeLoop.step
#print axioms RangeLoop.entry_const
#print axioms RangeLoop.entry_guarded
#print axioms RangeLoop.entry_narrow
#print axioms RangeLoop.narrow63_wrong
#print axioms RangeLoop.add_guarded
#print axioms RangeLoop.old_rule_wrong
