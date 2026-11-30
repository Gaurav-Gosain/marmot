/-
DivConst.lean: tier0 division by constants (backend/tier0/DivConst.h, the model of the sequences
Emitter::divConst emits in MirX64.cpp, MARMOT_TIER0_DIVCONST=1).

Operands are 64-bit words (narrower ones are widened first). Unsigned words are Nats below 2^64,
signed words Ints in [-2^63, 2^63). The machine operations are modeled exactly:
  mulhu x m = x*m / 2^64 (the high word of the unsigned product), mulhs x m = x*m / 2^64 on Ints
  (floor, the high word of the signed product), >>u and >>s as floor division by 2^k,
  x >>u 63 of a signed word as 1 when x < 0, else 0.
Each theorem also shows that every intermediate value stays a word, so the wrapping machine
operations compute the exact values used here.

Theorems (all for every dividend):
  udiv_magic      q = mulhu(x, m) >> s, under UOk with add = false
  udiv_magic_add  q = (((x - h) >> 1) + h) >> (s - 1), h = mulhu(x, m), under UOk with add = true
  udiv_big        d >= 2^63: q = (x >= d)
  udiv_pow2, urem_pow2   x >> k and x & (2^k - 1)
  urem_eq         x - q*d is x % d
  sdiv_magic      h = mulhs(x, m), h += x when m < 0, q = (h >>s s) + (x >>u 63), under SOk:
                  q is Go's truncating x / d (Int.tdiv)
  sdiv_pow2       t = (x >>s 63) >>u (64 - k), q = (x + t) >>s k
  srem_eq         x - q*d (wrapping) is Int.tmod x d

UOk and SOk are exact integer conditions on (d, m, s, add), checked for each divisor the
emitter lowers (the tie). They are the conditions Hacker's Delight's magicu2 and magic loops
test (Granlund and Montgomery): with P = 2^(64+s) and M the multiplier (65 bits for add),
e = M*d - P >= 0 (> 0 signed), nc*e < P for nc the largest dividend with remainder d - 1,
plus for signed the dividend -2^63 (whose magnitude 2^63 is not a signed word).
-/

namespace DivConst

/-! ## The core: a multiplier close above P/d gives the quotient for one dividend -/

theorem lower (x d m P e : Nat) (hd : 0 < d) (hmd : m * d = P + e) :
    (x / d) * P * d ≤ x * m * d := by
  have h1 : x * m * d = x * P + x * e := by rw [Nat.mul_assoc, hmd, Nat.mul_add]
  have h2 : (x / d) * d ≤ x := Nat.div_mul_le_self x d
  have h3 : (x / d) * P * d = ((x / d) * d) * P := by
    rw [Nat.mul_assoc, Nat.mul_comm P d, ← Nat.mul_assoc]
  rw [h1, h3]
  have := Nat.mul_le_mul_right P h2
  omega

theorem upper_eq (x d m P e : Nat) (hd : 0 < d) (hmd : m * d = P + e) :
    x * m * d = x * P + x * e ∧ (x / d + 1) * P * d = x * P + (d - x % d) * P := by
  refine ⟨by rw [Nat.mul_assoc, hmd, Nat.mul_add], ?_⟩
  have hx := Nat.div_add_mod x d
  have hr := Nat.mod_lt x hd
  have : (x / d + 1) * d = x + (d - x % d) := by
    rw [Nat.add_mul, Nat.one_mul, Nat.mul_comm]; omega
  rw [Nat.mul_assoc, Nat.mul_comm P d, ← Nat.mul_assoc, this, Nat.add_mul]

/-- floor(x*m / P) = floor(x / d) when x*e < (d - x mod d) * P -/
theorem floor_one (x d m P e : Nat) (hd : 0 < d) (hP : 0 < P) (hmd : m * d = P + e)
    (h : x * e < (d - x % d) * P) : x * m / P = x / d := by
  have lo := lower x d m P e hd hmd
  obtain ⟨u1, u2⟩ := upper_eq x d m P e hd hmd
  have hlo : (x / d) * P ≤ x * m := Nat.le_of_mul_le_mul_right lo hd
  have hhi : x * m < (x / d + 1) * P := by
    apply Nat.lt_of_mul_lt_mul_right (a := d); omega
  have a : x / d ≤ x * m / P := (Nat.le_div_iff_mul_le hP).mpr hlo
  have b : x * m / P < x / d + 1 := (Nat.div_lt_iff_lt_mul hP).mpr hhi
  omega

