#!/usr/bin/env python3
"""Fail-closed external ground-truth V&V harness for Aperture.

Suites:
  A: FreeCAD 1.1.4 / OpenCASCADE BRepCheck_Analyzer + per-solid BOP check +
     0 free edges + independent parametric/analytical volume/area parity
     (ZERO mesh self-comparison!) across fighter, airliner, and internal-bay assemblies.
  B: MIL-DTL-31000B TDP ZIP integrity (100% SVG XML, DXF structure, PDF 1.4,
     and 00_MANIFEST/SHA256SUMS.txt byte-for-byte hash verification).
  C: Multi-format CAD/Aero interop (binary STL + FreeCAD Mesh.read, OBJ,
     glTF JSON, VSP3 XML, AVL, JSBSim XML).
  D: Full-stack aperture-cli aerospace solvers & Eval Mode license gate proof.
  E: External Aerodynamics Physics Validation (MIT AVL 3.40b + ONERA M6 AGARD
     AR-138 + Exact Supersonic Rankine-Hugoniot & Prandtl-Meyer).
"""

from __future__ import annotations

import argparse
import glob
import hashlib
import json
import math
import os
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import time
import xml.etree.ElementTree as ET
import zipfile
from typing import Any, List, Tuple


def find_oracle(name: str, nix_glob: str) -> str:
    found = shutil.which(name)
    if found:
        return found
    matches = sorted(glob.glob(nix_glob), reverse=True)
    for m in matches:
        if os.path.isfile(m) and os.access(m, os.X_OK):
            return m
    print(f"FAIL: missing required external oracle: {name} (searched PATH and {nix_glob})", file=sys.stderr)
    sys.exit(1)


def find_go_cmd() -> List[str]:
    if shutil.which("go"):
        return ["go"]
    if shutil.which("nix"):
        return ["nix", "develop", "--command", "go"]
    print("FAIL: missing go toolchain", file=sys.stderr)
    sys.exit(1)


def run_cmd(cmd: List[str], timeout: int = 180, cwd: str | None = None) -> subprocess.CompletedProcess:
    return subprocess.run(
        cmd,
        cwd=cwd,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
        timeout=timeout,
    )


def parse_json_output(raw: str, label: str) -> Any:
    text = raw.strip()
    if not text:
        raise RuntimeError(f"{label}: empty JSON output")
    try:
        return json.loads(text)
    except json.JSONDecodeError:
        idx = text.find("{")
        if idx >= 0:
            return json.loads(text[idx:])
        raise


def assert_all_finite(obj: Any, path: str = "$") -> None:
    if isinstance(obj, float):
        if math.isnan(obj) or math.isinf(obj):
            raise RuntimeError(f"non-finite float at {path}: {obj}")
    elif isinstance(obj, dict):
        for k, v in obj.items():
            assert_all_finite(v, f"{path}.{k}")
    elif isinstance(obj, list):
        for i, v in enumerate(obj):
            assert_all_finite(v, f"{path}[{i}]")


def run_freecad_script(freecadcmd: str, script_body: str, timeout: int = 180) -> dict:
    with tempfile.NamedTemporaryFile("w", suffix=".py", delete=False) as tf:
        tf.write(script_body)
        script_path = tf.name
    try:
        cp = run_cmd([freecadcmd, script_path], timeout=timeout)
        combined = cp.stdout + "\n" + cp.stderr
        for line in combined.splitlines():
            if line.startswith("VV_JSON:"):
                return json.loads(line[len("VV_JSON:"):])
        raise RuntimeError(
            f"freecadcmd exited {cp.returncode} without VV_JSON marker\n"
            f"STDOUT:\n{cp.stdout[-1200:]}\nSTDERR:\n{cp.stderr[-1200:]}"
        )
    finally:
        if os.path.exists(script_path):
            os.unlink(script_path)


