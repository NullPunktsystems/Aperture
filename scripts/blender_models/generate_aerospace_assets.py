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
import sys
import time
from pathlib import Path

_SCRIPT_DIR = str(Path(__file__).resolve().parent)
if _SCRIPT_DIR not in sys.path:
    sys.path.insert(0, _SCRIPT_DIR)

import bmesh
import bpy
from mathutils import Euler, Matrix, Vector

from airframe import (
    build_aces_ii_cockpit,
    build_caret_inlet_duct,
    build_conformal_fuel_tank,
    build_dorsal_speedbrake,
    build_drop_tank_370gal,
    build_eha_actuator,
    build_fuel_manifold_pipes,
    build_landing_gear_heavy_bogie,
    build_landing_gear_main,
    build_landing_gear_nose,
    build_landing_gear_tailwheel,
    build_pitot_intake_duct,
    build_refueling_probe,
    build_tailhook_assembly,
)
from avionics_ordnance import (
    build_aesa_radar,
    build_aim120_amraam,
    build_aim9x_sidewinder,
    build_avionics_ecs_rack,
    build_eots_turret,
    build_gbu39_sdb,
    build_iwb_weapons_bay,
    build_jassm_cruise,
    build_jdam_gbu31,
    build_lau128_rail,
    build_m61a2_vulcan,
    build_meteor_bvraam,
)
from common import clear_scene, get_material
from propulsion import (
    build_exhaust_nozzle_cd,
    build_piston_prop_engine,
    build_ramjet_scramjet,
    build_turbofan_afterburner,
    build_turbofan_high_bpr,
    build_turbofan_stealth_2d,
    build_turbofan_tvc_3d,
    build_turboprop_engine,
    build_vtol_pegasus_turbofan,
)

REPO_ROOT = Path(__file__).resolve().parents[2]
ASSETS_DIR = REPO_ROOT / "pkg" / "render" / "scene" / "assets"
PREVIEW_PNG = Path("/tmp/blender_assets_preview.png")
FULL_CATALOG_PNG = Path("/tmp/blender_full_catalog.png")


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

    world = bpy.data.worlds.new("StudioWorld")
    scene.world = world
    bg = world.node_tree.nodes.get("Background") if world.node_tree else None
    if bg:
        bg.inputs["Color"].default_value = (0.045, 0.052, 0.065, 1.0)
        bg.inputs["Strength"].default_value = 0.8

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

    cell_positions = [
        (-2.45, 0.0, 1.25, (12.0, -8.0, -138.0)),
        (0.0, 0.0, 1.25, (10.0, -12.0, -122.0)),
        (2.45, 0.0, 1.25, (10.0, 8.0, -42.0)),
        (-2.45, 0.0, -1.20, (8.0, 6.0, -38.0)),
        (0.0, 0.0, -1.20, (12.0, 6.0, -28.0)),
        (2.45, 0.0, -1.20, (10.0, 8.0, -32.0)),
    ]

    for (asset_name, gz_path), (gx, gy, gz, rot_deg) in zip(hero_assets, cell_positions):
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

    catalog_specs = [
        ("turbofan_afterburner", (14.0, -10.0, -135.0)),
        ("turbofan_stealth_2d", (14.0, -10.0, -135.0)),
        ("turbofan_tvc_3d", (14.0, -10.0, -135.0)),
        ("turbofan_high_bpr", (12.0, 8.0, -35.0)),
        ("vtol_pegasus_turbofan", (14.0, 10.0, -40.0)),
        ("exhaust_nozzle_cd", (12.0, -12.0, -122.0)),
        ("turboprop_engine", (12.0, 10.0, -35.0)),
        ("piston_prop_engine", (14.0, 10.0, -35.0)),
        ("ramjet_scramjet", (12.0, 8.0, -38.0)),
        ("caret_inlet_duct", (14.0, 8.0, -35.0)),
        ("pitot_intake_duct", (14.0, 8.0, -35.0)),
        ("fuel_manifold_pipes", (22.0, 10.0, -32.0)),
        ("landing_gear_nose", (10.0, 8.0, -38.0)),
        ("landing_gear_main", (10.0, 8.0, -38.0)),
        ("landing_gear_heavy_bogie", (12.0, 8.0, -38.0)),
        ("landing_gear_tailwheel", (10.0, 8.0, -38.0)),
        ("aces_ii_cockpit", (12.0, 8.0, -42.0)),
        ("m61a2_vulcan", (14.0, 8.0, -28.0)),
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
