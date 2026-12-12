"""Airframe, cockpit, landing gear, intake, fuel, and mechanical asset builders."""

import math

import bmesh
from mathutils import Euler, Vector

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


def build_aces_ii_cockpit():
    """5. Fighter cockpit + ACES II ejection seat + HOTAS + 3-MFD dash + HUD."""
    tub_bm = bmesh.new()
    bm_add_box(tub_bm, (0.0, 0.0, -0.46), (1.65, 0.82, 0.06))
    bm_add_box(tub_bm, (0.02, -0.37, -0.22), (1.55, 0.16, 0.42))
    bm_add_box(tub_bm, (0.02, 0.37, -0.22), (1.55, 0.16, 0.42))
    bm_add_box(tub_bm, (0.78, 0.0, -0.02), (0.07, 0.84, 0.88))
    bm_add_box(tub_bm, (-0.56, 0.0, 0.02), (0.14, 0.78, 0.42), rot_deg=(0.0, -16.0, 0.0))
    bm_add_box(tub_bm, (-0.50, 0.0, 0.23), (0.36, 0.80, 0.055), rot_deg=(0.0, 6.0, 0.0))
    for my in (-0.22, 0.0, 0.22):
        bm_add_box(tub_bm, (-0.49, my, 0.02), (0.04, 0.17, 0.17), rot_deg=(0.0, -16.0, 0.0))
    bm_add_box(tub_bm, (-0.68, -0.14, -0.33), (0.04, 0.10, 0.16), rot_deg=(0.0, 18.0, 0.0))
    bm_add_box(tub_bm, (-0.68, 0.14, -0.33), (0.04, 0.10, 0.16), rot_deg=(0.0, 18.0, 0.0))
    bm_add_cyl(tub_bm, (-0.18, -0.34, -0.02), (-0.14, -0.34, 0.10), 0.018, 0.018, segs=8)
    bm_add_box(tub_bm, (-0.14, -0.34, 0.11), (0.06, 0.11, 0.045))
    bm_add_cyl(tub_bm, (-0.14, 0.34, -0.02), (-0.11, 0.32, 0.14), 0.018, 0.022, segs=8)
    bm_add_box(tub_bm, (-0.10, 0.32, 0.16), (0.05, 0.045, 0.06))
    add_bevel(make_obj("ckp_tub", "hw_cockpit_tub", tub_bm), 0.010)

    seat_bm = bmesh.new()
    bm_add_box(seat_bm, (0.20, 0.0, -0.31), (0.48, 0.44, 0.11))
    bm_add_box(seat_bm, (0.18, -0.22, -0.22), (0.46, 0.065, 0.18))
    bm_add_box(seat_bm, (0.18, 0.22, -0.22), (0.46, 0.065, 0.18))
    bm_add_box(seat_bm, (0.46, 0.0, 0.06), (0.12, 0.44, 0.68), rot_deg=(0.0, -22.0, 0.0))
    for rz in (-0.12, 0.04, 0.20):
        bm_add_box(seat_bm, (0.41 + rz * 0.35, 0.0, rz), (0.05, 0.36, 0.11), rot_deg=(0.0, -22.0, 0.0))
    bm_add_box(seat_bm, (0.59, 0.0, 0.44), (0.18, 0.30, 0.24), rot_deg=(0.0, -18.0, 0.0))
    bm_add_box(seat_bm, (0.61, -0.17, 0.53), (0.12, 0.04, 0.10), rot_deg=(0.0, -18.0, 0.0))
    bm_add_box(seat_bm, (0.61, 0.17, 0.53), (0.12, 0.04, 0.10), rot_deg=(0.0, -18.0, 0.0))
    bm_add_cyl(seat_bm, (0.48, -0.15, -0.38), (0.72, -0.15, 0.50), 0.024, 0.024, segs=10)
    bm_add_cyl(seat_bm, (0.48, 0.15, -0.38), (0.72, 0.15, 0.50), 0.024, 0.024, segs=10)
    add_bevel(make_obj("ckp_aces_seat", "hw_cockpit_seat", seat_bm), 0.012)

    har_bm = bmesh.new()
    for sy in (-0.11, 0.11):
        bm_add_box(har_bm, (0.41, sy, 0.10), (0.025, 0.052, 0.46), rot_deg=(0.0, -22.0, 0.0))
    bm_add_box(har_bm, (0.28, 0.0, -0.19), (0.06, 0.34, 0.032))
    make_obj("ckp_harness", "hw_cockpit_harness", har_bm)

    hdl_bm = bmesh.new()
    loop_pts = [
        (-0.04, -0.045, -0.28),
        (-0.08, -0.045, -0.22),
        (-0.08, 0.045, -0.22),
        (-0.04, 0.045, -0.28),
    ]
    bm_add_tube(hdl_bm, loop_pts, radius=0.012, segs=8)
    make_obj("ckp_ejection_loop", "hw_cockpit_handle", hdl_bm)

    hud_bm = bmesh.new()
    bm_add_cyl(hud_bm, (-0.48, 0.0, 0.24), (-0.48, 0.0, 0.30), 0.075, 0.065, segs=14)
    bm_add_box(hud_bm, (-0.44, -0.11, 0.40), (0.022, 0.018, 0.24), rot_deg=(0.0, 32.0, 0.0))
    bm_add_box(hud_bm, (-0.44, 0.11, 0.40), (0.022, 0.018, 0.24), rot_deg=(0.0, 32.0, 0.0))
    make_obj("ckp_hud_frame", "hw_cockpit_tub", hud_bm)

    glass_bm = bmesh.new()
    bm_add_box(glass_bm, (-0.44, 0.0, 0.41), (0.008, 0.21, 0.22), rot_deg=(0.0, 32.0, 0.0))
    make_obj("ckp_hud_combiner", "hw_cockpit_hud", glass_bm)