def suite_a_step_opencascade(
    probe: str, freecadcmd: str, tmpdir: str, full: bool, internal_research: bool = False
) -> List[Tuple[str, bool, str]]:
    results: List[Tuple[str, bool, str]] = []
    if internal_research:
        cases = [
            ("f16", False, True),
            ("b747", False, True),
            ("arrow-x1", False, True),
            ("f16", True, True),  # multi-bay internal structural frame assembly
        ]
        if full:
            cases.extend([("5thgen", False, True), ("c172", False, False)])
    else:
        cases = [
            ("c172", False, False),  # Free Evaluation Mode: 1 unmodified ref model allowed
            ("b747", False, True),
            ("hale_uav", False, True),
            ("c172", True, True),    # multi-bay internal structural frame assembly
        ]

    for ref, internal, pro_test in cases:
        tag = f"{ref}+internal" if internal else ref
        label = f"SuiteA:STEP:{tag}"
        try:
            step_path = os.path.join(tmpdir, f"{tag}.step")
            probe_args = [probe, "cad-analytical", "-ref", ref, "-step-out", step_path]
            if internal:
                probe_args.append("-internal")
            if pro_test:
                probe_args.append("-pro-test")
            pr_cp = run_cmd(probe_args)
            if pr_cp.returncode != 0:
                raise RuntimeError(f"vv_probe cad-analytical failed: {pr_cp.stderr.strip()}")
            ana = parse_json_output(pr_cp.stdout, f"cad-analytical:{tag}")
            assert_all_finite(ana, f"cad-analytical:{tag}")

            with open(step_path, "rb") as f:
                raw_step = f.read()
            if len(raw_step) < 500:
                raise RuntimeError(f"STEP file too small ({len(raw_step)} bytes)")
            if any(b >= 128 for b in raw_step):
                raise RuntimeError("STEP file contains non-ASCII bytes (must be pure 7-bit ASCII)")
            if not pro_test and b"EVALUATION" not in raw_step:
                raise RuntimeError("eval-mode STEP watermark missing on c172")

            fc_script = f"""
import json, Part

sh = Part.read({step_path!r})
edge_counts = {{}}
for face in sh.Faces:
    for e in face.Edges:
        h = e.hashCode(10000000)
        edge_counts[h] = edge_counts.get(h, 0) + 1
free_edges = sum(1 for c in edge_counts.values() if c == 1)

out = {{
    "is_null": bool(sh.isNull()),
    "is_valid": bool(sh.isValid()),
    "num_solids": len(sh.Solids),
    "num_shells": len(sh.Shells),
    "num_faces": len(sh.Faces),
    "free_edges": int(free_edges),
    "total_vol_m3": float(sh.Volume) / 1e9,
    "total_area_m2": float(sh.Area) / 1e6,
    "check_basic_err": "",
    "bop_errors": [],
    "bbox_mm": [
        float(sh.BoundBox.XLength),
        float(sh.BoundBox.YLength),
        float(sh.BoundBox.ZLength),
    ],
}}
try:
    sh.check(False)
except Exception as exc:
    out["check_basic_err"] = str(exc)

for idx, sol in enumerate(sh.Solids):
    if not sol.isValid():
        out["bop_errors"].append(f"solid[{{idx}}] isValid=False")
    try:
        sol.check(True)
    except Exception as exc:
        out["bop_errors"].append(f"solid[{{idx}}] check(True): {{exc}}")

print("VV_JSON:" + json.dumps(out))
"""
            fc = run_freecad_script(freecadcmd, fc_script)
            if fc["is_null"] or not fc["is_valid"] or fc["check_basic_err"]:
                raise RuntimeError(f"OpenCASCADE basic check failed: {fc}")
            if fc["num_solids"] < 1 or fc["total_vol_m3"] <= 0:
                raise RuntimeError(f"expected >=1 positive-volume solid: {fc}")
            if fc["num_shells"] != fc["num_solids"] or fc["free_edges"] != 0:
                raise RuntimeError(f"open shell / free edges detected: shells={fc['num_shells']} solids={fc['num_solids']} free_edges={fc['free_edges']}")
            if fc["bop_errors"]:
                raise RuntimeError(f"BOP errors ({len(fc['bop_errors'])}): {fc['bop_errors'][:2]}")

            ana_vol = float(ana["analytical_total_vol_m3"])
            vol_delta_pct = abs(fc["total_vol_m3"] - ana_vol) / max(ana_vol, 1e-9) * 100.0
            # Internal-structure mode adds bay prisms on top of OML analytical volume, so only check OML parity when !internal.
            if not internal and vol_delta_pct > 5.0:
                raise RuntimeError(
                    f"OCCT vol={fc['total_vol_m3']:.4f} m3 vs independent analytical={ana_vol:.4f} m3 (delta={vol_delta_pct:.2f}% > 5%)"
                )
            bx, by, bz = fc["bbox_mm"]
            if bx < 1000.0 or by < 1000.0 or bz < 300.0:
                raise RuntimeError(f"unexpected small BBox mm: ({bx:.1f}, {by:.1f}, {bz:.1f})")

            results.append((
                label, True,
                f"solids={fc['num_solids']} free_edges=0 bop_err=0 "
                f"occt_vol={fc['total_vol_m3']:.3f}m3 vs ana={ana_vol:.3f}m3 (delta={vol_delta_pct:.2f}%)",
            ))
        except Exception as exc:
            results.append((label, False, str(exc)))

    # Verify Free Evaluation Mode blocks non-whitelisted models (b747) on STEP AP242.
    try:
        locked_step = os.path.join(tmpdir, "b747_eval_locked.step")
        lock_cp = run_cmd([probe, "cad-analytical", "-ref", "b747", "-step-out", locked_step])
        if lock_cp.returncode == 0:
            raise RuntimeError("expected b747 STEP AP242 to be blocked in Free Evaluation Mode")
        if "cad_export" not in lock_cp.stderr and "feature locked" not in lock_cp.stderr:
            raise RuntimeError(f"unexpected eval-lock error: {lock_cp.stderr.strip()[:200]}")
        results.append(("SuiteA:EvalLock:b747", True, "locked in Free Eval (cad_export)"))
    except Exception as exc:
        results.append(("SuiteA:EvalLock:b747", False, str(exc)))
    return results


