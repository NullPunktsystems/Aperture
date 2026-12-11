#!/usr/bin/env python3
"""Deterministic headless Blender 5.1.1 aerospace 3D asset generator for Aperture.

Generates 35 multi-part aerospace CAD models in Aperture's CAD coordinate frame:
  +X = aft (length)
  +Y = starboard / right (width)
  +Z = up (height)
Centered at (0, 0, 0), exported as compact gzipped Wavefront .obj.gz files
grouped by PBR role (`o <role>`) into pkg/render/scene/assets/, plus a
high-resolution studio contact-sheet preview PNG at /tmp/blender_full_catalog.png.

Usage:
  /run/current-system/sw/bin/blender --background --python \
      scripts/blender_models/generate_aerospace_assets.py
"""

import gzip
import math
import os
import sys
import time
from pathlib import Path

import bpy
import bmesh
from mathutils import Euler, Matrix, Vector

REPO_ROOT = Path(__file__).resolve().parents[2]
ASSETS_DIR = REPO_ROOT / "pkg" / "render" / "scene" / "assets"
PREVIEW_PNG = Path("/tmp/blender_assets_preview.png")
FULL_CATALOG_PNG = Path("/tmp/blender_full_catalog.png")

# Consistent PBR-inspired viewport/Cycles preview colors per role (linear-ish RGBA)
ROLE_COLORS = {
    "hw_engine_fan": (0.76, 0.80, 0.84, 1.0),
    "hw_engine_core": (0.48, 0.52, 0.57, 1.0),
    "hw_engine_cowl": (0.78, 0.81, 0.85, 1.0),
    "hw_engine_nozzle": (0.18, 0.20, 0.24, 1.0),
    "hw_engine_flameholder": (0.42, 0.28, 0.20, 1.0),
    "hw_engine_gearbox": (0.24, 0.27, 0.31, 1.0),
    "hw_engine_pipes": (0.78, 0.62, 0.30, 1.0),
    "hw_engine_prop": (0.14, 0.16, 0.19, 1.0),
    "hw_engine_spinner": (0.84, 0.87, 0.91, 1.0),
    "hw_inlet_duct": (0.44, 0.48, 0.54, 1.0),
    "hw_intake_lip": (0.68, 0.72, 0.77, 1.0),
    "hw_fuel_pipe": (0.80, 0.64, 0.32, 1.0),
    "hw_cockpit_tub": (0.22, 0.25, 0.29, 1.0),
    "hw_cockpit_seat": (0.28, 0.32, 0.27, 1.0),
    "hw_cockpit_harness": (0.38, 0.36, 0.30, 1.0),
    "hw_cockpit_handle": (0.92, 0.76, 0.12, 1.0),
    "hw_cockpit_hud": (0.22, 0.82, 0.56, 0.45),
    "hw_radar_face": (0.76, 0.58, 0.26, 1.0),
    "hw_radar_feed": (0.52, 0.56, 0.62, 1.0),
    "hw_radar_gimbal": (0.28, 0.31, 0.36, 1.0),
    "hw_eots_prism": (0.22, 0.40, 0.58, 0.72),
    "hw_eots_lens": (0.10, 0.14, 0.22, 1.0),
    "hw_eots_housing": (0.30, 0.33, 0.37, 1.0),
    "hw_gear_tire": (0.11, 0.12, 0.14, 1.0),
    "hw_gear_strut": (0.82, 0.86, 0.90, 1.0),
    "hw_gear_hub": (0.58, 0.62, 0.67, 1.0),
    "hw_weapon_body": (0.72, 0.75, 0.78, 1.0),
    "hw_weapon_fins": (0.25, 0.28, 0.32, 1.0),
    "hw_weapon_nozzle": (0.19, 0.21, 0.24, 1.0),
    "hw_weapon_rail": (0.44, 0.48, 0.53, 1.0),
    "hw_gun_barrels": (0.30, 0.33, 0.38, 1.0),
    "hw_gun_breech": (0.46, 0.50, 0.54, 1.0),
    "hw_gun_drum": (0.64, 0.56, 0.32, 1.0),
    "hw_fuel_cell": (0.62, 0.66, 0.70, 1.0),
    "hw_fuel_pump": (0.78, 0.60, 0.24, 1.0),
    "hw_actuator_body": (0.36, 0.40, 0.46, 1.0),
    "hw_actuator_piston": (0.84, 0.88, 0.92, 1.0),
    "hw_avionics_rack": (0.25, 0.28, 0.33, 1.0),
    "hw_avionics_fins": (0.54, 0.60, 0.66, 1.0),
    "hw_probe_boom": (0.72, 0.76, 0.80, 1.0),
    "hw_probe_drogue": (0.82, 0.46, 0.18, 1.0),
    "hw_tailhook_beam": (0.42, 0.46, 0.52, 1.0),
    "hw_tailhook_shoe": (0.82, 0.70, 0.22, 1.0),
    "hw_speedbrake_panel": (0.56, 0.61, 0.67, 1.0),
    "hw_speedbrake_strut": (0.80, 0.84, 0.88, 1.0),
}


# ---------------------------------------------------------------------------
# Scene & Mesh Construction Helpers
# ---------------------------------------------------------------------------

def clear_scene():
    bpy.ops.wm.read_factory_settings(use_empty=True)
    for col in list(bpy.data.collections):
        bpy.data.collections.remove(col)


def get_material(role: str):
    mat = bpy.data.materials.get(role)
    if mat is not None:
        return mat
    mat = bpy.data.materials.new(name=role)
    bsdf = mat.node_tree.nodes.get("Principled BSDF") if mat.node_tree else None
    col = ROLE_COLORS.get(role, (0.6, 0.65, 0.7, 1.0))
    if bsdf:
        bsdf.inputs["Base Color"].default_value = (col[0], col[1], col[2], 1.0)
        is_metal = any(
            k in role
            for k in (
                "fan", "core", "cowl", "nozzle", "flameholder", "pipes", "pipe",
                "spinner", "inlet", "intake",
                "strut", "hub", "barrels", "breech", "piston", "boom",
                "shoe", "rail", "feed", "pump", "fins",
            )
        )
        bsdf.inputs["Metallic"].default_value = 0.85 if is_metal else 0.22
        bsdf.inputs["Roughness"].default_value = (
            0.18 if ("strut" in role or "piston" in role or "fan" in role)
            else 0.78 if "tire" in role
            else 0.36 if is_metal
            else 0.52
        )
        if col[3] < 0.99:
            bsdf.inputs["Alpha"].default_value = col[3]
    return mat


def make_obj(name: str, role: str, bm: bmesh.types.BMesh):
    bmesh.ops.remove_doubles(bm, verts=bm.verts[:], dist=1e-5)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces[:])
    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj["role"] = role
    bpy.context.scene.collection.objects.link(obj)
    obj.data.materials.append(get_material(role))
    return obj


def add_bevel(obj, width: float, segments: int = 1, angle_deg: float = 34.0):
    mod = obj.modifiers.new(name="Bevel", type="BEVEL")
    mod.width = width
    mod.segments = segments
    mod.limit_method = "ANGLE"
    mod.angle_limit = math.radians(angle_deg)
    mod.use_clamp_overlap = True
    return mod


def add_solidify(obj, thickness: float, offset: float = 0.0):
    mod = obj.modifiers.new(name="Solidify", type="SOLIDIFY")
    mod.thickness = thickness
    mod.offset = offset
    mod.use_rim = True
    return mod


def add_radial_array(obj, count: int, axis: str = "X", center=(0.0, 0.0, 0.0)):
    """Real Blender ARRAY modifier with rotated Empty offset object."""
    empty = bpy.data.objects.new(f"{obj.name}_arr_pivot", None)
    empty.location = Vector(center)
    angle = 2.0 * math.pi / count
    if axis == "X":
        empty.rotation_euler = Euler((angle, 0.0, 0.0), "XYZ")
    elif axis == "Y":
        empty.rotation_euler = Euler((0.0, angle, 0.0), "XYZ")
    else:
        empty.rotation_euler = Euler((0.0, 0.0, angle), "XYZ")
    bpy.context.scene.collection.objects.link(empty)

    # Ensure object origin is at center so rotation pivots cleanly
    if Vector(center).length > 1e-6:
        offset_vec = Vector(center) - obj.location
        for v in obj.data.vertices:
            v.co -= offset_vec
        obj.location = Vector(center)

    mod = obj.modifiers.new(name="RadialArray", type="ARRAY")
    mod.count = count
    mod.use_relative_offset = False
    mod.use_object_offset = True
    mod.offset_object = empty
    return mod


def make_screw_revolve(
    name: str,
    role: str,
    profile_xr,
    steps: int = 28,
    axis: str = "X",
    closed_profile: bool = False,
):
    """Build a revolved solid/shell using Blender's SCREW modifier."""
    bm = bmesh.new()
    verts = []
    for x, r in profile_xr:
        if axis == "X":
            verts.append(bm.verts.new((x, 0.0, r)))
        elif axis == "Z":
            verts.append(bm.verts.new((r, 0.0, x)))
        else:
            verts.append(bm.verts.new((r, x, 0.0)))
    for i in range(len(verts) - 1):
        bm.edges.new((verts[i], verts[i + 1]))
    if closed_profile and len(verts) > 2:
        bm.edges.new((verts[-1], verts[0]))

    mesh = bpy.data.meshes.new(name)
    bm.to_mesh(mesh)
    bm.free()
    obj = bpy.data.objects.new(name, mesh)
    obj["role"] = role
    bpy.context.scene.collection.objects.link(obj)
    obj.data.materials.append(get_material(role))

    mod = obj.modifiers.new(name="Screw", type="SCREW")
    mod.axis = axis
    mod.angle = 2.0 * math.pi
    mod.steps = steps
    mod.render_steps = steps
    mod.use_merge_vertices = True
    mod.merge_threshold = 1e-4
    mod.use_normal_calculate = True
    return obj


def bm_add_box(bm, center, size, rot_deg=(0.0, 0.0, 0.0)):
    mat = (
        Matrix.Translation(Vector(center))
        @ Euler([math.radians(a) for a in rot_deg], "XYZ").to_matrix().to_4x4()
        @ Matrix.Diagonal((size[0], size[1], size[2], 1.0))
    )
    bmesh.ops.create_cube(bm, size=1.0, matrix=mat)


def bm_add_cyl(bm, p0, p1, r0, r1=None, segs=16, cap_ends=True):
    if r1 is None:
        r1 = r0
    v0 = Vector(p0)
    v1 = Vector(p1)
    dv = v1 - v0
    length = dv.length
    if length < 1e-6:
        return
    mid = (v0 + v1) * 0.5
    rot = Vector((0.0, 0.0, 1.0)).rotation_difference(dv.normalized()).to_matrix().to_4x4()
    mat = Matrix.Translation(mid) @ rot
    bmesh.ops.create_cone(
        bm,
        cap_ends=cap_ends,
        cap_tris=False,
        segments=segs,
        radius1=r0,
        radius2=r1,
        depth=length,
        matrix=mat,
    )


def bm_add_tube(bm, pts, radius, segs=10, closed=False, cap_ends=True):
    """Sweep a circular cross-section along a 3D polyline."""
    vecs = [Vector(p) for p in pts]
    n = len(vecs)
    if n < 2:
        return
    rings = []
    for i, p in enumerate(vecs):
        if i == 0:
            t = (vecs[1] - vecs[0]).normalized()
        elif i == n - 1:
            t = (vecs[-1] - vecs[-2]).normalized()
        else:
            t = (vecs[i + 1] - vecs[i - 1]).normalized()
        up = Vector((0.0, 0.0, 1.0))
        if abs(t.dot(up)) > 0.92:
            up = Vector((0.0, 1.0, 0.0))
        u = t.cross(up).normalized()
        v = t.cross(u).normalized()
        ring = []
        for s in range(segs):
            ang = 2.0 * math.pi * s / segs
            co = p + (u * math.cos(ang) + v * math.sin(ang)) * radius
            ring.append(bm.verts.new(co))
        rings.append(ring)

    ring_count = n if closed else n - 1
    for i in range(ring_count):
        rA = rings[i]
        rB = rings[(i + 1) % n]
        for s in range(segs):
            sn = (s + 1) % segs
            bm.faces.new((rA[s], rA[sn], rB[sn], rB[s]))

    if cap_ends and not closed:
        bm.faces.new(list(reversed(rings[0])))
        bm.faces.new(rings[-1])


def bm_add_corrugated_liner(bm, x0, x1, r0, r1, flutes=24, amp=0.012, wall=0.014):
    """Hollow corrugated cooling liner (ZERO end caps, open front & aft!)."""
    segs = flutes * 2
    stations = 4
    out_rings = []
    in_rings = []
    for st in range(stations):
        t = st / (stations - 1)
        x = x0 + (x1 - x0) * t
        r_mid = r0 + (r1 - r0) * t
        o_ring = []
        i_ring = []
        for s in range(segs):
            ang = 2.0 * math.pi * s / segs
            wave = amp if (s % 2 == 0) else -amp
            ro = r_mid + wall * 0.5 + wave * 0.4
            ri = r_mid - wall * 0.5 + wave
            o_ring.append(bm.verts.new((x, ro * math.cos(ang), ro * math.sin(ang))))
            i_ring.append(bm.verts.new((x, ri * math.cos(ang), ri * math.sin(ang))))
        out_rings.append(o_ring)
        in_rings.append(i_ring)

    for st in range(stations - 1):
        for s in range(segs):
            sn = (s + 1) % segs
            bm.faces.new((out_rings[st][s], out_rings[st + 1][s], out_rings[st + 1][sn], out_rings[st][sn]))
            bm.faces.new((in_rings[st][s], in_rings[st][sn], in_rings[st + 1][sn], in_rings[st + 1][s]))

    # Annular rims at front and aft ends (leaving center completely hollow!)
    for s in range(segs):
        sn = (s + 1) % segs
        bm.faces.new((out_rings[0][s], out_rings[0][sn], in_rings[0][sn], in_rings[0][s]))
        bm.faces.new((out_rings[-1][s], in_rings[-1][s], in_rings[-1][sn], out_rings[-1][sn]))


def bm_add_vgutter_ring(bm, x_center, radius, width=0.042, depth=0.075, segs=24):
    """True hollow V-gutter flameholder ring (pointing upstream -X, open aft +X)."""
    # V-cross-section with finite wall thickness (6 points closed loop)
    t = 0.008
    prof = [
        (x_center - depth * 0.5, radius),
        (x_center + depth * 0.5, radius + width * 0.5),
        (x_center + depth * 0.5, radius + width * 0.5 - t),
        (x_center - depth * 0.5 + t * 1.4, radius),
        (x_center + depth * 0.5, radius - width * 0.5 + t),
        (x_center + depth * 0.5, radius - width * 0.5),
    ]
    rings = []
    for px, pr in prof:
        ring = []
        for s in range(segs):
            ang = 2.0 * math.pi * s / segs
            ring.append(bm.verts.new((px, pr * math.cos(ang), pr * math.sin(ang))))
        rings.append(ring)
    np = len(prof)
    for p in range(np):
        pn = (p + 1) % np
        for s in range(segs):
            sn = (s + 1) % segs
            bm.faces.new((rings[p][s], rings[pn][s], rings[pn][sn], rings[p][sn]))


