/-
SliceGrow.lean: slice growth (lib/src/runtime/slice.go nextslicecap, growslice and mulUintptr;
lib/src/runtime/msize.go roundupsize and sizeClassUp; the cards of the copy, malloc.c
rt_card_range and gc.c rt_wbmove). 64-bit targets: ptrSize is 8, uintptr wraps at 2^64.

`nextslicecap_ge`: growslice is called for append when newLen > oldCap >= 0. Every exit of
nextslicecap returns at least newLen, with Go's int as a wrapping 64-bit integer (the loop's
`newcap += (newcap + 768) >> 2` may wrap; the loop then leaves through the unsigned compare
and the `newcap <= 0` fallback). The loop is modeled with fuel: whatever number of rounds it
runs before it exits, the result is at least newLen.

`grow_fits`: the capacity growslice returns, roundupsize(newcap * size) / size, is at least
newcap when roundupsize(x) >= x.

`roundupsize_ge`: roundupsize(x) >= x and the result is a word, for every word x, from the
size class tables of msize.go (`table8`, `table128` by decide; TestSliceGrowTables checks that
the tables and constants here are those of msize.go and string.go).

`grow1_ok`, `growPtr_ok`, `growPow2_ok`, `growAny_ok`: one theorem per case of growslice's
switch. When growslice does not panic, lenmem and newlenmem do not wrap, lenmem <= newlenmem
<= capmem (the copy stays in the allocation and the clear of [newlenmem, capmem) does not
wrap), newLen <= the new capacity, and the new capacity's elements fit in capmem. The size 1
case does not need the overflow flag and the ptrSize case does not need capmem <= maxAlloc.

`grow_cards`: with a barrier, growslice copies elements with pointers by rt_wbmove, which
marks the cards of the destination by rt_card_range. Every byte of the copy is on a marked
card (cards are 512 bytes, the index is taken mod 2^27).

verify/testdata/progs/appendcap.go checks cap >= len, kept elements and an unchanged old array on real output (capacities themselves are implementation
defined: stock Go 1.25 starts small non-escaping slices on the stack).

Not covered: that the allocator gives capmem bytes, that memmove copies, and what the collector
does with a marked card (the concurrent mark rescans it at its second stop).
-/

namespace SliceGrow

/-- 64-bit two's complement wrap -/
def wrap (x : Int) : Int := (x + 2^63) % 2^64 - 2^63

/-- unsigned view of a signed 64-bit value -/
def u (x : Int) : Int := x % 2^64

/-- the loop: `newcap += (newcap + 3*256) >> 2` until uint(newcap) >= uint(newLen). The shift
of a signed value is arithmetic: floor division by 4. -/
def loop (newLen : Int) : Nat → Int → Option Int
  | 0, _ => none
  | fuel + 1, c =>
    let c' := wrap (c + (wrap (c + 768)) / 4)
    if u c' ≥ u newLen then some c' else loop newLen fuel c'

def nextslicecap (newLen oldCap : Int) (fuel : Nat) : Option Int :=
  let doublecap := wrap (oldCap + oldCap)
  if newLen > doublecap then some newLen
  else if oldCap < 256 then some doublecap
  else match loop newLen fuel oldCap with
    | none => none
    | some c => if c ≤ 0 then some newLen else some c

theorem wrap_range (x : Int) : -2^63 ≤ wrap x ∧ wrap x < 2^63 := by unfold wrap; omega

theorem loop_exit (newLen : Int) (fuel : Nat) (c r : Int) (h : loop newLen fuel c = some r) :
    u r ≥ u newLen ∧ -2^63 ≤ r ∧ r < 2^63 := by
  induction fuel generalizing c with
  | zero => simp [loop] at h
  | succ f ih =>
    simp only [loop] at h
    split at h
    · cases h; exact ⟨by assumption, wrap_range _⟩
    · exact ih _ h

