"""Propulsion asset builders (turbofans, turboprops, piston, VTOL, TVC, ramjet)."""

import math

import bmesh

from common import (
    add_bevel,
    add_radial_array,
    add_solidify,
    bm_add_box,
    bm_add_corrugated_liner,
    bm_add_cyl,
    bm_add_tube,
    bm_add_vgutter_ring,
    build_cd_nozzle_assembly,
    make_obj,
    make_scimitar_prop_blade,
    make_screw_revolve,
    make_twisted_fan_blade,
)


def build_turbofan_afterburner():
    """1. Fighter afterburning turbofan (EJ200 / F119 / F414 / F135)."""
    spin_prof = [
        (-2.00, 0.0),
        (-1.92, 0.075),
        (-1.76, 0.145),
        (-1.58, 0.175),
        (-1.58, 0.0),
    ]
    make_screw_revolve("tf_spinner", "hw_engine_fan", spin_prof, steps=24)

    make_twisted_fan_blade(
        "tf_fan_blades",
        "hw_engine_fan",
        x_pos=-1.60,
        r_hub=0.16,
        r_tip=0.445,
        chord_root=0.14,
        chord_tip=0.18,
        twist_root_deg=26.0,
        twist_tip_deg=54.0,
        sweep_tip=0.035,
        count=22,
    )

    igv_bm = bmesh.new()
    bm_add_box(igv_bm, (-1.80, 0.0, 0.30), (0.055, 0.012, 0.29))
    igv_obj = make_obj("tf_igv", "hw_engine_fan", igv_bm)
    add_radial_array(igv_obj, count=16, axis="X", center=(-1.80, 0.0, 0.0))

    case_prof = [
        (-1.88, 0.445),
        (-1.90, 0.465),
        (-1.86, 0.485),
        (-1.32, 0.485),
        (-1.32, 0.525),
        (-1.28, 0.525),
        (-1.28, 0.470),
        (-0.82, 0.435),
        (-0.82, 0.480),
        (-0.78, 0.480),
        (-0.78, 0.435),
        (-0.32, 0.465),
        (-0.32, 0.505),
        (-0.28, 0.505),
        (-0.28, 0.460),
        (0.24, 0.455),
        (0.24, 0.495),
        (0.28, 0.495),
        (0.28, 0.455),
        (1.06, 0.455),
        (1.06, 0.420),
        (0.25, 0.420),
        (-1.30, 0.440),
        (-1.88, 0.445),
    ]
    make_screw_revolve("tf_casing", "hw_engine_core", case_prof, steps=32, closed_profile=True)

    gb_bm = bmesh.new()
    bm_add_box(gb_bm, (-0.75, 0.0, -0.52), (0.68, 0.42, 0.18))
    bm_add_cyl(gb_bm, (-0.50, -0.14, -0.56), (-0.50, -0.14, -0.66), 0.065, 0.065, segs=12)
    bm_add_cyl(gb_bm, (-0.95, 0.14, -0.56), (-0.95, 0.14, -0.66), 0.055, 0.055, segs=12)
    bm_add_box(gb_bm, (-0.25, 0.49, 0.05), (0.44, 0.11, 0.24))
    gb_obj = make_obj("tf_gearbox_fadec", "hw_engine_gearbox", gb_bm)
    add_bevel(gb_obj, 0.012, segments=1)

    pipe_bm = bmesh.new()
    for ang_deg in (-55.0, 55.0, 130.0, -130.0):
        ang = math.radians(ang_deg)
        r = 0.505
        pts = [
            (-1.22, r * math.cos(ang), r * math.sin(ang)),
            (-0.60, (r - 0.02) * math.cos(ang), (r - 0.02) * math.sin(ang)),
            (0.10, r * math.cos(ang), r * math.sin(ang)),
            (0.85, (r - 0.01) * math.cos(ang), (r - 0.01) * math.sin(ang)),
        ]
        bm_add_tube(pipe_bm, pts, radius=0.018, segs=8)
    for rx in (-0.30, 0.55):
        ring_pts = [
            (rx, 0.515 * math.cos(2 * math.pi * i / 20), 0.515 * math.sin(2 * math.pi * i / 20))
            for i in range(20)
        ]
        bm_add_tube(pipe_bm, ring_pts, radius=0.015, segs=6, closed=True)
    make_obj("tf_pipes", "hw_engine_pipes", pipe_bm)

    build_cd_nozzle_assembly(x_start=1.02, length=0.98, r_in=0.455, r_exit=0.395)