def make_grooved_tire(name: str, y_offset: float, r_outer: float, r_rim: float, width: float):
    """Revolved rubber tire with circumferential tread grooves using SCREW around Y."""
    hw = width * 0.5
    prof = [
        (y_offset - hw * 0.72, r_rim),
        (y_offset - hw, r_rim + (r_outer - r_rim) * 0.52),
        (y_offset - hw * 0.88, r_outer * 0.985),
        (y_offset - hw * 0.45, r_outer),
        (y_offset - hw * 0.36, r_outer * 0.975),
        (y_offset - hw * 0.28, r_outer),
        (y_offset - hw * 0.05, r_outer),
        (y_offset, r_outer * 0.975),
        (y_offset + hw * 0.05, r_outer),
        (y_offset + hw * 0.28, r_outer),
        (y_offset + hw * 0.36, r_outer * 0.975),
        (y_offset + hw * 0.45, r_outer),
        (y_offset + hw * 0.88, r_outer * 0.985),
        (y_offset + hw, r_rim + (r_outer - r_rim) * 0.52),
        (y_offset + hw * 0.72, r_rim),
    ]
    return make_screw_revolve(name, "hw_gear_tire", prof, steps=28, axis="Y", closed_profile=True)


def build_landing_gear_nose():
    """8. Twin-wheel nose landing gear with oleo strut, scissor links & drag brace."""
    st_bm = bmesh.new()
    bm_add_cyl(st_bm, (0.0, -0.18, 0.68), (0.0, 0.18, 0.68), 0.055, 0.055, segs=12)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.68), (0.0, 0.0, 0.06), 0.058, 0.054, segs=16)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.08), (0.0, 0.0, -0.34), 0.040, 0.038, segs=16)
    bm_add_box(st_bm, (0.08, 0.0, 0.02), (0.16, 0.045, 0.032), rot_deg=(0.0, 34.0, 0.0))
    bm_add_box(st_bm, (0.08, 0.0, -0.14), (0.16, 0.045, 0.032), rot_deg=(0.0, -34.0, 0.0))
    bm_add_cyl(st_bm, (0.0, 0.0, 0.16), (-0.38, 0.0, 0.64), 0.026, 0.024, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.42), (0.28, 0.0, 0.64), 0.030, 0.024, segs=10)
    bm_add_cyl(st_bm, (0.0, -0.24, -0.34), (0.0, 0.24, -0.34), 0.030, 0.030, segs=12)
    add_bevel(make_obj("nlg_strut", "hw_gear_strut", st_bm), 0.006)

    for tag, yoff in (("L", -0.17), ("R", 0.17)):
        t_obj = make_grooved_tire(f"nlg_tire_{tag}", yoff, r_outer=0.22, r_rim=0.11, width=0.11)
        t_obj.location = Vector((0.0, 0.0, -0.34))

    hub_bm = bmesh.new()
    for yoff in (-0.17, 0.17):
        bm_add_cyl(hub_bm, (0.0, yoff - 0.04, -0.34), (0.0, yoff + 0.04, -0.34), 0.112, 0.112, segs=16)
        for s in range(6):
            ang = math.pi * s / 3.0
            bm_add_box(
                hub_bm,
                (0.055 * math.cos(ang), yoff + (0.042 if yoff > 0 else -0.042), -0.34 + 0.055 * math.sin(ang)),
                (0.085, 0.018, 0.020),
                rot_deg=(0.0, -math.degrees(ang), 0.0),
            )
    make_obj("nlg_hubs", "hw_gear_hub", hub_bm)