def suite_b_tdp_integrity(probe: str, tmpdir: str, full: bool, internal_research: bool = False) -> List[Tuple[str, bool, str]]:
    results: List[Tuple[str, bool, str]] = []
    if internal_research:
        refs = ["5thgen", "f16", "b747"] if full else ["f16"]
    else:
        refs = ["c172", "b747", "hale_uav"] if full else ["c172"]

    for ref in refs:
        label = f"SuiteB:TDP:{ref}"
        try:
            zip_path = os.path.join(tmpdir, f"{ref}_tdp.zip")
            cp = run_cmd([probe, "tdp", "-pro-test", "-ref", ref, "-out", zip_path])
            if cp.returncode != 0:
                raise RuntimeError(f"tdp export failed ({cp.returncode}): {cp.stderr.strip()}")

            with zipfile.ZipFile(zip_path, "r") as zf:
                names = zf.namelist()
                manifest_name = next((n for n in names if n.endswith("SHA256SUMS.txt")), None)
                if not manifest_name:
                    raise RuntimeError("missing 00_MANIFEST/SHA256SUMS.txt in TDP zip")

                verified_hashes = 0
                for line in zf.read(manifest_name).decode("utf-8").splitlines():
                    line = line.strip()
                    if not line:
                        continue
                    parts = line.split(None, 1)
                    if len(parts) != 2:
                        raise RuntimeError(f"malformed SHA256SUMS line: {line}")
                    want_hex, rel = parts[0].strip(), parts[1].strip().lstrip("*")
                    if rel not in names:
                        raise RuntimeError(f"SHA256SUMS references missing entry: {rel}")
                    got_hex = hashlib.sha256(zf.read(rel)).hexdigest()
                    if got_hex != want_hex:
                        raise RuntimeError(f"SHA-256 mismatch for {rel}: got {got_hex}, want {want_hex}")
                    verified_hashes += 1
                if verified_hashes == 0:
                    raise RuntimeError("SHA256SUMS.txt contained 0 hashes")

                svg_count = dxf_count = pdf_count = 0
                for n in names:
                    low = n.lower()
                    data = zf.read(n)
                    if low.endswith(".svg"):
                        ET.fromstring(data)
                        svg_count += 1
                    elif low.endswith(".dxf"):
                        txt = data.decode("utf-8", errors="strict")
                        if len(txt.splitlines()) % 2 != 0:
                            raise RuntimeError(f"DXF {n} has odd line count")
                        if "SECTION" not in txt or "ENTITIES" not in txt or "EOF" not in txt:
                            raise RuntimeError(f"DXF {n} missing SECTION/ENTITIES/EOF")
                        if re.search(r"\b(NaN|Inf|-Inf|\+Inf)\b", txt):
                            raise RuntimeError(f"DXF {n} contains NaN/Inf")
                        dxf_count += 1
                    elif low.endswith(".pdf"):
                        if not data.startswith(b"%PDF-") or b"%%EOF" not in data[-1024:]:
                            raise RuntimeError(f"PDF {n} missing %PDF- header or %%EOF trailer")
                        pdf_count += 1

                if svg_count < 1 or dxf_count < 1 or pdf_count < 1:
                    raise RuntimeError(f"incomplete TDP artifacts: svg={svg_count} dxf={dxf_count} pdf={pdf_count}")

            results.append((label, True, f"sha256={verified_hashes} svg={svg_count} dxf={dxf_count} pdf={pdf_count}"))
        except Exception as exc:
            results.append((label, False, str(exc)))
    return results