def build_turbofan_stealth_2d():
    """2. Stealth 2D thrust-vectoring wedge nozzle turbofan (F119 / F-22)."""
    spin_prof = [(-2.0, 0.0), (-1.85, 0.11), (-1.62, 0.16), (-1.62, 0.0)]
    make_screw_revolve("st2d_spinner", "hw_engine_fan", spin_prof, steps=20)
    make_twisted_fan_blade(
        "st2d_fan", "hw_engine_fan",
        x_pos=-1.65, r_hub=0.15, r_tip=0.43,
        chord_root=0.13, chord_tip=0.17, count=20,
    )

    case_prof = [
        (-1.88, 0.43), (-1.90, 0.46), (-1.30, 0.47), (-1.28, 0.50), (-1.24, 0.50),
        (-1.24, 0.45), (-0.40, 0.45), (-0.38, 0.49), (-0.34, 0.49), (-0.34, 0.45),
        (0.65, 0.44), (0.65, 0.40), (-1.88, 0.43),
    ]
    make_screw_revolve("st2d_core", "hw_engine_core", case_prof, steps=28, closed_profile=True)

    gb_bm = bmesh.new()
    bm_add_box(gb_bm, (-0.70, 0.0, -0.50), (0.62, 0.38, 0.16))
    add_bevel(make_obj("st2d_gb", "hw_engine_gearbox", gb_bm), 0.012)

    noz_bm = bmesh.new()
    segs = 24
    trans_rings_out = []
    trans_rings_in = []
    for st, (tx, morph, wy, wz) in enumerate([
        (0.62, 0.0, 0.45, 0.45),
        (0.95, 0.55, 0.48, 0.34),
        (1.25, 1.0, 0.50, 0.27),
    ]):
        ro_ring, ri_ring = [], []
        for s in range(segs):
            ang = 2.0 * math.pi * s / segs
            cy, cz = math.cos(ang), math.sin(ang)
            sy = math.copysign(abs(cy) ** 0.25, cy) * wy
            sz = math.copysign(abs(cz) ** 0.25, cz) * wz
            py = (1 - morph) * (cy * wy) + morph * sy
            pz = (1 - morph) * (cz * wz) + morph * sz
            ro_ring.append(noz_bm.verts.new((tx, py, pz)))
            ri_ring.append(noz_bm.verts.new((tx, py * 0.89, pz * 0.86)))
        trans_rings_out.append(ro_ring)
        trans_rings_in.append(ri_ring)

    for st in range(2):
        for s in range(segs):
            sn = (s + 1) % segs
            noz_bm.faces.new((trans_rings_out[st][s], trans_rings_out[st + 1][s], trans_rings_out[st + 1][sn], trans_rings_out[st][sn]))
            noz_bm.faces.new((trans_rings_in[st][s], trans_rings_in[st][sn], trans_rings_in[st + 1][sn], trans_rings_in[st + 1][s]))
    for s in range(segs):
        sn = (s + 1) % segs
        noz_bm.faces.new((trans_rings_out[-1][s], trans_rings_in[-1][s], trans_rings_in[-1][sn], trans_rings_out[-1][sn]))

    bm_add_box(noz_bm, (1.62, 0.0, 0.23), (0.76, 0.88, 0.065), rot_deg=(0.0, 7.0, 0.0))
    bm_add_box(noz_bm, (1.62, 0.0, -0.23), (0.76, 0.88, 0.065), rot_deg=(0.0, -7.0, 0.0))
    bm_add_box(noz_bm, (1.55, 0.48, 0.0), (0.68, 0.075, 0.50))
    bm_add_box(noz_bm, (1.55, -0.48, 0.0), (0.68, 0.075, 0.50))
    bm_add_box(noz_bm, (1.18, 0.53, 0.0), (0.48, 0.09, 0.20))
    bm_add_box(noz_bm, (1.18, -0.53, 0.0), (0.48, 0.09, 0.20))
    noz_obj = make_obj("st2d_nozzle", "hw_engine_nozzle", noz_bm)
    add_bevel(noz_obj, 0.015, segments=1)

    fh_bm = bmesh.new()
    for iy in (-0.30, -0.15, 0.0, 0.15, 0.30):
        bm_add_box(fh_bm, (1.58, iy, 0.18), (0.62, 0.018, 0.024), rot_deg=(0.0, 7.0, 0.0))
        bm_add_box(fh_bm, (1.58, iy, -0.18), (0.62, 0.018, 0.024), rot_deg=(0.0, -7.0, 0.0))
    bm_add_vgutter_ring(fh_bm, 0.72, 0.28, width=0.048, depth=0.08, segs=20)
    bm_add_box(fh_bm, (0.95, 0.0, 0.0), (0.45, 0.30, 0.12))
    make_obj("st2d_flameholder", "hw_engine_flameholder", fh_bm)


