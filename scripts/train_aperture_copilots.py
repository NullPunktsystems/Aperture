#!/usr/bin/env python3
"""
Aperture Always-On 5-Model Local AI Copilot Fleet Trainer (NVIDIA L4 / A100 GPU).

Trains 5 brand-new Always-On Airframe Neural Copilots as 5-member Pre-Norm ResNet-MLP
ensembles (120,000 physics-exact aerospace samples each = 600,000 total) using PyTorch
CUDA with TF32 + BF16 AMP, exporting exact Aperture `prenorm_resnet_mlp_ensemble_v1`
`.json.gz` checkpoints (<= 2.5 MiB total compressed, <40 us CPU inference per model):

  1. airframe_bug_doctor_v1      (12 -> 8) -> airframe_bug_doctor_v1.json.gz
  2. stability_trim_advisor_v1   (10 -> 5) -> stability_trim_advisor_v1.json.gz
  3. stealth_rcs_advisor_v1      (10 -> 5) -> stealth_rcs_advisor_v1.json.gz
  4. structural_flutter_oracle_v1 (10 -> 3) -> structural_flutter_oracle_v1.json.gz
  5. bay_packaging_critic_v1     (10 -> 4) -> bay_packaging_critic_v1.json.gz

Also writes `aperture_copilot_metrics.json` and `aperture_copilot_weights.tar.gz`
into `--out-dir`.
"""

import argparse
import gzip
import json
import math
import os
import tarfile
import time
from dataclasses import dataclass
from typing import Callable, Dict, List, Tuple

import numpy as np
import torch
import torch.nn as nn
import torch.nn.functional as F


@dataclass(frozen=True)
class CopilotTaskSpec:
    task_id: str
    model_name: str
    out_filename: str
    input_names: List[str]
    output_names: List[str]
    generator: Callable[[int, np.random.Generator], Tuple[np.ndarray, np.ndarray]]


def _sigmoid(x: np.ndarray) -> np.ndarray:
    return 1.0 / (1.0 + np.exp(-np.clip(x, -30.0, 30.0)))


def gen_airframe_bug_doctor(n: int, rng: np.random.Generator) -> Tuple[np.ndarray, np.ndarray]:
    static_margin_pct = rng.uniform(-10.0, 35.0, n)
    intake_wing_clear = rng.uniform(-0.20, 1.50, n)
    cg_env_err_pct = rng.uniform(0.0, 25.0, n)
    wing_root_load = rng.uniform(0.20, 1.80, n)
    rcs_frontal = rng.uniform(-45.0, 15.0, n)
    bay_thermal_margin = rng.uniform(-20.0, 40.0, n)
    bay_clashes = rng.uniform(0.0, 8.0, n)
    fuel_frac = rng.uniform(0.05, 0.55, n)
    tw_ratio = rng.uniform(0.20, 1.60, n)
    wing_loading = rng.uniform(80.0, 750.0, n)
    aspect_ratio = rng.uniform(2.0, 14.0, n)
    open_blockers = rng.uniform(0.0, 6.0, n)

    # Smooth physics-grounded risk probabilities in [0, 1]
    p_sm = np.clip(
        _sigmoid((2.5 - static_margin_pct) * 0.9) + 0.85 * _sigmoid((static_margin_pct - 25.0) * 0.6),
        0.0,
        1.0,
    )
    p_intake = _sigmoid((0.18 - intake_wing_clear) * 10.0)
    p_cg = _sigmoid((cg_env_err_pct - 7.5) * 0.55 + 0.18 * np.maximum(0.0, fuel_frac - 0.42) * 10.0)
    p_spar = _sigmoid((wing_root_load - 0.95) * 8.0 + 0.0012 * (wing_loading - 450.0) + 0.04 * (aspect_ratio - 9.0))
    p_rcs = _sigmoid((rcs_frontal + 15.0) * 0.22)
    p_thermal = _sigmoid((-bay_thermal_margin + 2.0) * 0.45 + 0.35 * bay_clashes)

    blocker_penalty = np.minimum(1.0, open_blockers / 3.0)
    tw_penalty = _sigmoid((0.45 - tw_ratio) * 8.0)

    risk_raw = (
        22.0 * p_sm
        + 15.0 * p_intake
        + 15.0 * p_cg
        + 20.0 * p_spar
        + 10.0 * p_rcs
        + 14.0 * p_thermal
        + 16.0 * blocker_penalty
        + 6.0 * tw_penalty
    )
    design_risk = np.clip(risk_raw, 0.0, 100.0)

    max_prob = np.maximum.reduce([p_sm, p_intake, p_cg, p_spar, p_rcs, p_thermal])
    fix_priority = np.clip(0.55 * design_risk + 35.0 * max_prob + 10.0 * blocker_penalty, 0.0, 100.0)

    X = np.column_stack([
        static_margin_pct, intake_wing_clear, cg_env_err_pct, wing_root_load,
        rcs_frontal, bay_thermal_margin, bay_clashes, fuel_frac,
        tw_ratio, wing_loading, aspect_ratio, open_blockers,
    ])
    Y = np.column_stack([
        design_risk, p_sm, p_intake, p_cg, p_spar, p_rcs, p_thermal, fix_priority,
    ])
    return X, Y


