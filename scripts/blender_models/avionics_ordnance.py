"""Avionics, radar, electro-optical, cannon, bay, and ordnance asset builders."""

import math

import bmesh
from mathutils import Euler, Matrix, Vector

from common import (
    add_bevel,
    add_radial_array,
    add_solidify,
    bm_add_box,
    bm_add_cyl,
    bm_add_tube,
    make_obj,
    make_screw_revolve,
)


def build_aesa_radar():
    """6. Tilted circular AN/APG-77 AESA radar plate + T/R array + waveguide feed + gimbal."""
    tilt_deg = -18.0
    tilt_mat = Euler((0.0, math.radians(tilt_deg), 0.0), "XYZ").to_matrix().to_4x4()

    face_bm = bmesh.new()
    bmesh.ops.create_cone(
        face_bm, cap_ends=True, segments=32, radius1=0.38, radius2=0.36, depth=0.06,
        matrix=tilt_mat @ Matrix.Rotation(math.pi / 2, 4, "Y"),
    )
    for iy in range(-3, 4):
        for iz in range(-3, 4):
            y = iy * 0.088
            z = iz * 0.088
            if math.hypot(y, z) > 0.30:
                continue
            p = tilt_mat @ Vector((-0.036, y, z))
            bm_add_box(face_bm, p, (0.018, 0.070, 0.070), rot_deg=(0.0, tilt_deg, 0.0))
    add_bevel(make_obj("aesa_face", "hw_radar_face", face_bm), 0.005)

    feed_bm = bmesh.new()
    bmesh.ops.create_cone(
        feed_bm, cap_ends=True, segments=24, radius1=0.31, radius2=0.25, depth=0.14,
        matrix=tilt_mat @ Matrix.Translation((0.09, 0.0, 0.0)) @ Matrix.Rotation(math.pi / 2, 4, "Y"),
    )
    for ang_deg in range(0, 360, 60):
        ang = math.radians(ang_deg)
        p0 = tilt_mat @ Vector((0.06, 0.28 * math.cos(ang), 0.28 * math.sin(ang)))
        p1 = tilt_mat @ Vector((0.20, 0.14 * math.cos(ang), 0.14 * math.sin(ang)))
        bm_add_cyl(feed_bm, p0, p1, 0.018, 0.016, segs=8)
    make_obj("aesa_feed", "hw_radar_feed", feed_bm)

    gim_bm = bmesh.new()
    bm_add_box(gim_bm, (0.28, 0.0, 0.0), (0.06, 0.44, 0.44))
    bm_add_box(gim_bm, (0.20, -0.22, 0.0), (0.20, 0.045, 0.09))
    bm_add_box(gim_bm, (0.20, 0.22, 0.0), (0.20, 0.045, 0.09))
    bm_add_cyl(gim_bm, (0.16, 0.0, -0.20), (0.16, 0.0, 0.20), 0.025, 0.025, segs=10)
    add_bevel(make_obj("aesa_gimbal", "hw_radar_gimbal", gim_bm), 0.008)


def build_eots_turret():
    """7. Faceted 7-pane sapphire EOTS/IRST electro-optical prism turret."""
    hs_bm = bmesh.new()
    bmesh.ops.create_cone(
        hs_bm, cap_ends=True, segments=6, radius1=0.24, radius2=0.21, depth=0.08,
        matrix=Matrix.Translation((0.0, 0.0, 0.12)),
    )
    bm_add_box(hs_bm, (0.04, 0.0, 0.02), (0.14, 0.16, 0.14))
    add_bevel(make_obj("eots_housing", "hw_eots_housing", hs_bm), 0.008)

    pr_bm = bmesh.new()
    top_pts = [
        (-0.20, 0.0, 0.08),
        (-0.10, 0.17, 0.08),
        (0.11, 0.17, 0.08),
        (0.20, 0.0, 0.08),
        (0.11, -0.17, 0.08),
        (-0.10, -0.17, 0.08),
    ]
    bot_pts = [
        (-0.14, 0.0, -0.10),
        (-0.04, 0.11, -0.13),
        (0.10, 0.09, -0.10),
        (0.15, 0.0, -0.05),
        (0.10, -0.09, -0.10),
        (-0.04, -0.11, -0.13),
    ]
    tv = [pr_bm.verts.new(p) for p in top_pts]
    bv = [pr_bm.verts.new(p) for p in bot_pts]
    for i in range(6):
        inext = (i + 1) % 6
        pr_bm.faces.new((tv[i], tv[inext], bv[inext], bv[i]))
    pr_bm.faces.new(list(reversed(bv)))
    pr_bm.faces.new(tv)
    pr_obj = make_obj("eots_prism", "hw_eots_prism", pr_bm)
    add_bevel(pr_obj, 0.006, segments=1)

    ln_bm = bmesh.new()
    bm_add_cyl(ln_bm, (0.04, 0.0, 0.02), (-0.11, 0.0, -0.05), 0.062, 0.054, segs=16)
    bm_add_cyl(ln_bm, (-0.09, 0.0, -0.04), (-0.12, 0.0, -0.055), 0.046, 0.042, segs=16)
    make_obj("eots_lens", "hw_eots_lens", ln_bm)