theorem nextslicecap_ge (newLen oldCap : Int) (fuel : Nat) (r : Int)
    (h0 : 0 ≤ oldCap) (h1 : oldCap < newLen) (h2 : newLen < 2^63)
    (h : nextslicecap newLen oldCap fuel = some r) : newLen ≤ r := by
  unfold nextslicecap at h
  simp only at h
  split at h
  · cases h; exact Int.le_refl _
  · split at h
    · cases h
      -- oldCap < 256: no wrap, doublecap = 2*oldCap >= newLen
      rename_i hn _
      have : wrap (oldCap + oldCap) = oldCap + oldCap := by unfold wrap; omega
      omega
    · split at h
      · cases h
      · rename_i c hc
        have := loop_exit newLen fuel oldCap c hc
        split at h
        · cases h; exact Int.le_refl _
        · cases h; unfold u at this; omega

/-- growslice's capacity from the rounded allocation size -/
theorem grow_fits (newcap size rounded : Nat) (hs : 0 < size) (hr : newcap * size ≤ rounded) :
    newcap ≤ rounded / size := (Nat.le_div_iff_mul_le hs).mpr hr

/-! ## roundupsize (lib/src/runtime/msize.go)

The size class tables as in msize.go (TestSliceGrowTables compares them). sizeClassUp and
roundupsize compute with uintptr: a subtraction wraps modulo 2^64. -/

def classToSize : List Nat := [
  0, 8, 16, 24, 32, 48, 64, 80, 96, 112, 128, 144, 160, 176, 192, 208, 224, 240, 256, 288, 320, 352, 384, 416,
  448, 480, 512, 576, 640, 704, 768, 896, 1024, 1152, 1280, 1408, 1536, 1792, 2048, 2304, 2688, 3072, 3200, 3456, 4096, 4864, 5376, 6144,
  6528, 6784, 6912, 8192, 9472, 9728, 10240, 10880, 12288, 13568, 14336, 16384, 18432, 19072, 20480, 21760, 24576, 27264, 28672, 32768]

def sizeToClass8 : List Nat := [
  0, 1, 2, 3, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13, 14,
  14, 15, 15, 16, 16, 17, 17, 18, 18, 19, 19, 19, 19, 20, 20, 20, 20, 21, 21, 21, 21, 22, 22, 22,
  22, 23, 23, 23, 23, 24, 24, 24, 24, 25, 25, 25, 25, 26, 26, 26, 26, 27, 27, 27, 27, 27, 27, 27,
  27, 28, 28, 28, 28, 28, 28, 28, 28, 29, 29, 29, 29, 29, 29, 29, 29, 30, 30, 30, 30, 30, 30, 30,
  30, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 32, 32, 32, 32, 32, 32, 32,
  32, 32, 32, 32, 32, 32, 32, 32, 32]

def sizeToClass128 : List Nat := [
  32, 33, 34, 35, 36, 37, 37, 38, 38, 39, 39, 40, 40, 40, 41, 41, 41, 42, 43, 43, 44, 44, 44, 44,
  44, 45, 45, 45, 45, 45, 45, 46, 46, 46, 46, 47, 47, 47, 47, 47, 47, 48, 48, 48, 49, 49, 50, 51,
  51, 51, 51, 51, 51, 51, 51, 51, 51, 52, 52, 52, 52, 52, 52, 52, 52, 52, 52, 53, 53, 54, 54, 54,
  54, 55, 55, 55, 55, 55, 56, 56, 56, 56, 56, 56, 56, 56, 56, 56, 56, 57, 57, 57, 57, 57, 57, 57,
  57, 57, 57, 58, 58, 58, 58, 58, 58, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59,
  59, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 61, 61, 61, 61, 61, 62, 62,
  62, 62, 62, 62, 62, 62, 62, 62, 62, 63, 63, 63, 63, 63, 63, 63, 63, 63, 63, 64, 64, 64, 64, 64,
  64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 65, 65, 65, 65, 65, 65, 65,
  65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 66, 66, 66, 66, 66, 66, 66, 66, 66, 66,
  66, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67,
  67, 67, 67, 67, 67, 67, 67, 67, 67]

def W : Nat := 2^64