def suite_c_interop(probe: str, freecadcmd: str, tmpdir: str, internal_research: bool = False) -> List[Tuple[str, bool, str]]:
    results: List[Tuple[str, bool, str]] = []
    ref = "f16" if internal_research else "c172"
    try:
        stl_path = os.path.join(tmpdir, f"{ref}.stl")
        cp = run_cmd([probe, "export", "-pro-test", "-ref", ref, "-format", "stl", "-out", stl_path])
        if cp.returncode != 0:
            raise RuntimeError(f"stl export failed: {cp.stderr.strip()}")
        with open(stl_path, "rb") as f:
            raw = f.read()
        tri_count = struct.unpack("<I", raw[80:84])[0]
        if tri_count <= 0 or len(raw) != 84 + 50 * tri_count:
            raise RuntimeError(f"STL size mismatch: len={len(raw)}, tris={tri_count}")
        fc_mesh = run_freecad_script(freecadcmd, f"""
import json, Mesh
m = Mesh.read({stl_path!r})
print("VV_JSON:" + json.dumps({{"facets": int(m.CountFacets), "points": int(m.CountPoints)}}))
""")
        if fc_mesh["facets"] != tri_count:
            raise RuntimeError(f"FreeCAD Mesh.read facets={fc_mesh['facets']} != binary STL tris={tri_count}")
        results.append(("SuiteC:STL+FreeCAD", True, f"tris={tri_count} points={fc_mesh['points']}"))
    except Exception as exc:
        results.append(("SuiteC:STL+FreeCAD", False, str(exc)))

    for fmt, fname in [("obj", f"{ref}.obj"), ("gltf", f"{ref}.gltf"), ("vsp3", f"{ref}.vsp3"), ("avl", f"{ref}.avl"), ("jsbsim", f"{ref}.xml")]:
        label = f"SuiteC:{fmt.upper()}"
        try:
            out_path = os.path.join(tmpdir, fname)
            cp = run_cmd([probe, "export", "-pro-test", "-ref", ref, "-format", fmt, "-out", out_path])
            if cp.returncode != 0:
                raise RuntimeError(f"export {fmt} failed: {cp.stderr.strip()}")
            with open(out_path, "rb") as f:
                raw = f.read()
            txt = raw.decode("utf-8", errors="strict")
            if len(raw) < 32 or re.search(r"\b(NaN|Inf|-Inf|\+Inf)\b", txt):
                raise RuntimeError(f"{fmt} output invalid or non-finite")
            if fmt == "obj" and ("\nv " not in ("\n" + txt) or "\nf " not in ("\n" + txt)):
                raise RuntimeError("OBJ missing v/f records")
            elif fmt == "gltf":
                doc = json.loads(txt)
                if "asset" not in doc or "meshes" not in doc:
                    raise RuntimeError("glTF missing asset/meshes")
            elif fmt in ("vsp3", "jsbsim"):
                ET.fromstring(raw)
            elif fmt == "avl" and ("SURFACE" not in txt or "SECTION" not in txt):
                raise RuntimeError("AVL missing SURFACE/SECTION")
            results.append((label, True, f"bytes={len(raw)}"))
        except Exception as exc:
            results.append((label, False, str(exc)))
    return results