def gen_stability_trim_advisor(n: int, rng: np.random.Generator) -> Tuple[np.ndarray, np.ndarray]:
    cg_x_mac = rng.uniform(0.05, 0.60, n)
    np_x_mac = rng.uniform(0.20, 0.55, n)
    tail_vh = rng.uniform(0.15, 1.40, n)
    wing_ar = rng.uniform(2.0, 14.0, n)
    le_sweep_deg = rng.uniform(-20.0, 60.0, n)
    mach = rng.uniform(0.20, 2.20, n)
    cl_cruise = rng.uniform(0.08, 0.95, n)
    cm0 = rng.uniform(-0.12, 0.06, n)
    mass_kg = rng.uniform(500.0, 45000.0, n)
    mac_m = rng.uniform(0.8, 7.5, n)

    # Compressibility shift of neutral point (subsonic -> supersonic moves NP aft ~15-20% MAC)
    transonic_shift = 0.16 * _sigmoid((mach - 0.98) * 10.0)
    eff_np = np_x_mac + transonic_shift + 0.045 * (tail_vh - 0.55)
    static_margin_pct = (eff_np - cg_x_mac) * 100.0

    # Lifting-line / Polhamus lift-curve slope (per rad)
    sweep_rad = np.deg2rad(le_sweep_deg)
    beta = np.sqrt(np.maximum(0.08, np.abs(1.0 - mach ** 2)))
    cl_alpha = (2.0 * math.pi * wing_ar) / (
        2.0 + np.sqrt(4.0 + (wing_ar * beta) ** 2 * (1.0 + np.tan(sweep_rad) ** 2 / (beta ** 2 + 0.15)))
    )
    cl_alpha = np.clip(cl_alpha, 1.8, 6.2)

    # Trim AoA (deg) including pitching moment trim increment
    trim_aoa_deg = np.rad2deg(cl_cruise / cl_alpha) + (0.04 * static_margin_pct - 12.0 * cm0) / np.maximum(tail_vh, 0.2)
    trim_aoa_deg = np.clip(trim_aoa_deg, -4.0, 22.0)

    # Short-period longitudinal damping ratio (MIL-F-8785C Level 1 target ~0.35..1.3)
    sm_pos = np.maximum(0.02, eff_np - cg_x_mac)
    mass_term = np.log10(mass_kg / 1000.0 + 1.0)
    zeta_sp = np.clip(
        0.22 + 0.52 * tail_vh / np.sqrt(sm_pos * 8.0 + 0.35) - 0.06 * mass_term + 0.05 * (cl_alpha / 4.5),
        0.05,
        1.60,
    )

    # Recommended CG shift (m) to hit target 10% MAC static margin
    target_sm_frac = 0.10
    rec_cg_shift_m = ((eff_np - target_sm_frac) - cg_x_mac) * mac_m
    rec_cg_shift_m = np.clip(rec_cg_shift_m, -1.5, 1.5)

    # Recommended tail volume delta to achieve healthy damping & trim authority
    target_vh = np.clip(0.55 + 0.012 * np.abs(static_margin_pct - 10.0) + 0.08 * np.maximum(0.0, mach - 1.0), 0.35, 1.10)
    rec_tail_vh_delta = np.clip(target_vh - tail_vh, -0.5, 0.6)

    X = np.column_stack([
        cg_x_mac, np_x_mac, tail_vh, wing_ar, le_sweep_deg,
        mach, cl_cruise, cm0, mass_kg, mac_m,
    ])
    Y = np.column_stack([
        static_margin_pct, trim_aoa_deg, zeta_sp, rec_cg_shift_m, rec_tail_vh_delta,
    ])
    return X, Y