/-- sizeClassUp: for 1016 < n < 1024 the index (n - 1024 + 127) / 128 wraps twice and is 0. -/
def sizeClassUp (n : Nat) : Nat :=
  if n ≤ 1024 - 8 then classToSize.getD (sizeToClass8.getD ((n + 7) / 8) 0) 0
  else classToSize.getD (sizeToClass128.getD ((((n + W - 1024) % W + 127) % W) / 128) 0) 0

def roundupsize (size : Nat) (noscan : Bool) : Nat :=
  if size ≤ 32768 - 8 then
    let req := if !noscan && size > 512 then size + 8 else size
    (sizeClassUp req + W - (req - size)) % W
  else
    let req := (size + 8192 - 1) % W
    if req < size then size else req / 8192 * 8192

set_option maxRecDepth 100000 in
theorem table8 : ∀ k, k < 129 → 8 * k ≤ classToSize.getD (sizeToClass8.getD k 0) 0 := by decide +kernel

set_option maxRecDepth 100000 in
theorem table128 : ∀ k, k < 249 → 1024 + 128 * k ≤ classToSize.getD (sizeToClass128.getD k 0) 0 := by
  decide +kernel

set_option maxRecDepth 100000 in
theorem class_le (i : Nat) : classToSize.getD i 0 ≤ 32768 := by
  by_cases h : i < 68
  · have : ∀ k, k < 68 → classToSize.getD k 0 ≤ 32768 := by decide +kernel
    exact this i h
  · have hl : classToSize.length ≤ i := by simp [classToSize]; omega
    simp [List.getD, hl]

theorem sizeClassUp_le (n : Nat) : sizeClassUp n ≤ 32768 := by
  unfold sizeClassUp; split <;> exact class_le _

theorem sizeClassUp_ge (n : Nat) (h : n ≤ 32768) : n ≤ sizeClassUp n := by
  unfold sizeClassUp
  split
  · have := table8 ((n + 7) / 8) (by omega); omega
  · have e : (((n + W - 1024) % W + 127) % W) = n - 897 := by unfold W; omega
    rw [e]
    have := table128 ((n - 897) / 128) (by omega); omega

/-- roundupsize never returns less than it is asked for, and the result is a word. -/
theorem roundupsize_ge (size : Nat) (noscan : Bool) (h : size < W) :
    size ≤ roundupsize size noscan ∧ roundupsize size noscan < W := by
  unfold roundupsize
  split
  · have hreq : ∀ req, size ≤ req → req ≤ 32768 → size ≤ (sizeClassUp req + W - (req - size)) % W ∧
        (sizeClassUp req + W - (req - size)) % W < W := by
      intro req h1 h2
      have := sizeClassUp_ge req h2
      have hs : sizeClassUp req < W := by have := sizeClassUp_le req; unfold W; omega
      constructor
      · rw [show sizeClassUp req + W - (req - size) = (sizeClassUp req - (req - size)) + W by omega,
          Nat.add_mod_right, Nat.mod_eq_of_lt (by omega)]
        omega
      · exact Nat.mod_lt _ (by unfold W; omega)
    split
    · exact hreq _ (by omega) (by omega)
    · exact hreq _ (by omega) (by omega)
  · simp only
    split
    · exact ⟨Nat.le_refl _, h⟩
    · unfold W at *; omega

/-! ## growslice: sizes, the copy and the clear (lib/src/runtime/slice.go)

One function per case of growslice's switch, for et.size > 0 and newcap from nextslicecap
(newLen <= newcap < 2^63). maxAlloc = 2^47. The result is (lenmem, newlenmem, capmem, newcap,
overflow). growslice panics when overflow or capmem > maxAlloc. -/

def maxAlloc : Nat := 2^47

structure Grow where
  lenmem : Nat
  newlenmem : Nat
  capmem : Nat
  newcap : Nat
  overflow : Bool

/-- et.size == 1 -/
def grow1 (oldLen newLen newcap : Nat) (noscan : Bool) : Grow :=
  let capmem := roundupsize newcap noscan
  ⟨oldLen, newLen, capmem, capmem, decide (newcap > maxAlloc)⟩