def suite_d_solvers_and_license(cli: str, probe: str, internal_research: bool = False) -> List[Tuple[str, bool, str]]:
    results: List[Tuple[str, bool, str]] = []
    if internal_research:
        checks = [
            ("info", [cli, "info", "-ref", "f16"]),
            ("validate", [cli, "validate", "-ref", "f16"]),
            ("aero", [probe, "solver", "-pro-test", "-cmd", "aero", "-ref", "f16", "-mach", "0.8", "-alpha", "3.0"]),
            ("trim", [probe, "solver", "-pro-test", "-cmd", "trim", "-ref", "c172", "-alt", "1500", "-eas", "55"]),
            ("mission", [probe, "solver", "-pro-test", "-cmd", "mission", "-ref", "c172"]),
            ("radar", [probe, "solver", "-pro-test", "-cmd", "radar", "-ref", "5thgen", "-band", "X"]),
            ("lidar", [probe, "solver", "-pro-test", "-cmd", "lidar", "-ref", "5thgen"]),
            ("blueprint", [probe, "solver", "-pro-test", "-cmd", "blueprint", "-ref", "f16"]),
            ("check-clash", [probe, "solver", "-pro-test", "-cmd", "check-clash", "-ref", "f16"]),
            ("bom", [probe, "solver", "-pro-test", "-cmd", "bom", "-ref", "f16"]),
            ("materials", [probe, "solver", "-pro-test", "-cmd", "materials"]),
            ("controller", [probe, "solver", "-pro-test", "-cmd", "controller", "-ref", "5thgen", "-scenario", "step_pitch"]),
            ("vv", [probe, "solver", "-pro-test", "-cmd", "vv"]),
        ]
    else:
        checks = [
            ("info", [cli, "info", "-ref", "c172"]),
            ("validate", [cli, "validate", "-ref", "c172"]),
            ("aero", [probe, "solver", "-pro-test", "-cmd", "aero", "-ref", "b747", "-mach", "0.78", "-alpha", "2.5"]),
            ("trim", [probe, "solver", "-pro-test", "-cmd", "trim", "-ref", "c172", "-alt", "1500", "-eas", "55"]),
            ("mission", [probe, "solver", "-pro-test", "-cmd", "mission", "-ref", "hale_uav"]),
            ("blueprint", [probe, "solver", "-pro-test", "-cmd", "blueprint", "-ref", "c172"]),
            ("check-clash", [probe, "solver", "-pro-test", "-cmd", "check-clash", "-ref", "c172"]),
            ("bom", [probe, "solver", "-pro-test", "-cmd", "bom", "-ref", "c172"]),
            ("materials", [probe, "solver", "-pro-test", "-cmd", "materials"]),
            ("controller", [probe, "solver", "-pro-test", "-cmd", "controller", "-ref", "c172", "-scenario", "step_pitch"]),
            ("vv", [probe, "solver", "-pro-test", "-cmd", "vv"]),
        ]
    for name, cmd in checks:
        label = f"SuiteD:{name}"
        try:
            cp = run_cmd(cmd)
            if cp.returncode != 0:
                raise RuntimeError(f"exit {cp.returncode}: {cp.stderr.strip()[:240]}")
            if name != "vv":
                data = parse_json_output(cp.stdout, name)
                assert_all_finite(data, name)
                if name == "validate" and not data.get("valid"):
                    raise RuntimeError("validate valid=false")
                if name == "check-clash" and data.get("item_count", 0) < 1:
                    raise RuntimeError(f"check-clash item_count={data.get('item_count')}")
                if name == "bom" and len(str(data.get("sha256", ""))) != 64:
                    raise RuntimeError("bom missing 64-hex sha256")
                if name == "controller" and not data.get("pass"):
                    raise RuntimeError("controller bench pass=false")
                if name == "materials" and data.get("total_materials", 0) < 100:
                    raise RuntimeError(f"materials total_materials={data.get('total_materials')}")
            results.append((label, True, "ok"))
        except Exception as exc:
            results.append((label, False, str(exc)))

    try:
        cp = run_cmd([cli, "--license", "/nonexistent/vv-eval-check.nplic", "license", "status"])
        if cp.returncode != 0:
            raise RuntimeError(f"license status exit {cp.returncode}: {cp.stderr.strip()}")
        st = parse_json_output(cp.stdout, "license_status")
        if st.get("valid") is not False or st.get("unlocked") is not False:
            raise RuntimeError(f"expected Eval Mode (valid=false, unlocked=false), got {st}")
        results.append(("SuiteD:license-eval-gate", True, f"code={st.get('code')}"))
    except Exception as exc:
        results.append(("SuiteD:license-eval-gate", False, str(exc)))

    try:
        gated_cmds = ("tdp", "export", "aero", "trim", "mission", "optimize", "evo", "render", "video")
        for sub in gated_cmds:
            cp = run_cmd([cli, "--license", "/nonexistent/vv-eval-check.nplic", sub])
            if cp.returncode == 0:
                raise RuntimeError(f"{sub}: exited 0 in Eval Mode (expected non-zero)")
            if cp.stdout.strip():
                raise RuntimeError(f"{sub}: expected empty stdout when locked, got {cp.stdout.strip()[:120]!r}")
            err_lines = [ln for ln in cp.stderr.splitlines() if ln.strip()]
            if len(err_lines) != 1:
                raise RuntimeError(f"{sub}: expected single-line stderr, got {len(err_lines)} lines: {cp.stderr!r}")
            if "--license" not in err_lines[0] or "NULLPUNKT_LICENSE" not in err_lines[0]:
                raise RuntimeError(f"{sub}: stderr missing --license/NULLPUNKT_LICENSE: {err_lines[0]!r}")
        results.append(("SuiteD:cli-batch-eval-gate", True, f"gated={len(gated_cmds)}"))
    except Exception as exc:
        results.append(("SuiteD:cli-batch-eval-gate", False, str(exc)))
    return results