def build_landing_gear_main():
    """9. Heavy main landing gear with oleo strut, folding side-stay, caliper & wide tire."""
    st_bm = bmesh.new()
    bm_add_cyl(st_bm, (-0.22, 0.0, 0.74), (0.22, 0.0, 0.74), 0.068, 0.068, segs=12)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.74), (0.0, 0.0, 0.04), 0.074, 0.068, segs=16)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.06), (0.0, 0.0, -0.36), 0.052, 0.048, segs=16)
    bm_add_box(st_bm, (0.10, 0.0, 0.00), (0.20, 0.055, 0.038), rot_deg=(0.0, 32.0, 0.0))
    bm_add_box(st_bm, (0.10, 0.0, -0.18), (0.20, 0.055, 0.038), rot_deg=(0.0, -32.0, 0.0))
    bm_add_cyl(st_bm, (0.0, 0.02, 0.10), (0.0, 0.34, 0.42), 0.032, 0.030, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.34, 0.42), (0.0, 0.56, 0.72), 0.032, 0.030, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.04, 0.48), (0.0, 0.36, 0.68), 0.034, 0.026, segs=10)
    bm_add_cyl(st_bm, (0.0, -0.06, -0.36), (0.0, -0.32, -0.36), 0.044, 0.042, segs=14)
    add_bevel(make_obj("mlg_strut", "hw_gear_strut", st_bm), 0.007)

    t_obj = make_grooved_tire("mlg_tire", -0.21, r_outer=0.33, r_rim=0.165, width=0.22)
    t_obj.location = Vector((0.0, 0.0, -0.36))

    hub_bm = bmesh.new()
    bm_add_cyl(hub_bm, (0.0, -0.29, -0.36), (0.0, -0.13, -0.36), 0.168, 0.168, segs=18)
    bm_add_box(hub_bm, (-0.11, -0.10, -0.36), (0.14, 0.07, 0.18))
    for s in range(8):
        ang = 2.0 * math.pi * s / 8.0
        bm_add_box(
            hub_bm,
            (0.085 * math.cos(ang), -0.295, -0.36 + 0.085 * math.sin(ang)),
            (0.11, 0.022, 0.024),
            rot_deg=(0.0, -math.degrees(ang), 0.0),
        )
    make_obj("mlg_hub", "hw_gear_hub", hub_bm)


def build_conformal_fuel_tank():
    """15. Ribbed conformal fuel cell + flush filler cap + electric boost pump."""
    cell_bm = bmesh.new()
    stations = [
        (-1.20, 0.06, 0.06),
        (-0.90, 0.22, 0.18),
        (-0.35, 0.28, 0.23),
        (0.45, 0.27, 0.22),
        (0.95, 0.19, 0.15),
        (1.20, 0.05, 0.05),
    ]
    segs = 16
    rings = []
    for x, wy, wz in stations:
        ring = []
        for s in range(segs):
            ang = 2.0 * math.pi * s / segs
            cy, cz = math.cos(ang), math.sin(ang)
            py = cy * wy * (0.45 if cy < 0 else 1.0)
            pz = cz * wz
            ring.append(cell_bm.verts.new((x, py, pz)))
        rings.append(ring)
    for k in range(len(rings) - 1):
        for s in range(segs):
            sn = (s + 1) % segs
            cell_bm.faces.new((rings[k][s], rings[k + 1][s], rings[k + 1][sn], rings[k][sn]))
    cell_bm.faces.new(list(reversed(rings[0])))
    cell_bm.faces.new(rings[-1])

    for rx in (-0.60, -0.15, 0.30, 0.70):
        bm_add_box(cell_bm, (rx, 0.08, 0.0), (0.032, 0.42, 0.46))
    add_bevel(make_obj("cft_cell", "hw_fuel_cell", cell_bm), 0.010)

    pmp_bm = bmesh.new()
    bm_add_cyl(pmp_bm, (-0.15, 0.06, 0.22), (-0.15, 0.06, 0.26), 0.075, 0.070, segs=14)
    bm_add_cyl(pmp_bm, (0.55, 0.04, -0.22), (0.55, 0.04, -0.32), 0.065, 0.058, segs=12)
    bm_add_tube(pmp_bm, [(0.55, 0.04, -0.28), (0.85, 0.04, -0.28), (0.98, 0.0, -0.18)], radius=0.018, segs=8)
    make_obj("cft_pump", "hw_fuel_pump", pmp_bm)