/-- et.size == ptrSize: capmem stays the rounded size. -/
def growPtr (oldLen newLen newcap : Nat) (noscan : Bool) : Grow :=
  let capmem := roundupsize (newcap * 8 % W) noscan
  ⟨oldLen * 8 % W, newLen * 8 % W, capmem, capmem / 8, decide (newcap > maxAlloc / 8)⟩

/-- et.size == 2^s: shifts by s. -/
def growPow2 (s oldLen newLen newcap : Nat) (noscan : Bool) : Grow :=
  let capmem := roundupsize (newcap * 2^s % W) noscan
  let nc := capmem / 2^s
  ⟨oldLen * 2^s % W, newLen * 2^s % W, nc * 2^s % W, nc, decide (newcap > maxAlloc / 2^s)⟩

/-- mulUintptr(a, b) -/
def mulUintptr (a b : Nat) : Nat × Bool :=
  if a ||| b < 2^32 ∨ a = 0 then (a * b % W, false) else (a * b % W, decide (b > (W - 1) / a))

theorem mul_nooverflow (a b : Nat) (ha : a < W) (h : (mulUintptr a b).2 = false) :
    a * b < W := by
  unfold mulUintptr at h
  split at h
  · rename_i hc
    rcases hc with hc | hc
    · have h1 : a < 2^32 := Nat.lt_of_le_of_lt Nat.left_le_or hc
      have h2 : b < 2^32 := Nat.lt_of_le_of_lt Nat.right_le_or hc
      have : a * b < 2^32 * 2^32 := Nat.mul_lt_mul_of_lt_of_lt h1 h2
      unfold W; omega
    · subst hc; unfold W; omega
  · simp at h
    rename_i hc
    have h3 : b * a ≤ (W - 1) / a * a := Nat.mul_le_mul_right a h
    have h4 := Nat.div_mul_le_self (W - 1) a
    have h5 : a * b ≤ W - 1 := by rw [Nat.mul_comm]; exact Nat.le_trans h3 h4
    have : 0 < W := by unfold W; omega
    omega

/-- any other size -/
def growAny (size oldLen newLen newcap : Nat) (noscan : Bool) : Grow :=
  let (m, ov) := mulUintptr size newcap
  let capmem := roundupsize m noscan
  let nc := capmem / size
  ⟨oldLen * size % W, newLen * size % W, nc * size % W, nc, ov⟩

/-- What a growslice that does not panic gives, for element size `size`: the lengths in bytes
do not wrap; the old elements (lenmem bytes) and the new length fit in the allocation, so the
copy stays inside it and the clear of [newlenmem, capmem) has a length that does not wrap;
the new capacity holds newLen and its elements fit in the allocation; it is a positive int. -/
def GrowOk (size oldLen newLen : Nat) (g : Grow) : Prop :=
  g.lenmem = oldLen * size ∧ g.newlenmem = newLen * size ∧
  g.lenmem ≤ g.newlenmem ∧ g.newlenmem ≤ g.capmem ∧
  newLen ≤ g.newcap ∧ g.newcap * size ≤ g.capmem ∧ g.newcap < 2^63

theorem grow1_ok (oldLen newLen newcap : Nat) (noscan : Bool)
    (h1 : oldLen ≤ newLen) (h2 : newLen ≤ newcap) (h3 : newcap < 2^63)
    (hcap : (grow1 oldLen newLen newcap noscan).capmem ≤ maxAlloc) :
    GrowOk 1 oldLen newLen (grow1 oldLen newLen newcap noscan) := by
  simp only [grow1] at hcap ⊢
  have := roundupsize_ge newcap noscan (by unfold W; omega)
  unfold GrowOk maxAlloc at *; simp only; omega