def build_turbofan_high_bpr():
    """3. Commercial high-bypass turbofan (LEAP / PW1000G / GE9X)."""
    cowl_prof = [
        (-1.45, 0.82),
        (-1.52, 0.87),
        (-1.50, 0.94),
        (-1.25, 1.02),
        (-0.55, 1.06),
        (0.15, 1.01),
        (0.60, 0.90),
        (0.60, 0.84),
        (0.05, 0.86),
        (-0.90, 0.84),
        (-1.45, 0.82),
    ]
    make_screw_revolve("hbpr_cowl", "hw_engine_cowl", cowl_prof, steps=36, closed_profile=True)

    spin_prof = [(-1.32, 0.0), (-1.18, 0.12), (-0.98, 0.23), (-0.82, 0.26), (-0.82, 0.0)]
    make_screw_revolve("hbpr_spinner", "hw_engine_fan", spin_prof, steps=24)

    make_twisted_fan_blade(
        "hbpr_fan", "hw_engine_fan",
        x_pos=-0.92, r_hub=0.24, r_tip=0.82,
        chord_root=0.20, chord_tip=0.30,
        twist_root_deg=22.0, twist_tip_deg=58.0,
        sweep_tip=0.08, count=18,
    )

    ogv_bm = bmesh.new()
    bm_add_box(ogv_bm, (-0.35, 0.0, 0.64), (0.14, 0.018, 0.36))
    ogv_obj = make_obj("hbpr_ogv", "hw_engine_core", ogv_bm)
    add_radial_array(ogv_obj, count=20, axis="X", center=(-0.35, 0.0, 0.0))

    core_prof = [
        (-0.82, 0.42),
        (-0.20, 0.48),
        (0.55, 0.45),
        (1.08, 0.36),
        (1.08, 0.32),
        (0.50, 0.38),
        (-0.82, 0.38),
    ]
    make_screw_revolve("hbpr_core", "hw_engine_core", core_prof, steps=28, closed_profile=True)

    plug_prof = [
        (0.65, 0.0),
        (0.65, 0.25),
        (1.05, 0.21),
        (1.38, 0.10),
        (1.56, 0.0),
    ]
    make_screw_revolve("hbpr_plug", "hw_engine_nozzle", plug_prof, steps=24)

    py_bm = bmesh.new()
    bm_add_box(py_bm, (0.05, 0.0, 1.06), (1.35, 0.20, 0.24))
    add_bevel(make_obj("hbpr_pylon_saddle", "hw_engine_gearbox", py_bm), 0.02)


def build_exhaust_nozzle_cd():
    """4. Standalone hollow 18-petal C-D turkey-feather afterburner nozzle shroud."""
    build_cd_nozzle_assembly(x_start=-0.50, length=1.00, r_in=0.46, r_exit=0.39)