def build_eha_actuator():
    """16. Machined Moog EHA servo block + chrome piston + dual clevis eyes."""
    body_bm = bmesh.new()
    bm_add_cyl(body_bm, (-0.28, 0.0, 0.0), (0.18, 0.0, 0.0), 0.062, 0.062, segs=18)
    bm_add_box(body_bm, (-0.06, 0.0, 0.085), (0.28, 0.11, 0.095))
    bm_add_cyl(body_bm, (-0.20, 0.0, 0.165), (0.08, 0.0, 0.165), 0.048, 0.048, segs=14)
    for fx in (-0.16, -0.11, -0.06, -0.01, 0.04):
        bm_add_cyl(body_bm, (fx - 0.008, 0.0, 0.165), (fx + 0.008, 0.0, 0.165), 0.056, 0.056, segs=14)
    add_bevel(make_obj("eha_body", "hw_actuator_body", body_bm), 0.006)

    pis_bm = bmesh.new()
    bm_add_cyl(pis_bm, (0.16, 0.0, 0.0), (0.44, 0.0, 0.0), 0.032, 0.032, segs=14)
    for cx in (-0.34, 0.48):
        bm_add_cyl(pis_bm, (cx, -0.032, 0.0), (cx, 0.032, 0.0), 0.044, 0.044, segs=14)
        bm_add_cyl(pis_bm, (cx, -0.038, 0.0), (cx, 0.038, 0.0), 0.020, 0.020, segs=10)
    make_obj("eha_piston", "hw_actuator_piston", pis_bm)


def build_refueling_probe():
    """18. Curved retractable inflight refueling probe + NATO drogue coupling."""
    bm = bmesh.new()
    bm_add_box(bm, (0.58, 0.0, -0.06), (0.28, 0.16, 0.18))
    boom_pts = [
        (0.56, 0.0, -0.06),
        (0.26, 0.0, 0.02),
        (-0.12, 0.0, 0.08),
        (-0.56, 0.0, 0.09),
    ]
    bm_add_tube(bm, boom_pts, radius=0.042, segs=14)
    bm_add_cyl(bm, (-0.56, 0.0, 0.09), (-0.78, 0.0, 0.09), 0.036, 0.022, segs=14)
    add_bevel(make_obj("probe_boom", "hw_probe_boom", bm), 0.006)

    dr_bm = bmesh.new()
    bm_add_cyl(dr_bm, (-0.72, 0.0, 0.09), (-0.82, 0.0, 0.09), 0.048, 0.042, segs=14)
    ring_pts = [
        (-0.96, 0.14 * math.cos(2 * math.pi * i / 16), 0.09 + 0.14 * math.sin(2 * math.pi * i / 16))
        for i in range(16)
    ]
    bm_add_tube(dr_bm, ring_pts, radius=0.010, segs=6, closed=True)
    for s in range(6):
        ang = 2.0 * math.pi * s / 6.0
        bm_add_cyl(
            dr_bm,
            (-0.78, 0.036 * math.cos(ang), 0.09 + 0.036 * math.sin(ang)),
            (-0.96, 0.14 * math.cos(ang), 0.09 + 0.14 * math.sin(ang)),
            0.007, 0.007, segs=6,
        )
    make_obj("probe_drogue", "hw_probe_drogue", dr_bm)


def build_tailhook_assembly():
    """19. Carrier arresting tailhook + A-frame pivot yoke + hydraulic damper."""
    bm = bmesh.new()
    bm_add_cyl(bm, (-0.76, -0.22, 0.14), (-0.18, 0.0, 0.04), 0.036, 0.042, segs=10)
    bm_add_cyl(bm, (-0.76, 0.22, 0.14), (-0.18, 0.0, 0.04), 0.036, 0.042, segs=10)
    bm_add_cyl(bm, (-0.76, -0.26, 0.14), (-0.76, 0.26, 0.14), 0.038, 0.038, segs=10)
    bm_add_cyl(bm, (-0.54, 0.0, 0.26), (-0.12, 0.0, 0.08), 0.032, 0.024, segs=10)
    bm_add_cyl(bm, (-0.22, 0.0, 0.04), (0.64, 0.0, -0.10), 0.044, 0.032, segs=12)
    add_bevel(make_obj("th_beam", "hw_tailhook_beam", bm), 0.006)

    sh_bm = bmesh.new()
    hook_pts = [
        (0.60, 0.0, -0.10),
        (0.76, 0.0, -0.12),
        (0.84, 0.0, -0.18),
        (0.78, 0.0, -0.26),
        (0.64, 0.0, -0.24),
    ]
    bm_add_tube(sh_bm, hook_pts, radius=0.034, segs=10)
    make_obj("th_shoe", "hw_tailhook_shoe", sh_bm)


