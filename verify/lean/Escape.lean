/-
Escape.lean: go-escape's use rules (backend/lib/Dialect/Go/Escape.cpp), on a provenance model.

Model. Every runtime value carries the set of allocations whose address it may contain (its
provenance). Instructions, one per row of the use table:
  alloc d            d := a fresh object; its provenance is {that allocation}
  derive d srcs      gep, go.index, go.slice, select, insertvalue/extractvalue, block argument
                     passing, go.make_iface data, go.box, go.make_closure capture, nocopy
                     bytes_to_str: d's provenance is within the union of the sources'
  load d addr        d := memory at addr (the address operand is harmless)
  store v addr       memory at addr := v (the address operand is harmless)
  pure d srcs        icmp, copying string ops, map key reads: d carries no provenance
  call d args        direct call whose parameters have go.noescape: by the summary contract the
                     callee neither keeps nor returns the arguments' provenance, and what it
                     writes to memory carries none of it
  sink v             everything else: return, ptrtoint, go.go, chan send, map update, indirect
                     and interface calls, call arguments without go.noescape, branch conditions
An execution is any sequence of instruction instances of the function (so any CFG path, any
number of loop iterations), SSA style: each instance writes its destination.

The analysis: the taint set T is closed under the rules (alloc's d is in T; a derive with a
tainted source has a tainted destination). The allocation does not escape when no store has
a tainted value operand, no sink has a tainted operand, and no non-pure, non-derive use is
of a tainted value except as a load or store address or a noescape call argument.