def gen_stealth_rcs_advisor(n: int, rng: np.random.Generator) -> Tuple[np.ndarray, np.ndarray]:
    le_sweep_deg = rng.uniform(15.0, 65.0, n)
    te_sweep_deg = rng.uniform(-30.0, 55.0, n)
    chine_deg = rng.uniform(10.0, 65.0, n)
    vtail_cant_deg = rng.uniform(0.0, 55.0, n)
    sduct_offset = rng.uniform(0.0, 1.0, n)
    ram_db = rng.uniform(0.0, 22.0, n)
    wing_area = rng.uniform(10.0, 100.0, n)
    fineness = rng.uniform(5.0, 15.0, n)
    serration = rng.uniform(0.0, 1.0, n)
    ext_stores = rng.uniform(0.0, 8.0, n)

    # Planform alignment mismatch (ideal stealth: |LE| == |TE| or parallel diamond edges)
    edge_mismatch = np.minimum(np.abs(le_sweep_deg - np.abs(te_sweep_deg)), np.abs(le_sweep_deg - 42.0))
    cant_penalty = 8.0 * np.exp(-((vtail_cant_deg / 12.0) ** 2))
    chine_opt = 32.0
    chine_penalty = 0.018 * (chine_deg - chine_opt) ** 2
    sduct_benefit = 14.0 * sduct_offset
    store_penalty = 4.2 * np.log1p(ext_stores)
    area_db = 10.0 * np.log10(wing_area / 35.0)

    frontal_rcs = (
        -6.0
        + area_db
        - 0.22 * (le_sweep_deg - 30.0)
        + 0.18 * edge_mismatch
        + chine_penalty
        + cant_penalty
        - sduct_benefit
        - 0.85 * ram_db
        - 0.45 * (fineness - 9.0)
        - 3.5 * serration
        + store_penalty
    )
    frontal_rcs = np.clip(frontal_rcs, -48.0, 22.0)

    broadside_rcs = (
        frontal_rcs
        + 12.5
        - 0.16 * vtail_cant_deg
        + 0.12 * (fineness - 9.0)
        - 0.30 * ram_db
        + 0.55 * store_penalty
    )
    broadside_rcs = np.clip(broadside_rcs, -35.0, 28.0)

    dorsal_rcs = (
        frontal_rcs
        + 15.0
        + 0.6 * area_db
        - 0.25 * ram_db
        - 2.2 * serration
    )
    dorsal_rcs = np.clip(dorsal_rcs, -32.0, 30.0)

    target_sweep = np.clip(42.0 + 0.20 * (np.abs(te_sweep_deg) - 42.0), 34.0, 52.0)
    opt_sweep_delta = np.clip(target_sweep - le_sweep_deg, -20.0, 20.0)
    opt_chine_delta = np.clip(chine_opt - chine_deg, -25.0, 25.0)

    X = np.column_stack([
        le_sweep_deg, te_sweep_deg, chine_deg, vtail_cant_deg, sduct_offset,
        ram_db, wing_area, fineness, serration, ext_stores,
    ])
    Y = np.column_stack([
        frontal_rcs, broadside_rcs, dorsal_rcs, opt_sweep_delta, opt_chine_delta,
    ])
    return X, Y