def make_twisted_fan_blade(
    name: str,
    role: str,
    x_pos: float,
    r_hub: float,
    r_tip: float,
    chord_root: float,
    chord_tip: float,
    twist_root_deg: float = 28.0,
    twist_tip_deg: float = 56.0,
    sweep_tip: float = 0.04,
    count: int = 22,
):
    """Single airfoil-section twisted swept titanium fan blade + Blender ARRAY."""
    bm = bmesh.new()
    n_span = 5
    # 6-point cambered airfoil profile (LE -> upper -> TE -> lower)
    foil = [
        (-0.50, 0.000),
        (-0.22, 0.048),
        (0.18, 0.038),
        (0.50, 0.000),
        (0.18, -0.020),
        (-0.22, -0.022),
    ]
    rings = []
    for k in range(n_span):
        t = k / (n_span - 1)
        r = r_hub + (r_tip - r_hub) * t
        c = chord_root + (chord_tip - chord_root) * t
        ang = math.radians(twist_root_deg + (twist_tip_deg - twist_root_deg) * t)
        sw = sweep_tip * (t * t)
        ca, sa = math.cos(ang), math.sin(ang)
        ring = []
        for fx, fz in foil:
            lx = fx * c
            ly = fz * c
            # Rotate airfoil in X-Y plane (blade stands along +Z)
            rx = x_pos + sw + lx * ca - ly * sa
            ry = lx * sa + ly * ca
            ring.append(bm.verts.new((rx, ry, r)))
        rings.append(ring)

    nf = len(foil)
    for k in range(n_span - 1):
        for s in range(nf):
            sn = (s + 1) % nf
            bm.faces.new((rings[k][s], rings[k][sn], rings[k + 1][sn], rings[k + 1][s]))
    bm.faces.new(list(reversed(rings[0])))
    bm.faces.new(rings[-1])

    obj = make_obj(name, role, bm)
    add_radial_array(obj, count=count, axis="X", center=(x_pos, 0.0, 0.0))
    return obj


def build_cd_nozzle_assembly(x_start: float, length: float, r_in: float, r_exit: float):
    """Shared hollow 18-petal C-D turkey-feather nozzle + flameholder interior."""
    x_throat = x_start + length * 0.42
    x_end = x_start + length
    r_throat = r_exit * 0.90

    # 1. Outer fairing collar + hydraulic sync ring (SCREW)
    collar_prof = [
        (x_start, r_in * 0.94),
        (x_start, r_in * 1.06),
        (x_start + length * 0.22, r_in * 1.07),
        (x_start + length * 0.28, r_in * 1.02),
        (x_start + length * 0.28, r_in * 0.95),
    ]
    make_screw_revolve("noz_collar", "hw_engine_nozzle", collar_prof, steps=32, closed_profile=True)

    sync_x = x_start + length * 0.34
    sync_prof = [
        (sync_x - 0.028, r_in * 1.02),
        (sync_x - 0.028, r_in * 1.09),
        (sync_x + 0.028, r_in * 1.09),
        (sync_x + 0.028, r_in * 1.02),
    ]
    make_screw_revolve("noz_sync_ring", "hw_engine_nozzle", sync_prof, steps=32, closed_profile=True)

    # 2. 18 overlapping primary C-D turkey-feather petals (ARRAY x 18)
    n_petals = 18
    petal_bm = bmesh.new()
    half_w0 = (2.0 * math.pi * r_in / n_petals) * 0.44
    half_w1 = (2.0 * math.pi * r_exit / n_petals) * 0.42
    pts_top = [
        (x_start + length * 0.14, -half_w0, r_in * 1.02),
        (x_start + length * 0.14, half_w0, r_in * 1.02),
        (x_throat, half_w0 * 0.94, r_throat * 1.04),
        (x_throat, -half_w0 * 0.94, r_throat * 1.04),
        (x_end, -half_w1, r_exit * 1.01),
        (x_end, half_w1, r_exit * 1.01),
    ]
    # Build two-segment contoured feather plate with thickness via SOLIDIFY
    v0, v1, v2, v3, v4, v5 = [petal_bm.verts.new(p) for p in pts_top]
    petal_bm.faces.new((v0, v1, v2, v3))
    petal_bm.faces.new((v3, v2, v5, v4))
    petal_obj = make_obj("noz_primary_petals", "hw_engine_nozzle", petal_bm)
    add_solidify(petal_obj, thickness=0.016, offset=-0.5)
    add_radial_array(petal_obj, count=n_petals, axis="X", center=(x_start, 0.0, 0.0))

    # 3. 18 alternating recessed seal flaps (ARRAY x 18, offset by half-pitch)
    seal_bm = bmesh.new()
    ang_off = math.pi / n_petals
    ca, sa = math.cos(ang_off), math.sin(ang_off)

    def rot_x(x, y, z):
        return (x, y * ca - z * sa, y * sa + z * ca)

    sw0 = half_w0 * 0.62
    sw1 = half_w1 * 0.62
    sv = [
        seal_bm.verts.new(rot_x(x_start + length * 0.18, -sw0, r_in * 0.975)),
        seal_bm.verts.new(rot_x(x_start + length * 0.18, sw0, r_in * 0.975)),
        seal_bm.verts.new(rot_x(x_end - 0.02, sw1, r_exit * 0.965)),
        seal_bm.verts.new(rot_x(x_end - 0.02, -sw1, r_exit * 0.965)),
    ]
    seal_bm.faces.new(sv)
    seal_obj = make_obj("noz_seal_petals", "hw_engine_nozzle", seal_bm)
    add_solidify(seal_obj, thickness=0.011, offset=-0.5)
    add_radial_array(seal_obj, count=n_petals, axis="X", center=(x_start, 0.0, 0.0))

    # 4. 18 hydraulic pushrod actuators (ARRAY x 18)
    act_bm = bmesh.new()
    bm_add_cyl(
        act_bm,
        (x_start + 0.02, 0.0, r_in * 1.07),
        (x_start + length * 0.44, 0.0, r_throat * 1.08),
        0.014,
        0.011,
        segs=8,
    )
    bm_add_box(act_bm, (x_start + length * 0.12, 0.0, r_in * 1.08), (0.09, 0.032, 0.036))
    act_obj = make_obj("noz_actuators", "hw_engine_pipes", act_bm)
    add_radial_array(act_obj, count=n_petals, axis="X", center=(x_start, 0.0, 0.0))

    # 5. HOLLOW corrugated flame-liner wall + 2 V-gutter rings + 6 spraybars + centerbody cone
    fh_bm = bmesh.new()
    bm_add_corrugated_liner(
        fh_bm,
        x_start + 0.02,
        x_end - length * 0.05,
        r_in * 0.88,
        r_exit * 0.88,
        flutes=24,
        amp=0.010,
        wall=0.014,
    )
    # 2 concentric V-gutter flameholder rings deep inside the hollow duct
    x_vg = x_start + length * 0.16
    bm_add_vgutter_ring(fh_bm, x_vg, r_in * 0.64, width=0.052, depth=0.085, segs=24)
    bm_add_vgutter_ring(fh_bm, x_vg + 0.03, r_in * 0.38, width=0.044, depth=0.072, segs=20)
    make_obj("noz_flameholder_liner", "hw_engine_flameholder", fh_bm)

    # 6 radial fuel spraybars (ARRAY x 6)
    sb_bm = bmesh.new()
    bm_add_cyl(
        sb_bm,
        (x_vg - 0.03, 0.0, r_in * 0.22),
        (x_vg - 0.03, 0.0, r_in * 0.85),
        0.014,
        0.012,
        segs=8,
    )
    sb_obj = make_obj("noz_spraybars", "hw_engine_flameholder", sb_bm)
    add_radial_array(sb_obj, count=6, axis="X", center=(x_vg - 0.03, 0.0, 0.0))

    # Central pointed LPT turbine exhaust bullet cone (SCREW)
    cone_prof = [
        (x_start + 0.03, 0.0),
        (x_start + 0.03, r_in * 0.28),
        (x_start + length * 0.18, r_in * 0.24),
        (x_start + length * 0.38, r_in * 0.12),
        (x_start + length * 0.50, 0.0),
    ]
    make_screw_revolve("noz_centerbody_cone", "hw_engine_flameholder", cone_prof, steps=20)


# ---------------------------------------------------------------------------
# 20 Mandatory Aerospace Models
# ---------------------------------------------------------------------------

def build_turbofan_afterburner():
    """1. Fighter afterburning turbofan (EJ200 / F119 / F414 / F135)."""
    # Nose bullet spinner (SCREW)
    spin_prof = [
        (-2.00, 0.0),
        (-1.92, 0.075),
        (-1.76, 0.145),
        (-1.58, 0.175),
        (-1.58, 0.0),
    ]
    make_screw_revolve("tf_spinner", "hw_engine_fan", spin_prof, steps=24)

    # 22 twisted swept titanium fan blades (ARRAY x 22)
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

    # Inlet guide vane ring (16 radial struts)
    igv_bm = bmesh.new()
    bm_add_box(igv_bm, (-1.80, 0.0, 0.30), (0.055, 0.012, 0.29))
    igv_obj = make_obj("tf_igv", "hw_engine_fan", igv_bm)
    add_radial_array(igv_obj, count=16, axis="X", center=(-1.80, 0.0, 0.0))

    # Multi-stage ribbed compressor/combustor/turbine casing + 5 bolted flanges (SCREW)
    # Hollow front intake lip so you see the 22 fan blades clearly!
    case_prof = [
        (-1.88, 0.445),
        (-1.90, 0.465),
        (-1.86, 0.485),
        (-1.32, 0.485),
        # Flange 1
        (-1.32, 0.525),
        (-1.28, 0.525),
        (-1.28, 0.470),
        # Compressor taper + ribs
        (-0.82, 0.435),
        (-0.82, 0.480),
        (-0.78, 0.480),
        (-0.78, 0.435),
        # Combustor bulge
        (-0.32, 0.465),
        (-0.32, 0.505),
        (-0.28, 0.505),
        (-0.28, 0.460),
        # HPT/LPT section
        (0.24, 0.455),
        (0.24, 0.495),
        (0.28, 0.495),
        (0.28, 0.455),
        # Afterburner duct outer wall
        (1.06, 0.455),
        (1.06, 0.420),
        (0.25, 0.420),
        (-1.30, 0.440),
        (-1.88, 0.445),
    ]
    make_screw_revolve("tf_casing", "hw_engine_core", case_prof, steps=32, closed_profile=True)

    # Accessory gearbox + finned FADEC control box under belly
    gb_bm = bmesh.new()
    bm_add_box(gb_bm, (-0.75, 0.0, -0.52), (0.68, 0.42, 0.18))
    bm_add_cyl(gb_bm, (-0.50, -0.14, -0.56), (-0.50, -0.14, -0.66), 0.065, 0.065, segs=12)
    bm_add_cyl(gb_bm, (-0.95, 0.14, -0.56), (-0.95, 0.14, -0.66), 0.055, 0.055, segs=12)
    # FADEC box on starboard flank
    bm_add_box(gb_bm, (-0.25, 0.49, 0.05), (0.44, 0.11, 0.24))
    gb_obj = make_obj("tf_gearbox_fadec", "hw_engine_gearbox", gb_bm)
    add_bevel(gb_obj, 0.012, segments=1)

    # External fuel manifold rings & bleed-air pipes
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
    # Fuel manifold ring around combustor & AB
    for rx in (-0.30, 0.55):
        ring_pts = [
            (rx, 0.515 * math.cos(2 * math.pi * i / 20), 0.515 * math.sin(2 * math.pi * i / 20))
            for i in range(20)
        ]
        bm_add_tube(pipe_bm, ring_pts, radius=0.015, segs=6, closed=True)
    make_obj("tf_pipes", "hw_engine_pipes", pipe_bm)

    # 18-petal C-D turkey-feather nozzle + completely hollow flameholder interior
    build_cd_nozzle_assembly(x_start=1.02, length=0.98, r_in=0.455, r_exit=0.395)


def build_turbofan_stealth_2d():
    """2. Stealth 2D thrust-vectoring wedge nozzle turbofan (F119 / F-22)."""
    # Spinner + 20 swept fan blades
    spin_prof = [(-2.0, 0.0), (-1.85, 0.11), (-1.62, 0.16), (-1.62, 0.0)]
    make_screw_revolve("st2d_spinner", "hw_engine_fan", spin_prof, steps=20)
    make_twisted_fan_blade(
        "st2d_fan", "hw_engine_fan",
        x_pos=-1.65, r_hub=0.15, r_tip=0.43,
        chord_root=0.13, chord_tip=0.17, count=20,
    )

    # Ribbed circular core casing
    case_prof = [
        (-1.88, 0.43), (-1.90, 0.46), (-1.30, 0.47), (-1.28, 0.50), (-1.24, 0.50),
        (-1.24, 0.45), (-0.40, 0.45), (-0.38, 0.49), (-0.34, 0.49), (-0.34, 0.45),
        (0.65, 0.44), (0.65, 0.40), (-1.88, 0.43),
    ]
    make_screw_revolve("st2d_core", "hw_engine_core", case_prof, steps=28, closed_profile=True)

    # Gearbox + pipes
    gb_bm = bmesh.new()
    bm_add_box(gb_bm, (-0.70, 0.0, -0.50), (0.62, 0.38, 0.16))
    add_bevel(make_obj("st2d_gb", "hw_engine_gearbox", gb_bm), 0.012)

    # Circular-to-rectangular 2D stealth TVC nozzle shroud + upper/lower paddles + cheeks
    noz_bm = bmesh.new()
    # Transition shroud (4 rings morphing from circle r=0.45 to rectangle 0.96w x 0.52h)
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
            # Superellipse square projection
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
    # Aft rim of transition collar
    for s in range(segs):
        sn = (s + 1) % segs
        noz_bm.faces.new((trans_rings_out[-1][s], trans_rings_in[-1][s], trans_rings_in[-1][sn], trans_rings_out[-1][sn]))

    # Upper & lower movable 2D wedge vectoring paddles (angled slightly convergent)
    bm_add_box(noz_bm, (1.62, 0.0, 0.23), (0.76, 0.88, 0.065), rot_deg=(0.0, 7.0, 0.0))
    bm_add_box(noz_bm, (1.62, 0.0, -0.23), (0.76, 0.88, 0.065), rot_deg=(0.0, -7.0, 0.0))
    # Beveled trapezoidal stealth side cheeks (port & starboard)
    bm_add_box(noz_bm, (1.55, 0.48, 0.0), (0.68, 0.075, 0.50))
    bm_add_box(noz_bm, (1.55, -0.48, 0.0), (0.68, 0.075, 0.50))
    # Side actuator fairings
    bm_add_box(noz_bm, (1.18, 0.53, 0.0), (0.48, 0.09, 0.20))
    bm_add_box(noz_bm, (1.18, -0.53, 0.0), (0.48, 0.09, 0.20))
    noz_obj = make_obj("st2d_nozzle", "hw_engine_nozzle", noz_bm)
    add_bevel(noz_obj, 0.015, segments=1)

    # Hollow ribbed interior: rectangular cooling ribs + V-gutter flameholder + centerbody wedge
    fh_bm = bmesh.new()
    for iy in (-0.30, -0.15, 0.0, 0.15, 0.30):
        bm_add_box(fh_bm, (1.58, iy, 0.18), (0.62, 0.018, 0.024), rot_deg=(0.0, 7.0, 0.0))
        bm_add_box(fh_bm, (1.58, iy, -0.18), (0.62, 0.018, 0.024), rot_deg=(0.0, -7.0, 0.0))
    bm_add_vgutter_ring(fh_bm, 0.72, 0.28, width=0.048, depth=0.08, segs=20)
    # Radar-blocker centerbody wedge inside the hollow 2D duct
    bm_add_box(fh_bm, (0.95, 0.0, 0.0), (0.45, 0.30, 0.12))
    make_obj("st2d_flameholder", "hw_engine_flameholder", fh_bm)