/-- the bounds for the negative dividends: P*q < y*m <= P*(q+1), q = y / d, so that
floor(-y*m / P) = -(q + 1) -/
theorem ceil_one (y d m P e : Nat) (hd : 0 < d) (hmd : m * d = P + e) (hy : 0 < y) (he : 0 < e)
    (h : y * e ≤ (d - y % d) * P) : (y / d) * P < y * m ∧ y * m ≤ (y / d + 1) * P := by
  have lo := lower y d m P e hd hmd
  obtain ⟨u1, u2⟩ := upper_eq y d m P e hd hmd
  have hye : 0 < y * e := Nat.mul_pos hy he
  have h2 : (y / d) * d ≤ y := Nat.div_mul_le_self y d
  have h3 : (y / d) * P * d = ((y / d) * d) * P := by
    rw [Nat.mul_assoc, Nat.mul_comm P d, ← Nat.mul_assoc]
  have h4 := Nat.mul_le_mul_right P h2
  constructor
  · apply Nat.lt_of_mul_lt_mul_right (a := d); omega
  · apply Nat.le_of_mul_le_mul_right (c := d) _ hd; omega

/-! ## All dividends below 2^N from one condition on nc -/

/-- nc: the largest value below 2^N with remainder d - 1 -/
def nc (N d : Nat) : Nat := 2 ^ N - 1 - 2 ^ N % d

/-- Every x < 2^N has x*e < (d - x mod d) * P when nc*e < P. -/
theorem all_below (N d P e : Nat) (hd : 0 < d) (hdN : d ≤ 2 ^ N) (hc : nc N d * e < P) (x : Nat)
    (hx : x < 2 ^ N) : x * e < (d - x % d) * P := by
  have hQ := Nat.div_add_mod (2 ^ N) d
  have ht := Nat.mod_lt (2 ^ N) hd
  have hxq := Nat.div_add_mod x d
  have hr := Nat.mod_lt x hd
  have hQ1 : 1 ≤ 2 ^ N / d := (Nat.le_div_iff_mul_le hd).mpr (by omega)
  have hQd : d ≤ d * (2 ^ N / d) := by
    have := Nat.mul_le_mul_left d hQ1; omega
  have hnc : nc N d + 1 = d * (2 ^ N / d) := by unfold nc; omega
  by_cases hq : x / d < 2 ^ N / d
  · -- x + (d - 1 - r) <= nc: x*e <= nc*e < P <= (d - r) * P
    have : d * (x / d + 1) ≤ d * (2 ^ N / d) := Nat.mul_le_mul_left d hq
    have hle : x ≤ nc N d := by rw [Nat.mul_add, Nat.mul_one] at this; omega
    have a := Nat.mul_le_mul_right e hle
    have b : 1 * P ≤ (d - x % d) * P := Nat.mul_le_mul_right P (by omega)
    omega
  · -- the last partial block: r < 2^N mod d, so d - r >= 2, and x <= 2 * nc
    have : d * (2 ^ N / d) ≤ d * (x / d) := Nat.mul_le_mul_left d (by omega)
    have hle : x ≤ 2 * nc N d := by omega
    have hr2 : x % d + 2 ≤ d := by omega
    have a := Nat.mul_le_mul_right e hle
    have b : 2 * P ≤ (d - x % d) * P := Nat.mul_le_mul_right P (by omega)
    rw [Nat.mul_assoc] at a
    omega

/-! ## Unsigned -/

notation "W" => (18446744073709551616 : Nat)

theorem pow64 (s : Nat) : 2 ^ (64 + s) = W * 2 ^ s := by rw [Nat.pow_add]