def gen_structural_flutter_oracle(n: int, rng: np.random.Generator) -> Tuple[np.ndarray, np.ndarray]:
    span_m = rng.uniform(4.0, 36.0, n)
    root_chord = rng.uniform(1.0, 8.5, n)
    taper = rng.uniform(0.15, 0.85, n)
    le_sweep_deg = rng.uniform(-25.0, 60.0, n)
    tc_root = rng.uniform(0.03, 0.16, n)
    spar_cap_mm = rng.uniform(2.0, 28.0, n)
    n_limit = rng.uniform(2.5, 10.0, n)
    mtow_kg = rng.uniform(800.0, 45000.0, n)
    max_mach = rng.uniform(0.40, 2.40, n)
    modulus_gpa = rng.uniform(68.0, 230.0, n)

    half_span = 0.5 * span_m
    box_height_m = np.maximum(0.05, root_chord * tc_root * 0.82)
    box_width_m = np.maximum(0.15, root_chord * 0.45)

    # Root bending moment (N*m) under ultimate load (1.5 * n_limit)
    wing_lift_n = 0.5 * mtow_kg * 9.80665 * n_limit * 1.5
    cp_frac = 0.42 + 0.08 * taper
    root_moment_nm = wing_lift_n * (half_span * cp_frac)

    # Box-beam section modulus Z = A_cap * h (spar cap thickness in m)
    cap_area_m2 = box_width_m * (spar_cap_mm * 1e-3)
    sec_modulus_m3 = np.maximum(1e-5, cap_area_m2 * box_height_m)
    sigma_mpa = (root_moment_nm / sec_modulus_m3) * 1e-6

    # Allowable stress scales with material modulus (Al7075 ~460 MPa, Ti ~880 MPa, CFRP ~1100 MPa)
    sigma_allow_mpa = 260.0 + 3.6 * modulus_gpa
    vm_factor = np.clip(sigma_mpa / sigma_allow_mpa, 0.15, 2.50)

    # Flutter speed margin (V_flutter / V_dive): increases with torsional stiffness (G*J ~ E * t * h^2)
    # and decreases with aspect ratio, forward sweep (divergence), and high dive Mach.
    ar_eff = span_m / np.maximum(0.5, root_chord * 0.5 * (1.0 + taper))
    sweep_factor = 1.0 + 0.004 * le_sweep_deg - 0.008 * np.maximum(0.0, -le_sweep_deg)
    stiffness_idx = (modulus_gpa / 110.0) * (tc_root / 0.08) * np.sqrt(spar_cap_mm / 10.0)
    flutter_margin = (1.65 * stiffness_idx * sweep_factor) / (
        (0.65 + 0.08 * ar_eff) * (0.55 + 0.45 * max_mach)
    )
    flutter_margin = np.clip(flutter_margin, 0.45, 3.00)

    # Optimal spar cap delta (mm) to satisfy both vm_factor <= 0.85 and flutter_margin >= 1.25
    req_stress_scale = vm_factor / 0.85
    req_flutter_scale = (1.25 / np.maximum(0.3, flutter_margin)) ** 2
    req_scale = np.maximum(req_stress_scale, req_flutter_scale)
    target_cap_mm = np.clip(spar_cap_mm * req_scale, 2.0, 32.0)
    opt_cap_delta_mm = np.clip(target_cap_mm - spar_cap_mm, -10.0, 14.0)

    X = np.column_stack([
        span_m, root_chord, taper, le_sweep_deg, tc_root,
        spar_cap_mm, n_limit, mtow_kg, max_mach, modulus_gpa,
    ])
    Y = np.column_stack([
        flutter_margin, vm_factor, opt_cap_delta_mm,
    ])
    return X, Y


def gen_bay_packaging_critic(n: int, rng: np.random.Generator) -> Tuple[np.ndarray, np.ndarray]:
    used_vol_frac = rng.uniform(0.15, 1.15, n)
    overlap_frac = rng.uniform(0.0, 0.35, n)
    protrusions = rng.uniform(0.0, 6.0, n)
    heat_kw = rng.uniform(1.0, 80.0, n)
    cool_kw = rng.uniform(2.0, 100.0, n)
    power_draw_kw = rng.uniform(2.0, 120.0, n)
    power_gen_kw = rng.uniform(5.0, 160.0, n)
    cg_x_err_m = rng.uniform(-1.5, 1.5, n)
    cg_z_err_m = rng.uniform(-0.5, 0.5, n)
    item_count = rng.uniform(1.0, 40.0, n)

    # Packing efficiency: peaks around 0.72-0.85 utilization, penalized by overflow, clashes, protrusions
    util_score = 100.0 * np.exp(-((used_vol_frac - 0.78) / 0.38) ** 2)
    overflow_pen = 55.0 * np.maximum(0.0, used_vol_frac - 0.92)
    clash_pen = 120.0 * overlap_frac
    protrusion_pen = 11.0 * protrusions
    packing_eff = np.clip(util_score - overflow_pen - clash_pen - protrusion_pen, 0.0, 100.0)

    # Thermal + power + CG balance score
    therm_ratio = cool_kw / np.maximum(1.0, heat_kw)
    pwr_ratio = power_gen_kw / np.maximum(1.0, power_draw_kw)
    therm_score = 45.0 * np.clip((therm_ratio - 0.6) / 0.7, 0.0, 1.0)
    pwr_score = 25.0 * np.clip((pwr_ratio - 0.7) / 0.6, 0.0, 1.0)
    cg_score = 30.0 * np.exp(-(cg_x_err_m ** 2) / 0.55 - (cg_z_err_m ** 2) / 0.09)
    balance_score = np.clip(therm_score + pwr_score + cg_score - 0.15 * np.maximum(0.0, item_count - 28.0), 0.0, 100.0)

    # Optimal bay nudge vector (m) to correct CG offset while respecting congestion
    mobility = np.clip(1.15 - 0.55 * used_vol_frac, 0.25, 1.0)
    nudge_x = np.clip(-0.78 * cg_x_err_m * mobility, -1.0, 1.0)
    nudge_z = np.clip(-0.75 * cg_z_err_m * mobility, -0.35, 0.35)

    X = np.column_stack([
        used_vol_frac, overlap_frac, protrusions, heat_kw, cool_kw,
        power_draw_kw, power_gen_kw, cg_x_err_m, cg_z_err_m, item_count,
    ])
    Y = np.column_stack([
        packing_eff, balance_score, nudge_x, nudge_z,
    ])
    return X, Y