def build_turbofan_high_bpr():
    """3. Commercial high-bypass turbofan (LEAP / PW1000G / GE9X)."""
    # Sculpted thick acoustic intake cowl + bypass nacelle (SCREW, completely hollow!)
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

    # Pointed spiral nose spinner (SCREW)
    spin_prof = [(-1.32, 0.0), (-1.18, 0.12), (-0.98, 0.23), (-0.82, 0.26), (-0.82, 0.0)]
    make_screw_revolve("hbpr_spinner", "hw_engine_fan", spin_prof, steps=24)

    # 18 wide-chord swept scimitar fan blades (ARRAY x 18)
    make_twisted_fan_blade(
        "hbpr_fan", "hw_engine_fan",
        x_pos=-0.92, r_hub=0.24, r_tip=0.82,
        chord_root=0.20, chord_tip=0.30,
        twist_root_deg=22.0, twist_tip_deg=58.0,
        sweep_tip=0.08, count=18,
    )

    # Bypass outlet guide vanes (20 vanes)
    ogv_bm = bmesh.new()
    bm_add_box(ogv_bm, (-0.35, 0.0, 0.64), (0.14, 0.018, 0.36))
    ogv_obj = make_obj("hbpr_ogv", "hw_engine_core", ogv_bm)
    add_radial_array(ogv_obj, count=20, axis="X", center=(-0.35, 0.0, 0.0))

    # Core fairing & exposed hot core exhaust sleeve (SCREW, hollow annular exit)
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

    # Pointed core exhaust plug nozzle (SCREW)
    plug_prof = [
        (0.65, 0.0),
        (0.65, 0.25),
        (1.05, 0.21),
        (1.38, 0.10),
        (1.56, 0.0),
    ]
    make_screw_revolve("hbpr_plug", "hw_engine_nozzle", plug_prof, steps=24)

    # Top pylon mounting saddle
    py_bm = bmesh.new()
    bm_add_box(py_bm, (0.05, 0.0, 1.06), (1.35, 0.20, 0.24))
    add_bevel(make_obj("hbpr_pylon_saddle", "hw_engine_gearbox", py_bm), 0.02)


def build_exhaust_nozzle_cd():
    """4. Standalone hollow 18-petal C-D turkey-feather afterburner nozzle shroud."""
    build_cd_nozzle_assembly(x_start=-0.50, length=1.00, r_in=0.46, r_exit=0.39)


def build_aces_ii_cockpit():
    """5. Fighter cockpit + ACES II ejection seat + HOTAS + 3-MFD dash + HUD."""
    # Cockpit tub, sloped side consoles, 3-screen panoramic MFD dash, glare shield, rudder pedals
    tub_bm = bmesh.new()
    # Floor pan
    bm_add_box(tub_bm, (0.0, 0.0, -0.46), (1.65, 0.82, 0.06))
    # Side walls & sloped consoles
    bm_add_box(tub_bm, (0.02, -0.37, -0.22), (1.55, 0.16, 0.42))
    bm_add_box(tub_bm, (0.02, 0.37, -0.22), (1.55, 0.16, 0.42))
    # Aft bulkhead behind seat
    bm_add_box(tub_bm, (0.78, 0.0, -0.02), (0.07, 0.84, 0.88))
    # Forward panoramic instrument panel + glare shield coaming
    bm_add_box(tub_bm, (-0.56, 0.0, 0.02), (0.14, 0.78, 0.42), rot_deg=(0.0, -16.0, 0.0))
    bm_add_box(tub_bm, (-0.50, 0.0, 0.23), (0.36, 0.80, 0.055), rot_deg=(0.0, 6.0, 0.0))
    # 3 recessed MFD bezel frames
    for my in (-0.22, 0.0, 0.22):
        bm_add_box(tub_bm, (-0.49, my, 0.02), (0.04, 0.17, 0.17), rot_deg=(0.0, -16.0, 0.0))
    # Rudder pedals
    bm_add_box(tub_bm, (-0.68, -0.14, -0.33), (0.04, 0.10, 0.16), rot_deg=(0.0, 18.0, 0.0))
    bm_add_box(tub_bm, (-0.68, 0.14, -0.33), (0.04, 0.10, 0.16), rot_deg=(0.0, 18.0, 0.0))
    # HOTAS throttle grip (port console) & side-stick (starboard console)
    bm_add_cyl(tub_bm, (-0.18, -0.34, -0.02), (-0.14, -0.34, 0.10), 0.018, 0.018, segs=8)
    bm_add_box(tub_bm, (-0.14, -0.34, 0.11), (0.06, 0.11, 0.045))
    bm_add_cyl(tub_bm, (-0.14, 0.34, -0.02), (-0.11, 0.32, 0.14), 0.018, 0.022, segs=8)
    bm_add_box(tub_bm, (-0.10, 0.32, 0.16), (0.05, 0.045, 0.06))
    add_bevel(make_obj("ckp_tub", "hw_cockpit_tub", tub_bm), 0.010)

    # ACES II ejection seat (reclined 22 deg)
    seat_bm = bmesh.new()
    # Armored seat pan + leg thigh bolsters
    bm_add_box(seat_bm, (0.20, 0.0, -0.31), (0.48, 0.44, 0.11))
    bm_add_box(seat_bm, (0.18, -0.22, -0.22), (0.46, 0.065, 0.18))
    bm_add_box(seat_bm, (0.18, 0.22, -0.22), (0.46, 0.065, 0.18))
    # Contoured reclined seat back + lumbar/thoracic ribs
    bm_add_box(seat_bm, (0.46, 0.0, 0.06), (0.12, 0.44, 0.68), rot_deg=(0.0, -22.0, 0.0))
    for rz in (-0.12, 0.04, 0.20):
        bm_add_box(seat_bm, (0.41 + rz * 0.35, 0.0, rz), (0.05, 0.36, 0.11), rot_deg=(0.0, -22.0, 0.0))
    # Twin drogue-chute headrest box + pitot horns
    bm_add_box(seat_bm, (0.59, 0.0, 0.44), (0.18, 0.30, 0.24), rot_deg=(0.0, -18.0, 0.0))
    bm_add_box(seat_bm, (0.61, -0.17, 0.53), (0.12, 0.04, 0.10), rot_deg=(0.0, -18.0, 0.0))
    bm_add_box(seat_bm, (0.61, 0.17, 0.53), (0.12, 0.04, 0.10), rot_deg=(0.0, -18.0, 0.0))
    # Twin ejection catapult rails behind seat
    bm_add_cyl(seat_bm, (0.48, -0.15, -0.38), (0.72, -0.15, 0.50), 0.024, 0.024, segs=10)
    bm_add_cyl(seat_bm, (0.48, 0.15, -0.38), (0.72, 0.15, 0.50), 0.024, 0.024, segs=10)
    add_bevel(make_obj("ckp_aces_seat", "hw_cockpit_seat", seat_bm), 0.012)

    # Shoulder harness straps + lap belts
    har_bm = bmesh.new()
    for sy in (-0.11, 0.11):
        bm_add_box(har_bm, (0.41, sy, 0.10), (0.025, 0.052, 0.46), rot_deg=(0.0, -22.0, 0.0))
    bm_add_box(har_bm, (0.28, 0.0, -0.19), (0.06, 0.34, 0.032))
    make_obj("ckp_harness", "hw_cockpit_harness", har_bm)

    # Center yellow/black ejection pull handle loop between knees
    hdl_bm = bmesh.new()
    loop_pts = [
        (-0.04, -0.045, -0.28),
        (-0.08, -0.045, -0.22),
        (-0.08, 0.045, -0.22),
        (-0.04, 0.045, -0.28),
    ]
    bm_add_tube(hdl_bm, loop_pts, radius=0.012, segs=8)
    make_obj("ckp_ejection_loop", "hw_cockpit_handle", hdl_bm)

    # Framed holographic HUD combiner + projector optics
    hud_bm = bmesh.new()
    # Projector housing
    bm_add_cyl(hud_bm, (-0.48, 0.0, 0.24), (-0.48, 0.0, 0.30), 0.075, 0.065, segs=14)
    # Twin metal combiner side frames
    bm_add_box(hud_bm, (-0.44, -0.11, 0.40), (0.022, 0.018, 0.24), rot_deg=(0.0, 32.0, 0.0))
    bm_add_box(hud_bm, (-0.44, 0.11, 0.40), (0.022, 0.018, 0.24), rot_deg=(0.0, 32.0, 0.0))
    make_obj("ckp_hud_frame", "hw_cockpit_tub", hud_bm)

    glass_bm = bmesh.new()
    bm_add_box(glass_bm, (-0.44, 0.0, 0.41), (0.008, 0.21, 0.22), rot_deg=(0.0, 32.0, 0.0))
    make_obj("ckp_hud_combiner", "hw_cockpit_hud", glass_bm)


def build_aesa_radar():
    """6. Tilted circular AN/APG-77 AESA radar plate + T/R array + waveguide feed + gimbal."""
    tilt_deg = -18.0  # Canted upward for stealth RCS reduction
    tilt_mat = Euler((0.0, math.radians(tilt_deg), 0.0), "XYZ").to_matrix().to_4x4()

    # Main beveled circular AESA aperture plate + recessed T/R module tiles
    face_bm = bmesh.new()
    bmesh.ops.create_cone(
        face_bm, cap_ends=True, segments=32, radius1=0.38, radius2=0.36, depth=0.06,
        matrix=tilt_mat @ Matrix.Rotation(math.pi / 2, 4, "Y"),
    )
    # T/R module grid blocks on forward (-X) face
    for iy in range(-3, 4):
        for iz in range(-3, 4):
            y = iy * 0.088
            z = iz * 0.088
            if math.hypot(y, z) > 0.30:
                continue
            p = tilt_mat @ Vector((-0.036, y, z))
            bm_add_box(face_bm, p, (0.018, 0.070, 0.070), rot_deg=(0.0, tilt_deg, 0.0))
    add_bevel(make_obj("aesa_face", "hw_radar_face", face_bm), 0.005)

    # Rear waveguide feed network & liquid cooling manifold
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

    # 2-axis machined bulkhead gimbal mount
    gim_bm = bmesh.new()
    bm_add_box(gim_bm, (0.28, 0.0, 0.0), (0.06, 0.44, 0.44))
    bm_add_box(gim_bm, (0.20, -0.22, 0.0), (0.20, 0.045, 0.09))
    bm_add_box(gim_bm, (0.20, 0.22, 0.0), (0.20, 0.045, 0.09))
    bm_add_cyl(gim_bm, (0.16, 0.0, -0.20), (0.16, 0.0, 0.20), 0.025, 0.025, segs=10)
    add_bevel(make_obj("aesa_gimbal", "hw_radar_gimbal", gim_bm), 0.008)


def build_eots_turret():
    """7. Faceted 7-pane sapphire EOTS/IRST electro-optical prism turret."""
    # Flush stealth base collar + internal gimbal housing
    hs_bm = bmesh.new()
    # Hexagonal beveled stealth base collar
    bmesh.ops.create_cone(
        hs_bm, cap_ends=True, segments=6, radius1=0.24, radius2=0.21, depth=0.08,
        matrix=Matrix.Translation((0.0, 0.0, 0.12)),
    )
    # Gimbal yoke inside prism
    bm_add_box(hs_bm, (0.04, 0.0, 0.02), (0.14, 0.16, 0.14))
    add_bevel(make_obj("eots_housing", "hw_eots_housing", hs_bm), 0.008)

    # Faceted 7-pane sapphire prism shroud (stealth diamond lower dome)
    pr_bm = bmesh.new()
    # Top hex ring (z=0.08), mid 7-vertex faceted ring (z=-0.06), lower keel edge (z=-0.16)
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
    pr_bm.faces.new(list(reversed(bv)))  # 7th bottom pane
    pr_bm.faces.new(tv)
    pr_obj = make_obj("eots_prism", "hw_eots_prism", pr_bm)
    add_bevel(pr_obj, 0.006, segments=1)

    # Internal gimbaled optical lens barrel pointing forward-down
    ln_bm = bmesh.new()
    bm_add_cyl(ln_bm, (0.04, 0.0, 0.02), (-0.11, 0.0, -0.05), 0.062, 0.054, segs=16)
    bm_add_cyl(ln_bm, (-0.09, 0.0, -0.04), (-0.12, 0.0, -0.055), 0.046, 0.042, segs=16)
    make_obj("eots_lens", "hw_eots_lens", ln_bm)