/-- the condition on the magic: M = m (add false) or 2^64 + m (add true), P = 2^(64+s) -/
structure UOk (d m s : Nat) (add : Bool) : Prop where
  d1 : 1 < d
  dw : d < W
  mw : m < W
  s1 : add = true → 1 ≤ s
  ge : 2 ^ (64 + s) ≤ (if add then W + m else m) * d
  nc : nc 64 d * ((if add then W + m else m) * d - 2 ^ (64 + s)) < 2 ^ (64 + s)

theorem udiv_exact (d m s : Nat) (add : Bool) (h : UOk d m s add) (x : Nat) (hx : x < W) :
    x * (if add then W + m else m) / 2 ^ (64 + s) = x / d := by
  have hP : 0 < 2 ^ (64 + s) := Nat.two_pow_pos _
  apply floor_one x d _ _ ((if add then W + m else m) * d - 2 ^ (64 + s)) (by have := h.d1; omega) hP
    (by have := h.ge; omega)
  exact all_below 64 d _ _ (by have := h.d1; omega) (by have := h.dw; simp; omega) h.nc x (by simpa using hx)

def mulhu (x m : Nat) : Nat := x * m / W

theorem udiv_magic (d m s : Nat) (h : UOk d m s false) (x : Nat) (hx : x < W) :
    mulhu x m / 2 ^ s = x / d ∧ mulhu x m < W := by
  have e := udiv_exact d m s false h x hx
  simp only [ite_false, Bool.false_eq_true] at e
  refine ⟨?_, ?_⟩
  · unfold mulhu; rw [Nat.div_div_eq_div_mul, ← pow64]; exact e
  · unfold mulhu
    have := h.mw
    have : x * m < W * W := Nat.mul_lt_mul_of_lt_of_lt hx this
    exact (Nat.div_lt_iff_lt_mul (by decide)).mpr this