def build_avionics_ecs_rack():
    """17. Multi-LRU finned ATR avionics & ECS rack."""
    rk_bm = bmesh.new()
    bm_add_box(rk_bm, (0.0, 0.0, -0.24), (0.52, 0.68, 0.035))
    bm_add_box(rk_bm, (0.25, 0.0, 0.0), (0.035, 0.68, 0.50))
    bm_add_box(rk_bm, (0.0, -0.33, 0.0), (0.52, 0.028, 0.50))
    bm_add_box(rk_bm, (0.0, 0.33, 0.0), (0.52, 0.028, 0.50))
    for ly in (-0.20, 0.0, 0.20):
        bm_add_box(rk_bm, (-0.01, ly, 0.01), (0.46, 0.175, 0.42))
        bm_add_tube(
            rk_bm,
            [(-0.24, ly - 0.05, 0.08), (-0.29, ly - 0.05, 0.08), (-0.29, ly + 0.05, 0.08), (-0.24, ly + 0.05, 0.08)],
            radius=0.009, segs=6,
        )
        bm_add_cyl(rk_bm, (-0.24, ly, -0.18), (-0.29, ly, -0.18), 0.016, 0.016, segs=8)
    add_bevel(make_obj("av_rack", "hw_avionics_rack", rk_bm), 0.005)

    fin_bm = bmesh.new()
    bm_add_box(fin_bm, (-0.01, -0.28, 0.235), (0.44, 0.010, 0.045))
    fin_obj = make_obj("av_fins", "hw_avionics_fins", fin_bm)
    mod = fin_obj.modifiers.new(name="FinArray", type="ARRAY")
    mod.count = 15
    mod.use_relative_offset = False
    mod.use_constant_offset = True
    mod.constant_offset_displace = (0.0, 0.040, 0.0)


def build_aim120_amraam():
    """10. AIM-120 AMRAAM BVR air-to-air missile."""
    prof = [
        (-1.82, 0.0),
        (-1.66, 0.042),
        (-1.46, 0.074),
        (-1.26, 0.089),
        (-0.50, 0.089),
        (-0.48, 0.094),
        (-0.44, 0.094),
        (-0.42, 0.089),
        (1.66, 0.089),
        (1.74, 0.072),
    ]
    make_screw_revolve("amraam_body", "hw_weapon_body", prof, steps=24)

    noz_prof = [
        (1.72, 0.072), (1.84, 0.068), (1.84, 0.056), (1.74, 0.046), (1.62, 0.062),
    ]
    make_screw_revolve("amraam_nozzle", "hw_weapon_nozzle", noz_prof, steps=20)

    fin_bm = bmesh.new()

    def add_fin_prism(bm, x_r0, x_r1, x_t0, x_t1, r0, r1, thick=0.010):
        ht = thick * 0.5
        pts_l = [(x_r0, -ht, r0), (x_r1, -ht, r0), (x_t1, -ht, r1), (x_t0, -ht, r1)]
        pts_r = [(x_r0, ht, r0), (x_r1, ht, r0), (x_t1, ht, r1), (x_t0, ht, r1)]
        vl = [bm.verts.new(p) for p in pts_l]
        vr = [bm.verts.new(p) for p in pts_r]
        bm.faces.new(list(reversed(vl)))
        bm.faces.new(vr)
        for i in range(4):
            inext = (i + 1) % 4
            bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))

    add_fin_prism(fin_bm, -0.18, 0.30, 0.14, 0.30, 0.086, 0.28, thick=0.012)
    add_fin_prism(fin_bm, 1.38, 1.72, 1.54, 1.72, 0.086, 0.29, thick=0.012)
    fin_obj = make_obj("amraam_fins", "hw_weapon_fins", fin_bm)
    fin_obj.rotation_euler = Euler((math.radians(45.0), 0.0, 0.0), "XYZ")
    add_radial_array(fin_obj, count=4, axis="X", center=(0.0, 0.0, 0.0))