def build_dorsal_speedbrake():
    """20. Ribbed hydraulic dorsal speedbrake panel + deployment actuator strut."""
    pan_bm = bmesh.new()
    pts = [
        (-0.55, -0.34, 0.02),
        (-0.55, 0.34, 0.02),
        (0.55, 0.26, 0.44),
        (0.55, -0.26, 0.44),
    ]
    v0, v1, v2, v3 = [pan_bm.verts.new(p) for p in pts]
    pan_bm.faces.new((v0, v1, v2, v3))
    pan_obj = make_obj("sb_panel", "hw_speedbrake_panel", pan_bm)
    add_solidify(pan_obj, thickness=0.036, offset=-0.5)
    add_bevel(pan_obj, 0.008, segments=1)

    rib_bm = bmesh.new()
    for t in (0.22, 0.48, 0.74):
        rx = -0.55 + 1.10 * t
        rz = 0.02 + 0.42 * t - 0.03
        rw = 0.62 - 0.14 * t
        bm_add_box(rib_bm, (rx, 0.0, rz), (0.024, rw, 0.052), rot_deg=(0.0, -21.0, 0.0))
    for sy in (-0.16, 0.0, 0.16):
        bm_add_box(rib_bm, (0.0, sy, 0.20), (0.96, 0.022, 0.048), rot_deg=(0.0, -21.0, 0.0))
    for hy in (-0.24, 0.24):
        bm_add_cyl(rib_bm, (-0.54, hy - 0.03, 0.0), (-0.54, hy + 0.03, 0.0), 0.035, 0.035, segs=10)
    make_obj("sb_ribs", "hw_speedbrake_panel", rib_bm)

    st_bm = bmesh.new()
    bm_add_cyl(st_bm, (0.34, 0.0, -0.10), (0.18, 0.0, 0.14), 0.034, 0.032, segs=12)
    bm_add_cyl(st_bm, (0.18, 0.0, 0.14), (0.06, 0.0, 0.28), 0.022, 0.022, segs=12)
    bm_add_box(st_bm, (0.34, 0.0, -0.12), (0.12, 0.10, 0.06))
    make_obj("sb_strut", "hw_speedbrake_strut", st_bm)


def build_landing_gear_heavy_bogie():
    """26. Heavy 4-wheel main landing gear bogie beam + oleo + scissor links + braces + 4 grooved tires."""
    st_bm = bmesh.new()
    bm_add_cyl(st_bm, (-0.34, 0.0, 1.02), (0.34, 0.0, 1.02), 0.085, 0.085, segs=14)
    bm_add_cyl(st_bm, (0.0, 0.0, 1.02), (0.0, 0.0, 0.14), 0.095, 0.088, segs=18)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.16), (0.0, 0.0, -0.34), 0.068, 0.064, segs=18)
    bm_add_box(st_bm, (0.13, 0.0, 0.10), (0.24, 0.068, 0.044), rot_deg=(0.0, 32.0, 0.0))
    bm_add_box(st_bm, (0.13, 0.0, -0.10), (0.24, 0.068, 0.044), rot_deg=(0.0, -32.0, 0.0))
    bm_add_cyl(st_bm, (0.0, 0.04, 0.24), (0.0, 0.46, 0.60), 0.038, 0.036, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.46, 0.60), (0.0, 0.72, 0.98), 0.038, 0.036, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.28), (-0.54, 0.0, 0.98), 0.036, 0.034, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.06, 0.66), (0.0, 0.48, 0.92), 0.042, 0.030, segs=10)
    bm_add_cyl(st_bm, (-0.44, 0.0, -0.38), (0.44, 0.0, -0.38), 0.062, 0.062, segs=14)
    bm_add_box(st_bm, (0.0, 0.0, -0.36), (0.22, 0.16, 0.14))
    bm_add_cyl(st_bm, (-0.28, 0.0, -0.34), (-0.08, 0.0, 0.02), 0.028, 0.024, segs=10)
    for ax_x in (-0.42, 0.42):
        bm_add_cyl(st_bm, (ax_x, -0.42, -0.38), (ax_x, 0.42, -0.38), 0.046, 0.046, segs=14)
    add_bevel(make_obj("bogie_strut", "hw_gear_strut", st_bm), 0.008)

    for ix, ax_x in enumerate((-0.42, 0.42)):
        for iy, yoff in enumerate((-0.30, 0.30)):
            t_obj = make_grooved_tire(f"bogie_tire_{ix}_{iy}", yoff, r_outer=0.32, r_rim=0.16, width=0.20)
            t_obj.location = Vector((ax_x, 0.0, -0.38))

    hub_bm = bmesh.new()
    for ax_x in (-0.42, 0.42):
        for yoff in (-0.30, 0.30):
            bm_add_cyl(hub_bm, (ax_x, yoff - 0.08, -0.38), (ax_x, yoff + 0.08, -0.38), 0.162, 0.162, segs=16)
            inboard_y = yoff - 0.11 if yoff > 0 else yoff + 0.11
            bm_add_cyl(hub_bm, (ax_x, inboard_y - 0.025, -0.38), (ax_x, inboard_y + 0.025, -0.38), 0.145, 0.145, segs=14)
            bm_add_box(hub_bm, (ax_x, inboard_y, -0.26), (0.12, 0.065, 0.11))
            out_y = yoff + 0.082 if yoff > 0 else yoff - 0.082
            for s in range(6):
                ang = math.pi * s / 3.0
                bm_add_box(
                    hub_bm,
                    (ax_x + 0.08 * math.cos(ang), out_y, -0.38 + 0.08 * math.sin(ang)),
                    (0.10, 0.020, 0.022),
                    rot_deg=(0.0, -math.degrees(ang), 0.0),
                )
    make_obj("bogie_hubs", "hw_gear_hub", hub_bm)