theorem growPtr_ok (oldLen newLen newcap : Nat) (noscan : Bool)
    (h1 : oldLen ≤ newLen) (h2 : newLen ≤ newcap) (h3 : newcap < 2^63)
    (hok : (growPtr oldLen newLen newcap noscan).overflow = false) :
    GrowOk 8 oldLen newLen (growPtr oldLen newLen newcap noscan) := by
  simp only [growPtr, decide_eq_false_iff_not] at hok ⊢
  unfold maxAlloc at hok
  have hm : newcap * 8 % W = newcap * 8 := Nat.mod_eq_of_lt (by unfold W; omega)
  rw [hm]
  have := roundupsize_ge (newcap * 8) noscan (by unfold W; omega)
  have e1 : oldLen * 8 % W = oldLen * 8 := Nat.mod_eq_of_lt (by unfold W; omega)
  have e2 : newLen * 8 % W = newLen * 8 := Nat.mod_eq_of_lt (by unfold W; omega)
  have hW : W = 2^64 := rfl
  unfold GrowOk; dsimp only
  refine ⟨e1, e2, ?_, ?_, ?_, ?_, ?_⟩ <;> omega

theorem growPow2_ok (s oldLen newLen newcap : Nat) (noscan : Bool)
    (h1 : oldLen ≤ newLen) (h2 : newLen ≤ newcap)
    (hok : (growPow2 s oldLen newLen newcap noscan).overflow = false)
    (hcap : (growPow2 s oldLen newLen newcap noscan).capmem ≤ maxAlloc) :
    GrowOk (2^s) oldLen newLen (growPow2 s oldLen newLen newcap noscan) := by
  simp only [growPow2, decide_eq_false_iff_not, Nat.not_lt] at hok hcap ⊢
  have hp : 0 < 2^s := Nat.two_pow_pos s
  have hmA : maxAlloc < W := by unfold maxAlloc W; omega
  -- newcap <= maxAlloc / 2^s: no product wraps
  have hn : newcap * 2^s ≤ maxAlloc := (Nat.le_div_iff_mul_le hp).mp hok
  have hm : newcap * 2^s % W = newcap * 2^s := Nat.mod_eq_of_lt (by omega)
  rw [hm] at hcap ⊢
  have hr := roundupsize_ge (newcap * 2^s) noscan (by omega)
  have hnc : newcap ≤ roundupsize (newcap * 2^s) noscan / 2^s := (Nat.le_div_iff_mul_le hp).mpr hr.1
  have hdm := Nat.div_mul_le_self (roundupsize (newcap * 2^s) noscan) (2^s)
  have hc : roundupsize (newcap * 2^s) noscan / 2^s * 2^s % W =
      roundupsize (newcap * 2^s) noscan / 2^s * 2^s := Nat.mod_eq_of_lt (by omega)
  rw [hc] at hcap ⊢
  have l1 : oldLen * 2^s ≤ newLen * 2^s := Nat.mul_le_mul_right _ h1
  have l2 : newLen * 2^s ≤ newcap * 2^s := Nat.mul_le_mul_right _ h2
  have l3 : newcap * 2^s ≤ roundupsize (newcap * 2^s) noscan / 2^s * 2^s := Nat.mul_le_mul_right _ hnc
  have e1 : oldLen * 2^s % W = oldLen * 2^s := Nat.mod_eq_of_lt (by omega)
  have e2 : newLen * 2^s % W = newLen * 2^s := Nat.mod_eq_of_lt (by omega)
  have hq : roundupsize (newcap * 2^s) noscan / 2^s ≤ roundupsize (newcap * 2^s) noscan / 2^s * 2^s :=
    Nat.le_mul_of_pos_right _ hp
  have hM : maxAlloc = 2^47 := rfl
  have hW : W = 2^64 := rfl
  unfold GrowOk; dsimp only
  refine ⟨e1, e2, ?_, ?_, ?_, ?_, ?_⟩ <;> omega

