/-
  StaticStability.lean — Formal Lean 4 proofs of Aperture's Longitudinal Static
  Stability Sign Theorem (zero sorry, zero custom axioms).
-/

namespace Aperture.Formal.StaticStability

/-- Nondimensional Static Margin `SM = (X_NP - X_CG) / MAC`. -/
def staticMargin (xNP xCG mac : Rat) : Rat :=
  (xNP - xCG) / mac

/-- Pitching-moment slope `Cm_alpha = -CL_alpha * SM`. -/
def cmAlpha (clAlpha sm : Rat) : Rat :=
  -(clAlpha * sm)

/-- Positive Static Margin iff Neutral Point is aft of CG (`X_NP > X_CG`) for `MAC > 0`. -/
theorem staticMargin_pos_iff (xNP xCG mac : Rat) (hMAC : (0 : Rat) < mac) :
    (0 : Rat) < staticMargin xNP xCG mac ↔ xCG < xNP := by
  unfold staticMargin
  rw [Rat.div_def]
  have hNe : mac ≠ 0 := by grind
  have hInvPos : (0 : Rat) < mac⁻¹ := Rat.inv_pos.mpr hMAC
  constructor
  · intro hPos
    have hMul := Rat.mul_pos hPos hMAC
    have hCancel : (xNP - xCG) * mac⁻¹ * mac = xNP - xCG := by
      rw [Rat.mul_assoc, Rat.inv_mul_cancel _ hNe, Rat.mul_one]
    rw [hCancel] at hMul
    grind
  · intro hLt
    have hDiff : (0 : Rat) < xNP - xCG := by grind
    exact Rat.mul_pos hDiff hInvPos

/-- Longitudinal Static Stability Sign Theorem:
    For `CL_alpha > 0` and `MAC > 0`, `SM > 0 ↔ Cm_alpha < 0`. -/
theorem longitudinal_static_stability_iff (xNP xCG mac clAlpha : Rat)
    (hCL : (0 : Rat) < clAlpha) (_hMAC : (0 : Rat) < mac) :
    (0 : Rat) < staticMargin xNP xCG mac ↔ cmAlpha clAlpha (staticMargin xNP xCG mac) < 0 := by
  unfold cmAlpha
  have hNe : clAlpha ≠ 0 := by grind
  have hInvCL : (0 : Rat) < clAlpha⁻¹ := Rat.inv_pos.mpr hCL
  constructor
  · intro hSM
    have hProd : (0 : Rat) < clAlpha * staticMargin xNP xCG mac := Rat.mul_pos hCL hSM
    grind
  · intro hCm
    have hProd : (0 : Rat) < clAlpha * staticMargin xNP xCG mac := by grind
    have hMul := Rat.mul_pos hInvCL hProd
    have hCancel : clAlpha⁻¹ * (clAlpha * staticMargin xNP xCG mac) = staticMargin xNP xCG mac := by
      rw [← Rat.mul_assoc, Rat.inv_mul_cancel _ hNe, Rat.one_mul]
    rw [hCancel] at hMul
    exact hMul

/-- Neutral stability boundary: `SM = 0 ↔ Cm_alpha = 0` for `CL_alpha > 0` and `MAC > 0`. -/
theorem longitudinal_neutral_stability_iff (xNP xCG mac clAlpha : Rat)
    (hCL : (0 : Rat) < clAlpha) (_hMAC : (0 : Rat) < mac) :
    staticMargin xNP xCG mac = 0 ↔ cmAlpha clAlpha (staticMargin xNP xCG mac) = 0 := by
  unfold cmAlpha
  have hNe : clAlpha ≠ 0 := by grind
  constructor
  · intro h0
    rw [h0]
    grind
  · intro hCm
    have hProd : clAlpha * staticMargin xNP xCG mac = 0 := by grind
    have hMul : clAlpha⁻¹ * (clAlpha * staticMargin xNP xCG mac) = 0 := by
      rw [hProd]; grind
    have hCancel : clAlpha⁻¹ * (clAlpha * staticMargin xNP xCG mac) = staticMargin xNP xCG mac := by
      rw [← Rat.mul_assoc, Rat.inv_mul_cancel _ hNe, Rat.one_mul]
    rw [hCancel] at hMul
    exact hMul

/-- Unstable regime: `SM < 0 ↔ Cm_alpha > 0` for `CL_alpha > 0` and `MAC > 0`. -/
theorem longitudinal_static_instability_iff (xNP xCG mac clAlpha : Rat)
    (hCL : (0 : Rat) < clAlpha) (_hMAC : (0 : Rat) < mac) :
    staticMargin xNP xCG mac < 0 ↔ (0 : Rat) < cmAlpha clAlpha (staticMargin xNP xCG mac) := by
  unfold cmAlpha
  have hNe : clAlpha ≠ 0 := by grind
  have hInvCL : (0 : Rat) < clAlpha⁻¹ := Rat.inv_pos.mpr hCL
  constructor
  · intro hSM
    have hNegSM : (0 : Rat) < -staticMargin xNP xCG mac := by grind
    have hProd := Rat.mul_pos hCL hNegSM
    grind
  · intro hCm
    have hProd : (0 : Rat) < clAlpha * (-staticMargin xNP xCG mac) := by grind
    have hMul := Rat.mul_pos hInvCL hProd
    have hCancel : clAlpha⁻¹ * (clAlpha * -staticMargin xNP xCG mac) = -staticMargin xNP xCG mac := by
      rw [← Rat.mul_assoc, Rat.inv_mul_cancel _ hNe, Rat.one_mul]
    rw [hCancel] at hMul
    grind

end Aperture.Formal.StaticStability