def build_landing_gear_tailwheel():
    """27. Retractable steerable tailwheel oleo strut + castoring fork + grooved tail tire + yoke."""
    st_bm = bmesh.new()
    bm_add_box(st_bm, (-0.16, 0.0, 0.36), (0.18, 0.16, 0.10))
    bm_add_cyl(st_bm, (-0.16, -0.10, 0.36), (-0.16, 0.10, 0.36), 0.036, 0.036, segs=12)
    bm_add_cyl(st_bm, (-0.16, 0.0, 0.36), (-0.02, 0.0, 0.04), 0.044, 0.040, segs=14)
    bm_add_cyl(st_bm, (-0.02, 0.0, 0.06), (0.06, 0.0, -0.10), 0.030, 0.028, segs=14)
    bm_add_cyl(st_bm, (-0.08, 0.0, 0.22), (0.18, 0.0, 0.34), 0.022, 0.018, segs=10)
    bm_add_box(st_bm, (0.08, 0.0, -0.10), (0.09, 0.22, 0.042))
    for side in (-1.0, 1.0):
        bm_add_cyl(st_bm, (0.08, side * 0.095, -0.10), (0.15, side * 0.095, -0.26), 0.022, 0.020, segs=10)
    bm_add_cyl(st_bm, (0.15, -0.11, -0.26), (0.15, 0.11, -0.26), 0.022, 0.022, segs=12)
    add_bevel(make_obj("tw_strut", "hw_gear_strut", st_bm), 0.005)

    t_obj = make_grooved_tire("tw_tire", 0.0, r_outer=0.16, r_rim=0.08, width=0.095)
    t_obj.location = Vector((0.15, 0.0, -0.26))

    hub_bm = bmesh.new()
    bm_add_cyl(hub_bm, (0.15, -0.042, -0.26), (0.15, 0.042, -0.26), 0.082, 0.082, segs=16)
    for side in (-1.0, 1.0):
        for s in range(5):
            ang = 2.0 * math.pi * s / 5.0
            bm_add_box(
                hub_bm,
                (0.15 + 0.042 * math.cos(ang), side * 0.044, -0.26 + 0.042 * math.sin(ang)),
                (0.056, 0.012, 0.015),
                rot_deg=(0.0, -math.degrees(ang), 0.0),
            )
    make_obj("tw_hub", "hw_gear_hub", hub_bm)


def build_caret_inlet_duct():
    """29. Supersonic Caret/DSI boundary-layer diverter ramp lip + contoured hollow S-bend duct."""
    duct_bm = bmesh.new()
    segs = 24
    stations = [
        (-1.60, 0.22, -0.06, 0.42, 0.34, 0.00, 0.08),
        (-1.10, 0.19, -0.05, 0.41, 0.34, 0.20, 0.05),
        (-0.50, 0.10, -0.02, 0.40, 0.35, 0.50, 0.02),
        (0.20, -0.02, 0.02, 0.39, 0.37, 0.80, 0.00),
        (0.95, -0.08, 0.04, 0.39, 0.39, 1.00, 0.00),
        (1.60, -0.08, 0.04, 0.40, 0.40, 1.00, 0.00),
    ]
    out_rings = []
    in_rings = []
    wall = 0.036
    for x, cy, cz, wy, wz, morph, shear_y in stations:
        o_ring, i_ring = [], []
        for s in range(segs):
            ang = 2.0 * math.pi * s / segs
            c_a, s_a = math.cos(ang), math.sin(ang)
            sy = math.copysign(abs(c_a) ** 0.25, c_a) * wy
            sz = math.copysign(abs(s_a) ** 0.25, s_a) * wz
            py = (1.0 - morph) * sy + morph * (c_a * wy) + shear_y * s_a
            pz = (1.0 - morph) * sz + morph * (s_a * wz)
            dx = -0.22 * s_a * (1.0 - morph) if x < -1.2 else 0.0
            o_ring.append(duct_bm.verts.new((x + dx, cy + py, cz + pz)))
            i_ring.append(duct_bm.verts.new((x + dx, cy + py * (1.0 - wall / wy), cz + pz * (1.0 - wall / wz))))
        out_rings.append(o_ring)
        in_rings.append(i_ring)

    for st in range(len(stations) - 1):
        for s in range(segs):
            sn = (s + 1) % segs
            duct_bm.faces.new((out_rings[st][s], out_rings[st + 1][s], out_rings[st + 1][sn], out_rings[st][sn]))
            duct_bm.faces.new((in_rings[st][s], in_rings[st][sn], in_rings[st + 1][sn], in_rings[st + 1][s]))
    for s in range(segs):
        sn = (s + 1) % segs
        duct_bm.faces.new((out_rings[0][s], out_rings[0][sn], in_rings[0][sn], in_rings[0][s]))
        duct_bm.faces.new((out_rings[-1][s], in_rings[-1][s], in_rings[-1][sn], out_rings[-1][sn]))

    for x_r, cy_r, cz_r, ry_r in [(-0.50, 0.10, -0.02, 0.43), (0.55, -0.05, 0.03, 0.43), (1.56, -0.08, 0.04, 0.445)]:
        ring_pts = [
            (x_r, cy_r + ry_r * math.cos(2 * math.pi * i / 20), cz_r + ry_r * math.sin(2 * math.pi * i / 20))
            for i in range(20)
        ]
        bm_add_tube(duct_bm, ring_pts, radius=0.024, segs=6, closed=True)
    make_obj("caret_s_duct", "hw_inlet_duct", duct_bm)

    lip_bm = bmesh.new()
    bm_add_box(lip_bm, (-1.68, -0.22, -0.06), (0.56, 0.045, 0.72), rot_deg=(0.0, 0.0, -8.0))
    bm_add_cyl(lip_bm, (-1.88, -0.18, -0.06), (-1.28, -0.14, -0.06), 0.04, 0.16, segs=12)
    add_bevel(make_obj("caret_diverter_lip", "hw_intake_lip", lip_bm), 0.008)