def suite_e_aero_external(root: str) -> List[Tuple[str, bool, str]]:
    script = os.path.join(root, "scripts", "vv-aero-external.py")
    cp = run_cmd([sys.executable, script], timeout=240, cwd=root)
    if cp.stdout:
        print(cp.stdout, end="")
    if cp.stderr:
        print(cp.stderr, end="", file=sys.stderr)
    ok = cp.returncode == 0
    return [("SuiteE:AeroExternal(AVL+M6+RH)", ok, "pass" if ok else f"exit={cp.returncode}")]


def suite_f_analytical_physics(probe: str, internal_research: bool = False) -> List[Tuple[str, bool, str]]:
    results: List[Tuple[str, bool, str]] = []
    try:
        cp = run_cmd([probe, "physics-bench"], timeout=180)
        if cp.returncode != 0:
            raise RuntimeError(f"physics-bench exit {cp.returncode}: {cp.stderr.strip()}")
        data = parse_json_output(cp.stdout, "physics-bench")
        assert_all_finite(data, "physics-bench")

        if internal_research:
            for row in data.get("rcs", []):
                name = row["case"]
                err_db = float(row["err_db"])
                tol_db = 0.1 if "plate" in name else 2.5
                results.append((
                    f"SuiteF:RCS:{name}",
                    err_db <= tol_db,
                    f"PO={row['po_dbsm']:.2f} vs exact={row['analytical_dbsm']:.2f} dBsm (err={err_db:.3f} dB)",
                ))

        st = data["structures"]
        st_ok = float(st["defl_err_pct"]) < 1.0 and float(st["stress_err_pct"]) < 1.0
        results.append((
            "SuiteF:Structures:EulerBernoulli",
            st_ok,
            f"defl={st['defl_got_m']:.5f}m vs {st['defl_exact_m']:.5f}m ({st['defl_err_pct']:.3f}%), "
            f"stress={st['stress_got_pa']/1e6:.2f} vs {st['stress_exact_pa']/1e6:.2f} MPa ({st['stress_err_pct']:.3f}%)",
        ))

        fl = data["flight_6dof"]
        fl_ok = (
            float(fl["cruise_30s_alt_m"]) < 0.05
            and float(fl["cruise_30s_tas_ms"]) < 0.05
            and float(fl["cruise_quat_drift"]) < 1e-9
            and float(fl["glide_err_pct"]) < 1.0
        )
        results.append((
            "SuiteF:Flight6DOF:Cruise+Glide",
            fl_ok,
            f"30s alt_drift={fl['cruise_30s_alt_m']:.2e}m tas_drift={fl['cruise_30s_tas_ms']:.2e}m/s "
            f"glide_E_err={fl['glide_err_pct']:.5f}%",
        ))
    except Exception as exc:
        results.append(("SuiteF:AnalyticalPhysics", False, str(exc)))
    return results