def make_grooved_tire(name: str, y_offset: float, r_outer: float, r_rim: float, width: float):
    """Revolved rubber tire with circumferential tread grooves using SCREW around Y."""
    hw = width * 0.5
    # Profile in (X, R) where SCREW axis is Y -> profile_xr uses (y_coord, radius)
    prof = [
        (y_offset - hw * 0.72, r_rim),
        (y_offset - hw, r_rim + (r_outer - r_rim) * 0.52),
        (y_offset - hw * 0.88, r_outer * 0.985),
        # Tread grooves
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
    # Upper cylinder, chrome oleo piston, steering collar, scissor torque links, drag brace, fork
    st_bm = bmesh.new()
    # Trunnion head
    bm_add_cyl(st_bm, (0.0, -0.18, 0.68), (0.0, 0.18, 0.68), 0.055, 0.055, segs=12)
    # Upper outer shock cylinder
    bm_add_cyl(st_bm, (0.0, 0.0, 0.68), (0.0, 0.0, 0.06), 0.058, 0.054, segs=16)
    # Telescoping chrome oleo piston
    bm_add_cyl(st_bm, (0.0, 0.0, 0.08), (0.0, 0.0, -0.34), 0.040, 0.038, segs=16)
    # Articulated aft scissor torque links
    bm_add_box(st_bm, (0.08, 0.0, 0.02), (0.16, 0.045, 0.032), rot_deg=(0.0, 34.0, 0.0))
    bm_add_box(st_bm, (0.08, 0.0, -0.14), (0.16, 0.045, 0.032), rot_deg=(0.0, -34.0, 0.0))
    # Forward drag brace + retraction hydraulic actuator
    bm_add_cyl(st_bm, (0.0, 0.0, 0.16), (-0.38, 0.0, 0.64), 0.026, 0.024, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.42), (0.28, 0.0, 0.64), 0.030, 0.024, segs=10)
    # Axle fork & twin wheel axle
    bm_add_cyl(st_bm, (0.0, -0.24, -0.34), (0.0, 0.24, -0.34), 0.030, 0.030, segs=12)
    add_bevel(make_obj("nlg_strut", "hw_gear_strut", st_bm), 0.006)

    # Twin grooved rubber tires (port & starboard)
    for tag, yoff in (("L", -0.17), ("R", 0.17)):
        t_obj = make_grooved_tire(f"nlg_tire_{tag}", yoff, r_outer=0.22, r_rim=0.11, width=0.11)
        t_obj.location = Vector((0.0, 0.0, -0.34))

    # Multi-spoke alloy hubs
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
    # Heavy forged trunnion beam
    bm_add_cyl(st_bm, (-0.22, 0.0, 0.74), (0.22, 0.0, 0.74), 0.068, 0.068, segs=12)
    # Main shock cylinder + chrome oleo piston
    bm_add_cyl(st_bm, (0.0, 0.0, 0.74), (0.0, 0.0, 0.04), 0.074, 0.068, segs=16)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.06), (0.0, 0.0, -0.36), 0.052, 0.048, segs=16)
    # Scissor torque links
    bm_add_box(st_bm, (0.10, 0.0, 0.00), (0.20, 0.055, 0.038), rot_deg=(0.0, 32.0, 0.0))
    bm_add_box(st_bm, (0.10, 0.0, -0.18), (0.20, 0.055, 0.038), rot_deg=(0.0, -32.0, 0.0))
    # Folding side-stay drag brace + hydraulic retraction actuator
    bm_add_cyl(st_bm, (0.0, 0.02, 0.10), (0.0, 0.34, 0.42), 0.032, 0.030, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.34, 0.42), (0.0, 0.56, 0.72), 0.032, 0.030, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.04, 0.48), (0.0, 0.36, 0.68), 0.034, 0.026, segs=10)
    # Cantilevered main axle
    bm_add_cyl(st_bm, (0.0, -0.06, -0.36), (0.0, -0.32, -0.36), 0.044, 0.042, segs=14)
    add_bevel(make_obj("mlg_strut", "hw_gear_strut", st_bm), 0.007)

    # Wide grooved main rubber tire
    t_obj = make_grooved_tire("mlg_tire", -0.21, r_outer=0.33, r_rim=0.165, width=0.22)
    t_obj.location = Vector((0.0, 0.0, -0.36))

    # Multi-spoke alloy hub + brake disc & multi-piston caliper
    hub_bm = bmesh.new()
    bm_add_cyl(hub_bm, (0.0, -0.29, -0.36), (0.0, -0.13, -0.36), 0.168, 0.168, segs=18)
    # Brake caliper block on inboard side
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


def build_aim120_amraam():
    """10. AIM-120 AMRAAM BVR air-to-air missile."""
    # Tangent-ogive radome + body with structural bands (SCREW)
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

    # Hollow rocket nozzle (SCREW)
    noz_prof = [
        (1.72, 0.072), (1.84, 0.068), (1.84, 0.056), (1.74, 0.046), (1.62, 0.062),
    ]
    make_screw_revolve("amraam_nozzle", "hw_weapon_nozzle", noz_prof, steps=20)

    # 4 clipped-delta mid wings + 4 cropped tail control fins (ARRAY x 4)
    fin_bm = bmesh.new()
    # Mid wing (root LE=-0.18, TE=0.30, tip LE=0.14, TE=0.30, span=0.22)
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
    # Hemispherical IR seeker dome + slender body
    prof = [
        (-1.50, 0.0),
        (-1.48, 0.036),
        (-1.44, 0.056),
        (-1.38, 0.064),
        (1.36, 0.064),
        (1.42, 0.054),
    ]
    make_screw_revolve("aim9x_body", "hw_weapon_body", prof, steps=22)

    # Hollow TVC rocket nozzle + 4 jet vanes
    noz_prof = [(1.40, 0.056), (1.50, 0.054), (1.50, 0.044), (1.42, 0.038), (1.34, 0.048)]
    make_screw_revolve("aim9x_nozzle", "hw_weapon_nozzle", noz_prof, steps=18)

    # 4 compact forward canards + 4 cropped aft tail fins (ARRAY x 4)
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

    # Twin ventral/chin asymmetric ramjet intake ducts with hollow intake openings
    in_bm = bmesh.new()
    for side in (-1.0, 1.0):
        # Outer duct shell running along lower flanks from x=-0.10 to x=1.45
        bm_add_box(in_bm, (0.68, side * 0.082, -0.072), (1.52, 0.056, 0.068), rot_deg=(side * 30.0, 0.0, 0.0))
        # Swept chin inlet splitter lip
        bm_add_box(in_bm, (-0.12, side * 0.082, -0.068), (0.14, 0.056, 0.014), rot_deg=(side * 30.0, 16.0, 0.0))
    add_bevel(make_obj("meteor_intakes", "hw_weapon_body", in_bm), 0.005)

    # Hollow ramjet exhaust nozzle
    noz_prof = [(1.74, 0.075), (1.86, 0.072), (1.86, 0.058), (1.76, 0.048), (1.64, 0.064)]
    make_screw_revolve("meteor_nozzle", "hw_weapon_nozzle", noz_prof, steps=20)

    # 4 cropped cruciform tail fins (ARRAY x 4)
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
    # Main upper housing beam
    bm_add_box(bm, (0.0, 0.0, 0.04), (2.40, 0.095, 0.085))
    # Slotted lower T-rail flanges (left & right with center slot)
    bm_add_box(bm, (0.0, -0.036, -0.028), (2.36, 0.026, 0.032))
    bm_add_box(bm, (0.0, 0.036, -0.028), (2.36, 0.026, 0.032))
    bm_add_box(bm, (0.0, 0.0, -0.006), (2.36, 0.036, 0.022))
    # Aerodynamic tapered nose & tail fairings
    bm_add_cyl(bm, (-1.20, 0.0, 0.04), (-1.42, 0.0, 0.03), 0.048, 0.012, segs=10)
    bm_add_cyl(bm, (1.20, 0.0, 0.04), (1.36, 0.0, 0.04), 0.046, 0.018, segs=10)
    # Forward & aft sway braces + suspension lugs
    for sx in (-0.52, 0.52):
        bm_add_box(bm, (sx, 0.0, 0.10), (0.09, 0.028, 0.045))
        bm_add_box(bm, (sx, -0.068, -0.02), (0.07, 0.045, 0.032), rot_deg=(35.0, 0.0, 0.0))
        bm_add_box(bm, (sx, 0.068, -0.02), (0.07, 0.045, 0.032), rot_deg=(-35.0, 0.0, 0.0))
    # Umbilical connector block
    bm_add_box(bm, (-0.10, 0.0, -0.055), (0.16, 0.055, 0.035))
    add_bevel(make_obj("lau128_rail", "hw_weapon_rail", bm), 0.005)


def build_m61a2_vulcan():
    """14. Real 6-barrel M61A2 20mm Gatling rotary cannon + clamps + breech + ammo drum."""
    # 6 hollow-muzzle 20mm barrels arranged in ring (ARRAY x 6)
    bar_bm = bmesh.new()
    bm_add_cyl(bar_bm, (-1.10, 0.0, 0.052), (0.42, 0.0, 0.052), 0.014, 0.017, segs=10, cap_ends=False)
    bar_obj = make_obj("m61_barrels", "hw_gun_barrels", bar_bm)
    add_solidify(bar_obj, thickness=0.004, offset=-1.0)
    add_radial_array(bar_obj, count=6, axis="X", center=(0.0, 0.0, 0.0))

    # Muzzle clamp, mid-barrel clamp & rear barrel cluster collar
    cl_bm = bmesh.new()
    for cx, rad, thick in [(-1.02, 0.076, 0.042), (-0.42, 0.078, 0.038), (0.12, 0.082, 0.045)]:
        bm_add_cyl(cl_bm, (cx - thick * 0.5, 0.0, 0.0), (cx + thick * 0.5, 0.0, 0.0), rad, rad, segs=18)
    make_obj("m61_clamps", "hw_gun_barrels", cl_bm)

    # Heavy rotary breech housing + hydraulic drive motor
    br_bm = bmesh.new()
    bm_add_cyl(br_bm, (0.38, 0.0, 0.0), (1.06, 0.0, 0.0), 0.115, 0.108, segs=18)
    # Top hydraulic drive motor & mounting lugs
    bm_add_cyl(br_bm, (0.58, 0.0, 0.13), (0.94, 0.0, 0.13), 0.052, 0.048, segs=12)
    bm_add_box(br_bm, (0.68, 0.0, -0.10), (0.48, 0.16, 0.09))
    add_bevel(make_obj("m61_breech", "hw_gun_breech", br_bm), 0.008)

    # Curved linkless ammunition feed chute + cylindrical ribbed 500-round ammo drum
    dr_bm = bmesh.new()
    # Cylindrical ammo drum offset starboard-aft
    bm_add_cyl(dr_bm, (0.36, 0.34, -0.16), (1.16, 0.34, -0.16), 0.21, 0.21, segs=22)
    # Ribbed stiffening rings on ammo drum
    for rx in (0.48, 0.76, 1.04):
        bm_add_cyl(dr_bm, (rx - 0.014, 0.34, -0.16), (rx + 0.014, 0.34, -0.16), 0.222, 0.222, segs=22)
    # Curved feed chute from drum to breech
    chute_pts = [
        (0.76, 0.28, -0.02),
        (0.76, 0.18, 0.06),
        (0.74, 0.08, 0.04),
    ]
    bm_add_tube(dr_bm, chute_pts, radius=0.055, segs=8)
    add_bevel(make_obj("m61_drum", "hw_gun_drum", dr_bm), 0.008)


def build_conformal_fuel_tank():
    """15. Ribbed conformal fuel cell + flush filler cap + electric boost pump."""
    cell_bm = bmesh.new()
    # Aerodynamic contoured conformal fuselage-hugging cell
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
            # Flattened inboard wall (y < 0) so it hugs fuselage smoothly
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

    # External structural stiffening ribs
    for rx in (-0.60, -0.15, 0.30, 0.70):
        bm_add_box(cell_bm, (rx, 0.08, 0.0), (0.032, 0.42, 0.46))
    add_bevel(make_obj("cft_cell", "hw_fuel_cell", cell_bm), 0.010)

    # Flush gravity filler cap + electric boost pump & manifold fitting
    pmp_bm = bmesh.new()
    bm_add_cyl(pmp_bm, (-0.15, 0.06, 0.22), (-0.15, 0.06, 0.26), 0.075, 0.070, segs=14)
    bm_add_cyl(pmp_bm, (0.55, 0.04, -0.22), (0.55, 0.04, -0.32), 0.065, 0.058, segs=12)
    bm_add_tube(pmp_bm, [(0.55, 0.04, -0.28), (0.85, 0.04, -0.28), (0.98, 0.0, -0.18)], radius=0.018, segs=8)
    make_obj("cft_pump", "hw_fuel_pump", pmp_bm)


def build_eha_actuator():
    """16. Machined Moog EHA servo block + chrome piston + dual clevis eyes."""
    body_bm = bmesh.new()
    # Main hydraulic cylinder housing
    bm_add_cyl(body_bm, (-0.28, 0.0, 0.0), (0.18, 0.0, 0.0), 0.062, 0.062, segs=18)
    # Machined Moog manifold valve block + brushless servo motor canister on top
    bm_add_box(body_bm, (-0.06, 0.0, 0.085), (0.28, 0.11, 0.095))
    bm_add_cyl(body_bm, (-0.20, 0.0, 0.165), (0.08, 0.0, 0.165), 0.048, 0.048, segs=14)
    # Cooling fins along motor housing
    for fx in (-0.16, -0.11, -0.06, -0.01, 0.04):
        bm_add_cyl(body_bm, (fx - 0.008, 0.0, 0.165), (fx + 0.008, 0.0, 0.165), 0.056, 0.056, segs=14)
    add_bevel(make_obj("eha_body", "hw_actuator_body", body_bm), 0.006)

    # Bright chrome hydraulic piston rod + dual spherical bearing clevis eyes
    pis_bm = bmesh.new()
    bm_add_cyl(pis_bm, (0.16, 0.0, 0.0), (0.44, 0.0, 0.0), 0.032, 0.032, segs=14)
    # Aft & forward clevis eyes
    for cx in (-0.34, 0.48):
        bm_add_cyl(pis_bm, (cx, -0.032, 0.0), (cx, 0.032, 0.0), 0.044, 0.044, segs=14)
        bm_add_cyl(pis_bm, (cx, -0.038, 0.0), (cx, 0.038, 0.0), 0.020, 0.020, segs=10)
    make_obj("eha_piston", "hw_actuator_piston", pis_bm)