def build_pitot_intake_duct():
    """30. Fighter chin pitot/oval supersonic intake scoop + splitter plate + curved internal duct."""
    duct_bm = bmesh.new()
    segs = 24
    stations = [
        (-1.45, 0.0, -0.22, 0.46, 0.26, 0.15),
        (-0.90, 0.0, -0.20, 0.44, 0.28, 0.35),
        (-0.20, 0.0, -0.12, 0.41, 0.32, 0.65),
        (0.60, 0.0, -0.02, 0.38, 0.36, 0.90),
        (1.45, 0.0, 0.04, 0.38, 0.38, 1.00),
    ]
    out_rings, in_rings = [], []
    wall = 0.032
    for x, cy, cz, wy, wz, morph in stations:
        o_ring, i_ring = [], []
        for s in range(segs):
            ang = 2.0 * math.pi * s / segs
            c_a, s_a = math.cos(ang), math.sin(ang)
            py = c_a * wy
            pz = s_a * wz * (0.78 if (s_a > 0 and morph < 0.5) else 1.0)
            o_ring.append(duct_bm.verts.new((x, cy + py, cz + pz)))
            i_ring.append(duct_bm.verts.new((x, cy + py * (1.0 - wall / wy), cz + pz * (1.0 - wall / wz))))
        out_rings.append(o_ring)
        in_rings.append(i_ring)

    for st in range(len(stations) - 1):
        for s in range(segs):
            sn = (s + 1) % segs
            duct_bm.faces.new((out_rings[st][s], out_rings[st + 1][s], out_rings[st + 1][sn], out_rings[st][sn]))
            duct_bm.faces.new((in_rings[st][s], in_rings[st][sn], in_rings[st + 1][sn], in_rings[st + 1][s]))
    for s in range(segs):
        sn = (s + 1) % segs
        duct_bm.faces.new((out_rings[0][s], out_rings[0][sn], in_rings[0][sn], in_rings[0][s]))
        duct_bm.faces.new((out_rings[-1][s], in_rings[-1][s], in_rings[-1][sn], out_rings[-1][sn]))

    ring_pts = [
        (1.42, 0.415 * math.cos(2 * math.pi * i / 20), 0.04 + 0.415 * math.sin(2 * math.pi * i / 20))
        for i in range(20)
    ]
    bm_add_tube(duct_bm, ring_pts, radius=0.025, segs=6, closed=True)
    make_obj("pitot_duct", "hw_inlet_duct", duct_bm)

    lip_bm = bmesh.new()
    bm_add_box(lip_bm, (-1.42, 0.0, 0.08), (0.58, 0.88, 0.032), rot_deg=(0.0, -5.0, 0.0))
    for sy in (-0.28, 0.0, 0.28):
        bm_add_cyl(lip_bm, (-1.34, sy, 0.00), (-1.34, sy, 0.14), 0.022, 0.022, segs=8)
    add_bevel(make_obj("pitot_splitter", "hw_intake_lip", lip_bm), 0.006)