def build_aim9x_sidewinder():
    """11. AIM-9X Sidewinder short-range IR missile."""
    prof = [
        (-1.50, 0.0),
        (-1.48, 0.036),
        (-1.44, 0.056),
        (-1.38, 0.064),
        (1.36, 0.064),
        (1.42, 0.054),
    ]
    make_screw_revolve("aim9x_body", "hw_weapon_body", prof, steps=22)

    noz_prof = [(1.40, 0.056), (1.50, 0.054), (1.50, 0.044), (1.42, 0.038), (1.34, 0.048)]
    make_screw_revolve("aim9x_nozzle", "hw_weapon_nozzle", noz_prof, steps=18)

    fin_bm = bmesh.new()
    for (x0, x1, xt0, xt1, r1) in [
        (-1.12, -0.84, -0.96, -0.84, 0.175),
        (1.06, 1.38, 1.20, 1.38, 0.21),
    ]:
        ht = 0.005
        vl = [fin_bm.verts.new(p) for p in ((x0, -ht, 0.062), (x1, -ht, 0.062), (xt1, -ht, r1), (xt0, -ht, r1))]
        vr = [fin_bm.verts.new(p) for p in ((x0, ht, 0.062), (x1, ht, 0.062), (xt1, ht, r1), (xt0, ht, r1))]
        fin_bm.faces.new(list(reversed(vl)))
        fin_bm.faces.new(vr)
        for i in range(4):
            inext = (i + 1) % 4
            fin_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
    fin_obj = make_obj("aim9x_fins", "hw_weapon_fins", fin_bm)
    fin_obj.rotation_euler = Euler((math.radians(45.0), 0.0, 0.0), "XYZ")
    add_radial_array(fin_obj, count=4, axis="X", center=(0.0, 0.0, 0.0))


def build_meteor_bvraam():
    """12. MBDA Meteor ramjet BVRAAM with twin chin ramjet intakes."""
    prof = [
        (-1.84, 0.0),
        (-1.66, 0.046),
        (-1.42, 0.080),
        (-1.18, 0.090),
        (1.66, 0.090),
        (1.76, 0.074),
    ]
    make_screw_revolve("meteor_body", "hw_weapon_body", prof, steps=24)

    in_bm = bmesh.new()
    for side in (-1.0, 1.0):
        bm_add_box(in_bm, (0.68, side * 0.082, -0.072), (1.52, 0.056, 0.068), rot_deg=(side * 30.0, 0.0, 0.0))
        bm_add_box(in_bm, (-0.12, side * 0.082, -0.068), (0.14, 0.056, 0.014), rot_deg=(side * 30.0, 16.0, 0.0))
    add_bevel(make_obj("meteor_intakes", "hw_weapon_body", in_bm), 0.005)

    noz_prof = [(1.74, 0.075), (1.86, 0.072), (1.86, 0.058), (1.76, 0.048), (1.64, 0.064)]
    make_screw_revolve("meteor_nozzle", "hw_weapon_nozzle", noz_prof, steps=20)

    fin_bm = bmesh.new()
    ht = 0.006
    vl = [fin_bm.verts.new(p) for p in ((1.22, -ht, 0.086), (1.72, -ht, 0.086), (1.72, -ht, 0.30), (1.46, -ht, 0.30))]
    vr = [fin_bm.verts.new(p) for p in ((1.22, ht, 0.086), (1.72, ht, 0.086), (1.72, ht, 0.30), (1.46, ht, 0.30))]
    fin_bm.faces.new(list(reversed(vl)))
    fin_bm.faces.new(vr)
    for i in range(4):
        inext = (i + 1) % 4
        fin_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
    fin_obj = make_obj("meteor_fins", "hw_weapon_fins", fin_bm)
    fin_obj.rotation_euler = Euler((math.radians(45.0), 0.0, 0.0), "XYZ")
    add_radial_array(fin_obj, count=4, axis="X", center=(0.0, 0.0, 0.0))