def build_turboprop_engine():
    """21. PT6A / TP400 turboprop: 6-blade scimitar prop, spinner, gearbox, chin intake, twin stacks."""
    spin_prof = [
        (-1.42, 0.0),
        (-1.32, 0.085),
        (-1.14, 0.175),
        (-0.92, 0.225),
        (-0.84, 0.225),
        (-0.84, 0.0),
    ]
    make_screw_revolve("tp_spinner", "hw_engine_spinner", spin_prof, steps=24)

    make_scimitar_prop_blade(
        "tp_prop_blades",
        "hw_engine_prop",
        x_pos=-1.00,
        r_hub=0.17,
        r_tip=1.18,
        chord_root=0.10,
        chord_mid=0.22,
        chord_tip=0.075,
        twist_root_deg=54.0,
        twist_tip_deg=16.0,
        scimitar_sweep=0.09,
        count=6,
    )

    gb_prof = [
        (-0.84, 0.21),
        (-0.84, 0.26),
        (-0.56, 0.34),
        (-0.56, 0.38),
        (-0.52, 0.38),
        (-0.52, 0.34),
        (-0.36, 0.35),
        (-0.36, 0.0),
    ]
    make_screw_revolve("tp_gearbox", "hw_engine_gearbox", gb_prof, steps=24)

    core_prof = [
        (-0.36, 0.35),
        (0.10, 0.36),
        (0.10, 0.40),
        (0.14, 0.40),
        (0.14, 0.35),
        (0.68, 0.33),
        (0.68, 0.37),
        (0.72, 0.37),
        (0.72, 0.31),
        (1.16, 0.27),
        (1.32, 0.18),
        (1.32, 0.0),
    ]
    make_screw_revolve("tp_core", "hw_engine_core", core_prof, steps=24)

    cowl_bm = bmesh.new()
    bm_add_box(cowl_bm, (-0.22, 0.0, -0.405), (0.94, 0.36, 0.21))
    bm_add_box(cowl_bm, (-0.77, 0.0, -0.32), (0.14, 0.36, 0.04))
    bm_add_box(cowl_bm, (-0.77, 0.0, -0.49), (0.14, 0.36, 0.04))
    bm_add_box(cowl_bm, (-0.77, -0.16, -0.405), (0.14, 0.04, 0.13))
    bm_add_box(cowl_bm, (-0.77, 0.16, -0.405), (0.14, 0.04, 0.13))
    make_obj("tp_chin_intake", "hw_engine_cowl", cowl_bm)

    exh_bm = bmesh.new()
    for side in (-1.0, 1.0):
        pts = [
            (-0.18, side * 0.30, 0.06),
            (-0.04, side * 0.48, 0.04),
            (0.24, side * 0.54, 0.00),
            (0.46, side * 0.52, -0.03),
        ]
        bm_add_tube(exh_bm, pts, radius=0.072, segs=12, cap_ends=False)
    exh_obj = make_obj("tp_exhaust_stacks", "hw_engine_nozzle", exh_bm)
    add_solidify(exh_obj, thickness=0.012, offset=-1.0)

    pipe_bm = bmesh.new()
    for side in (-1.0, 1.0):
        pts = [
            (-0.46, side * 0.32, 0.22),
            (0.08, side * 0.36, 0.24),
            (0.66, side * 0.33, 0.20),
            (1.06, side * 0.26, 0.14),
        ]
        bm_add_tube(pipe_bm, pts, radius=0.016, segs=8)
    make_obj("tp_pipes", "hw_engine_pipes", pipe_bm)


def build_piston_prop_engine():
    """22. IO-540 / boxer 6-cylinder piston engine: finned cylinders, crankcase, headers, 3-blade prop."""
    spin_prof = [
        (-1.12, 0.0),
        (-1.02, 0.085),
        (-0.86, 0.165),
        (-0.70, 0.195),
        (-0.70, 0.0),
    ]
    make_screw_revolve("pp_spinner", "hw_engine_spinner", spin_prof, steps=22)

    make_scimitar_prop_blade(
        "pp_prop_blades",
        "hw_engine_prop",
        x_pos=-0.82,
        r_hub=0.14,
        r_tip=0.98,
        chord_root=0.075,
        chord_mid=0.155,
        chord_tip=0.055,
        twist_root_deg=48.0,
        twist_tip_deg=15.0,
        scimitar_sweep=0.035,
        count=3,
    )

    cr_bm = bmesh.new()
    bm_add_box(cr_bm, (0.14, 0.0, 0.0), (0.96, 0.34, 0.32))
    bm_add_cyl(cr_bm, (-0.70, 0.0, 0.0), (-0.32, 0.0, 0.0), 0.11, 0.16, segs=16)
    bm_add_box(cr_bm, (0.14, 0.0, -0.22), (0.82, 0.28, 0.16))
    bm_add_box(cr_bm, (0.68, 0.0, 0.02), (0.20, 0.32, 0.30))
    add_bevel(make_obj("pp_crankcase", "hw_engine_gearbox", cr_bm), 0.014)

    cyl_bm = bmesh.new()
    for side in (-1.0, 1.0):
        for cx in (-0.16, 0.14, 0.44):
            y_in = side * 0.16
            y_out = side * 0.44
            bm_add_cyl(cyl_bm, (cx, y_in, 0.02), (cx, y_out, 0.02), 0.095, 0.098, segs=16)
            for k in range(5):
                fy = y_in + (y_out - y_in) * (0.18 + 0.16 * k)
                bm_add_cyl(cyl_bm, (cx, fy - 0.008, 0.02), (cx, fy + 0.008, 0.02), 0.128, 0.128, segs=16)
            bm_add_box(cyl_bm, (cx, side * 0.47, 0.02), (0.18, 0.075, 0.18))
    add_bevel(make_obj("pp_cylinders", "hw_engine_core", cyl_bm), 0.006)

    exh_bm = bmesh.new()
    for side in (-1.0, 1.0):
        for cx in (-0.16, 0.14, 0.44):
            hdr_pts = [
                (cx, side * 0.38, -0.07),
                (cx + 0.04, side * 0.36, -0.20),
                (cx + 0.12, side * 0.24, -0.30),
            ]
            bm_add_tube(exh_bm, hdr_pts, radius=0.028, segs=8)
        col_pts = [
            (-0.08, side * 0.24, -0.30),
            (0.45, side * 0.24, -0.30),
            (0.84, side * 0.22, -0.32),
        ]
        bm_add_tube(exh_bm, col_pts, radius=0.036, segs=10, cap_ends=False)
    exh_obj = make_obj("pp_exhaust_headers", "hw_engine_nozzle", exh_bm)
    add_solidify(exh_obj, thickness=0.006, offset=-1.0)

    pipe_bm = bmesh.new()
    bm_add_box(pipe_bm, (0.14, 0.0, 0.20), (0.28, 0.16, 0.06))
    for side in (-1.0, 1.0):
        for cx in (-0.16, 0.14, 0.44):
            bm_add_tube(
                pipe_bm,
                [(0.14, side * 0.06, 0.21), (cx, side * 0.22, 0.20), (cx, side * 0.34, 0.12)],
                radius=0.011,
                segs=6,
            )
    make_obj("pp_injection_lines", "hw_engine_pipes", pipe_bm)


