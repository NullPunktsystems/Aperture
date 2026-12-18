/-
  MassCG.lean — Formal Lean 4 proofs of Aperture's Additive Mass & CG
  Convex-Hull invariants (zero sorry, zero custom axioms).
-/

namespace Aperture.Formal.MassCG

/-- A discrete point-mass component with mass `m` (kg) and longitudinal station `x` (m). -/
structure MassItem where
  mass : Rat
  x    : Rat
deriving Repr, DecidableEq

/-- Exact additive total mass of a list of components. -/
def totalMass : List MassItem -> Rat
  | [] => 0
  | it :: rest => it.mass + totalMass rest

/-- Exact mass-weighted longitudinal moment `sum(m_i * x_i)`. -/
def weightedX : List MassItem -> Rat
  | [] => 0
  | it :: rest => it.mass * it.x + weightedX rest

/-- Longitudinal center of gravity `X_CG = sum(m_i * x_i) / sum(m_i)`. -/
def cgX (items : List MassItem) : Rat :=
  weightedX items / totalMass items

/-- Additive Mass Theorem: concatenating two assemblies sums their total masses exactly. -/
theorem totalMass_append (a b : List MassItem) :
    totalMass (a ++ b) = totalMass a + totalMass b := by
  induction a with
  | nil => simp [totalMass, Rat.zero_add]
  | cons hd tl ih =>
    simp [totalMass, ih, Rat.add_assoc]

/-- Additive Moment Theorem: concatenating two assemblies sums their weighted moments exactly. -/
theorem weightedX_append (a b : List MassItem) :
    weightedX (a ++ b) = weightedX a + weightedX b := by
  induction a with
  | nil => simp [weightedX, Rat.zero_add]
  | cons hd tl ih =>
    simp [weightedX, ih, Rat.add_assoc]

/-- Non-negative components always yield non-negative total mass. -/
theorem totalMass_nonneg (items : List MassItem)
    (hNonneg : ∀ it ∈ items, (0 : Rat) ≤ it.mass) :
    (0 : Rat) ≤ totalMass items := by
  induction items with
  | nil => simp [totalMass]
  | cons hd tl ih =>
    have hHd : (0 : Rat) ≤ hd.mass := hNonneg hd (List.mem_cons_self ..)
    have hTl : (0 : Rat) ≤ totalMass tl := ih (fun it h => hNonneg it (List.mem_cons_of_mem _ h))
    simp only [totalMass]
    grind

/-- Weighted moment lower bound: if `m_i >= 0` and `lo <= x_i`, then `lo * M <= sum(m_i * x_i)`. -/
theorem weightedX_ge_mul_totalMass (items : List MassItem) (lo : Rat)
    (hNonneg : ∀ it ∈ items, (0 : Rat) ≤ it.mass)
    (hLo : ∀ it ∈ items, lo ≤ it.x) :
    lo * totalMass items ≤ weightedX items := by
  induction items with
  | nil => simp [totalMass, weightedX]
  | cons hd tl ih =>
    have hHdM : (0 : Rat) ≤ hd.mass := hNonneg hd (List.mem_cons_self ..)
    have hHdX : lo ≤ hd.x := hLo hd (List.mem_cons_self ..)
    have hTl := ih
      (fun it h => hNonneg it (List.mem_cons_of_mem _ h))
      (fun it h => hLo it (List.mem_cons_of_mem _ h))
    have hProd : hd.mass * lo ≤ hd.mass * hd.x := Rat.mul_le_mul_of_nonneg_left hHdX hHdM
    simp only [totalMass, weightedX]
    grind

/-- Weighted moment upper bound: if `m_i >= 0` and `x_i <= hi`, then `sum(m_i * x_i) <= hi * M`. -/
theorem weightedX_le_mul_totalMass (items : List MassItem) (hi : Rat)
    (hNonneg : ∀ it ∈ items, (0 : Rat) ≤ it.mass)
    (hHi : ∀ it ∈ items, it.x ≤ hi) :
    weightedX items ≤ hi * totalMass items := by
  induction items with
  | nil => simp [totalMass, weightedX]
  | cons hd tl ih =>
    have hHdM : (0 : Rat) ≤ hd.mass := hNonneg hd (List.mem_cons_self ..)
    have hHdX : hd.x ≤ hi := hHi hd (List.mem_cons_self ..)
    have hTl := ih
      (fun it h => hNonneg it (List.mem_cons_of_mem _ h))
      (fun it h => hHi it (List.mem_cons_of_mem _ h))
    have hProd : hd.mass * hd.x ≤ hd.mass * hi := Rat.mul_le_mul_of_nonneg_left hHdX hHdM
    simp only [totalMass, weightedX]
    grind

/-- CG Convex-Hull Theorem: for positive total mass with all `m_i >= 0` and
    `lo <= x_i <= hi`, the longitudinal CG `X_CG` lies within `[lo, hi]`. -/
theorem cgX_in_convex_hull (items : List MassItem) (lo hi : Rat)
    (hNonneg : ∀ it ∈ items, (0 : Rat) ≤ it.mass)
    (hPos : (0 : Rat) < totalMass items)
    (hBounds : ∀ it ∈ items, lo ≤ it.x ∧ it.x ≤ hi) :
    lo ≤ cgX items ∧ cgX items ≤ hi := by
  have hLoMul := weightedX_ge_mul_totalMass items lo hNonneg (fun it h => (hBounds it h).1)
  have hHiMul := weightedX_le_mul_totalMass items hi hNonneg (fun it h => (hBounds it h).2)
  have hNe : totalMass items ≠ 0 := by grind
  have hInvPos : (0 : Rat) < (totalMass items)⁻¹ := Rat.inv_pos.mpr hPos
  have hInvNonneg : (0 : Rat) ≤ (totalMass items)⁻¹ := Rat.le_of_lt hInvPos
  have h1 := Rat.mul_le_mul_of_nonneg_right hLoMul hInvNonneg
  have h2 := Rat.mul_le_mul_of_nonneg_right hHiMul hInvNonneg
  have hLoCancel : lo * totalMass items * (totalMass items)⁻¹ = lo := by
    rw [Rat.mul_assoc, Rat.mul_inv_cancel _ hNe, Rat.mul_one]
  have hHiCancel : hi * totalMass items * (totalMass items)⁻¹ = hi := by
    rw [Rat.mul_assoc, Rat.mul_inv_cancel _ hNe, Rat.mul_one]
  rw [hLoCancel] at h1
  rw [hHiCancel] at h2
  unfold cgX
  rw [Rat.div_def]
  exact ⟨h1, h2⟩

end Aperture.Formal.MassCG