def build_avionics_ecs_rack():
    """17. Multi-LRU finned ATR avionics & ECS rack."""
    rk_bm = bmesh.new()
    # Structural rack tray + vertical side rails + ARINC backplane
    bm_add_box(rk_bm, (0.0, 0.0, -0.24), (0.52, 0.68, 0.035))
    bm_add_box(rk_bm, (0.25, 0.0, 0.0), (0.035, 0.68, 0.50))
    bm_add_box(rk_bm, (0.0, -0.33, 0.0), (0.52, 0.028, 0.50))
    bm_add_box(rk_bm, (0.0, 0.33, 0.0), (0.52, 0.028, 0.50))
    # 3 distinct slide-in 1/2-ATR LRU modules with front handles & hold-down thumbscrews
    for ly in (-0.20, 0.0, 0.20):
        bm_add_box(rk_bm, (-0.01, ly, 0.01), (0.46, 0.175, 0.42))
        # Front pull handle
        bm_add_tube(
            rk_bm,
            [(-0.24, ly - 0.05, 0.08), (-0.29, ly - 0.05, 0.08), (-0.29, ly + 0.05, 0.08), (-0.24, ly + 0.05, 0.08)],
            radius=0.009, segs=6,
        )
        # Hold-down thumbscrews at bottom front
        bm_add_cyl(rk_bm, (-0.24, ly, -0.18), (-0.29, ly, -0.18), 0.016, 0.016, segs=8)
    add_bevel(make_obj("av_rack", "hw_avionics_rack", rk_bm), 0.005)

    # Extruded heatsink cooling fins across top & flanks (ARRAY)
    fin_bm = bmesh.new()
    bm_add_box(fin_bm, (-0.01, -0.28, 0.235), (0.44, 0.010, 0.045))
    fin_obj = make_obj("av_fins", "hw_avionics_fins", fin_bm)
    mod = fin_obj.modifiers.new(name="FinArray", type="ARRAY")
    mod.count = 15
    mod.use_relative_offset = False
    mod.use_constant_offset = True
    mod.constant_offset_displace = (0.0, 0.040, 0.0)


def build_refueling_probe():
    """18. Curved retractable inflight refueling probe + NATO drogue coupling."""
    bm = bmesh.new()
    # Pivot mounting housing & aerodynamic fairing collar
    bm_add_box(bm, (0.58, 0.0, -0.06), (0.28, 0.16, 0.18))
    # Smooth curved S-bend refueling probe boom
    boom_pts = [
        (0.56, 0.0, -0.06),
        (0.26, 0.0, 0.02),
        (-0.12, 0.0, 0.08),
        (-0.56, 0.0, 0.09),
    ]
    bm_add_tube(bm, boom_pts, radius=0.042, segs=14)
    # Machined NATO MA-2 probe nozzle tip
    bm_add_cyl(bm, (-0.56, 0.0, 0.09), (-0.78, 0.0, 0.09), 0.036, 0.022, segs=14)
    add_bevel(make_obj("probe_boom", "hw_probe_boom", bm), 0.006)

    # Open-frame drogue basket coupling ring & struts
    dr_bm = bmesh.new()
    # Coupling collar at tip
    bm_add_cyl(dr_bm, (-0.72, 0.0, 0.09), (-0.82, 0.0, 0.09), 0.048, 0.042, segs=14)
    # Open drogue stabilizer ring + 6 struts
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
    # Forged A-frame pivot yoke arms
    bm_add_cyl(bm, (-0.76, -0.22, 0.14), (-0.18, 0.0, 0.04), 0.036, 0.042, segs=10)
    bm_add_cyl(bm, (-0.76, 0.22, 0.14), (-0.18, 0.0, 0.04), 0.036, 0.042, segs=10)
    bm_add_cyl(bm, (-0.76, -0.26, 0.14), (-0.76, 0.26, 0.14), 0.038, 0.038, segs=10)
    # Hydraulic hold-down damper cylinder
    bm_add_cyl(bm, (-0.54, 0.0, 0.26), (-0.12, 0.0, 0.08), 0.032, 0.024, segs=10)
    # Long tapered forged tailhook shank
    bm_add_cyl(bm, (-0.22, 0.0, 0.04), (0.64, 0.0, -0.10), 0.044, 0.032, segs=12)
    add_bevel(make_obj("th_beam", "hw_tailhook_beam", bm), 0.006)

    # Replaceable hooked arresting shoe point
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
    # Curved aerodynamic speedbrake panel deployed at 38 deg
    pan_bm = bmesh.new()
    # Main tapered panel surface (solidified)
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

    # Deep recessed underside waffle stiffening ribs + forward hinge lugs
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

    # Central hydraulic deployment actuator strut + base clevis
    st_bm = bmesh.new()
    bm_add_cyl(st_bm, (0.34, 0.0, -0.10), (0.18, 0.0, 0.14), 0.034, 0.032, segs=12)
    bm_add_cyl(st_bm, (0.18, 0.0, 0.14), (0.06, 0.0, 0.28), 0.022, 0.022, segs=12)
    bm_add_box(st_bm, (0.34, 0.0, -0.12), (0.12, 0.10, 0.06))
    make_obj("sb_strut", "hw_speedbrake_strut", st_bm)


# ---------------------------------------------------------------------------
# 15 Additional Aerospace Models (Bringing Embedded Library from 20 -> 35)
# ---------------------------------------------------------------------------

def make_scimitar_prop_blade(
    name: str,
    role: str,
    x_pos: float,
    r_hub: float,
    r_tip: float,
    chord_root: float,
    chord_mid: float,
    chord_tip: float,
    twist_root_deg: float = 52.0,
    twist_tip_deg: float = 16.0,
    scimitar_sweep: float = 0.08,
    count: int = 6,
):
    """Twisted cambered airfoil propeller blade with scimitar planform + ARRAY."""
    bm = bmesh.new()
    n_span = 8
    foil = [
        (-0.50, 0.000),
        (-0.24, 0.056),
        (0.16, 0.044),
        (0.50, 0.000),
        (0.16, -0.022),
        (-0.24, -0.026),
    ]
    rings = []
    for k in range(n_span):
        t = k / (n_span - 1)
        r = r_hub + (r_tip - r_hub) * t
        # Smooth chord envelope: cuff -> wide mid-blade -> tapered tip
        if t < 0.45:
            u = t / 0.45
            c = chord_root + (chord_mid - chord_root) * math.sin(u * math.pi * 0.5)
        else:
            u = (t - 0.45) / 0.55
            c = chord_mid + (chord_tip - chord_mid) * (u * u)
        thick_scale = 1.65 - 1.15 * t
        ang = math.radians(twist_root_deg + (twist_tip_deg - twist_root_deg) * (t ** 0.8))
        # Scimitar tangential sweep (forward mid-span, swept back at tip)
        tan_sweep = scimitar_sweep * math.sin(t * math.pi) - 0.65 * scimitar_sweep * (t ** 2.2)
        ca, sa = math.cos(ang), math.sin(ang)
        ring = []
        for fx, fz in foil:
            lx = fx * c
            ly = fz * c * thick_scale
            rx = x_pos + lx * ca - ly * sa
            ry = tan_sweep + lx * sa + ly * ca
            ring.append(bm.verts.new((rx, ry, r)))
        rings.append(ring)

    nf = len(foil)
    for k in range(n_span - 1):
        for s in range(nf):
            sn = (s + 1) % nf
            bm.faces.new((rings[k][s], rings[k][sn], rings[k + 1][sn], rings[k + 1][s]))
    bm.faces.new(list(reversed(rings[0])))
    bm.faces.new(rings[-1])

    obj = make_obj(name, role, bm)
    add_radial_array(obj, count=count, axis="X", center=(x_pos, 0.0, 0.0))
    return obj