def build_vtol_pegasus_turbofan():
    """23. Rolls-Royce Pegasus / F135-PW-600 VTOL vectored-thrust turbofan + 4 swiveling nozzles."""
    spin_prof = [(-1.85, 0.0), (-1.72, 0.11), (-1.52, 0.175), (-1.52, 0.0)]
    make_screw_revolve("vtol_spinner", "hw_engine_fan", spin_prof, steps=22)
    make_twisted_fan_blade(
        "vtol_fan_blades",
        "hw_engine_fan",
        x_pos=-1.56,
        r_hub=0.16,
        r_tip=0.52,
        chord_root=0.14,
        chord_tip=0.20,
        twist_root_deg=24.0,
        twist_tip_deg=54.0,
        sweep_tip=0.04,
        count=20,
    )

    case_prof = [
        (-1.76, 0.52),
        (-1.78, 0.56),
        (-1.12, 0.58),
        (-1.12, 0.62),
        (-1.06, 0.62),
        (-1.06, 0.54),
        (-0.35, 0.48),
        (-0.35, 0.52),
        (-0.30, 0.52),
        (-0.30, 0.47),
        (0.58, 0.46),
        (0.58, 0.50),
        (0.64, 0.50),
        (0.64, 0.44),
        (1.06, 0.42),
        (1.06, 0.37),
        (-1.12, 0.48),
        (-1.76, 0.52),
    ]
    make_screw_revolve("vtol_casing", "hw_engine_core", case_prof, steps=30, closed_profile=True)

    noz_bm = bmesh.new()
    for x_noz, is_hot in ((-0.74, False), (0.36, True)):
        r_b = 0.24 if not is_hot else 0.22
        for side in (-1.0, 1.0):
            bm_add_cyl(
                noz_bm,
                (x_noz, side * 0.42, -0.02),
                (x_noz, side * 0.58, -0.02),
                r_b * 1.15,
                r_b * 1.12,
                segs=16,
            )
            elbow_pts = [
                (x_noz, side * 0.54, -0.02),
                (x_noz + 0.08, side * 0.68, -0.08),
                (x_noz + 0.24, side * 0.72, -0.22),
                (x_noz + 0.38, side * 0.70, -0.38),
            ]
            bm_add_tube(noz_bm, elbow_pts, radius=r_b * 0.88, segs=12, cap_ends=False)
            for lv in (-0.09, 0.0, 0.09):
                bm_add_box(
                    noz_bm,
                    (x_noz + 0.34 + lv * 0.6, side * 0.70, -0.34 + lv * 0.6),
                    (0.12, r_b * 1.45, 0.018),
                    rot_deg=(0.0, 42.0, 0.0),
                )

    swiv_prof = [
        (1.04, 0.42),
        (1.04, 0.46),
        (1.28, 0.44),
        (1.30, 0.47),
        (1.34, 0.47),
        (1.34, 0.41),
        (1.56, 0.38),
        (1.58, 0.41),
        (1.62, 0.41),
        (1.62, 0.36),
        (1.88, 0.34),
        (1.88, 0.30),
        (1.04, 0.36),
    ]
    make_screw_revolve("vtol_3bsm_duct", "hw_engine_nozzle", swiv_prof, steps=28, closed_profile=True)
    noz_obj = make_obj("vtol_side_nozzles", "hw_engine_nozzle", noz_bm)
    add_solidify(noz_obj, thickness=0.016, offset=-0.5)

    fh_bm = bmesh.new()
    bm_add_corrugated_liner(fh_bm, 1.08, 1.82, 0.34, 0.29, flutes=18, amp=0.008, wall=0.012)
    bm_add_cyl(fh_bm, (1.06, 0.0, 0.0), (1.58, 0.0, 0.0), 0.14, 0.015, segs=16)
    make_obj("vtol_aft_liner", "hw_engine_flameholder", fh_bm)

    gb_bm = bmesh.new()
    bm_add_box(gb_bm, (-0.30, 0.0, -0.56), (0.64, 0.36, 0.16))
    add_bevel(make_obj("vtol_gearbox", "hw_engine_gearbox", gb_bm), 0.012)

    pipe_bm = bmesh.new()
    for side in (-1.0, 1.0):
        bm_add_tube(
            pipe_bm,
            [(-0.74, side * 0.56, 0.20), (-0.18, side * 0.54, 0.22), (0.36, side * 0.56, 0.20)],
            radius=0.022,
            segs=8,
        )
    make_obj("vtol_sync_shafts", "hw_engine_pipes", pipe_bm)