def build_lau128_rail():
    """13. Slotted LAU-128 missile launch rail with T-slot channel & sway braces."""
    bm = bmesh.new()
    bm_add_box(bm, (0.0, 0.0, 0.04), (2.40, 0.095, 0.085))
    bm_add_box(bm, (0.0, -0.036, -0.028), (2.36, 0.026, 0.032))
    bm_add_box(bm, (0.0, 0.036, -0.028), (2.36, 0.026, 0.032))
    bm_add_box(bm, (0.0, 0.0, -0.006), (2.36, 0.036, 0.022))
    bm_add_cyl(bm, (-1.20, 0.0, 0.04), (-1.42, 0.0, 0.03), 0.048, 0.012, segs=10)
    bm_add_cyl(bm, (1.20, 0.0, 0.04), (1.36, 0.0, 0.04), 0.046, 0.018, segs=10)
    for sx in (-0.52, 0.52):
        bm_add_box(bm, (sx, 0.0, 0.10), (0.09, 0.028, 0.045))
        bm_add_box(bm, (sx, -0.068, -0.02), (0.07, 0.045, 0.032), rot_deg=(35.0, 0.0, 0.0))
        bm_add_box(bm, (sx, 0.068, -0.02), (0.07, 0.045, 0.032), rot_deg=(-35.0, 0.0, 0.0))
    bm_add_box(bm, (-0.10, 0.0, -0.055), (0.16, 0.055, 0.035))
    add_bevel(make_obj("lau128_rail", "hw_weapon_rail", bm), 0.005)


def build_m61a2_vulcan():
    """14. Real 6-barrel M61A2 20mm Gatling rotary cannon + clamps + breech + ammo drum."""
    bar_bm = bmesh.new()
    bm_add_cyl(bar_bm, (-1.10, 0.0, 0.052), (0.42, 0.0, 0.052), 0.014, 0.017, segs=10, cap_ends=False)
    bar_obj = make_obj("m61_barrels", "hw_gun_barrels", bar_bm)
    add_solidify(bar_obj, thickness=0.004, offset=-1.0)
    add_radial_array(bar_obj, count=6, axis="X", center=(0.0, 0.0, 0.0))

    cl_bm = bmesh.new()
    for cx, rad, thick in [(-1.02, 0.076, 0.042), (-0.42, 0.078, 0.038), (0.12, 0.082, 0.045)]:
        bm_add_cyl(cl_bm, (cx - thick * 0.5, 0.0, 0.0), (cx + thick * 0.5, 0.0, 0.0), rad, rad, segs=18)
    make_obj("m61_clamps", "hw_gun_barrels", cl_bm)

    br_bm = bmesh.new()
    bm_add_cyl(br_bm, (0.38, 0.0, 0.0), (1.06, 0.0, 0.0), 0.115, 0.108, segs=18)
    bm_add_cyl(br_bm, (0.58, 0.0, 0.13), (0.94, 0.0, 0.13), 0.052, 0.048, segs=12)
    bm_add_box(br_bm, (0.68, 0.0, -0.10), (0.48, 0.16, 0.09))
    add_bevel(make_obj("m61_breech", "hw_gun_breech", br_bm), 0.008)

    dr_bm = bmesh.new()
    bm_add_cyl(dr_bm, (0.36, 0.34, -0.16), (1.16, 0.34, -0.16), 0.21, 0.21, segs=22)
    for rx in (0.48, 0.76, 1.04):
        bm_add_cyl(dr_bm, (rx - 0.014, 0.34, -0.16), (rx + 0.014, 0.34, -0.16), 0.222, 0.222, segs=22)
    chute_pts = [
        (0.76, 0.28, -0.02),
        (0.76, 0.18, 0.06),
        (0.74, 0.08, 0.04),
    ]
    bm_add_tube(dr_bm, chute_pts, radius=0.055, segs=8)
    add_bevel(make_obj("m61_drum", "hw_gun_drum", dr_bm), 0.008)