def build_fuel_manifold_pipes():
    """31. Braided titanium multi-branch high-pressure fuel manifold + AN fittings + dual boost pumps."""
    pipe_bm = bmesh.new()
    bm_add_tube(pipe_bm, [(-1.10, 0.0, 0.0), (0.0, 0.0, 0.0), (1.10, 0.0, 0.0)], radius=0.044, segs=12)
    for bx in (-0.72, 0.0, 0.72):
        for side in (-1.0, 1.0):
            branch_pts = [
                (bx, 0.0, 0.0),
                (bx, side * 0.22, 0.0),
                (bx + 0.10, side * 0.36, 0.08),
                (bx + 0.16, side * 0.42, 0.18),
            ]
            bm_add_tube(pipe_bm, branch_pts, radius=0.026, segs=10)
    bm_add_tube(
        pipe_bm,
        [(-1.02, 0.0, 0.14), (-0.42, 0.10, 0.14), (0.42, 0.10, 0.14), (1.02, 0.0, 0.14)],
        radius=0.022,
        segs=8,
    )
    make_obj("fm_pipes", "hw_fuel_pipe", pipe_bm)

    pmp_bm = bmesh.new()
    for px in (-0.36, 0.36):
        bm_add_cyl(pmp_bm, (px, -0.14, -0.14), (px, -0.14, 0.06), 0.095, 0.090, segs=16)
        bm_add_cyl(pmp_bm, (px, -0.14, 0.06), (px, -0.14, 0.11), 0.065, 0.058, segs=12)
    for ax in (-1.06, -0.72, -0.36, 0.0, 0.36, 0.72, 1.06):
        bm_add_cyl(pmp_bm, (ax - 0.032, 0.0, 0.0), (ax + 0.032, 0.0, 0.0), 0.064, 0.064, segs=6)
    for bx in (-0.72, 0.72):
        for side in (-1.0, 1.0):
            bm_add_box(pmp_bm, (bx, side * 0.22, 0.0), (0.09, 0.09, 0.09))
            bm_add_cyl(pmp_bm, (bx, side * 0.22, 0.04), (bx, side * 0.22, 0.13), 0.034, 0.030, segs=10)
    add_bevel(make_obj("fm_pumps_fittings", "hw_fuel_pump", pmp_bm), 0.005)

    cl_bm = bmesh.new()
    for cx in (-0.88, 0.0, 0.88):
        bm_add_box(cl_bm, (cx, 0.0, -0.08), (0.05, 0.28, 0.04))
    make_obj("fm_clamps", "hw_engine_gearbox", cl_bm)


def build_drop_tank_370gal():
    """32. Streamlined supersonic Sears-Haack 370-gal external drop tank + pylon + tail fins."""
    prof = [
        (-2.25, 0.0),
        (-2.02, 0.095),
        (-1.68, 0.195),
        (-1.24, 0.268),
        (-0.72, 0.305),
        (-0.20, 0.312),
        (0.45, 0.310),
        (0.98, 0.278),
        (1.48, 0.205),
        (1.92, 0.102),
        (2.25, 0.0),
    ]
    make_screw_revolve("dt_body", "hw_fuel_cell", prof, steps=30)

    py_bm = bmesh.new()
    bm_add_box(py_bm, (0.0, 0.0, 0.40), (1.36, 0.12, 0.24))
    bm_add_cyl(py_bm, (-0.68, 0.0, 0.40), (-0.92, 0.0, 0.36), 0.06, 0.015, segs=10)
    bm_add_cyl(py_bm, (0.68, 0.0, 0.40), (0.88, 0.0, 0.38), 0.06, 0.018, segs=10)
    for sx in (-0.38, 0.38):
        for side in (-1.0, 1.0):
            bm_add_cyl(py_bm, (sx, side * 0.05, 0.36), (sx, side * 0.18, 0.25), 0.018, 0.016, segs=8)
    add_bevel(make_obj("dt_pylon", "hw_weapon_rail", py_bm), 0.008)

    fin_bm = bmesh.new()
    ht = 0.008
    vl = [fin_bm.verts.new(p) for p in ((1.38, -ht, 0.18), (2.06, -ht, 0.06), (2.14, -ht, 0.42), (1.76, -ht, 0.42))]
    vr = [fin_bm.verts.new(p) for p in ((1.38, ht, 0.18), (2.06, ht, 0.06), (2.14, ht, 0.42), (1.76, ht, 0.42))]
    fin_bm.faces.new(list(reversed(vl)))
    fin_bm.faces.new(vr)
    for i in range(4):
        inext = (i + 1) % 4
        fin_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
    fin_obj = make_obj("dt_tail_fins", "hw_weapon_fins", fin_bm)
    fin_obj.rotation_euler = Euler((math.radians(45.0), 0.0, 0.0), "XYZ")
    add_radial_array(fin_obj, count=4, axis="X", center=(0.0, 0.0, 0.0))