def build_turbofan_tvc_3d():
    """24. AL-41F1S / F135-class 3D TVC turbofan with serrated sawtooth petals & hollow interior."""
    spin_prof = [(-2.00, 0.0), (-1.88, 0.09), (-1.62, 0.175), (-1.62, 0.0)]
    make_screw_revolve("tvc3d_spinner", "hw_engine_fan", spin_prof, steps=22)
    make_twisted_fan_blade(
        "tvc3d_fan",
        "hw_engine_fan",
        x_pos=-1.64,
        r_hub=0.16,
        r_tip=0.445,
        chord_root=0.14,
        chord_tip=0.18,
        twist_root_deg=26.0,
        twist_tip_deg=54.0,
        sweep_tip=0.035,
        count=22,
    )
    igv_bm = bmesh.new()
    bm_add_box(igv_bm, (-1.82, 0.0, 0.30), (0.055, 0.012, 0.28))
    igv_obj = make_obj("tvc3d_igv", "hw_engine_fan", igv_bm)
    add_radial_array(igv_obj, count=16, axis="X", center=(-1.82, 0.0, 0.0))

    case_prof = [
        (-1.88, 0.445), (-1.90, 0.475), (-1.30, 0.485), (-1.30, 0.525), (-1.26, 0.525),
        (-1.26, 0.465), (-0.75, 0.440), (-0.75, 0.485), (-0.71, 0.485), (-0.71, 0.445),
        (-0.22, 0.465), (-0.22, 0.505), (-0.18, 0.505), (-0.18, 0.460), (0.35, 0.455),
        (0.35, 0.495), (0.39, 0.495), (0.39, 0.455), (0.98, 0.455), (0.98, 0.420),
        (-1.30, 0.440), (-1.88, 0.445),
    ]
    make_screw_revolve("tvc3d_casing", "hw_engine_core", case_prof, steps=30, closed_profile=True)

    gb_bm = bmesh.new()
    bm_add_box(gb_bm, (-0.72, 0.0, -0.52), (0.64, 0.40, 0.17))
    bm_add_box(gb_bm, (-0.22, 0.49, 0.04), (0.42, 0.10, 0.22))
    add_bevel(make_obj("tvc3d_gearbox", "hw_engine_gearbox", gb_bm), 0.012)

    x_start = 0.96
    length = 1.04
    r_in = 0.455
    r_throat = 0.375
    r_exit = 0.405
    x_throat = x_start + length * 0.42
    x_tip = x_start + length

    collar_prof = [
        (x_start, r_in * 0.94),
        (x_start, r_in * 1.09),
        (x_start + 0.16, r_in * 1.13),
        (x_start + 0.28, r_in * 1.07),
        (x_start + 0.28, r_in * 0.95),
    ]
    make_screw_revolve("tvc3d_gimbal_collar", "hw_engine_nozzle", collar_prof, steps=30, closed_profile=True)

    n_petals = 12
    hw0 = (2.0 * math.pi * r_in / n_petals) * 0.47
    hw1 = (2.0 * math.pi * r_exit / n_petals) * 0.46
    pet_bm = bmesh.new()
    v0 = pet_bm.verts.new((x_start + 0.18, -hw0, r_in * 1.04))
    v1 = pet_bm.verts.new((x_start + 0.18, hw0, r_in * 1.04))
    v2 = pet_bm.verts.new((x_throat, hw0 * 0.94, r_throat * 1.05))
    v3 = pet_bm.verts.new((x_throat, -hw0 * 0.94, r_throat * 1.05))
    v4 = pet_bm.verts.new((x_tip - 0.18, -hw1, r_exit * 1.01))
    v5 = pet_bm.verts.new((x_tip - 0.18, hw1, r_exit * 1.01))
    v6 = pet_bm.verts.new((x_tip, 0.0, r_exit * 0.985))
    pet_bm.faces.new((v0, v1, v2, v3))
    pet_bm.faces.new((v3, v2, v5, v4))
    pet_bm.faces.new((v4, v5, v6))
    pet_obj = make_obj("tvc3d_sawtooth_petals", "hw_engine_nozzle", pet_bm)
    add_solidify(pet_obj, thickness=0.018, offset=-0.5)
    add_radial_array(pet_obj, count=n_petals, axis="X", center=(x_start, 0.0, 0.0))

    ang_off = math.pi / n_petals
    ca, sa = math.cos(ang_off), math.sin(ang_off)

    def rot_x(x, y, z):
        return (x, y * ca - z * sa, y * sa + z * ca)

    seal_bm = bmesh.new()
    sw0 = hw0 * 0.56
    sw1 = hw1 * 0.56
    sv = [
        seal_bm.verts.new(rot_x(x_start + 0.22, -sw0, r_in * 0.975)),
        seal_bm.verts.new(rot_x(x_start + 0.22, sw0, r_in * 0.975)),
        seal_bm.verts.new(rot_x(x_tip - 0.16, sw1, r_exit * 0.955)),
        seal_bm.verts.new(rot_x(x_tip - 0.16, -sw1, r_exit * 0.955)),
    ]
    seal_bm.faces.new(sv)
    seal_obj = make_obj("tvc3d_seal_flaps", "hw_engine_nozzle", seal_bm)
    add_solidify(seal_obj, thickness=0.012, offset=-0.5)
    add_radial_array(seal_obj, count=n_petals, axis="X", center=(x_start, 0.0, 0.0))

    act_bm = bmesh.new()
    for ang_deg in (30.0, 150.0, 270.0):
        ang = math.radians(ang_deg)
        cy, cz = math.cos(ang), math.sin(ang)
        bm_add_cyl(act_bm, (0.55, 0.52 * cy, 0.52 * cz), (1.32, 0.53 * cy, 0.53 * cz), 0.036, 0.032, segs=10)
        bm_add_cyl(act_bm, (1.28, 0.53 * cy, 0.53 * cz), (1.56, 0.44 * cy, 0.44 * cz), 0.020, 0.018, segs=8)
    for rx in (-0.20, 0.52):
        ring_pts = [
            (rx, 0.515 * math.cos(2 * math.pi * i / 18), 0.515 * math.sin(2 * math.pi * i / 18))
            for i in range(18)
        ]
        bm_add_tube(act_bm, ring_pts, radius=0.015, segs=6, closed=True)
    make_obj("tvc3d_actuators", "hw_engine_pipes", act_bm)

    fh_bm = bmesh.new()
    bm_add_corrugated_liner(fh_bm, x_start + 0.04, x_tip - 0.14, r_in * 0.88, r_exit * 0.88, flutes=22, amp=0.010, wall=0.014)
    x_vg = x_start + 0.16
    bm_add_vgutter_ring(fh_bm, x_vg, r_in * 0.64, width=0.050, depth=0.082, segs=22)
    bm_add_vgutter_ring(fh_bm, x_vg + 0.03, r_in * 0.38, width=0.042, depth=0.070, segs=18)
    make_obj("tvc3d_flameholder", "hw_engine_flameholder", fh_bm)

    sb_bm = bmesh.new()
    bm_add_cyl(sb_bm, (x_vg - 0.03, 0.0, r_in * 0.20), (x_vg - 0.03, 0.0, r_in * 0.85), 0.014, 0.012, segs=8)
    sb_obj = make_obj("tvc3d_spraybars", "hw_engine_flameholder", sb_bm)
    add_radial_array(sb_obj, count=6, axis="X", center=(x_vg - 0.03, 0.0, 0.0))

    cone_prof = [
        (x_start + 0.02, 0.0), (x_start + 0.02, r_in * 0.27),
        (x_start + 0.26, r_in * 0.20), (x_start + 0.48, 0.0),
    ]
    make_screw_revolve("tvc3d_centerbody", "hw_engine_flameholder", cone_prof, steps=18)