def build_iwb_weapons_bay():
    """28. Ribbed structural internal weapons bay box + trapeze launcher + 4x AIM-120D missiles."""
    bay_bm = bmesh.new()
    bm_add_box(bay_bm, (0.0, 0.0, 0.34), (4.10, 1.56, 0.055))
    bm_add_box(bay_bm, (-2.02, 0.0, 0.02), (0.075, 1.56, 0.66))
    bm_add_box(bay_bm, (2.02, 0.0, 0.02), (0.075, 1.56, 0.66))
    bm_add_box(bay_bm, (0.0, -0.76, 0.02), (4.06, 0.055, 0.64))
    bm_add_box(bay_bm, (0.0, 0.76, 0.02), (4.06, 0.055, 0.64))
    bm_add_box(bay_bm, (0.0, 0.0, 0.14), (4.00, 0.08, 0.38))
    for rx in (-1.40, -0.70, 0.0, 0.70, 1.40):
        bm_add_box(bay_bm, (rx, 0.0, 0.28), (0.045, 1.48, 0.08))
    for my in (-0.52, -0.20, 0.20, 0.52):
        bm_add_box(bay_bm, (0.0, my, 0.21), (2.80, 0.07, 0.065))
        for sx in (-0.65, 0.65):
            bm_add_cyl(bay_bm, (sx, my, 0.24), (sx + 0.12, my, 0.08), 0.018, 0.016, segs=8)
            bm_add_cyl(bay_bm, (sx + 0.24, my, 0.24), (sx + 0.12, my, 0.08), 0.018, 0.016, segs=8)
    add_bevel(make_obj("iwb_structure", "hw_weapon_rail", bay_bm), 0.008)

    body_bm = bmesh.new()
    fin_bm = bmesh.new()
    noz_bm = bmesh.new()
    for my in (-0.52, -0.20, 0.20, 0.52):
        mz = -0.02
        bm_add_cyl(body_bm, (-1.80, my, mz), (-1.44, my, mz), 0.010, 0.072, segs=12)
        bm_add_cyl(body_bm, (-1.44, my, mz), (-1.18, my, mz), 0.072, 0.088, segs=14)
        bm_add_cyl(body_bm, (-1.18, my, mz), (1.62, my, mz), 0.088, 0.088, segs=14)
        bm_add_cyl(body_bm, (1.62, my, mz), (1.74, my, mz), 0.088, 0.068, segs=12)
        bm_add_cyl(noz_bm, (1.72, my, mz), (1.82, my, mz), 0.066, 0.056, segs=12)
        for deg in (45.0, 135.0, 225.0, 315.0):
            ang = math.radians(deg)
            dy, dz = math.cos(ang), math.sin(ang)
            bm_add_box(fin_bm, (0.06, my + dy * 0.14, mz + dz * 0.14), (0.38, 0.13, 0.012), rot_deg=(deg, 0.0, 0.0))
            bm_add_box(fin_bm, (1.52, my + dy * 0.14, mz + dz * 0.14), (0.30, 0.14, 0.012), rot_deg=(deg, 0.0, 0.0))
    make_obj("iwb_missiles_body", "hw_weapon_body", body_bm)
    make_obj("iwb_missiles_fins", "hw_weapon_fins", fin_bm)
    make_obj("iwb_missiles_nozzles", "hw_weapon_nozzle", noz_bm)