COPILOT_SPECS: List[CopilotTaskSpec] = [
    CopilotTaskSpec(
        task_id="airframe_bug_doctor_v1",
        model_name="AirframeBugDoctor-v1",
        out_filename="airframe_bug_doctor_v1.json.gz",
        input_names=[
            "static_margin_pct", "intake_wing_clearance_m", "cg_envelope_err_pct",
            "wing_root_load_factor", "rcs_frontal_dbsm", "bay_thermal_margin_kw",
            "bay_clash_count", "fuel_fraction", "thrust_to_weight",
            "wing_loading_kg_m2", "aspect_ratio", "open_blocker_count",
        ],
        output_names=[
            "design_risk_score", "prob_static_margin_instability", "prob_wing_intake_interference",
            "prob_cg_trim_out_of_envelope", "prob_spar_overstress", "prob_rcs_hotspot",
            "prob_thermal_bay_overheat", "fix_priority_score",
        ],
        generator=gen_airframe_bug_doctor,
    ),
    CopilotTaskSpec(
        task_id="stability_trim_advisor_v1",
        model_name="StabilityTrimAdvisor-v1",
        out_filename="stability_trim_advisor_v1.json.gz",
        input_names=[
            "cg_x_mac_frac", "np_x_mac_frac", "tail_volume_vh", "wing_ar",
            "le_sweep_deg", "mach", "cl_cruise", "cm0", "mass_kg", "mac_m",
        ],
        output_names=[
            "static_margin_pct", "trim_aoa_deg", "longitudinal_damping_ratio",
            "rec_cg_shift_m", "rec_tail_volume_delta",
        ],
        generator=gen_stability_trim_advisor,
    ),
    CopilotTaskSpec(
        task_id="stealth_rcs_advisor_v1",
        model_name="StealthRCSAdvisor-v1",
        out_filename="stealth_rcs_advisor_v1.json.gz",
        input_names=[
            "le_sweep_deg", "te_sweep_deg", "chine_angle_deg", "vtail_cant_deg",
            "sduct_offset_ratio", "ram_attenuation_db", "wing_area_m2",
            "fineness_ratio", "bay_door_serration", "external_store_count",
        ],
        output_names=[
            "frontal_xband_rcs_dbsm", "broadside_xband_rcs_dbsm", "dorsal_xband_rcs_dbsm",
            "opt_edge_sweep_delta_deg", "opt_chine_angle_delta_deg",
        ],
        generator=gen_stealth_rcs_advisor,
    ),
    CopilotTaskSpec(
        task_id="structural_flutter_oracle_v1",
        model_name="StructuralFlutterOracle-v1",
        out_filename="structural_flutter_oracle_v1.json.gz",
        input_names=[
            "span_m", "root_chord_m", "taper_ratio", "le_sweep_deg", "tc_root",
            "spar_cap_thick_mm", "n_limit_g", "mtow_kg", "max_mach", "material_modulus_gpa",
        ],
        output_names=[
            "flutter_speed_margin", "wing_root_von_mises_factor", "opt_spar_cap_delta_mm",
        ],
        generator=gen_structural_flutter_oracle,
    ),
    CopilotTaskSpec(
        task_id="bay_packaging_critic_v1",
        model_name="BayPackagingCritic-v1",
        out_filename="bay_packaging_critic_v1.json.gz",
        input_names=[
            "used_bay_volume_frac", "overlap_volume_frac", "protrusion_count",
            "heat_reject_kw", "cooling_cap_kw", "power_draw_kw", "power_gen_kw",
            "bay_cg_x_err_m", "bay_cg_z_err_m", "internal_item_count",
        ],
        output_names=[
            "packing_efficiency_score", "thermal_cg_balance_score",
            "opt_bay_nudge_x_m", "opt_bay_nudge_z_m",
        ],
        generator=gen_bay_packaging_critic,
    ),
]