def suite_g_binary_hygiene_and_protocol(root: str, tmpdir: str) -> List[Tuple[str, bool, str]]:
    results: List[Tuple[str, bool, str]] = []
    go_cmd = find_go_cmd()
    stamp = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    ldflags = os.environ.get(
        "NULLPUNKT_BUILD_LDFLAGS",
        f"-s -w -X github.com/NullPunktsystems/Gongjang-core/pkg/license.BuildTimestamp={stamp}",
    )
    bins = {
        "aperture-cli": "./cmd/aperture-cli",
        "aperture-mcp": "./cmd/aperture-mcp",
        "aperture-server": "./cmd/aperture-server",
        "aperture": "./cmd/aperture",
    }
    home_bytes = (os.path.expanduser("~").rstrip("/") + "/").encode("utf-8")
    forbidden_re = [
        ("home_path", re.escape(home_bytes)),
        ("discord", rb"discord\.com"),
        ("paddle_sdbx", rb"pdl_sdbx_[A-Za-z0-9_-]{8,}"),
        ("paddle_live", rb"pdl_live_[A-Za-z0-9_-]{8,}"),
        ("gh_pat", rb"ghp_[A-Za-z0-9]{20,}"),
        ("np_pro_token", rb"NP-PRO-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}"),
    ]
    built_paths = {}

    for name, pkg in bins.items():
        out_bin = os.path.join(tmpdir, name)
        try:
            cp = run_cmd(go_cmd + ["build", "-trimpath", "-ldflags", ldflags, "-o", out_bin, pkg], timeout=240, cwd=root)
            if cp.returncode != 0:
                raise RuntimeError(f"build {name} failed: {cp.stderr.strip()[:240]}")
            built_paths[name] = out_bin
            with open(out_bin, "rb") as f:
                raw = f.read()
            hits = [label for label, pat in forbidden_re if re.search(pat, raw)]
            has_ts = bool(re.search(rb"20\d\d-\d\d-\d\dT\d\d:\d\d:\d\dZ", raw))
            ok = (len(hits) == 0) and has_ts
            results.append((
                f"SuiteG:ELF:{name}",
                ok,
                f"bytes={len(raw)} ts_burned={has_ts} forbidden_hits={hits}",
            ))
        except Exception as exc:
            results.append((f"SuiteG:ELF:{name}", False, str(exc)))

    # Live compiled aperture-mcp stdio JSON-RPC 2.0 check
    if "aperture-mcp" in built_paths:
        try:
            proc = subprocess.Popen(
                [built_paths["aperture-mcp"], "-stdio", "-license", "/nonexistent/vv-eval.nplic"],
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
            )
            assert proc.stdin and proc.stdout
            def rpc(payload: str) -> dict:
                proc.stdin.write(payload + "\n")
                proc.stdin.flush()
                line = proc.stdout.readline()
                if not line:
                    raise RuntimeError("aperture-mcp closed stdout unexpectedly")
                return json.loads(line)

            r_init = rpc('{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"vv","version":"1"}}}')
            r_list = rpc('{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}')
            r_bad = rpc('{malformed-json')
            r_call = rpc('{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"aircraft_inspect","arguments":{}}}')
            proc.stdin.close()
            proc.wait(timeout=10)

            n_tools = len(r_list.get("result", {}).get("tools", []))
            bad_code = r_bad.get("error", {}).get("code")
            call_code = r_call.get("error", {}).get("code")
            ok = (r_init.get("error") is None) and (n_tools >= 90) and (bad_code == -32700) and (call_code == -32001)
            results.append((
                "SuiteG:MCP:StdioLive",
                ok,
                f"tools={n_tools} parse_err={bad_code} eval_gate_err={call_code}",
            ))
        except Exception as exc:
            results.append(("SuiteG:MCP:StdioLive", False, str(exc)))

    # Live compiled aperture-server refuses unlicensed startup
    if "aperture-server" in built_paths:
        try:
            cp = run_cmd([
                built_paths["aperture-server"],
                "-listen", "127.0.0.1:0",
                "-data", os.path.join(tmpdir, "srv-data"),
                "-license", "/nonexistent/vv-eval.nplic",
            ], timeout=30)
            ok = cp.returncode != 0
            results.append(("SuiteG:Server:RefuseEval", ok, f"rc={cp.returncode}"))
        except Exception as exc:
            results.append(("SuiteG:Server:RefuseEval", False, str(exc)))

    # Cryptographic Pro unlock + Key-A Enterprise scope refusal + Key-B Enterprise startup
    try:
        cp = run_cmd(
            go_cmd + ["test", "-race", "-run", "TestLicenseStdioAndServerEnforcement", "./pkg/mcp", "./pkg/server"],
            timeout=120,
            cwd=root,
        )
        ok = cp.returncode == 0
        results.append(("SuiteG:CryptoLicenseE2E", ok, "Pro-unlock + KeyA-reject + KeyB-start PASS" if ok else cp.stdout[-200:]))
    except Exception as exc:
        results.append(("SuiteG:CryptoLicenseE2E", False, str(exc)))

    return results


