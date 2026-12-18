/-
  AxiomCheck.lean — Compile-time axiom audit for all Aperture formal theorems.
  Compiled by `lake build` to confirm zero `sorryAx` and zero custom axioms.
-/

import AeroInvariants.MassCG
import AeroInvariants.StaticStability
import AeroInvariants.AttitudeSymmetry

#print axioms Aperture.Formal.MassCG.totalMass_append
#print axioms Aperture.Formal.MassCG.totalMass_nonneg
#print axioms Aperture.Formal.MassCG.cgX_in_convex_hull
#print axioms Aperture.Formal.StaticStability.staticMargin_pos_iff
#print axioms Aperture.Formal.StaticStability.longitudinal_static_stability_iff
#print axioms Aperture.Formal.StaticStability.longitudinal_neutral_stability_iff
#print axioms Aperture.Formal.StaticStability.longitudinal_static_instability_iff
#print axioms Aperture.Formal.AttitudeSymmetry.quat_normSq_mul
#print axioms Aperture.Formal.AttitudeSymmetry.unit_quat_mul_unit
#print axioms Aperture.Formal.AttitudeSymmetry.euler_zyx_gimbal_safe
#print axioms Aperture.Formal.AttitudeSymmetry.odd_moment_zero_at_zero_sideslip
#print axioms Aperture.Formal.AttitudeSymmetry.xz_symmetric_wing_zero_lateral_moments
