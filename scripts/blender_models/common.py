"""Shared scene, material, and BMesh/modifier helpers for Aperture Blender assets."""

import math

import bmesh
import bpy
from mathutils import Euler, Matrix, Vector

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
        if t < 0.45:
            u = t / 0.45
            c = chord_root + (chord_mid - chord_root) * math.sin(u * math.pi * 0.5)
        else:
            u = (t - 0.45) / 0.55
            c = chord_mid + (chord_tip - chord_mid) * (u * u)
        thick_scale = 1.65 - 1.15 * t
        ang = math.radians(twist_root_deg + (twist_tip_deg - twist_root_deg) * (t ** 0.8))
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


def build_cd_nozzle_assembly(x_start: float, length: float, r_in: float, r_exit: float):
    """Shared hollow 18-petal C-D turkey-feather nozzle + flameholder interior."""
    x_throat = x_start + length * 0.42
    x_end = x_start + length
    r_throat = r_exit * 0.90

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
    v0, v1, v2, v3, v4, v5 = [petal_bm.verts.new(p) for p in pts_top]
    petal_bm.faces.new((v0, v1, v2, v3))
    petal_bm.faces.new((v3, v2, v5, v4))
    petal_obj = make_obj("noz_primary_petals", "hw_engine_nozzle", petal_bm)
    add_solidify(petal_obj, thickness=0.016, offset=-0.5)
    add_radial_array(petal_obj, count=n_petals, axis="X", center=(x_start, 0.0, 0.0))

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
    x_vg = x_start + length * 0.16
    bm_add_vgutter_ring(fh_bm, x_vg, r_in * 0.64, width=0.052, depth=0.085, segs=24)
    bm_add_vgutter_ring(fh_bm, x_vg + 0.03, r_in * 0.38, width=0.044, depth=0.072, segs=20)
    make_obj("noz_flameholder_liner", "hw_engine_flameholder", fh_bm)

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

    cone_prof = [
        (x_start + 0.03, 0.0),
        (x_start + 0.03, r_in * 0.28),
        (x_start + length * 0.18, r_in * 0.24),
        (x_start + length * 0.38, r_in * 0.12),
        (x_start + length * 0.50, 0.0),
    ]
    make_screw_revolve("noz_centerbody_cone", "hw_engine_flameholder", cone_prof, steps=20)