def build_turboprop_engine():
    """21. PT6A / TP400 turboprop: 6-blade scimitar prop, spinner, gearbox, chin intake, twin stacks."""
    # Polished aerodynamic bullet spinner (SCREW)
    spin_prof = [
        (-1.42, 0.0),
        (-1.32, 0.085),
        (-1.14, 0.175),
        (-0.92, 0.225),
        (-0.84, 0.225),
        (-0.84, 0.0),
    ]
    make_screw_revolve("tp_spinner", "hw_engine_spinner", spin_prof, steps=24)

    # 6-blade twisted scimitar composite propeller (ARRAY x 6)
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

    # Planetary reduction gearbox nose case with bolted flange (SCREW)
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

    # Multi-stage gas generator turboprop core casing + bolted flanges (SCREW)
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

    # Cowled chin air intake scoop with hollow recessed lip (non-overlapping watertight boxes)
    cowl_bm = bmesh.new()
    # Sculpted ventral chin scoop duct body
    bm_add_box(cowl_bm, (-0.22, 0.0, -0.405), (0.94, 0.36, 0.21))
    # Forward chin scoop lip framing hollow dark intake throat
    bm_add_box(cowl_bm, (-0.77, 0.0, -0.32), (0.14, 0.36, 0.04))
    bm_add_box(cowl_bm, (-0.77, 0.0, -0.49), (0.14, 0.36, 0.04))
    bm_add_box(cowl_bm, (-0.77, -0.16, -0.405), (0.14, 0.04, 0.13))
    bm_add_box(cowl_bm, (-0.77, 0.16, -0.405), (0.14, 0.04, 0.13))
    make_obj("tp_chin_intake", "hw_engine_cowl", cowl_bm)

    # Twin swept exhaust stacks on port & starboard (hollow open exit tubes!)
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

    # External fuel/oil manifold lines & accessory drive pads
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
    # Aerodynamic nose spinner (SCREW)
    spin_prof = [
        (-1.12, 0.0),
        (-1.02, 0.085),
        (-0.86, 0.165),
        (-0.70, 0.195),
        (-0.70, 0.0),
    ]
    make_screw_revolve("pp_spinner", "hw_engine_spinner", spin_prof, steps=22)

    # 3-blade constant-speed twisted propeller (ARRAY x 3)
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

    # Cast aluminum split crankcase + prop shaft nose + oil sump
    cr_bm = bmesh.new()
    bm_add_box(cr_bm, (0.14, 0.0, 0.0), (0.96, 0.34, 0.32))
    bm_add_cyl(cr_bm, (-0.70, 0.0, 0.0), (-0.32, 0.0, 0.0), 0.11, 0.16, segs=16)
    # Finned ventral oil sump + rear accessory case
    bm_add_box(cr_bm, (0.14, 0.0, -0.22), (0.82, 0.28, 0.16))
    bm_add_box(cr_bm, (0.68, 0.0, 0.02), (0.20, 0.32, 0.30))
    add_bevel(make_obj("pp_crankcase", "hw_engine_gearbox", cr_bm), 0.014)

    # 6 horizontally opposed finned aluminum cylinders (3 port, 3 starboard) + rocker covers
    cyl_bm = bmesh.new()
    for side in (-1.0, 1.0):
        for cx in (-0.16, 0.14, 0.44):
            y_in = side * 0.16
            y_out = side * 0.44
            # Cylinder barrel
            bm_add_cyl(cyl_bm, (cx, y_in, 0.02), (cx, y_out, 0.02), 0.095, 0.098, segs=16)
            # 5 stacked cooling fins per cylinder
            for k in range(5):
                fy = y_in + (y_out - y_in) * (0.18 + 0.16 * k)
                bm_add_cyl(cyl_bm, (cx, fy - 0.008, 0.02), (cx, fy + 0.008, 0.02), 0.128, 0.128, segs=16)
            # Cast aluminum valve/rocker cover box at cylinder head
            bm_add_box(cyl_bm, (cx, side * 0.47, 0.02), (0.18, 0.075, 0.18))
    add_bevel(make_obj("pp_cylinders", "hw_engine_core", cyl_bm), 0.006)

    # Swept tubular exhaust headers merging into twin ventral collector tailpipes
    exh_bm = bmesh.new()
    for side in (-1.0, 1.0):
        for cx in (-0.16, 0.14, 0.44):
            hdr_pts = [
                (cx, side * 0.38, -0.07),
                (cx + 0.04, side * 0.36, -0.20),
                (cx + 0.12, side * 0.24, -0.30),
            ]
            bm_add_tube(exh_bm, hdr_pts, radius=0.028, segs=8)
        # Collector tailpipe running aft
        col_pts = [
            (-0.08, side * 0.24, -0.30),
            (0.45, side * 0.24, -0.30),
            (0.84, side * 0.22, -0.32),
        ]
        bm_add_tube(exh_bm, col_pts, radius=0.036, segs=10, cap_ends=False)
    exh_obj = make_obj("pp_exhaust_headers", "hw_engine_nozzle", exh_bm)
    add_solidify(exh_obj, thickness=0.006, offset=-1.0)

    # Top fuel-injection spider manifold & ignition leads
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
    # Nose spinner + 20 wide-chord titanium fan blades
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

    # Bypass fan case + stepped core compressor/combustor/turbine casing (SCREW)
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

    # 4 articulated louvered swiveling cold (fwd) & hot (aft) vectoring elbow nozzles
    noz_bm = bmesh.new()
    for x_noz, is_hot in ((-0.74, False), (0.36, True)):
        r_b = 0.24 if not is_hot else 0.22
        for side in (-1.0, 1.0):
            # Circular swivel bearing flange collar on engine flank
            bm_add_cyl(
                noz_bm,
                (x_noz, side * 0.42, -0.02),
                (x_noz, side * 0.58, -0.02),
                r_b * 1.15,
                r_b * 1.12,
                segs=16,
            )
            # Curved swiveling vectoring elbow duct (pointing aft-downward at 45 deg)
            elbow_pts = [
                (x_noz, side * 0.54, -0.02),
                (x_noz + 0.08, side * 0.68, -0.08),
                (x_noz + 0.24, side * 0.72, -0.22),
                (x_noz + 0.38, side * 0.70, -0.38),
            ]
            bm_add_tube(noz_bm, elbow_pts, radius=r_b * 0.88, segs=12, cap_ends=False)
            # 3 cascade turning louver vanes across each elbow exit
            for lv in (-0.09, 0.0, 0.09):
                bm_add_box(
                    noz_bm,
                    (x_noz + 0.34 + lv * 0.6, side * 0.70, -0.34 + lv * 0.6),
                    (0.12, r_b * 1.45, 0.018),
                    rot_deg=(0.0, 42.0, 0.0),
                )

    # Aft 3-bearing swivel exhaust duct (3 tilted swivel rings + hollow open exit!)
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

    # Recessed hollow turbine exhaust cone inside aft 3-bearing duct
    fh_bm = bmesh.new()
    bm_add_corrugated_liner(fh_bm, 1.08, 1.82, 0.34, 0.29, flutes=18, amp=0.008, wall=0.012)
    bm_add_cyl(fh_bm, (1.06, 0.0, 0.0), (1.58, 0.0, 0.0), 0.14, 0.015, segs=16)
    make_obj("vtol_aft_liner", "hw_engine_flameholder", fh_bm)

    # Ventral gearbox + external chain-drive nozzle synchronization shafts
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
    # Nose spinner + 22 swept fan blades + 16 IGVs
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

    # Multi-stage ribbed compressor/combustor/afterburner core casing (SCREW)
    case_prof = [
        (-1.88, 0.445), (-1.90, 0.475), (-1.30, 0.485), (-1.30, 0.525), (-1.26, 0.525),
        (-1.26, 0.465), (-0.75, 0.440), (-0.75, 0.485), (-0.71, 0.485), (-0.71, 0.445),
        (-0.22, 0.465), (-0.22, 0.505), (-0.18, 0.505), (-0.18, 0.460), (0.35, 0.455),
        (0.35, 0.495), (0.39, 0.495), (0.39, 0.455), (0.98, 0.455), (0.98, 0.420),
        (-1.30, 0.440), (-1.88, 0.445),
    ]
    make_screw_revolve("tvc3d_casing", "hw_engine_core", case_prof, steps=30, closed_profile=True)

    # Ventral gearbox + FADEC + fuel/bleed pipes
    gb_bm = bmesh.new()
    bm_add_box(gb_bm, (-0.72, 0.0, -0.52), (0.64, 0.40, 0.17))
    bm_add_box(gb_bm, (-0.22, 0.49, 0.04), (0.42, 0.10, 0.22))
    add_bevel(make_obj("tvc3d_gearbox", "hw_engine_gearbox", gb_bm), 0.012)

    # 3D TVC spherical gimbal collar + 12 serrated radar-absorbing sawtooth petals (ARRAY x 12)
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

    # 12 serrated sawtooth chevron petals with pointed triangular stealth trailing edges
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
    v6 = pet_bm.verts.new((x_tip, 0.0, r_exit * 0.985))  # Sharp stealth sawtooth chevron tip!
    pet_bm.faces.new((v0, v1, v2, v3))
    pet_bm.faces.new((v3, v2, v5, v4))
    pet_bm.faces.new((v4, v5, v6))
    pet_obj = make_obj("tvc3d_sawtooth_petals", "hw_engine_nozzle", pet_bm)
    add_solidify(pet_obj, thickness=0.018, offset=-0.5)
    add_radial_array(pet_obj, count=n_petals, axis="X", center=(x_start, 0.0, 0.0))

    # 12 recessed inner seal flaps (offset by half pitch)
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

    # 3 heavy external 3D TVC hydraulic vectoring actuators (120 deg apart) + fuel pipes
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

    # Completely HOLLOW corrugated cooling liner + 2 V-gutter rings + 6 spraybars + centerbody cone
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
    # Pointed biconic supersonic shock-cone inlet spike (SCREW)
    spike_prof = [
        (-2.10, 0.0),
        (-1.68, 0.105),
        (-1.26, 0.225),
        (-0.88, 0.255),
        (-0.42, 0.195),
        (-0.08, 0.0),
    ]
    make_screw_revolve("rj_spike", "hw_engine_fan", spike_prof, steps=26)

    # 4 swept supersonic spike support struts (ARRAY x 4)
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

    # Sharp-lipped hollow annular supersonic inlet cowl + diffuser + combustor barrel (SCREW)
    cowl_prof = [
        (-1.46, 0.345),  # Sharp supersonic inlet lip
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

    # Hollow convergent-divergent supersonic exhaust nozzle (SCREW, completely open!)
    noz_prof = [
        (1.04, 0.455),
        (1.38, 0.370),
        (1.98, 0.440),
        (1.98, 0.410),
        (1.38, 0.335),
        (1.04, 0.415),
    ]
    make_screw_revolve("rj_cd_nozzle", "hw_engine_nozzle", noz_prof, steps=30, closed_profile=True)

    # Recessed V-gutter flameholder + corrugated thermal liner inside hollow combustor
    fh_bm = bmesh.new()
    bm_add_corrugated_liner(fh_bm, 0.18, 1.02, 0.40, 0.40, flutes=20, amp=0.009, wall=0.012)
    bm_add_vgutter_ring(fh_bm, 0.26, 0.28, width=0.052, depth=0.085, segs=22)
    bm_add_vgutter_ring(fh_bm, 0.28, 0.15, width=0.042, depth=0.070, segs=18)
    make_obj("rj_flameholder", "hw_engine_flameholder", fh_bm)

    # External fuel metering unit + braided propellant manifold lines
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


def build_landing_gear_heavy_bogie():
    """26. Heavy 4-wheel main landing gear bogie beam + oleo + scissor links + braces + 4 grooved tires."""
    st_bm = bmesh.new()
    # Heavy forged wing-box trunnion beam
    bm_add_cyl(st_bm, (-0.34, 0.0, 1.02), (0.34, 0.0, 1.02), 0.085, 0.085, segs=14)
    # Main outer shock strut cylinder + telescoping bright chrome oleo piston
    bm_add_cyl(st_bm, (0.0, 0.0, 1.02), (0.0, 0.0, 0.14), 0.095, 0.088, segs=18)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.16), (0.0, 0.0, -0.34), 0.068, 0.064, segs=18)
    # Articulated aft scissor torque links
    bm_add_box(st_bm, (0.13, 0.0, 0.10), (0.24, 0.068, 0.044), rot_deg=(0.0, 32.0, 0.0))
    bm_add_box(st_bm, (0.13, 0.0, -0.10), (0.24, 0.068, 0.044), rot_deg=(0.0, -32.0, 0.0))
    # Twin diagonal folding side-stay + drag brace + hydraulic retraction actuator
    bm_add_cyl(st_bm, (0.0, 0.04, 0.24), (0.0, 0.46, 0.60), 0.038, 0.036, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.46, 0.60), (0.0, 0.72, 0.98), 0.038, 0.036, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.0, 0.28), (-0.54, 0.0, 0.98), 0.036, 0.034, segs=10)
    bm_add_cyl(st_bm, (0.0, 0.06, 0.66), (0.0, 0.48, 0.92), 0.042, 0.030, segs=10)
    # Articulated horizontal bogie truck beam + pitch-trim damper + twin axles
    bm_add_cyl(st_bm, (-0.44, 0.0, -0.38), (0.44, 0.0, -0.38), 0.062, 0.062, segs=14)
    bm_add_box(st_bm, (0.0, 0.0, -0.36), (0.22, 0.16, 0.14))
    bm_add_cyl(st_bm, (-0.28, 0.0, -0.34), (-0.08, 0.0, 0.02), 0.028, 0.024, segs=10)  # Bogie pitch-trim cylinder
    for ax_x in (-0.42, 0.42):
        bm_add_cyl(st_bm, (ax_x, -0.42, -0.38), (ax_x, 0.42, -0.38), 0.046, 0.046, segs=14)
    add_bevel(make_obj("bogie_strut", "hw_gear_strut", st_bm), 0.008)

    # 4 grooved rubber main tires (2 forward, 2 aft)
    for ix, ax_x in enumerate((-0.42, 0.42)):
        for iy, yoff in enumerate((-0.30, 0.30)):
            t_obj = make_grooved_tire(f"bogie_tire_{ix}_{iy}", yoff, r_outer=0.32, r_rim=0.16, width=0.20)
            t_obj.location = Vector((ax_x, 0.0, -0.38))

    # 4 multi-spoke alloy hubs + ventilated carbon brake packs & calipers
    hub_bm = bmesh.new()
    for ax_x in (-0.42, 0.42):
        for yoff in (-0.30, 0.30):
            bm_add_cyl(hub_bm, (ax_x, yoff - 0.08, -0.38), (ax_x, yoff + 0.08, -0.38), 0.162, 0.162, segs=16)
            # Inboard brake rotor & caliper pack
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
    # Upper trunnion bracket & steering collar
    bm_add_box(st_bm, (-0.16, 0.0, 0.36), (0.18, 0.16, 0.10))
    bm_add_cyl(st_bm, (-0.16, -0.10, 0.36), (-0.16, 0.10, 0.36), 0.036, 0.036, segs=12)
    # Slanted oleo shock cylinder + chrome piston + retraction actuator
    bm_add_cyl(st_bm, (-0.16, 0.0, 0.36), (-0.02, 0.0, 0.04), 0.044, 0.040, segs=14)
    bm_add_cyl(st_bm, (-0.02, 0.0, 0.06), (0.06, 0.0, -0.10), 0.030, 0.028, segs=14)
    bm_add_cyl(st_bm, (-0.08, 0.0, 0.22), (0.18, 0.0, 0.34), 0.022, 0.018, segs=10)
    # Castoring yoke bridge + twin fork arms embracing the tire
    bm_add_box(st_bm, (0.08, 0.0, -0.10), (0.09, 0.22, 0.042))
    for side in (-1.0, 1.0):
        bm_add_cyl(st_bm, (0.08, side * 0.095, -0.10), (0.15, side * 0.095, -0.26), 0.022, 0.020, segs=10)
    # Wheel axle
    bm_add_cyl(st_bm, (0.15, -0.11, -0.26), (0.15, 0.11, -0.26), 0.022, 0.022, segs=12)
    add_bevel(make_obj("tw_strut", "hw_gear_strut", st_bm), 0.005)

    # Grooved rubber tail tire
    t_obj = make_grooved_tire("tw_tire", 0.0, r_outer=0.16, r_rim=0.08, width=0.095)
    t_obj.location = Vector((0.15, 0.0, -0.26))

    # Alloy hub & spokes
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


def build_iwb_weapons_bay():
    """28. Ribbed structural internal weapons bay box + trapeze launcher + 4x AIM-120D missiles."""
    # Structural open-bottom ribbed weapons bay box
    bay_bm = bmesh.new()
    # Upper roof ceiling deck
    bm_add_box(bay_bm, (0.0, 0.0, 0.34), (4.10, 1.56, 0.055))
    # Forward & aft pressure bulkheads
    bm_add_box(bay_bm, (-2.02, 0.0, 0.02), (0.075, 1.56, 0.66))
    bm_add_box(bay_bm, (2.02, 0.0, 0.02), (0.075, 1.56, 0.66))
    # Port & starboard structural side walls + central longitudinal keel beam
    bm_add_box(bay_bm, (0.0, -0.76, 0.02), (4.06, 0.055, 0.64))
    bm_add_box(bay_bm, (0.0, 0.76, 0.02), (4.06, 0.055, 0.64))
    bm_add_box(bay_bm, (0.0, 0.0, 0.14), (4.00, 0.08, 0.38))
    # 5 transverse structural roof/side frames
    for rx in (-1.40, -0.70, 0.0, 0.70, 1.40):
        bm_add_box(bay_bm, (rx, 0.0, 0.28), (0.045, 1.48, 0.08))
    # 4 recessed sway-brace launcher rails under ceiling
    for my in (-0.52, -0.20, 0.20, 0.52):
        bm_add_box(bay_bm, (0.0, my, 0.21), (2.80, 0.07, 0.065))
        # Pneumatic trapeze scissor ejector arms
        for sx in (-0.65, 0.65):
            bm_add_cyl(bay_bm, (sx, my, 0.24), (sx + 0.12, my, 0.08), 0.018, 0.016, segs=8)
            bm_add_cyl(bay_bm, (sx + 0.24, my, 0.24), (sx + 0.12, my, 0.08), 0.018, 0.016, segs=8)
    add_bevel(make_obj("iwb_structure", "hw_weapon_rail", bay_bm), 0.008)

    # 4x recessed AIM-120D AMRAAM missiles suspended on the bay launchers
    body_bm = bmesh.new()
    fin_bm = bmesh.new()
    noz_bm = bmesh.new()
    for my in (-0.52, -0.20, 0.20, 0.52):
        mz = -0.02
        # Ogive nose + cylindrical missile fuselage
        bm_add_cyl(body_bm, (-1.80, my, mz), (-1.44, my, mz), 0.010, 0.072, segs=12)
        bm_add_cyl(body_bm, (-1.44, my, mz), (-1.18, my, mz), 0.072, 0.088, segs=14)
        bm_add_cyl(body_bm, (-1.18, my, mz), (1.62, my, mz), 0.088, 0.088, segs=14)
        bm_add_cyl(body_bm, (1.62, my, mz), (1.74, my, mz), 0.088, 0.068, segs=12)
        # Rocket nozzle
        bm_add_cyl(noz_bm, (1.72, my, mz), (1.82, my, mz), 0.066, 0.056, segs=12)
        # 4 mid-body clipped-delta fins + 4 tail control fins at 45-deg cruciform angles
        for deg in (45.0, 135.0, 225.0, 315.0):
            ang = math.radians(deg)
            dy, dz = math.cos(ang), math.sin(ang)
            bm_add_box(fin_bm, (0.06, my + dy * 0.14, mz + dz * 0.14), (0.38, 0.13, 0.012), rot_deg=(deg, 0.0, 0.0))
            bm_add_box(fin_bm, (1.52, my + dy * 0.14, mz + dz * 0.14), (0.30, 0.14, 0.012), rot_deg=(deg, 0.0, 0.0))
    make_obj("iwb_missiles_body", "hw_weapon_body", body_bm)
    make_obj("iwb_missiles_fins", "hw_weapon_fins", fin_bm)
    make_obj("iwb_missiles_nozzles", "hw_weapon_nozzle", noz_bm)