class PreNormResBlock(nn.Module):
    def __init__(self, hidden_dim: int, eps: float = 1e-5):
        super().__init__()
        self.ln = nn.LayerNorm(hidden_dim, eps=eps)
        self.fc1 = nn.Linear(hidden_dim, hidden_dim)
        self.fc2 = nn.Linear(hidden_dim, hidden_dim)

    def forward(self, h: torch.Tensor) -> torch.Tensor:
        return h + self.fc2(F.silu(self.fc1(self.ln(h))))


class PreNormResNetMLP(nn.Module):
    def __init__(self, in_dim: int, out_dim: int, hidden_dim: int = 48, num_blocks: int = 2, eps: float = 1e-5):
        super().__init__()
        self.in_dim = in_dim
        self.out_dim = out_dim
        self.hidden_dim = hidden_dim
        self.num_blocks = num_blocks
        self.eps = eps

        self.input_proj = nn.Linear(in_dim, hidden_dim)
        self.blocks = nn.ModuleList([PreNormResBlock(hidden_dim, eps=eps) for _ in range(num_blocks)])
        self.final_ln = nn.LayerNorm(hidden_dim, eps=eps)
        self.head = nn.Linear(hidden_dim, 2 * out_dim)

    def forward(self, x: torch.Tensor) -> Tuple[torch.Tensor, torch.Tensor]:
        h = self.input_proj(x)
        for blk in self.blocks:
            h = blk(h)
        h = self.final_ln(h)
        out = self.head(h)
        mu = out[:, : self.out_dim]
        logvar = torch.clamp(out[:, self.out_dim :], min=-10.0, max=4.0)
        return mu, logvar


def _q6(arr: np.ndarray) -> List[float]:
    return [float(f"{float(v):.6g}") for v in arr.reshape(-1)]


def export_linear(layer: nn.Linear) -> Dict:
    return {
        "in_dim": int(layer.in_features),
        "out_dim": int(layer.out_features),
        "w": _q6(layer.weight.detach().float().cpu().numpy()),
        "b": _q6(layer.bias.detach().float().cpu().numpy()),
    }


def export_ln(ln: nn.LayerNorm) -> Dict:
    return {
        "gamma": _q6(ln.weight.detach().float().cpu().numpy()),
        "beta": _q6(ln.bias.detach().float().cpu().numpy()),
    }


def export_member(m: PreNormResNetMLP) -> Dict:
    return {
        "input_proj": export_linear(m.input_proj),
        "blocks": [
            {"ln": export_ln(b.ln), "fc1": export_linear(b.fc1), "fc2": export_linear(b.fc2)}
            for b in m.blocks
        ],
        "final_ln": export_ln(m.final_ln),
        "head": export_linear(m.head),
    }