def build_ramjet_scramjet():
    """25. Supersonic axisymmetric spike-cone inlet ramjet/scramjet + diffuser + flameholder + C-D nozzle."""
    spike_prof = [
        (-2.10, 0.0),
        (-1.68, 0.105),
        (-1.26, 0.225),
        (-0.88, 0.255),
        (-0.42, 0.195),
        (-0.08, 0.0),
    ]
    make_screw_revolve("rj_spike", "hw_engine_fan", spike_prof, steps=26)

    st_bm = bmesh.new()
    ht = 0.014
    vl = [st_bm.verts.new(p) for p in ((-1.10, -ht, 0.19), (-0.68, -ht, 0.19), (-0.56, -ht, 0.40), (-0.94, -ht, 0.40))]
    vr = [st_bm.verts.new(p) for p in ((-1.10, ht, 0.19), (-0.68, ht, 0.19), (-0.56, ht, 0.40), (-0.94, ht, 0.40))]
    st_bm.faces.new(list(reversed(vl)))
    st_bm.faces.new(vr)
    for i in range(4):
        inext = (i + 1) % 4
        st_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
    st_obj = make_obj("rj_spike_struts", "hw_engine_fan", st_bm)
    add_radial_array(st_obj, count=4, axis="X", center=(0.0, 0.0, 0.0))

    cowl_prof = [
        (-1.46, 0.345),
        (-1.38, 0.375),
        (-0.96, 0.435),
        (-0.96, 0.465),
        (-0.92, 0.465),
        (-0.92, 0.435),
        (0.10, 0.455),
        (0.10, 0.485),
        (0.14, 0.485),
        (0.14, 0.455),
        (1.06, 0.455),
        (1.06, 0.415),
        (-0.96, 0.395),
        (-1.46, 0.345),
    ]
    make_screw_revolve("rj_cowl_combustor", "hw_engine_core", cowl_prof, steps=30, closed_profile=True)

    noz_prof = [
        (1.04, 0.455),
        (1.38, 0.370),
        (1.98, 0.440),
        (1.98, 0.410),
        (1.38, 0.335),
        (1.04, 0.415),
    ]
    make_screw_revolve("rj_cd_nozzle", "hw_engine_nozzle", noz_prof, steps=30, closed_profile=True)

    fh_bm = bmesh.new()
    bm_add_corrugated_liner(fh_bm, 0.18, 1.02, 0.40, 0.40, flutes=20, amp=0.009, wall=0.012)
    bm_add_vgutter_ring(fh_bm, 0.26, 0.28, width=0.052, depth=0.085, segs=22)
    bm_add_vgutter_ring(fh_bm, 0.28, 0.15, width=0.042, depth=0.070, segs=18)
    make_obj("rj_flameholder", "hw_engine_flameholder", fh_bm)

    pipe_bm = bmesh.new()
    bm_add_box(pipe_bm, (-0.15, 0.0, -0.51), (0.54, 0.26, 0.12))
    for side in (-1.0, 1.0):
        bm_add_tube(
            pipe_bm,
            [(-0.20, side * 0.14, -0.49), (0.18, side * 0.46, -0.22), (0.28, side * 0.48, 0.0)],
            radius=0.018,
            segs=8,
        )
    ring_pts = [
        (0.28, 0.485 * math.cos(2 * math.pi * i / 18), 0.485 * math.sin(2 * math.pi * i / 18))
        for i in range(18)
    ]
    bm_add_tube(pipe_bm, ring_pts, radius=0.016, segs=6, closed=True)
    make_obj("rj_fuel_manifold", "hw_engine_pipes", pipe_bm)