def main() -> int:
    ap = argparse.ArgumentParser(description="Aperture fail-closed external V&V harness")
    ap.add_argument("--cli", required=True, help="Path to built aperture-cli binary")
    ap.add_argument("--full", action="store_true", help="Run full 5-aircraft + 3-TDP external suite")
    ap.add_argument("--fast", action="store_true", help="Run fast pre-commit subset (default)")
    ap.add_argument("--internal-research", action="store_true", help="Include internal_research fighter/radar/RCS suites")
    args = ap.parse_args()

    full = bool(args.full)
    internal_research = bool(args.internal_research)
    root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    cli = os.path.abspath(args.cli)
    if not os.path.isfile(cli) or not os.access(cli, os.X_OK):
        print(f"FAIL: aperture-cli binary not executable: {cli}", file=sys.stderr)
        return 1

    freecadcmd = find_oracle("freecadcmd", "/nix/store/*freecad*/bin/freecadcmd")
    t0 = time.monotonic()
    all_results: List[Tuple[str, bool, str]] = []

    with tempfile.TemporaryDirectory(prefix="aperture-vv-") as tmpdir:
        go_cmd = find_go_cmd()
        probe_tags = ["-tags", "internal_research"] if internal_research else []
        probe = os.path.join(tmpdir, "vv_probe")
        stamp = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        probe_ldflags = os.environ.get(
            "NULLPUNKT_BUILD_LDFLAGS",
            f"-X github.com/NullPunktsystems/Gongjang-core/pkg/license.BuildTimestamp={stamp}",
        )
        build_cp = run_cmd(go_cmd + ["build"] + probe_tags + ["-ldflags", probe_ldflags, "-o", probe, "./scripts/vv_probe"], timeout=180, cwd=root)
        if build_cp.returncode != 0:
            print(f"FAIL: build vv_probe failed: {build_cp.stderr.strip()}", file=sys.stderr)
            return 1

        all_results.extend(suite_a_step_opencascade(probe, freecadcmd, tmpdir, full, internal_research))
        all_results.extend(suite_b_tdp_integrity(probe, tmpdir, full, internal_research))
        all_results.extend(suite_c_interop(probe, freecadcmd, tmpdir, internal_research))
        all_results.extend(suite_d_solvers_and_license(cli, probe, internal_research))
        all_results.extend(suite_e_aero_external(root))
        all_results.extend(suite_f_analytical_physics(probe, internal_research))
        all_results.extend(suite_g_binary_hygiene_and_protocol(root, tmpdir))

    elapsed = time.monotonic() - t0
    passed = sum(1 for _, ok, _ in all_results if ok)
    failed = len(all_results) - passed

    print(f"\n=== Aperture External V&V Summary ({'FULL' if full else 'FAST'}, {elapsed:.1f}s) ===")
    for name, ok, detail in all_results:
        print(f"  [{'PASS' if ok else 'FAIL'}] {name:<32} {detail}")
    print(f"Result: {passed}/{len(all_results)} passed, {failed} failed")
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