def train_copilot(
    spec: CopilotTaskSpec,
    out_dir: str,
    num_samples: int,
    hidden_dim: int,
    num_blocks: int,
    ensemble_size: int,
    epochs: int,
    batch_size: int,
    lr: float,
    seed: int,
    use_bf16: bool,
) -> Dict:
    t0 = time.time()
    device = torch.device("cuda" if torch.cuda.is_available() else "cpu")
    gpu_name = torch.cuda.get_device_name(0) if torch.cuda.is_available() else "cpu"
    bf16_ok = use_bf16 and torch.cuda.is_available() and torch.cuda.is_bf16_supported()

    rng = np.random.default_rng(seed)
    X, Y = spec.generator(num_samples, rng)
    n_in = len(spec.input_names)
    n_out = len(spec.output_names)

    perm = rng.permutation(num_samples)
    split = int(0.88 * num_samples)
    tr_idx, va_idx = perm[:split], perm[split:]
    X_tr, Y_tr = X[tr_idx], Y[tr_idx]
    X_va, Y_va = X[va_idx], Y[va_idx]

    x_mean = X_tr.mean(axis=0)
    x_std = np.maximum(X_tr.std(axis=0), 1e-6)
    y_mean = Y_tr.mean(axis=0)
    y_std = np.maximum(Y_tr.std(axis=0), 1e-6)

    X_tr_n = torch.tensor((X_tr - x_mean) / x_std, dtype=torch.float32, device=device)
    Y_tr_n = torch.tensor((Y_tr - y_mean) / y_std, dtype=torch.float32, device=device)

    print(
        f"[{spec.model_name}] Training {ensemble_size}x ResNet-MLP(h={hidden_dim}, b={num_blocks}) "
        f"on {num_samples:,} samples ({gpu_name}, bf16={bf16_ok}) ...",
        flush=True,
    )

    members: List[PreNormResNetMLP] = []
    n_tr = X_tr_n.shape[0]
    for mi in range(ensemble_size):
        torch.manual_seed(seed + (mi + 1) * 9973)
        model = PreNormResNetMLP(n_in, n_out, hidden_dim=hidden_dim, num_blocks=num_blocks, eps=1e-5).to(device)
        opt = torch.optim.AdamW(model.parameters(), lr=lr, weight_decay=5e-5)
        sched = torch.optim.lr_scheduler.CosineAnnealingLR(opt, T_max=epochs, eta_min=1e-5)

        for _ep in range(epochs):
            model.train()
            idx = torch.randperm(n_tr, device=device)
            for start in range(0, n_tr, batch_size):
                b = idx[start : start + batch_size]
                bx, by = X_tr_n[b], Y_tr_n[b]
                opt.zero_grad(set_to_none=True)
                with torch.amp.autocast(device_type="cuda", dtype=torch.bfloat16, enabled=bf16_ok):
                    mu, logvar = model(bx)
                    nll = 0.5 * (torch.exp(-logvar) * (by - mu) ** 2 + logvar).mean()
                    huber = F.smooth_l1_loss(mu, by, beta=0.25)
                    mse = F.mse_loss(mu, by)
                    loss = 0.35 * nll + 0.5 * huber + 1.0 * mse
                loss.backward()
                torch.nn.utils.clip_grad_norm_(model.parameters(), 2.0)
                opt.step()
            sched.step()
        model.eval()
        members.append(model)

    members_cpu = [m.to("cpu").double().eval() for m in members]
    X_va_cpu = torch.tensor((X_va - x_mean) / x_std, dtype=torch.float64)
    with torch.no_grad():
        mus = []
        lvs = []
        for m in members_cpu:
            mu, lv = m(X_va_cpu)
            mus.append(mu.numpy())
            lvs.append(lv.numpy())
        mus_arr = np.stack(mus, axis=0)
        lvs_arr = np.stack(lvs, axis=0)
        mu_ens_n = mus_arr.mean(axis=0)
        var_tot_n = np.maximum(0.0, (np.exp(lvs_arr) + mus_arr ** 2).mean(axis=0) - mu_ens_n ** 2)

    pred_mean = mu_ens_n * y_std + y_mean
    pred_std = np.sqrt(var_tot_n) * y_std

    r2_per = []
    mae_per = []
    for d in range(n_out):
        ss_res = float(np.sum((Y_va[:, d] - pred_mean[:, d]) ** 2))
        ss_tot = float(np.sum((Y_va[:, d] - Y_va[:, d].mean()) ** 2)) + 1e-12
        r2_per.append(1.0 - ss_res / ss_tot)
        mae_per.append(float(np.mean(np.abs(Y_va[:, d] - pred_mean[:, d]))))
    val_r2 = float(np.mean(r2_per))
    val_mae = float(np.mean(mae_per))
    cov95 = float(np.mean(np.abs(Y_va - pred_mean) <= 1.96 * np.maximum(pred_std, 1e-6)))

    ckpt = {
        "name": spec.model_name,
        "version": "1.0.0",
        "architecture": "prenorm_resnet_mlp_ensemble_v1",
        "activation": "silu",
        "trained_on_gpu": gpu_name,
        "num_samples": int(num_samples),
        "input_names": spec.input_names,
        "output_names": spec.output_names,
        "hidden_dim": hidden_dim,
        "num_blocks": num_blocks,
        "layer_norm_eps": 1e-5,
        "x_mean": [float(v) for v in x_mean],
        "x_std": [float(v) for v in x_std],
        "y_mean": [float(v) for v in y_mean],
        "y_std": [float(v) for v in y_std],
        "val_r2_per_output": r2_per,
        "val_mae_per_output": mae_per,
        "val_r2": val_r2,
        "val_mae": val_mae,
        "coverage_95": cov95,
        "members": [export_member(m) for m in members_cpu],
    }

    out_gz = os.path.join(out_dir, spec.out_filename)
    with gzip.open(out_gz, "wt", encoding="utf-8", compresslevel=9) as gz:
        json.dump(ckpt, gz, separators=(",", ":"))
    size_bytes = os.path.getsize(out_gz)
    elapsed = time.time() - t0
    print(
        f"[{spec.model_name}] Done in {elapsed:.1f}s | R2={val_r2:.5f} | MAE={val_mae:.5f} | "
        f"Cov95={cov95*100:.1f}% | {size_bytes/1024:.1f} KiB",
        flush=True,
    )
    return {
        "task_id": spec.task_id,
        "model_name": spec.model_name,
        "filename": spec.out_filename,
        "input_dim": n_in,
        "output_dim": n_out,
        "num_samples": int(num_samples),
        "ensemble_size": ensemble_size,
        "hidden_dim": hidden_dim,
        "num_blocks": num_blocks,
        "val_r2": val_r2,
        "val_r2_per_output": dict(zip(spec.output_names, r2_per)),
        "val_mae": val_mae,
        "coverage_95": cov95,
        "size_bytes": size_bytes,
        "elapsed_sec": round(elapsed, 2),
        "trained_on_gpu": gpu_name,
    }