def build_gbu39_sdb():
    """33. Boeing GBU-39/B Small Diameter Bomb + folded diamond glide wings + cruciform tail."""
    prof = [
        (-0.90, 0.0),
        (-0.78, 0.052),
        (-0.62, 0.088),
        (-0.46, 0.096),
        (0.62, 0.096),
        (0.82, 0.070),
        (0.90, 0.042),
        (0.90, 0.0),
    ]
    make_screw_revolve("sdb_body", "hw_weapon_body", prof, steps=22)

    wing_bm = bmesh.new()
    bm_add_box(wing_bm, (-0.02, 0.0, 0.105), (0.98, 0.11, 0.042))
    for side in (-1.0, 1.0):
        ht = 0.008
        vl = [wing_bm.verts.new(p) for p in ((-0.32, side * 0.05, 0.115 - ht), (-0.06, side * 0.05, 0.115 - ht), (0.34, side * 0.56, 0.115 - ht), (0.18, side * 0.56, 0.115 - ht))]
        vr = [wing_bm.verts.new(p) for p in ((-0.32, side * 0.05, 0.115 + ht), (-0.06, side * 0.05, 0.115 + ht), (0.34, side * 0.56, 0.115 + ht), (0.18, side * 0.56, 0.115 + ht))]
        if side > 0:
            wing_bm.faces.new(list(reversed(vl)))
            wing_bm.faces.new(vr)
            for i in range(4):
                inext = (i + 1) % 4
                wing_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
        else:
            wing_bm.faces.new(vl)
            wing_bm.faces.new(list(reversed(vr)))
            for i in range(4):
                inext = (i + 1) % 4
                wing_bm.faces.new((vr[i], vr[inext], vl[inext], vl[i]))
    make_obj("sdb_diamond_wings", "hw_weapon_fins", wing_bm)

    tf_bm = bmesh.new()
    ht = 0.005
    vl = [tf_bm.verts.new(p) for p in ((0.64, -ht, 0.078), (0.88, -ht, 0.052), (0.90, -ht, 0.22), (0.76, -ht, 0.22))]
    vr = [tf_bm.verts.new(p) for p in ((0.64, ht, 0.078), (0.88, ht, 0.052), (0.90, ht, 0.22), (0.76, ht, 0.22))]
    tf_bm.faces.new(list(reversed(vl)))
    tf_bm.faces.new(vr)
    for i in range(4):
        inext = (i + 1) % 4
        tf_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
    tf_obj = make_obj("sdb_tail_fins", "hw_weapon_fins", tf_bm)
    tf_obj.rotation_euler = Euler((math.radians(45.0), 0.0, 0.0), "XYZ")
    add_radial_array(tf_obj, count=4, axis="X", center=(0.0, 0.0, 0.0))

    lug_bm = bmesh.new()
    for lx in (-0.22, 0.14):
        bm_add_box(lug_bm, (lx, 0.0, 0.135), (0.045, 0.024, 0.032))
    make_obj("sdb_lugs", "hw_weapon_rail", lug_bm)


def build_jdam_gbu31():
    """34. Mk-84 2,000 lb GBU-31 JDAM with fuselage strakes + GPS/INS guided tail kit."""
    prof = [
        (-1.92, 0.0),
        (-1.86, 0.048),
        (-1.68, 0.125),
        (-1.38, 0.198),
        (-0.98, 0.228),
        (0.28, 0.228),
        (0.68, 0.175),
        (0.84, 0.165),
        (1.62, 0.145),
        (1.90, 0.102),
        (1.90, 0.0),
    ]
    make_screw_revolve("jdam_body", "hw_weapon_body", prof, steps=26)

    fin_bm = bmesh.new()
    for (x0, x1, xt0, xt1, r0, r1, thick) in [
        (-0.46, 0.52, -0.20, 0.50, 0.220, 0.315, 0.014),
        (1.36, 1.88, 1.62, 1.90, 0.128, 0.425, 0.016),
    ]:
        ht = thick * 0.5
        vl = [fin_bm.verts.new(p) for p in ((x0, -ht, r0), (x1, -ht, r0), (xt1, -ht, r1), (xt0, -ht, r1))]
        vr = [fin_bm.verts.new(p) for p in ((x0, ht, r0), (x1, ht, r0), (xt1, ht, r1), (xt0, ht, r1))]
        fin_bm.faces.new(list(reversed(vl)))
        fin_bm.faces.new(vr)
        for i in range(4):
            inext = (i + 1) % 4
            fin_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
    fin_obj = make_obj("jdam_strakes_fins", "hw_weapon_fins", fin_bm)
    fin_obj.rotation_euler = Euler((math.radians(45.0), 0.0, 0.0), "XYZ")
    add_radial_array(fin_obj, count=4, axis="X", center=(0.0, 0.0, 0.0))

    lug_bm = bmesh.new()
    bm_add_box(lug_bm, (0.05, 0.0, 0.236), (1.76, 0.048, 0.028))
    for lx in (-0.38, 0.38):
        bm_add_box(lug_bm, (lx, 0.0, 0.268), (0.065, 0.036, 0.055))
    add_bevel(make_obj("jdam_lugs", "hw_weapon_rail", lug_bm), 0.005)