Theorem `no_escape`: then in every execution, every value whose provenance contains the
allocation is named in T, no memory cell ever holds such a value, and no sink receives one.
So nothing outside the frame can reach the object when the function returns, and it can live
on the stack. Trusted: the summary contract of go.noescape callees (for functions in the
module it is the greatest fixpoint the pass computes; for declarations it is the frontend's
or a previous compile's promise). internal/abi.NoEscape under MARMOT_NOESCAPEFN is such a
call although it returns its argument: as for gc, its callers promise that the pointer it
returns does not outlive their frame, so the model's call row (no provenance in d) holds by
that promise alone (verify/ssacheck Env.NoEscapeFunc).

The cycle rule (one stack slot reused by every execution of an allocation in a CFG cycle) is
`Cycle.cycle_inv` and `Cycle.read_current` below.
-/

namespace Escape

abbrev Name := Nat
abbrev Alloc := Nat

/-- a value: an opaque payload and its provenance -/
structure Val where
  bits : Nat
  prov : Alloc → Prop

inductive Instr where
  | alloc (d : Name) (a : Alloc)
  | derive (d : Name) (srcs : List Name)
  | load (d : Name) (addr : Name)
  | store (v : Name) (addr : Name)
  | pure (d : Name) (srcs : List Name)
  | call (d : Name) (args : List Name)
  | sink (v : Name)

structure St where
  env : Name → Val
  mem : Nat → Val
  /-- provenance received by sinks so far -/
  out : Alloc → Prop

/-- One step. Nondeterministic parts (bit payloads, the cell an address denotes, what a call
returns and writes) are free; provenance follows the table. `own` holds this frame's
allocation sites (a callee cannot create objects of them). -/
inductive Step (own : Alloc → Prop) : St → Instr → St → Prop
  | alloc (s : St) (d : Name) (a : Alloc) (bits : Nat) :
      Step own s (.alloc d a) { s with env := fun x => if x = d then ⟨bits, fun b => b = a⟩ else s.env x }
  | derive (s : St) (d : Name) (srcs : List Name) (v : Val)
      (h : ∀ b, v.prov b → ∃ x ∈ srcs, (s.env x).prov b) :
      Step own s (.derive d srcs) { s with env := fun x => if x = d then v else s.env x }
  | load (s : St) (d addr : Name) (cell : Nat) :
      Step own s (.load d addr) { s with env := fun x => if x = d then s.mem cell else s.env x }
  | store (s : St) (v addr : Name) (cell : Nat) :
      Step own s (.store v addr) { s with mem := fun c => if c = cell then s.env v else s.mem c }
  | pure (s : St) (d : Name) (srcs : List Name) (bits : Nat) :
      Step own s (.pure d srcs) { s with env := fun x => if x = d then ⟨bits, fun _ => False⟩ else s.env x }
  | call (s : St) (d : Name) (args : List Name) (r : Val) (mem' : Nat → Val)
      -- the summary contract: what the callee returns or leaves in memory comes from memory,
      -- or is an object the callee created (not of this frame's sites); never from the
      -- noescape arguments alone
      (hr : ∀ b, r.prov b → (∃ c, (s.mem c).prov b) ∨ ¬ own b)
      (hm : ∀ c b, (mem' c).prov b → (∃ c', (s.mem c').prov b) ∨ ¬ own b) :
      Step own s (.call d args) { s with env := fun x => if x = d then r else s.env x, mem := mem' }
  | sink (s : St) (v : Name) :
      Step own s (.sink v) { s with out := fun b => s.out b ∨ (s.env v).prov b }

inductive Run (own : Alloc → Prop) (prog : List Instr) : St → St → Prop
  | nil (s : St) : Run own prog s s
  | step (s s' s'' : St) (i : Instr) (hi : i ∈ prog) (h1 : Step own s i s') (h2 : Run own prog s' s'') :
      Run own prog s s''

/-- the analysis for allocation site a over the instructions of the function -/
structure NoEscape (prog : List Instr) (a : Alloc) (T : Name → Prop) : Prop where
  alloc_t : ∀ d, .alloc d a ∈ prog → T d
  derive_t : ∀ d srcs, .derive d srcs ∈ prog → (∃ x ∈ srcs, T x) → T d
  store_ok : ∀ v addr, .store v addr ∈ prog → ¬ T v
  sink_ok : ∀ v, .sink v ∈ prog → ¬ T v

def Inv (a : Alloc) (T : Name → Prop) (s : St) : Prop :=
  (∀ x, (s.env x).prov a → T x) ∧ (∀ c, ¬ (s.mem c).prov a) ∧ ¬ s.out a

theorem step_inv (own : Alloc → Prop) (prog : List Instr) (a : Alloc) (ha : own a) (T : Name → Prop)
    (h : NoEscape prog a T) (i : Instr) (hi : i ∈ prog) (s s' : St) (st : Step own s i s')
    (inv : Inv a T s) : Inv a T s' := by
  obtain ⟨he, hm, ho⟩ := inv
  cases st with
  | alloc d b bits =>
    refine ⟨fun x hx => ?_, hm, ho⟩
    by_cases e : x = d
    · subst e; simp only [ite_true] at hx; subst hx; exact h.alloc_t x hi
    · simp only [e, ite_false] at hx; exact he x hx
  | derive d srcs v hv =>
    refine ⟨fun x hx => ?_, hm, ho⟩
    by_cases e : x = d
    · subst e; simp only [ite_true] at hx
      obtain ⟨y, hy, hp⟩ := hv a hx
      exact h.derive_t x srcs hi ⟨y, hy, he y hp⟩
    · simp only [e, ite_false] at hx; exact he x hx
  | load d addr cell =>
    refine ⟨fun x hx => ?_, hm, ho⟩
    by_cases e : x = d
    · subst e; simp only [ite_true] at hx; exact absurd hx (hm cell)
    · simp only [e, ite_false] at hx; exact he x hx
  | store v addr cell =>
    refine ⟨he, fun c hc => ?_, ho⟩
    by_cases e : c = cell
    · simp only [e, ite_true] at hc; exact h.store_ok v addr hi (he v hc)
    · simp only [e, ite_false] at hc; exact hm c hc
  | pure d srcs bits =>
    refine ⟨fun x hx => ?_, hm, ho⟩
    by_cases e : x = d
    · subst e; simp at hx
    · simp only [e, ite_false] at hx; exact he x hx
  | call d args r mem' hr hmem =>
    refine ⟨fun x hx => ?_, fun c hc => ?_, ho⟩
    · by_cases e : x = d
      · subst e; simp only [ite_true] at hx
        rcases hr a hx with ⟨c, hc⟩ | hn
        · exact absurd hc (hm c)
        · exact absurd ha hn
      · simp only [e, ite_false] at hx; exact he x hx
    · rcases hmem c a hc with ⟨c', hc'⟩ | hn
      · exact hm c' hc'
      · exact hn ha
  | sink v =>
    refine ⟨he, hm, fun ho' => ?_⟩
    rcases ho' with ho' | ho'
    · exact ho ho'
    · exact h.sink_ok v hi (he v ho')

/-- go-escape is sound on the model: from a state where nothing holds the allocation's
address (before it runs), every execution keeps the address out of memory and out of every
sink, and only tainted names hold it. -/
theorem no_escape (own : Alloc → Prop) (prog : List Instr) (a : Alloc) (ha : own a) (T : Name → Prop)
    (h : NoEscape prog a T) (s s' : St) (r : Run own prog s s') (inv : Inv a T s) : Inv a T s' := by
  induction r with
  | nil => exact inv
  | step s s' s'' i hi h1 _ ih => exact ih (step_inv own prog a ha T h i hi s s' h1 inv)

/-- No sink ever receives the allocation's address. -/
theorem out_never (own : Alloc → Prop) (prog : List Instr) (a : Alloc) (ha : own a) (T : Name → Prop)
    (h : NoEscape prog a T) (s s' : St) (r : Run own prog s s') (inv : Inv a T s) : ¬ s'.out a :=
  (no_escape own prog a ha T h s s' r inv).2.2

/-- the names an instruction reads -/
def reads : Instr → List Name
  | .alloc _ _ => []
  | .derive _ srcs => srcs
  | .load _ addr => [addr]
  | .store v addr => [v, addr]
  | .pure _ srcs => srcs
  | .call _ args => args
  | .sink v => [v]

/-- In-place reuse (reuse.go, as corrected after verify/testdata/progs/reusealias.go): the
chain values of an append chain are the taint set T of its backing array a (element
accesses only load and store through addresses, slices are never stored or passed on). If
after the freeing append no instruction reads a name of T (no chain value is used after the
free on any path), then no instruction after the free reads a value that can point to the
freed array, and memory holds none: the free is invisible. The run after the free starts
from a state where the invariant holds (by `no_escape` over the run up to the free). -/
theorem no_use_after_free (own : Alloc → Prop) (prog : List Instr) (a : Alloc) (ha : own a)
    (T : Name → Prop) (h : NoEscape prog a T) (s s' : St) (r : Run own prog s s') (inv : Inv a T s)
    (dead : ∀ i ∈ prog, ∀ x ∈ reads i, ¬ T x) :
    Inv a T s' ∧ ∀ i ∈ prog, ∀ x ∈ reads i, ¬ (s'.env x).prov a := by
  have hi := no_escape own prog a ha T h s s' r inv
  exact ⟨hi, fun i hi' x hx hp => dead i hi' x hx (hi.1 x hp)⟩

/-! ## The cycle rule: one stack slot for an allocation in a loop

An allocation inside a CFG cycle runs many times; the pass gives it one stack slot, so each
execution overwrites the object of the previous one. That is safe when no value of an older
instance is ever read after a newer one is made. The model counts the instances of site a and
gives each value a provenance of (site, instance) pairs. fresh holds the names defined since
the last execution of the allocation.

Hypothesis (SSA, from the cycle rule): every read of a tainted name happens after that name
was defined, since the last execution of the allocation. Why it holds: the cycle rule makes
go-escape treat a tainted value that is a successor operand (a block argument) or that reaches
go.defer as an escape, so every tainted name is the allocation's result or derived from
tainted operands, and its definition is dominated by the allocation (SSA operands dominate
their uses). Its definition dominates each use. Then on every walk to a use, the allocation
does not occur after the last execution of the definition: that is T3 of verify/bend/cfg.bend
(the fact Sink instantiates), with b the allocation and d the definition. A definition that
is the allocation itself is redefined by it.

Theorem cycle_inv: under NoEscape and that hypothesis, in every execution, memory and sinks
never hold any instance of a, every name holding an instance is tainted, and a fresh name holds
only the newest instance. Corollary read_current: every instruction reads only values of the
newest instance, through any operand (addresses included). So when the allocation runs again,
nothing will read the old object: overwriting its slot is invisible.
-/

namespace Cycle

structure CVal where
  prov : Alloc → Nat → Prop

structure CSt where
  env : Name → CVal
  mem : Nat → CVal
  out : Alloc → Nat → Prop
  /-- instances of site a so far -/
  inst : Nat
  /-- names defined since the last execution of the allocation of a -/
  fresh : Name → Prop

def setv (s : CSt) (d : Name) (v : CVal) : CSt :=
  { s with env := fun x => if x = d then v else s.env x, fresh := fun x => x = d ∨ s.fresh x }

inductive Step (own : Alloc → Prop) (a : Alloc) : CSt → Instr → CSt → Prop
  | alloc_a (s : CSt) (d : Name) :
      Step own a s (.alloc d a)
        { s with env := fun x => if x = d then ⟨fun c k => c = a ∧ k = s.inst + 1⟩ else s.env x,
                 inst := s.inst + 1, fresh := fun x => x = d }
  | alloc (s : CSt) (d : Name) (b : Alloc) (hb : b ≠ a) (n : Nat) :
      Step own a s (.alloc d b) (setv s d ⟨fun c k => c = b ∧ k = n⟩)
  | derive (s : CSt) (d : Name) (srcs : List Name) (v : CVal)
      (h : ∀ c k, v.prov c k → ∃ x ∈ srcs, (s.env x).prov c k) :
      Step own a s (.derive d srcs) (setv s d v)
  | load (s : CSt) (d addr : Name) (cell : Nat) :
      Step own a s (.load d addr) (setv s d (s.mem cell))
  | store (s : CSt) (v addr : Name) (cell : Nat) :
      Step own a s (.store v addr) { s with mem := fun c => if c = cell then s.env v else s.mem c }
  | pure (s : CSt) (d : Name) (srcs : List Name) :
      Step own a s (.pure d srcs) (setv s d ⟨fun _ _ => False⟩)
  | call (s : CSt) (d : Name) (args : List Name) (r : CVal) (mem' : Nat → CVal)
      (hr : ∀ c k, r.prov c k → (∃ cl, (s.mem cl).prov c k) ∨ ¬ own c)
      (hm : ∀ cl c k, (mem' cl).prov c k → (∃ cl', (s.mem cl').prov c k) ∨ ¬ own c) :
      Step own a s (.call d args) { setv s d r with mem := mem' }
  | sink (s : CSt) (v : Name) :
      Step own a s (.sink v) { s with out := fun c k => s.out c k ∨ (s.env v).prov c k }

/-- executions in which every read of a tainted name is fresh (the SSA hypothesis) -/
inductive Run (own : Alloc → Prop) (a : Alloc) (T : Name → Prop) (prog : List Instr) : CSt → CSt → Prop
  | nil (s : CSt) : Run own a T prog s s
  | step (s s' s'' : CSt) (i : Instr) (hi : i ∈ prog) (hr : ∀ x ∈ reads i, T x → s.fresh x)
      (h1 : Step own a s i s') (h2 : Run own a T prog s' s'') : Run own a T prog s s''

def CInv (a : Alloc) (T : Name → Prop) (s : CSt) : Prop :=
  (∀ x k, (s.env x).prov a k → T x ∧ k ≤ s.inst ∧ (s.fresh x → k = s.inst)) ∧
  (∀ cl k, ¬ (s.mem cl).prov a k) ∧ (∀ k, ¬ s.out a k)

theorem setv_inv (a : Alloc) (T : Name → Prop) (s : CSt) (d : Name) (v : CVal)
    (inv : CInv a T s) (hv : ∀ k, v.prov a k → T d ∧ k = s.inst) : CInv a T (setv s d v) := by
  obtain ⟨he, hm, ho⟩ := inv
  refine ⟨fun x k hx => ?_, hm, ho⟩
  unfold setv at hx ⊢
  by_cases e : x = d
  · subst e; simp only [ite_true] at hx
    obtain ⟨t, rfl⟩ := hv k hx
    exact ⟨t, Nat.le_refl _, fun _ => rfl⟩
  · simp only [e, ite_false] at hx
    obtain ⟨t, l, f⟩ := he x k hx
    exact ⟨t, l, fun hf => f (by simpa [e] using hf)⟩

theorem step_cinv (own : Alloc → Prop) (prog : List Instr) (a : Alloc) (ha : own a)
    (T : Name → Prop) (h : NoEscape prog a T) (i : Instr) (hi : i ∈ prog) (s s' : CSt)
    (hr : ∀ x ∈ reads i, T x → s.fresh x) (st : Step own a s i s')
    (inv : CInv a T s) : CInv a T s' := by
  have inv0 := inv
  obtain ⟨he, hm, ho⟩ := inv
  cases st with
  | alloc_a d =>
    refine ⟨fun x k hx => ?_, hm, ho⟩
    by_cases e : x = d
    · subst e; simp only [ite_true] at hx
      obtain ⟨_, rfl⟩ := hx
      exact ⟨h.alloc_t x hi, Nat.le_refl _, fun _ => rfl⟩
    · simp only [e, ite_false] at hx
      obtain ⟨t, l, _⟩ := he x k hx
      exact ⟨t, Nat.le_succ_of_le l, fun hf => absurd hf e⟩
  | alloc d b hb n =>
    exact setv_inv a T s d _ inv0 (fun k hk => absurd hk.1.symm hb)
  | derive d srcs v hv =>
    apply setv_inv a T s d v inv0
    intro k hk
    obtain ⟨y, hy, hp⟩ := hv a k hk
    obtain ⟨t, _, f⟩ := he y k hp
    exact ⟨h.derive_t d srcs hi ⟨y, hy, t⟩, f (hr y hy t)⟩
  | load d addr cell =>
    exact setv_inv a T s d _ inv0 (fun k hk => absurd hk (hm cell k))
  | store v addr cell =>
    refine ⟨he, fun c k hc => ?_, ho⟩
    by_cases e : c = cell
    · simp only [e, ite_true] at hc; exact h.store_ok v addr hi (he v k hc).1
    · simp only [e, ite_false] at hc; exact hm c k hc
  | pure d srcs =>
    exact setv_inv a T s d _ inv0 (fun k hk => hk.elim)
  | call d args r mem' hr' hmem =>
    have i1 := setv_inv a T s d r inv0 (fun k hk => by
      rcases hr' a k hk with ⟨c, hc⟩ | hn
      · exact absurd hc (hm c k)
      · exact absurd ha hn)
    refine ⟨i1.1, fun c k hc => ?_, ho⟩
    rcases hmem c a k hc with ⟨c', hc'⟩ | hn
    · exact hm c' k hc'
    · exact hn ha
  | sink v =>
    refine ⟨he, hm, fun k ho' => ?_⟩
    rcases ho' with ho' | ho'
    · exact ho k ho'
    · exact h.sink_ok v hi (he v k ho').1

theorem cycle_inv (own : Alloc → Prop) (prog : List Instr) (a : Alloc) (ha : own a)
    (T : Name → Prop) (h : NoEscape prog a T) (s s' : CSt) (r : Run own a T prog s s')
    (inv : CInv a T s) : CInv a T s' := by
  induction r with
  | nil => exact inv
  | step s s' s'' i hi hr h1 _ ih => exact ih (step_cinv own prog a ha T h i hi s s' hr h1 inv)

/-- every read sees only the newest instance -/
theorem read_current (a : Alloc) (T : Name → Prop) (s : CSt) (inv : CInv a T s) (i : Instr)
    (hr : ∀ x ∈ reads i, T x → s.fresh x) : ∀ x ∈ reads i, ∀ k, (s.env x).prov a k → k = s.inst := by
  intro x hx k hk
  obtain ⟨t, _, f⟩ := inv.1 x k hk
  exact f (hr x hx t)

/-- the start: nothing holds any instance -/
theorem init_cinv (a : Alloc) (T : Name → Prop) (mem : Nat → CVal) (hmem : ∀ cl k, ¬ (mem cl).prov a k) :
    CInv a T { env := fun _ => ⟨fun _ _ => False⟩, mem := mem, out := fun _ _ => False, inst := 0,
               fresh := fun _ => False } :=
  ⟨fun _ _ h => h.elim, hmem, fun _ h => h⟩

/-- Not vacuous: without the hypothesis (a tainted name read after a newer allocation, the
block argument pattern the cycle rule rejects), a read sees an older instance. -/
example : ∃ s s', Step (fun _ => True) 0 s (.alloc 1 0) s' ∧ (s.env 2).prov 0 1 ∧
    (s'.env 2).prov 0 1 ∧ s'.inst = 2 := by
  let s : CSt := { env := fun x => if x = 2 then ⟨fun c k => c = 0 ∧ k = 1⟩ else ⟨fun _ _ => False⟩,
                   mem := fun _ => ⟨fun _ _ => False⟩, out := fun _ _ => False, inst := 1,
                   fresh := fun _ => False }
  exact ⟨s, _, Step.alloc_a s 1, by simp [s], by simp [s], rfl⟩

end Cycle

end Escape

#print axioms Escape.no_escape
#print axioms Escape.no_use_after_free
#print axioms Escape.Cycle.cycle_inv
#print axioms Escape.Cycle.read_current
#print axioms Escape.Cycle.init_cinv