theorem growAny_ok (size oldLen newLen newcap : Nat) (noscan : Bool) (hs0 : 0 < size) (hs : size < W)
    (h1 : oldLen ≤ newLen) (h2 : newLen ≤ newcap)
    (hok : (growAny size oldLen newLen newcap noscan).overflow = false)
    (hcap : (growAny size oldLen newLen newcap noscan).capmem ≤ maxAlloc) :
    GrowOk size oldLen newLen (growAny size oldLen newLen newcap noscan) := by
  unfold growAny at hok hcap ⊢
  have hmw := mul_nooverflow size newcap hs hok
  have hm : (mulUintptr size newcap).1 = size * newcap := by
    unfold mulUintptr; split <;> exact Nat.mod_eq_of_lt hmw
  simp only [hm] at hok hcap ⊢
  have hr := roundupsize_ge (size * newcap) noscan hmw
  have hnc : newcap ≤ roundupsize (size * newcap) noscan / size :=
    (Nat.le_div_iff_mul_le hs0).mpr (by rw [Nat.mul_comm]; exact hr.1)
  have hdm := Nat.div_mul_le_self (roundupsize (size * newcap) noscan) size
  have hc : roundupsize (size * newcap) noscan / size * size % W =
      roundupsize (size * newcap) noscan / size * size := Nat.mod_eq_of_lt (by omega)
  rw [hc] at hcap ⊢
  have l1 : oldLen * size ≤ newLen * size := Nat.mul_le_mul_right _ h1
  have l2 : newLen * size ≤ newcap * size := Nat.mul_le_mul_right _ h2
  have l3 : newcap * size ≤ roundupsize (size * newcap) noscan / size * size := Nat.mul_le_mul_right _ hnc
  have e1 : oldLen * size % W = oldLen * size := Nat.mod_eq_of_lt (by rw [Nat.mul_comm] at hmw; omega)
  have e2 : newLen * size % W = newLen * size := Nat.mod_eq_of_lt (by rw [Nat.mul_comm] at hmw; omega)
  have hq : roundupsize (size * newcap) noscan / size ≤ roundupsize (size * newcap) noscan / size * size :=
    Nat.le_mul_of_pos_right _ hs0
  have hM : maxAlloc = 2^47 := rfl
  have hW : W = 2^64 := rfl
  unfold GrowOk; dsimp only
  refine ⟨e1, e2, ?_, ?_, ?_, ?_, ?_⟩ <;> omega

/-! ## The cards of the copy (runtime/core/src/malloc.c rt_card_range, gc.c rt_wbmove)

With a barrier, growslice copies the old elements of a type with pointers by rt_wbmove(p,
oldPtr, lenmem), which calls rt_card_range(p, lenmem). That marks the cards i & RT_CARD_MASK for
dst >> 9 <= i <= (dst + n - 1) >> 9 (words). Every byte the copy writes is on a marked card. -/

def cardOf (x : Nat) : Nat := x / 2^9 % 2^27

/-- the cards that rt_card_range(dst, n) marks, for n > 0 -/
def marked (dst n c : Nat) : Prop :=
  ∃ i, dst / 2^9 ≤ i ∧ i ≤ ((dst + n - 1) % W) / 2^9 ∧ c = i % 2^27

theorem card_cover (dst n x : Nat) (hw : dst + n ≤ W) (h1 : dst ≤ x) (h2 : x < dst + n) :
    marked dst n (cardOf x) := by
  have e : (dst + n - 1) % W = dst + n - 1 := Nat.mod_eq_of_lt (by omega)
  refine ⟨x / 2^9, Nat.div_le_div_right h1, ?_, rfl⟩
  rw [e]; exact Nat.div_le_div_right (by omega)

/-- growslice: an allocation of capmem bytes at p (p + capmem <= 2^64) holds the copy, and
every byte of the old elements in it is on a card that rt_wbmove marks. -/
theorem grow_cards (size oldLen newLen p x : Nat) (g : Grow) (hg : GrowOk size oldLen newLen g)
    (hp : p + g.capmem ≤ W) (h1 : p ≤ x) (h2 : x < p + g.lenmem) :
    marked p g.lenmem (cardOf x) :=
  card_cover p g.lenmem x (by unfold GrowOk at hg; omega) h1 h2

end SliceGrow

#print axioms SliceGrow.nextslicecap_ge
#print axioms SliceGrow.grow_fits
#print axioms SliceGrow.roundupsize_ge
#print axioms SliceGrow.grow1_ok
#print axioms SliceGrow.growPtr_ok
#print axioms SliceGrow.growPow2_ok
#print axioms SliceGrow.growAny_ok
#print axioms SliceGrow.grow_cards