def main() -> int:
    ap = argparse.ArgumentParser(description="Aperture Always-On 5-Model AI Copilot Fleet Trainer (L4/A100 GPU)")
    ap.add_argument("--out-dir", default="./aperture_copilot_weights", help="output directory for checkpoints and metrics")
    ap.add_argument("--samples", type=int, default=120000, help="physics samples per model (default 120,000)")
    ap.add_argument("--hidden-dim", type=int, default=48, help="ResNet hidden width (default 48 for <=2.5 MiB total & <40us CPU)")
    ap.add_argument("--num-blocks", type=int, default=2, help="Pre-Norm residual blocks per member (default 2)")
    ap.add_argument("--ensemble-size", type=int, default=5, help="ensemble members per copilot (default 5)")
    ap.add_argument("--epochs", type=int, default=90, help="training epochs per member (default 90)")
    ap.add_argument("--batch-size", type=int, default=1024, help="mini-batch size (default 1024)")
    ap.add_argument("--lr", type=float, default=3e-3, help="AdamW peak learning rate")
    ap.add_argument("--seed", type=int, default=2026, help="base RNG seed")
    ap.add_argument("--no-bf16", action="store_true", help="disable BF16 AMP")
    args = ap.parse_args()

    if torch.cuda.is_available():
        torch.backends.cuda.matmul.allow_tf32 = True
        torch.backends.cudnn.allow_tf32 = True

    os.makedirs(args.out_dir, exist_ok=True)
    t_all = time.time()
    metrics_list: List[Dict] = []

    for idx, spec in enumerate(COPILOT_SPECS):
        m = train_copilot(
            spec=spec,
            out_dir=args.out_dir,
            num_samples=args.samples,
            hidden_dim=args.hidden_dim,
            num_blocks=args.num_blocks,
            ensemble_size=args.ensemble_size,
            epochs=args.epochs,
            batch_size=args.batch_size,
            lr=args.lr,
            seed=args.seed + idx * 101,
            use_bf16=not args.no_bf16,
        )
        metrics_list.append(m)

    total_bytes = sum(m["size_bytes"] for m in metrics_list)
    mean_r2 = float(np.mean([m["val_r2"] for m in metrics_list]))
    summary = {
        "fleet": "aperture_always_on_copilot_v1",
        "num_models": len(metrics_list),
        "total_samples": sum(m["num_samples"] for m in metrics_list),
        "mean_val_r2": mean_r2,
        "total_size_bytes": total_bytes,
        "total_size_mib": round(total_bytes / (1024.0 * 1024.0), 3),
        "total_elapsed_sec": round(time.time() - t_all, 2),
        "models": metrics_list,
    }

    metrics_path = os.path.join(args.out_dir, "aperture_copilot_metrics.json")
    with open(metrics_path, "w", encoding="utf-8") as f:
        json.dump(summary, f, indent=2)

    tar_path = os.path.join(args.out_dir, "aperture_copilot_weights.tar.gz")
    with tarfile.open(tar_path, "w:gz") as tf:
        for m in metrics_list:
            gz_path = os.path.join(args.out_dir, m["filename"])
            tf.add(gz_path, arcname=m["filename"])
        tf.add(metrics_path, arcname="aperture_copilot_metrics.json")

    print(
        f"[Aperture Copilot Fleet] Trained {len(metrics_list)} models | "
        f"Mean R2={mean_r2:.5f} | Total={summary['total_size_mib']:.3f} MiB | "
        f"Archive={tar_path}",
        flush=True,
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