def build_jassm_cruise():
    """35. AGM-158 JASSM chined faceted stealth cruise missile with folded swept wings & V-tail."""
    body_bm = bmesh.new()
    stations = [
        (-2.12, 0.03, 0.025),
        (-1.76, 0.18, 0.145),
        (-1.28, 0.27, 0.215),
        (-0.55, 0.285, 0.225),
        (1.05, 0.280, 0.220),
        (1.72, 0.205, 0.165),
        (2.10, 0.105, 0.085),
    ]
    rings = []
    for x, ry, rz in stations:
        pts = [
            (x, ry, -rz * 0.18),
            (x, ry * 0.72, rz * 0.76),
            (x, ry * 0.26, rz),
            (x, -ry * 0.26, rz),
            (x, -ry * 0.72, rz * 0.76),
            (x, -ry, -rz * 0.18),
            (x, -ry * 0.80, -rz),
            (x, ry * 0.80, -rz),
        ]
        rings.append([body_bm.verts.new(p) for p in pts])
    for k in range(len(rings) - 1):
        for s in range(8):
            sn = (s + 1) % 8
            body_bm.faces.new((rings[k][s], rings[k][sn], rings[k + 1][sn], rings[k + 1][s]))
    body_bm.faces.new(list(reversed(rings[0])))
    body_bm.faces.new(rings[-1])
    add_bevel(make_obj("jassm_body", "hw_weapon_body", body_bm), 0.006)

    fin_bm = bmesh.new()
    for side in (-1.0, 1.0):
        ht = 0.012
        vl = [fin_bm.verts.new(p) for p in ((-0.45, side * 0.22, -0.10 - ht), (0.35, side * 0.22, -0.10 - ht), (0.82, side * 1.18, -0.10 - ht), (0.38, side * 1.18, -0.10 - ht))]
        vr = [fin_bm.verts.new(p) for p in ((-0.45, side * 0.22, -0.10 + ht), (0.35, side * 0.22, -0.10 + ht), (0.82, side * 1.18, -0.10 + ht), (0.38, side * 1.18, -0.10 + ht))]
        if side > 0:
            fin_bm.faces.new(list(reversed(vl)))
            fin_bm.faces.new(vr)
            for i in range(4):
                inext = (i + 1) % 4
                fin_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
        else:
            fin_bm.faces.new(vl)
            fin_bm.faces.new(list(reversed(vr)))
            for i in range(4):
                inext = (i + 1) % 4
                fin_bm.faces.new((vr[i], vr[inext], vl[inext], vl[i]))

        bm_add_box(fin_bm, (1.76, side * 0.36, 0.06), (0.52, 0.44, 0.020), rot_deg=(side * 24.0, 0.0, side * -18.0))

    ht = 0.012
    vl = [fin_bm.verts.new(p) for p in ((1.38, -ht, 0.15), (2.02, -ht, 0.08), (2.12, -ht, 0.56), (1.78, -ht, 0.56))]
    vr = [fin_bm.verts.new(p) for p in ((1.38, ht, 0.15), (2.02, ht, 0.08), (2.12, ht, 0.56), (1.78, ht, 0.56))]
    fin_bm.faces.new(list(reversed(vl)))
    fin_bm.faces.new(vr)
    for i in range(4):
        inext = (i + 1) % 4
        fin_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
    make_obj("jassm_wings_tail", "hw_weapon_fins", fin_bm)

    noz_bm = bmesh.new()
    bm_add_box(noz_bm, (0.72, 0.0, -0.24), (0.64, 0.20, 0.085))
    bm_add_box(noz_bm, (2.12, 0.0, 0.0), (0.14, 0.16, 0.11))
    make_obj("jassm_nozzle_intake", "hw_weapon_nozzle", noz_bm)