theorem udiv_magic_add (d m s : Nat) (h : UOk d m s true) (x : Nat) (hx : x < W) :
    let hi := mulhu x m
    hi ≤ x ∧ (x - hi) / 2 + hi < W ∧ ((x - hi) / 2 + hi) / 2 ^ (s - 1) = x / d := by
  intro hi
  have e := udiv_exact d m s true h x hx
  simp only [ite_true] at e
  have hle : hi ≤ x := by
    show x * m / W ≤ x
    exact (Nat.div_le_iff_le_mul_add_pred (by decide)).mpr (by
      have := Nat.mul_le_mul_left x (Nat.le_of_lt h.mw); omega)
  refine ⟨hle, by omega, ?_⟩
  have hs := h.s1 rfl
  -- x*(2^64 + m) / 2^64 = x + hi
  have e1 : x * (W + m) / W = x + hi := by
    show x * (W + m) / W = x + x * m / W
    rw [Nat.mul_add, Nat.mul_comm x W, Nat.add_comm, Nat.add_mul_div_left _ _ (by decide), Nat.add_comm]
  have e2 : x * (W + m) / 2 ^ (64 + s) = (x + hi) / 2 ^ s := by
    rw [← e1, Nat.div_div_eq_div_mul, ← pow64]
  have e3 : (x + hi) / 2 ^ s = ((x + hi) / 2) / 2 ^ (s - 1) := by
    rw [Nat.div_div_eq_div_mul, ← Nat.pow_succ']; congr 2; omega
  have e4 : (x + hi) / 2 = (x - hi) / 2 + hi := by omega
  rw [← e4, ← e3, ← e2, e]

theorem udiv_big (d x : Nat) (hd : W / 2 ≤ d) (hx : x < W) :
    x / d = if d ≤ x then 1 else 0 := by
  have hd0 : 0 < d := by omega
  split
  · have a : 1 ≤ x / d := (Nat.le_div_iff_mul_le hd0).mpr (by omega)
    have b : x / d < 2 := (Nat.div_lt_iff_lt_mul hd0).mpr (by omega)
    omega
  · exact Nat.div_eq_of_lt (by omega)

theorem udiv_pow2 (x k : Nat) : x >>> k = x / 2 ^ k := Nat.shiftRight_eq_div_pow x k

theorem urem_pow2 (x k : Nat) : x &&& (2 ^ k - 1) = x % 2 ^ k := Nat.and_two_pow_sub_one_eq_mod x k

/-- the remainder x - q*d needs no wrap: q*d <= x -/
theorem urem_eq (x d : Nat) : (x / d) * d ≤ x ∧ x - (x / d) * d = x % d := by
  have := Nat.div_add_mod x d
  have h2 : (x / d) * d = d * (x / d) := Nat.mul_comm _ _
  omega

/-! ## Signed -/

notation "H" => (9223372036854775808 : Nat)

theorem pow63 : 2 ^ 63 = H := rfl

/-- The signed condition, on the multiplier as an unsigned 65-bit-free value Mn (the int64 m
read as unsigned; m < 0 is the add case, where the multiplier is m + 2^64 = Mn). -/
structure SOk (d Mn s : Nat) : Prop where
  d2 : 2 ≤ d
  dh : d < H
  M0 : 0 < Mn
  Mw : Mn < W
  ge : 2 ^ (64 + s) < Mn * d
  nc : nc 63 d * (Mn * d - 2 ^ (64 + s)) < 2 ^ (64 + s)
  last : H * (Mn * d - 2 ^ (64 + s)) ≤ (d - H % d) * 2 ^ (64 + s)

def mulhs (x m : Int) : Int := x * m / (W : Int)

/-- the emitted signed sequence: h = mulhs(x, m), h += x when m < 0, q = (h >>s s) + (x >>u 63) -/
def sdivSeq (x m : Int) (s : Nat) : Int :=
  (if m < 0 then mulhs x m + x else mulhs x m) / (2 ^ s : Int) + (if x < 0 then 1 else 0)

theorem sdiv_magic (d Mn s : Nat) (h : SOk d Mn s) (m : Int)
    (hm : m = if Mn < H then (Mn : Int) else (Mn : Int) - W) (x : Int)
    (hx1 : -(H : Int) ≤ x) (hx2 : x < H) :
    sdivSeq x m s = x.tdiv d := by
  have hd0 : 0 < d := by have := h.d2; omega
  have hMw := h.Mw
  -- the high product with the add is the product with Mn
  have hh : (if m < 0 then mulhs x m + x else mulhs x m) = x * (Mn : Int) / (W : Int) := by
    unfold mulhs
    by_cases hc : Mn < H
    · have : m = Mn := by rw [hm, if_pos hc]
      rw [if_neg (by omega), this]
    · have : m = (Mn : Int) - W := by rw [hm, if_neg hc]
      rw [if_pos (by omega)]
      have e : x * (Mn : Int) = x * m + x * (W : Int) := by rw [this, Int.mul_sub]; omega
      rw [e, Int.add_mul_ediv_right _ _ (by decide)]
  -- shifting the high word by s is dividing by P = 2^(64+s)
  have hP : (0 : Int) < (2 ^ (64 + s) : Nat) := by have := Nat.two_pow_pos (64 + s); omega
  have hdiv : x * (Mn : Int) / (W : Int) / (2 ^ s : Int) = x * (Mn : Int) / ((2 ^ (64 + s) : Nat) : Int) := by
    have hW : ¬ ((W : Int) < 0) := by decide
    rw [Int.ediv_ediv]
    simp only [hW, false_and, ite_false, Int.sub_zero]
    rw [pow64, Int.natCast_mul, Int.natCast_pow]
    rfl
  unfold sdivSeq
  rw [hh, hdiv]
  -- the condition for one dividend
  have hge := h.ge
  have hmd : Mn * d = 2 ^ (64 + s) + (Mn * d - 2 ^ (64 + s)) := by omega
  have hdN : d ≤ 2 ^ 63 := by rw [pow63]; have := h.dh; omega
  by_cases hx : 0 ≤ x
  · obtain ⟨n, rfl⟩ := Int.eq_ofNat_of_zero_le hx
    have hn : n < 2 ^ 63 := by rw [pow63]; omega
    have f := floor_one n d Mn (2 ^ (64 + s)) _ hd0 (Nat.two_pow_pos _) hmd
      (all_below 63 d _ _ hd0 hdN h.nc n hn)
    rw [if_neg (by omega), Int.add_zero, ← Int.ofNat_tdiv, ← f, Int.natCast_ediv, Int.natCast_mul]
  · -- x = -y, 1 <= y <= 2^63
    have hy0 : 0 ≤ -x := by omega
    obtain ⟨y, hy⟩ := Int.eq_ofNat_of_zero_le hy0
    have hxy : x = -(y : Int) := by omega
    have hy1 : 0 < y := by omega
    have hyH : y ≤ H := by omega
    have he : 0 < Mn * d - 2 ^ (64 + s) := by omega
    have hcond : y * (Mn * d - 2 ^ (64 + s)) ≤ (d - y % d) * 2 ^ (64 + s) := by
      by_cases hl : y < H
      · exact Nat.le_of_lt (all_below 63 d _ _ hd0 hdN h.nc y (by rw [pow63]; exact hl))
      · have : y = H := by omega
        rw [this]; exact h.last
    obtain ⟨c1, c2⟩ := ceil_one y d Mn (2 ^ (64 + s)) _ hd0 hmd hy1 he hcond
    -- x*Mn / P = -(y/d) - 1
    have hq : x * (Mn : Int) / ((2 ^ (64 + s) : Nat) : Int) = -((y / d : Nat) : Int) - 1 := by
      have key := (Int.ediv_emod_unique (a := x * (Mn : Int)) (r := x * (Mn : Int) -
        ((2 ^ (64 + s) : Nat) : Int) * (-((y / d : Nat) : Int) - 1)) (q := -((y / d : Nat) : Int) - 1) hP).mpr
      refine (key ⟨by omega, ?_, ?_⟩).1
      · have e1 : x * (Mn : Int) = -(((y * Mn : Nat)) : Int) := by
          rw [hxy, Int.neg_mul, Int.natCast_mul]
        have e2 : ((2 ^ (64 + s) : Nat) : Int) * (-((y / d : Nat) : Int) - 1) =
            -((((y / d + 1) * 2 ^ (64 + s) : Nat)) : Int) := by
          push_cast; rw [Int.mul_sub, Int.mul_neg, Int.mul_one, Int.add_mul, Int.one_mul, Int.mul_comm]; omega
        rw [e1, e2]; have : y * Mn ≤ (y / d + 1) * 2 ^ (64 + s) := c2; omega
      · have e1 : x * (Mn : Int) = -(((y * Mn : Nat)) : Int) := by
          rw [hxy, Int.neg_mul, Int.natCast_mul]
        have e2 : ((2 ^ (64 + s) : Nat) : Int) * (-((y / d : Nat) : Int) - 1) =
            -((((y / d) * 2 ^ (64 + s) : Nat)) : Int) - ((2 ^ (64 + s) : Nat) : Int) := by
          push_cast; rw [Int.mul_sub, Int.mul_neg, Int.mul_one, Int.mul_comm]
        rw [e1, e2]; have : y / d * 2 ^ (64 + s) < y * Mn := c1; omega
    rw [hq, if_pos (by omega), hxy, Int.neg_tdiv, ← Int.ofNat_tdiv]
    omega

/-- (2^64 - 1) >> (64 - k) = 2^k - 1: the logical shift of the sign mask -/
theorem mask_shift (k : Nat) (hk1 : 1 ≤ k) (hk2 : k ≤ 63) : (W - 1) / 2 ^ (64 - k) = 2 ^ k - 1 := by
  have e : W = 2 ^ k * 2 ^ (64 - k) := by rw [← Nat.pow_add, show k + (64 - k) = 64 by omega]
  have hb := Nat.two_pow_pos (64 - k)
  have ha := Nat.two_pow_pos k
  apply Nat.le_antisymm
  · apply (Nat.div_le_iff_le_mul_add_pred hb).mpr
    rw [e, Nat.mul_comm (2 ^ (64 - k)) (2 ^ k - 1), Nat.sub_mul, Nat.one_mul]
    have : 2 ^ (64 - k) ≤ 2 ^ k * 2 ^ (64 - k) := Nat.le_mul_of_pos_left _ ha
    omega
  · apply (Nat.le_div_iff_mul_le hb).mpr
    rw [e, Nat.sub_mul, Nat.one_mul]
    have : 2 ^ (64 - k) ≤ 2 ^ k * 2 ^ (64 - k) := Nat.le_mul_of_pos_left _ ha
    omega

/-- signed division by 2^k: t = (x >>s 63) >>u (64 - k) is 2^k - 1 for x < 0 (mask_shift) and 0
otherwise; (x + t) >>s k is the truncating quotient, and x + t is a word -/
theorem sdiv_pow2 (x : Int) (k : Nat) (hk1 : 1 ≤ k) (hk2 : k ≤ 62) (hx1 : -(H : Int) ≤ x) (hx2 : x < H) :
    (x + (if x < 0 then ((2 ^ k - 1 : Nat) : Int) else 0)) / ((2 ^ k : Nat) : Int) = x.tdiv ((2 ^ k : Nat) : Int) ∧
    -(H : Int) ≤ x + (if x < 0 then ((2 ^ k - 1 : Nat) : Int) else 0) ∧
    x + (if x < 0 then ((2 ^ k - 1 : Nat) : Int) else 0) < H := by
  have hb := Nat.two_pow_pos k
  have hkH : 2 ^ k ≤ 2 ^ 62 := Nat.pow_le_pow_right (by decide) hk2
  have h62 : 2 ^ 62 = 4611686018427387904 := rfl
  have hbI : (0 : Int) < ((2 ^ k : Nat) : Int) := by omega
  by_cases hx : 0 ≤ x
  · rw [if_neg (by omega), Int.add_zero, Int.tdiv_eq_ediv_of_nonneg hx]
    exact ⟨rfl, hx1, hx2⟩
  · rw [if_pos (by omega)]
    refine ⟨?_, by omega, by omega⟩
    have hy0 : 0 ≤ -x := by omega
    obtain ⟨y, hy⟩ := Int.eq_ofNat_of_zero_le hy0
    have hxy : x = -(y : Int) := by omega
    rw [hxy, Int.neg_tdiv, ← Int.ofNat_tdiv]
    have hdm := Nat.div_add_mod y (2 ^ k)
    have hr := Nat.mod_lt y hb
    have key := (Int.ediv_emod_unique (a := -(y : Int) + ((2 ^ k - 1 : Nat) : Int))
      (r := (((2 ^ k - 1 - y % 2 ^ k : Nat)) : Int)) (q := -((y / 2 ^ k : Nat) : Int)) hbI).mpr
    refine (key ⟨?_, by omega, by omega⟩).1
    have e : ((2 ^ k : Nat) : Int) * -((y / 2 ^ k : Nat) : Int) = -(((2 ^ k * (y / 2 ^ k) : Nat)) : Int) := by
      rw [Int.mul_neg, Int.natCast_mul]
    rw [e]; omega

/-- the signed remainder x - q*d needs no wrap and is Go's x % d -/
theorem srem_eq (x d : Int) (hd : 0 < d) (hdH : d < H) (hx1 : -(H : Int) ≤ x) (hx2 : x < H) :
    x - x.tdiv d * d = x.tmod d ∧ -(H : Int) ≤ x.tdiv d * d ∧ x.tdiv d * d < H := by
  have e := Int.tmod_def x d
  have b1 := Int.tmod_lt_of_pos x hd
  have b2 := Int.lt_tmod_of_pos x hd
  have c : x.tdiv d * d = d * x.tdiv d := Int.mul_comm _ _
  by_cases hx : 0 ≤ x
  · have := Int.tmod_nonneg d hx
    omega
  · -- the remainder of a negative dividend is not positive
    have hy0 : 0 ≤ -x := by omega
    have : 0 ≤ (-x).tmod d := Int.tmod_nonneg d hy0
    rw [Int.neg_tmod] at this
    omega

end DivConst

#print axioms DivConst.udiv_magic
#print axioms DivConst.udiv_magic_add
#print axioms DivConst.udiv_big
#print axioms DivConst.urem_eq
#print axioms DivConst.sdiv_magic
#print axioms DivConst.mask_shift
#print axioms DivConst.sdiv_pow2
#print axioms DivConst.srem_eq