def build_caret_inlet_duct():
    """29. Supersonic Caret/DSI boundary-layer diverter ramp lip + contoured hollow S-bend duct."""
    # Hollow lofted S-bend serpentine duct morphing from swept Caret parallelogram -> circular engine face
    duct_bm = bmesh.new()
    segs = 24
    stations = [
        # (x, cy, cz, wy, wz, morph_to_circle, shear_y)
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
            # Superellipse square for Caret aperture -> circle at aft compressor face
            sy = math.copysign(abs(c_a) ** 0.25, c_a) * wy
            sz = math.copysign(abs(s_a) ** 0.25, s_a) * wz
            py = (1.0 - morph) * sy + morph * (c_a * wy) + shear_y * s_a
            pz = (1.0 - morph) * sz + morph * (s_a * wz)
            # Forward caret lip sweep (top edge extends further forward than bottom)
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
    # Open hollow front and aft annular rims
    for s in range(segs):
        sn = (s + 1) % segs
        duct_bm.faces.new((out_rings[0][s], out_rings[0][sn], in_rings[0][sn], in_rings[0][s]))
        duct_bm.faces.new((out_rings[-1][s], in_rings[-1][s], in_rings[-1][sn], out_rings[-1][sn]))

    # External structural stiffening frame rings + aft compressor-face bolt flange
    for x_r, cy_r, cz_r, ry_r in [(-0.50, 0.10, -0.02, 0.43), (0.55, -0.05, 0.03, 0.43), (1.56, -0.08, 0.04, 0.445)]:
        ring_pts = [
            (x_r, cy_r + ry_r * math.cos(2 * math.pi * i / 20), cz_r + ry_r * math.sin(2 * math.pi * i / 20))
            for i in range(20)
        ]
        bm_add_tube(duct_bm, ring_pts, radius=0.024, segs=6, closed=True)
    make_obj("caret_s_duct", "hw_inlet_duct", duct_bm)

    # Sharp supersonic Caret / DSI boundary-layer diverter ramp lip & compression bump
    lip_bm = bmesh.new()
    bm_add_box(lip_bm, (-1.68, -0.22, -0.06), (0.56, 0.045, 0.72), rot_deg=(0.0, 0.0, -8.0))
    # Contoured DSI compression bump along inboard wall
    bm_add_cyl(lip_bm, (-1.88, -0.18, -0.06), (-1.28, -0.14, -0.06), 0.04, 0.16, segs=12)
    add_bevel(make_obj("caret_diverter_lip", "hw_intake_lip", lip_bm), 0.008)


def build_pitot_intake_duct():
    """30. Fighter chin pitot/oval supersonic intake scoop + splitter plate + curved internal duct."""
    # Hollow oval-to-circular curved internal intake duct (completely open front & aft!)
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
            # Flattened oval smile-scoop at chin -> circle at compressor face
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

    # Aft circular compressor-face flange
    ring_pts = [
        (1.42, 0.415 * math.cos(2 * math.pi * i / 20), 0.04 + 0.415 * math.sin(2 * math.pi * i / 20))
        for i in range(20)
    ]
    bm_add_tube(duct_bm, ring_pts, radius=0.025, segs=6, closed=True)
    make_obj("pitot_duct", "hw_inlet_duct", duct_bm)

    # Upper boundary-layer diverter splitter plate + standoffs + forward lip reinforcement
    lip_bm = bmesh.new()
    bm_add_box(lip_bm, (-1.42, 0.0, 0.08), (0.58, 0.88, 0.032), rot_deg=(0.0, -5.0, 0.0))
    for sy in (-0.28, 0.0, 0.28):
        bm_add_cyl(lip_bm, (-1.34, sy, 0.00), (-1.34, sy, 0.14), 0.022, 0.022, segs=8)
    add_bevel(make_obj("pitot_splitter", "hw_intake_lip", lip_bm), 0.006)


def build_fuel_manifold_pipes():
    """31. Braided titanium multi-branch high-pressure fuel manifold + AN fittings + dual boost pumps."""
    # Multi-branch swept titanium fuel lines
    pipe_bm = bmesh.new()
    # Main longitudinal collector header
    bm_add_tube(pipe_bm, [(-1.10, 0.0, 0.0), (0.0, 0.0, 0.0), (1.10, 0.0, 0.0)], radius=0.044, segs=12)
    # 3 port & starboard cross-feed feeder branches with crisp 90-deg swept elbows
    for bx in (-0.72, 0.0, 0.72):
        for side in (-1.0, 1.0):
            branch_pts = [
                (bx, 0.0, 0.0),
                (bx, side * 0.22, 0.0),
                (bx + 0.10, side * 0.36, 0.08),
                (bx + 0.16, side * 0.42, 0.18),
            ]
            bm_add_tube(pipe_bm, branch_pts, radius=0.026, segs=10)
    # Secondary parallel return/vent manifold line
    bm_add_tube(
        pipe_bm,
        [(-1.02, 0.0, 0.14), (-0.42, 0.10, 0.14), (0.42, 0.10, 0.14), (1.02, 0.0, 0.14)],
        radius=0.022,
        segs=8,
    )
    make_obj("fm_pipes", "hw_fuel_pipe", pipe_bm)

    # Anodized hexagonal AN fittings, inline solenoid shutoff valves, and dual electric boost pumps
    pmp_bm = bmesh.new()
    # Dual electric boost pump canisters mounted along main header
    for px in (-0.36, 0.36):
        bm_add_cyl(pmp_bm, (px, -0.14, -0.14), (px, -0.14, 0.06), 0.095, 0.090, segs=16)
        bm_add_cyl(pmp_bm, (px, -0.14, 0.06), (px, -0.14, 0.11), 0.065, 0.058, segs=12)
    # Hexagonal AN-12 union nuts along header & branches
    for ax in (-1.06, -0.72, -0.36, 0.0, 0.36, 0.72, 1.06):
        bm_add_cyl(pmp_bm, (ax - 0.032, 0.0, 0.0), (ax + 0.032, 0.0, 0.0), 0.064, 0.064, segs=6)
    # Solenoid shutoff valve bodies on outer branches
    for bx in (-0.72, 0.72):
        for side in (-1.0, 1.0):
            bm_add_box(pmp_bm, (bx, side * 0.22, 0.0), (0.09, 0.09, 0.09))
            bm_add_cyl(pmp_bm, (bx, side * 0.22, 0.04), (bx, side * 0.22, 0.13), 0.034, 0.030, segs=10)
    add_bevel(make_obj("fm_pumps_fittings", "hw_fuel_pump", pmp_bm), 0.005)

    # Structural Adel clamp mounting brackets
    cl_bm = bmesh.new()
    for cx in (-0.88, 0.0, 0.88):
        bm_add_box(cl_bm, (cx, 0.0, -0.08), (0.05, 0.28, 0.04))
    make_obj("fm_clamps", "hw_engine_gearbox", cl_bm)


def build_drop_tank_370gal():
    """32. Streamlined supersonic Sears-Haack 370-gal external drop tank + pylon + tail fins."""
    # Smooth Sears-Haack area-ruled streamlined tank body (SCREW)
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

    # Dorsal aerodynamic sway-braced pylon adapter + twin suspension lugs
    py_bm = bmesh.new()
    bm_add_box(py_bm, (0.0, 0.0, 0.40), (1.36, 0.12, 0.24))
    bm_add_cyl(py_bm, (-0.68, 0.0, 0.40), (-0.92, 0.0, 0.36), 0.06, 0.015, segs=10)
    bm_add_cyl(py_bm, (0.68, 0.0, 0.40), (0.88, 0.0, 0.38), 0.06, 0.018, segs=10)
    # Sway braces hugging upper tank shoulder
    for sx in (-0.38, 0.38):
        for side in (-1.0, 1.0):
            bm_add_cyl(py_bm, (sx, side * 0.05, 0.36), (sx, side * 0.18, 0.25), 0.018, 0.016, segs=8)
    add_bevel(make_obj("dt_pylon", "hw_weapon_rail", py_bm), 0.008)

    # Cruciform / canted stabilizing tail fins (ARRAY x 4 at 45 deg)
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


def build_gbu39_sdb():
    """33. Boeing GBU-39/B Small Diameter Bomb + folded diamond glide wings + cruciform tail."""
    # Slender penetrating warhead body (SCREW)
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

    # Dorsal Diamond Back glide-wing fairing + folded swept diamond wings
    wing_bm = bmesh.new()
    bm_add_box(wing_bm, (-0.02, 0.0, 0.105), (0.98, 0.11, 0.042))
    for side in (-1.0, 1.0):
        # Swept diamond glide wings (semi-deployed/stowed unmistakable profile)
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

    # 4 cruciform cropped tail guidance fins (ARRAY x 4)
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

    # Suspension lugs
    lug_bm = bmesh.new()
    for lx in (-0.22, 0.14):
        bm_add_box(lug_bm, (lx, 0.0, 0.135), (0.045, 0.024, 0.032))
    make_obj("sdb_lugs", "hw_weapon_rail", lug_bm)


def build_jdam_gbu31():
    """34. Mk-84 2,000 lb GBU-31 JDAM with fuselage strakes + GPS/INS guided tail kit."""
    # Classic Mk-84 low-drag warhead body + GPS/INS tail kit cone (SCREW)
    prof = [
        (-1.92, 0.0),
        (-1.86, 0.048),  # Nose fuze cap
        (-1.68, 0.125),
        (-1.38, 0.198),
        (-0.98, 0.228),
        (0.28, 0.228),
        (0.68, 0.175),
        (0.84, 0.165),   # JDAM tail kit collar
        (1.62, 0.145),
        (1.90, 0.102),
        (1.90, 0.0),
    ]
    make_screw_revolve("jdam_body", "hw_weapon_body", prof, steps=26)

    # 4 longitudinal JDAM fuselage strakes + 4 cruciform guided tail fins (ARRAY x 4)
    fin_bm = bmesh.new()
    for (x0, x1, xt0, xt1, r0, r1, thick) in [
        (-0.46, 0.52, -0.20, 0.50, 0.220, 0.315, 0.014),  # Fuselage aerodynamic strakes
        (1.36, 1.88, 1.62, 1.90, 0.128, 0.425, 0.016),    # Tail guidance fins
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

    # Dorsal cable raceway & twin 30-inch suspension lugs
    lug_bm = bmesh.new()
    bm_add_box(lug_bm, (0.05, 0.0, 0.236), (1.76, 0.048, 0.028))
    for lx in (-0.38, 0.38):
        bm_add_box(lug_bm, (lx, 0.0, 0.268), (0.065, 0.036, 0.055))
    add_bevel(make_obj("jdam_lugs", "hw_weapon_rail", lug_bm), 0.005)


def build_jassm_cruise():
    """35. AGM-158 JASSM chined faceted stealth cruise missile with folded swept wings & V-tail."""
    # Authentic chined faceted low-observable trapezoidal fuselage loft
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
        # 8-point faceted chined cross-section (flat stealth belly, sharp chines, sloped crown)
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

    # Swept stealth main wings + canted dorsal vertical tail + horizontal stabilizers
    fin_bm = bmesh.new()
    for side in (-1.0, 1.0):
        # Swept main cruise wings (semi-deployed stealth planform)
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

        # Canted V-tail / horizontal stabilizers
        bm_add_box(fin_bm, (1.76, side * 0.36, 0.06), (0.52, 0.44, 0.020), rot_deg=(side * 24.0, 0.0, side * -18.0))

    # Swept dorsal vertical tail fin
    ht = 0.012
    vl = [fin_bm.verts.new(p) for p in ((1.38, -ht, 0.15), (2.02, -ht, 0.08), (2.12, -ht, 0.56), (1.78, -ht, 0.56))]
    vr = [fin_bm.verts.new(p) for p in ((1.38, ht, 0.15), (2.02, ht, 0.08), (2.12, ht, 0.56), (1.78, ht, 0.56))]
    fin_bm.faces.new(list(reversed(vl)))
    fin_bm.faces.new(vr)
    for i in range(4):
        inext = (i + 1) % 4
        fin_bm.faces.new((vl[i], vl[inext], vr[inext], vr[i]))
    make_obj("jassm_wings_tail", "hw_weapon_fins", fin_bm)

    # Flush ventral turbojet intake scoop + recessed exhaust shroud
    noz_bm = bmesh.new()
    bm_add_box(noz_bm, (0.72, 0.0, -0.24), (0.64, 0.20, 0.085))
    bm_add_box(noz_bm, (2.12, 0.0, 0.0), (0.14, 0.16, 0.11))
    make_obj("jassm_nozzle_intake", "hw_weapon_nozzle", noz_bm)


# ---------------------------------------------------------------------------
# Export & Contact-Sheet Renderer
# ---------------------------------------------------------------------------

def export_scene_to_obj_gz(out_path: Path):
    """Evaluate all modifiers, triangulate, center at (0,0,0), write compact .obj.gz."""
    depsgraph = bpy.context.evaluated_depsgraph_get()
    role_tris = {}
    all_verts = []

    for obj in sorted(bpy.context.scene.objects, key=lambda o: o.name):
        if obj.type != "MESH":
            continue
        role = obj.get("role", "hw_generic")
        eval_obj = obj.evaluated_get(depsgraph)
        eval_mesh = eval_obj.to_mesh()
        if eval_mesh is None:
            continue

        bm = bmesh.new()
        bm.from_mesh(eval_mesh)
        eval_obj.to_mesh_clear()
        bmesh.ops.transform(bm, matrix=obj.matrix_world, verts=bm.verts[:])
        bmesh.ops.triangulate(bm, faces=bm.faces[:])
        bmesh.ops.recalc_face_normals(bm, faces=bm.faces[:])

        base_idx = len(all_verts)
        for v in bm.verts:
            all_verts.append(v.co.copy())

        tris = role_tris.setdefault(role, [])
        for f in bm.faces:
            if len(f.verts) == 3:
                tris.append((
                    base_idx + f.verts[0].index + 1,
                    base_idx + f.verts[1].index + 1,
                    base_idx + f.verts[2].index + 1,
                ))
        bm.free()

    if not all_verts:
        raise RuntimeError(f"No vertices generated for {out_path.name}")

    # Center bounding box at (0, 0, 0) while preserving exact true-aspect dimensions
    xs = [v.x for v in all_verts]
    ys = [v.y for v in all_verts]
    zs = [v.z for v in all_verts]
    cx = 0.5 * (min(xs) + max(xs))
    cy = 0.5 * (min(ys) + max(ys))
    cz = 0.5 * (min(zs) + max(zs))
    bbox = (max(xs) - min(xs), max(ys) - min(ys), max(zs) - min(zs))

    lines = ["# Aperture Blender 5.1.1 Aerospace Asset (CAD: +X aft, +Y right, +Z up)\n"]
    for v in all_verts:
        lines.append(f"v {v.x - cx:.4f} {v.y - cy:.4f} {v.z - cz:.4f}\n")

    total_tris = 0
    for role in sorted(role_tris.keys()):
        tris = role_tris[role]
        if not tris:
            continue
        lines.append(f"o {role}\n")
        for i0, i1, i2 in tris:
            lines.append(f"f {i0} {i1} {i2}\n")
        total_tris += len(tris)

    out_path.parent.mkdir(parents=True, exist_ok=True)
    raw = "".join(lines).encode("ascii")
    with open(out_path, "wb") as raw_f:
        with gzip.GzipFile(filename="", mode="wb", fileobj=raw_f, compresslevel=9, mtime=0) as gz:
            gz.write(raw)

    gz_bytes = out_path.stat().st_size
    return total_tris, len(all_verts), gz_bytes, bbox, sorted(role_tris.keys())


def render_contact_sheet(hero_assets):
    """Render a 3x2 studio Cycles contact sheet of hero models to /tmp/blender_assets_preview.png."""
    clear_scene()
    scene = bpy.context.scene
    scene.render.engine = "CYCLES"
    scene.cycles.device = "CPU"
    scene.cycles.samples = 24
    scene.cycles.use_denoising = True
    scene.render.resolution_x = 1800
    scene.render.resolution_y = 1200
    scene.render.resolution_percentage = 100
    scene.render.image_settings.file_format = "PNG"
    scene.render.filepath = str(PREVIEW_PNG)

    # Dark studio world background
    world = bpy.data.worlds.new("StudioWorld")
    scene.world = world
    bg = world.node_tree.nodes.get("Background") if world.node_tree else None
    if bg:
        bg.inputs["Color"].default_value = (0.045, 0.052, 0.065, 1.0)
        bg.inputs["Strength"].default_value = 0.8

    # Studio 3-point area lighting
    def add_area_light(name, loc, target, energy, size, color=(1.0, 1.0, 1.0)):
        ld = bpy.data.lights.new(name=name, type="AREA")
        ld.energy = energy
        ld.size = size
        ld.color = color
        lo = bpy.data.objects.new(name, ld)
        lo.location = Vector(loc)
        direction = Vector(target) - Vector(loc)
        lo.rotation_euler = direction.to_track_quat("-Z", "Y").to_euler()
        scene.collection.objects.link(lo)

    add_area_light("KeyLight", (-6.0, -7.0, 9.0), (0.0, 0.0, 0.0), 1600.0, 6.0, (1.0, 0.97, 0.93))
    add_area_light("FillLight", (7.0, -6.0, 5.0), (0.0, 0.0, 0.0), 750.0, 6.0, (0.82, 0.90, 1.0))
    add_area_light("RimLight", (6.0, 7.0, 6.0), (0.0, 0.0, 0.0), 1100.0, 5.0, (0.95, 0.98, 1.0))

    # Place 6 hero models in a clean 3x2 grid, normalized to ~2.1m max dimension per cell
    # and angled to show hollow exits / cockpit / barrels / radar clearly!
    cell_positions = [
        (-2.45, 0.0, 1.25, (12.0, -8.0, -138.0)),  # turbofan_afterburner (3/4 aft view showing hollow nozzle!)
        (0.0, 0.0, 1.25, (10.0, -12.0, -122.0)),   # exhaust_nozzle_cd (rear-quarter view into hollow V-gutters!)
        (2.45, 0.0, 1.25, (10.0, 8.0, -42.0)),     # aces_ii_cockpit (3/4 front view showing seat/HUD/MFDs!)
        (-2.45, 0.0, -1.20, (8.0, 6.0, -38.0)),    # landing_gear_main
        (0.0, 0.0, -1.20, (12.0, 6.0, -28.0)),     # m61a2_vulcan
        (2.45, 0.0, -1.20, (10.0, 8.0, -32.0)),    # aesa_radar
    ]

    for (asset_name, gz_path), (gx, gy, gz, rot_deg) in zip(hero_assets, cell_positions):
        # Load back from the exact exported .obj.gz to verify exported geometry!
        with gzip.open(gz_path, "rt", encoding="ascii") as f:
            verts = []
            role_faces = {}
            cur_role = "hw_generic"
            for line in f:
                if line.startswith("v "):
                    parts = line.split()
                    verts.append((float(parts[1]), float(parts[2]), float(parts[3])))
                elif line.startswith("o "):
                    cur_role = line.strip().split(" ", 1)[1]
                    role_faces.setdefault(cur_role, [])
                elif line.startswith("f "):
                    parts = line.split()
                    role_faces.setdefault(cur_role, []).append(
                        (int(parts[1]) - 1, int(parts[2]) - 1, int(parts[3]) - 1)
                    )

        xs = [v[0] for v in verts]
        ys = [v[1] for v in verts]
        zs = [v[2] for v in verts]
        span = max(max(xs) - min(xs), max(ys) - min(ys), max(zs) - min(zs), 1e-4)
        scale = 1.65 / span
        rot_m = Euler([math.radians(a) for a in rot_deg], "XYZ").to_matrix().to_4x4()
        xform = Matrix.Translation((gx, gy, gz)) @ rot_m @ Matrix.Scale(scale, 4)

        for role, faces in role_faces.items():
            if not faces:
                continue
            # Remap local vertices used by this role
            used = {}
            local_v = []
            local_f = []
            for a, b, c in faces:
                tri = []
                for idx in (a, b, c):
                    if idx not in used:
                        used[idx] = len(local_v)
                        local_v.append(xform @ Vector(verts[idx]))
                    tri.append(used[idx])
                local_f.append(tuple(tri))
            mesh = bpy.data.meshes.new(f"{asset_name}_{role}")
            mesh.from_pydata([tuple(v) for v in local_v], [], local_f)
            mesh.update()
            obj = bpy.data.objects.new(f"{asset_name}_{role}", mesh)
            obj.data.materials.append(get_material(role))
            scene.collection.objects.link(obj)

    # Telephoto camera cleanly framing all 6 models in the 3x2 grid
    cam_data = bpy.data.cameras.new("PreviewCam")
    cam_data.lens = 50.0
    cam_obj = bpy.data.objects.new("PreviewCam", cam_data)
    cam_obj.location = Vector((0.0, -11.5, 0.65))
    cam_obj.rotation_euler = (Vector((0.0, 0.0, 0.0)) - cam_obj.location).to_track_quat("-Z", "Y").to_euler()
    scene.collection.objects.link(cam_obj)
    scene.camera = cam_obj

    bpy.ops.render.render(write_still=True)


def render_full_catalog_sheet(catalog_entries):
    """Render a 6x4 high-resolution Cycles studio contact sheet -> /tmp/blender_full_catalog.png."""
    clear_scene()
    scene = bpy.context.scene
    scene.render.engine = "CYCLES"
    scene.cycles.device = "CPU"
    scene.cycles.samples = 24
    scene.cycles.use_denoising = True
    scene.render.resolution_x = 2400
    scene.render.resolution_y = 1600
    scene.render.resolution_percentage = 100
    scene.render.image_settings.file_format = "PNG"
    scene.render.filepath = str(FULL_CATALOG_PNG)

    # Dark studio world background
    world = bpy.data.worlds.new("CatalogStudioWorld")
    scene.world = world
    bg = world.node_tree.nodes.get("Background") if world.node_tree else None
    if bg:
        bg.inputs["Color"].default_value = (0.045, 0.052, 0.065, 1.0)
        bg.inputs["Strength"].default_value = 0.85

    def add_area_light(name, loc, target, energy, size, color=(1.0, 1.0, 1.0)):
        ld = bpy.data.lights.new(name=name, type="AREA")
        ld.energy = energy
        ld.size = size
        ld.color = color
        lo = bpy.data.objects.new(name, ld)
        lo.location = Vector(loc)
        direction = Vector(target) - Vector(loc)
        lo.rotation_euler = direction.to_track_quat("-Z", "Y").to_euler()
        scene.collection.objects.link(lo)

    add_area_light("CatKey", (-9.0, -12.0, 12.0), (0.0, 0.0, 0.0), 4200.0, 10.0, (1.0, 0.97, 0.93))
    add_area_light("CatFill", (10.0, -10.0, 7.0), (0.0, 0.0, 0.0), 2200.0, 10.0, (0.82, 0.90, 1.0))
    add_area_light("CatRim", (8.0, 10.0, 9.0), (0.0, 0.0, 0.0), 2800.0, 8.0, (0.95, 0.98, 1.0))

    cols = 6
    rows = 4
    dx = 2.25
    dz = 2.10
    x0 = -0.5 * (cols - 1) * dx
    z0 = 0.5 * (rows - 1) * dz

    for idx, (asset_name, gz_path, rot_deg) in enumerate(catalog_entries):
        col = idx % cols
        row = idx // cols
        gx = x0 + col * dx
        gz = z0 - row * dz

        with gzip.open(gz_path, "rt", encoding="ascii") as f:
            verts = []
            role_faces = {}
            cur_role = "hw_generic"
            for line in f:
                if line.startswith("v "):
                    parts = line.split()
                    verts.append((float(parts[1]), float(parts[2]), float(parts[3])))
                elif line.startswith("o "):
                    cur_role = line.strip().split(" ", 1)[1]
                    role_faces.setdefault(cur_role, [])
                elif line.startswith("f "):
                    parts = line.split()
                    role_faces.setdefault(cur_role, []).append(
                        (int(parts[1]) - 1, int(parts[2]) - 1, int(parts[3]) - 1)
                    )

        xs = [v[0] for v in verts]
        ys = [v[1] for v in verts]
        zs = [v[2] for v in verts]
        span = max(max(xs) - min(xs), max(ys) - min(ys), max(zs) - min(zs), 1e-4)
        scale = 1.62 / span
        rot_m = Euler([math.radians(a) for a in rot_deg], "XYZ").to_matrix().to_4x4()
        xform = Matrix.Translation((gx, 0.0, gz)) @ rot_m @ Matrix.Scale(scale, 4)

        for role, faces in role_faces.items():
            if not faces:
                continue
            used = {}
            local_v = []
            local_f = []
            for a, b, c in faces:
                tri = []
                for vi in (a, b, c):
                    if vi not in used:
                        used[vi] = len(local_v)
                        local_v.append(xform @ Vector(verts[vi]))
                    tri.append(used[vi])
                local_f.append(tuple(tri))
            mesh = bpy.data.meshes.new(f"cat_{asset_name}_{role}")
            mesh.from_pydata([tuple(v) for v in local_v], [], local_f)
            mesh.update()
            obj = bpy.data.objects.new(f"cat_{asset_name}_{role}", mesh)
            obj.data.materials.append(get_material(role))
            scene.collection.objects.link(obj)

    cam_data = bpy.data.cameras.new("CatalogCam")
    cam_data.type = "ORTHO"
    cam_data.ortho_scale = cols * dx + 0.85
    cam_obj = bpy.data.objects.new("CatalogCam", cam_data)
    cam_obj.location = Vector((0.0, -18.0, 0.0))
    cam_obj.rotation_euler = (Vector((0.0, 0.0, 0.0)) - cam_obj.location).to_track_quat("-Z", "Y").to_euler()
    scene.collection.objects.link(cam_obj)
    scene.camera = cam_obj

    bpy.ops.render.render(write_still=True)


ASSETS = [
    ("turbofan_afterburner", build_turbofan_afterburner),
    ("turbofan_stealth_2d", build_turbofan_stealth_2d),
    ("turbofan_high_bpr", build_turbofan_high_bpr),
    ("exhaust_nozzle_cd", build_exhaust_nozzle_cd),
    ("aces_ii_cockpit", build_aces_ii_cockpit),
    ("aesa_radar", build_aesa_radar),
    ("eots_turret", build_eots_turret),
    ("landing_gear_nose", build_landing_gear_nose),
    ("landing_gear_main", build_landing_gear_main),
    ("aim120_amraam", build_aim120_amraam),
    ("aim9x_sidewinder", build_aim9x_sidewinder),
    ("meteor_bvraam", build_meteor_bvraam),
    ("lau128_rail", build_lau128_rail),
    ("m61a2_vulcan", build_m61a2_vulcan),
    ("conformal_fuel_tank", build_conformal_fuel_tank),
    ("eha_actuator", build_eha_actuator),
    ("avionics_ecs_rack", build_avionics_ecs_rack),
    ("refueling_probe", build_refueling_probe),
    ("tailhook_assembly", build_tailhook_assembly),
    ("dorsal_speedbrake", build_dorsal_speedbrake),
    # 15 new Blender 5.1.1 aerospace assets (20 -> 35 total)
    ("turboprop_engine", build_turboprop_engine),
    ("piston_prop_engine", build_piston_prop_engine),
    ("vtol_pegasus_turbofan", build_vtol_pegasus_turbofan),
    ("turbofan_tvc_3d", build_turbofan_tvc_3d),
    ("ramjet_scramjet", build_ramjet_scramjet),
    ("landing_gear_heavy_bogie", build_landing_gear_heavy_bogie),
    ("landing_gear_tailwheel", build_landing_gear_tailwheel),
    ("iwb_weapons_bay", build_iwb_weapons_bay),
    ("caret_inlet_duct", build_caret_inlet_duct),
    ("pitot_intake_duct", build_pitot_intake_duct),
    ("fuel_manifold_pipes", build_fuel_manifold_pipes),
    ("drop_tank_370gal", build_drop_tank_370gal),
    ("gbu39_sdb", build_gbu39_sdb),
    ("jdam_gbu31", build_jdam_gbu31),
    ("jassm_cruise", build_jassm_cruise),
]


def main():
    t0 = time.time()
    ASSETS_DIR.mkdir(parents=True, exist_ok=True)
    print(f"Generating {len(ASSETS)} Blender 5.1.1 aerospace assets -> {ASSETS_DIR}")

    total_gz = 0
    for name, builder in ASSETS:
        clear_scene()
        builder()
        out_path = ASSETS_DIR / f"{name}.obj.gz"
        tris, verts, gz_bytes, bbox, roles = export_scene_to_obj_gz(out_path)
        total_gz += gz_bytes
        print(
            f"  [OK] {name:26s} | {tris:5d} tris | {verts:5d} verts | "
            f"{gz_bytes/1024:6.1f} KB | bbox=({bbox[0]:.2f},{bbox[1]:.2f},{bbox[2]:.2f}) | roles={roles}"
        )

    # 6x4 full studio catalog contact sheet showing all engines, all landing gear, and key hardware
    catalog_specs = [
        # Row 1: Jet engines & nozzles
        ("turbofan_afterburner", (14.0, -10.0, -135.0)),
        ("turbofan_stealth_2d", (14.0, -10.0, -135.0)),
        ("turbofan_tvc_3d", (14.0, -10.0, -135.0)),
        ("turbofan_high_bpr", (12.0, 8.0, -35.0)),
        ("vtol_pegasus_turbofan", (14.0, 10.0, -40.0)),
        ("exhaust_nozzle_cd", (12.0, -12.0, -122.0)),
        # Row 2: Prop, ramjet, intakes & plumbing
        ("turboprop_engine", (12.0, 10.0, -35.0)),
        ("piston_prop_engine", (14.0, 10.0, -35.0)),
        ("ramjet_scramjet", (12.0, 8.0, -38.0)),
        ("caret_inlet_duct", (14.0, 8.0, -35.0)),
        ("pitot_intake_duct", (14.0, 8.0, -35.0)),
        ("fuel_manifold_pipes", (22.0, 10.0, -32.0)),
        # Row 3: All 4 landing gear models + cockpit + rotary cannon
        ("landing_gear_nose", (10.0, 8.0, -38.0)),
        ("landing_gear_main", (10.0, 8.0, -38.0)),
        ("landing_gear_heavy_bogie", (12.0, 8.0, -38.0)),
        ("landing_gear_tailwheel", (10.0, 8.0, -38.0)),
        ("aces_ii_cockpit", (12.0, 8.0, -42.0)),
        ("m61a2_vulcan", (14.0, 8.0, -28.0)),
        # Row 4: Radar, weapons bay & ordnance
        ("aesa_radar", (10.0, 8.0, -32.0)),
        ("iwb_weapons_bay", (-125.0, 12.0, -28.0)),
        ("drop_tank_370gal", (14.0, 8.0, -32.0)),
        ("gbu39_sdb", (18.0, 8.0, -32.0)),
        ("jdam_gbu31", (14.0, 8.0, -32.0)),
        ("jassm_cruise", (18.0, 8.0, -35.0)),
    ]
    catalog_entries = [(n, ASSETS_DIR / f"{n}.obj.gz", rot) for n, rot in catalog_specs]
    print(f"Rendering 6x4 Cycles studio full catalog -> {FULL_CATALOG_PNG} ...")
    render_full_catalog_sheet(catalog_entries)
    dt = time.time() - t0
    print(f"Done in {dt:.1f}s! Total compressed asset size: {total_gz/1024:.1f} KB")


if __name__ == "__main__":
    main()
