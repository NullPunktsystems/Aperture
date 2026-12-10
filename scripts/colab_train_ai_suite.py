#!/usr/bin/env python3
"""
Aperture Multi-Physics Embedded AI Suite Trainer for Google Colab H100 / A100 / L4 GPUs.

Trains multi-seed Pre-Norm ResNet-MLP Deep Ensembles (default 3 members, HiddenDim=160,
NumBlocks=3, LayerNorm eps=1e-5, SiLU, Residual Skips, Final LayerNorm, Heteroscedastic
Gaussian NLL + Huber + MSE loss, AdamW + CosineAnnealingLR, bf16 autocast on Ampere/Hopper
GPUs with FP32 parity export) matching `pkg/evo/neural/resnet.go` to <1e-5 parity.

Supported tasks (auto-discovered from --data-dir when --task=all):
  - stealth_rcs        (12 -> 5)  -> stealth_rcs_v1.json.gz
  - propulsion_cycle   (10 -> 6)  -> propulsion_cycle_v1.json.gz
  - fbw_autotuner      (14 -> 10) -> fbw_autotuner_v1.json.gz
  - structures_flutter (12 -> 5)  -> structures_flutter_v1.json.gz
  - inverse_designer   (8  -> 12) -> inverse_designer_v1.json.gz
  - airfoil            (12 -> 6)  -> airfoil_surrogate_v1.json.gz
  - fighter_wing       (10 -> 7)  -> fighter_wing_surrogate_v1.json.gz

Drop exported `*_v1.json.gz` files directly into `pkg/evo/neural/weights/` — Go's
`//go:embed weights/*.json.gz` automatically embeds them into Aperture with zero code changes!
"""

import argparse
import csv
import gzip
import json
import os
import time
from dataclasses import dataclass
from typing import Dict, List, Optional, Tuple

import numpy as np
import torch
import torch.nn as nn
import torch.nn.functional as F


@dataclass(frozen=True)
class TaskSchema:
    task_id: str
    model_name: str
    out_filename: str
    input_names: List[str]
    output_names: List[str]


TASK_SCHEMAS: Dict[str, TaskSchema] = {
    "stealth_rcs": TaskSchema(
        task_id="stealth_rcs",
        model_name="StealthRCS-v1",
        out_filename="stealth_rcs_v1.json.gz",
        input_names=[
            "chine_angle_deg", "fineness", "le_sweep_deg", "te_sweep_deg",
            "vtail_cant_deg", "sduct_offset", "wing_area_m2", "span_m",
            "freq_band_idx", "ram_class_idx", "bay_door_state", "aspect_ratio",
        ],
        output_names=[
            "frontal_rcs_dbsm", "beam_rcs_dbsm", "rear_rcs_dbsm", "planform_score", "mean_360_dbsm",
        ],
    ),
    "propulsion_cycle": TaskSchema(
        task_id="propulsion_cycle",
        model_name="PropulsionCycle-v1",
        out_filename="propulsion_cycle_v1.json.gz",
        input_names=[
            "mach", "alt_km", "opr", "bpr", "tit_k",
            "ab_far", "nozzle_eff", "intake_rec", "mass_flow", "throttle",
        ],
        output_names=[
            "dry_thrust_kn", "ab_thrust_kn", "tsfc_dry", "tsfc_ab", "mwir_w_sr", "lwir_w_sr",
        ],
    ),
    "fbw_autotuner": TaskSchema(
        task_id="fbw_autotuner",
        model_name="FBWAutotuner-v1",
        out_filename="fbw_autotuner_v1.json.gz",
        input_names=[
            "mass_kg", "span_m", "mac_m", "sref_m2", "cg_pct_mac",
            "le_sweep_deg", "cl_alpha", "cm_alpha", "cn_beta", "vtail_arm_m",
            "ixx", "iyy", "izz", "mach",
        ],
        output_names=[
            "sp_zeta", "sp_wn", "dr_zeta", "dr_wn", "phugoid_zeta",
            "opt_kp_pitch", "opt_kd_pitch", "opt_yaw_damper_kr", "opt_roll_kp", "opt_aoa_limit_deg",
        ],
    ),
    "structures_flutter": TaskSchema(
        task_id="structures_flutter",
        model_name="StructuresFlutter-v1",
        out_filename="structures_flutter_v1.json.gz",
        input_names=[
            "span_m", "root_chord_m", "tip_chord_m", "le_sweep_deg",
            "tc_root", "tc_tip", "front_spar", "rear_spar",
            "n_limit_pos", "material_idx", "mass_kg", "mach",
        ],
        output_names=[
            "wingbox_mass_kg", "root_margin_sf", "tip_deflection_m", "flutter_q_kpa", "divergence_q_kpa",
        ],
    ),
    "inverse_designer": TaskSchema(
        task_id="inverse_designer",
        model_name="InverseDesigner-v1",
        out_filename="inverse_designer_v1.json.gz",
        input_names=[
            "cruise_mach", "range_km", "target_frontal_rcs_dbsm", "max_g",
            "payload_kg", "runway_m", "config_type_id", "service_ceiling_km",
        ],
        output_names=[
            "length_m", "span_m", "sref_m2", "le_sweep_deg", "taper", "tc_root",
            "vtail_cant_deg", "canard_frac", "fineness", "thrust_total_kn", "bpr", "cg_pct_mac",
        ],
    ),
    "airfoil": TaskSchema(
        task_id="airfoil",
        model_name="AirfoilSurrogate-v1",
        out_filename="airfoil_surrogate_v1.json.gz",
        input_names=[
            "u0", "u1", "u2", "u3", "l0", "l1", "l2", "l3",
            "mach", "log10_re", "alpha_deg", "te_gap",
        ],
        output_names=["Cl", "Cd", "Cm", "L_D", "Mdd", "tc"],
    ),
    "fighter_wing": TaskSchema(
        task_id="fighter_wing",
        model_name="FighterWingStealthSurrogate-v1",
        out_filename="fighter_wing_surrogate_v1.json.gz",
        input_names=[
            "span_m", "root_chord_m", "tip_chord_m", "sweep_deg", "dihedral_deg",
            "twist_deg", "tc_ratio", "tail_cant_deg", "mach", "alpha_deg",
        ],
        output_names=["CL", "CDi", "CD0", "CDw", "Cm_alpha", "FrontalRCS_dBsm", "WingMassKg"],
    ),
}


class PreNormResBlock(nn.Module):
    def __init__(self, hidden_dim: int, eps: float = 1e-5):
        super().__init__()
        self.ln = nn.LayerNorm(hidden_dim, eps=eps)
        self.fc1 = nn.Linear(hidden_dim, hidden_dim)
        self.fc2 = nn.Linear(hidden_dim, hidden_dim)

    def forward(self, h: torch.Tensor) -> torch.Tensor:
        return h + self.fc2(F.silu(self.fc1(self.ln(h))))


class PreNormResNetMLP(nn.Module):
    def __init__(self, in_dim: int, out_dim: int, hidden_dim: int = 160, num_blocks: int = 3, eps: float = 1e-5):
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


def export_linear(layer: nn.Linear) -> Dict:
    return {
        "in_dim": int(layer.in_features),
        "out_dim": int(layer.out_features),
        "w": [float(v) for v in layer.weight.detach().float().cpu().numpy().reshape(-1)],
        "b": [float(v) for v in layer.bias.detach().float().cpu().numpy().reshape(-1)],
    }


def export_ln(ln: nn.LayerNorm) -> Dict:
    return {
        "gamma": [float(v) for v in ln.weight.detach().float().cpu().numpy().reshape(-1)],
        "beta": [float(v) for v in ln.bias.detach().float().cpu().numpy().reshape(-1)],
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


def load_dataset(path: str, schema: TaskSchema) -> Tuple[np.ndarray, np.ndarray]:
    n_in = len(schema.input_names)
    n_out = len(schema.output_names)
    xs: List[List[float]] = []
    ys: List[List[float]] = []

    if path.endswith(".jsonl") or path.endswith(".jsonl.gz"):
        opener = gzip.open if path.endswith(".gz") else open
        with opener(path, "rt", encoding="utf-8") as f:
            for line in f:
                line = line.strip()
                if not line:
                    continue
                rec = json.loads(line)
                x, y = rec.get("x"), rec.get("y")
                if x is not None and y is not None and len(x) == n_in and len(y) == n_out:
                    xs.append([float(v) for v in x])
                    ys.append([float(v) for v in y])
    else:
        opener = gzip.open if path.endswith(".gz") else open
        with opener(path, "rt", encoding="utf-8", newline="") as f:
            reader = csv.reader(f)
            _header = next(reader, None)
            for row in reader:
                if len(row) != n_in + n_out:
                    continue
                vals = [float(v) for v in row]
                xs.append(vals[:n_in])
                ys.append(vals[n_in:])

    X = np.asarray(xs, dtype=np.float64)
    Y = np.asarray(ys, dtype=np.float64)
    finite_mask = np.isfinite(X).all(axis=1) & np.isfinite(Y).all(axis=1)
    return X[finite_mask], Y[finite_mask]


def train_task(
    schema: TaskSchema,
    data_path: str,
    out_dir: str,
    hidden_dim: int = 160,
    num_blocks: int = 3,
    ensemble_size: int = 3,
    epochs: int = 200,
    batch_size: int = 256,
    lr: float = 2e-3,
    seed: int = 42,
    use_bf16: bool = True,
) -> None:
    t0 = time.time()
    device = torch.device("cuda" if torch.cuda.is_available() else "cpu")
    gpu_name = torch.cuda.get_device_name(0) if torch.cuda.is_available() else "cpu"
    bf16_ok = use_bf16 and torch.cuda.is_available() and torch.cuda.is_bf16_supported()
    print(f"[{schema.model_name}] Loading {data_path} on device={gpu_name} (bf16={bf16_ok}) ...", flush=True)

    X, Y = load_dataset(data_path, schema)
    N = len(X)
    if N < 32:
        raise ValueError(f"[{schema.model_name}] Not enough finite samples in {data_path}: got {N}")

    n_in = len(schema.input_names)
    n_out = len(schema.output_names)

    rng = np.random.default_rng(seed)
    perm = rng.permutation(N)
    split = int(0.85 * N)
    tr_idx, va_idx = perm[:split], perm[split:]

    X_tr, Y_tr = X[tr_idx], Y[tr_idx]
    X_va, Y_va = X[va_idx], Y[va_idx]

    x_mean = X_tr.mean(axis=0)
    x_std = np.maximum(X_tr.std(axis=0), 1e-6)
    y_mean = Y_tr.mean(axis=0)
    y_std = np.maximum(Y_tr.std(axis=0), 1e-6)

    X_tr_n = torch.tensor((X_tr - x_mean) / x_std, dtype=torch.float32, device=device)
    Y_tr_n = torch.tensor((Y_tr - y_mean) / y_std, dtype=torch.float32, device=device)
    X_va_n = torch.tensor((X_va - x_mean) / x_std, dtype=torch.float32, device=device)

    members: List[PreNormResNetMLP] = []
    for mi in range(ensemble_size):
        torch.manual_seed(seed + (mi + 1) * 9973)
        model = PreNormResNetMLP(n_in, n_out, hidden_dim=hidden_dim, num_blocks=num_blocks, eps=1e-5).to(device)
        opt = torch.optim.AdamW(model.parameters(), lr=lr, weight_decay=1e-4)
        sched = torch.optim.lr_scheduler.CosineAnnealingLR(opt, T_max=epochs, eta_min=1e-5)

        n_tr = X_tr_n.shape[0]
        for _ep in range(epochs):
            model.train()
            idx = torch.randperm(n_tr, device=device)
            for start in range(0, n_tr, batch_size):
                b = idx[start : start + batch_size]
                bx, by = X_tr_n[b], Y_tr_n[b]
                opt.zero_grad(set_to_none=True)
                with torch.amp.autocast(device_type="cuda", dtype=torch.bfloat16, enabled=bf16_ok):
                    mu, logvar = model(bx)
                    # Heteroscedastic Gaussian NLL + Huber + MSE loss
                    nll = 0.5 * (torch.exp(-logvar) * (by - mu) ** 2 + logvar).mean()
                    huber = F.smooth_l1_loss(mu, by, beta=0.5)
                    mse = F.mse_loss(mu, by)
                    loss = nll + 0.5 * huber + 0.25 * mse
                loss.backward()
                torch.nn.utils.clip_grad_norm_(model.parameters(), 2.0)
                opt.step()
            sched.step()
        model.eval()
        members.append(model)
        print(f"[{schema.model_name}] Member {mi+1}/{ensemble_size} finished ({time.time()-t0:.1f}s)", flush=True)

    # Strict FP64 CPU parity evaluation so exported parity vectors match Go (<1e-5)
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

    print(f"[{schema.model_name}] Val Mean R2={val_r2:.4f} MAE={val_mae:.5f} Cov95={cov95*100:.2f}%", flush=True)
    for d, oname in enumerate(schema.output_names):
        print(f"  - {oname:20s}: R2={r2_per[d]:.4f}  MAE={mae_per[d]:.5f}", flush=True)

    ckpt = {
        "name": schema.model_name,
        "version": "1.0.0",
        "architecture": "prenorm_resnet_mlp_ensemble_v1",
        "activation": "silu",
        "trained_on_gpu": gpu_name,
        "num_samples": int(N),
        "input_names": schema.input_names,
        "output_names": schema.output_names,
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

    out_gz = os.path.join(out_dir, schema.out_filename)
    with gzip.open(out_gz, "wt", encoding="utf-8", compresslevel=9) as gz:
        json.dump(ckpt, gz, separators=(",", ":"))
    print(f"[{schema.model_name}] Wrote {out_gz} ({os.path.getsize(out_gz)/1024:.1f} KiB)", flush=True)

    # Export 10-sample parity fixture including analytical d(mean[0])/dx gradient vectors!
    k = min(10, len(X_va))
    x_mean_t = torch.tensor(x_mean, dtype=torch.float64)
    x_std_t = torch.tensor(x_std, dtype=torch.float64)
    y_mean_t = torch.tensor(y_mean, dtype=torch.float64)
    y_std_t = torch.tensor(y_std, dtype=torch.float64)

    parity_samples = []
    for i in range(k):
        x_in = torch.tensor(X_va[i], dtype=torch.float64, requires_grad=True)
        x_n = ((x_in - x_mean_t) / x_std_t).unsqueeze(0)
        mu_sum = torch.zeros(n_out, dtype=torch.float64)
        for m in members_cpu:
            mu_m, _ = m(x_n)
            mu_sum = mu_sum + mu_m[0]
        y_phys = (mu_sum / float(ensemble_size)) * y_std_t + y_mean_t
        y_phys[0].backward()
        grad_y0_dx = [float(v) for v in x_in.grad.detach().numpy()]
        parity_samples.append({
            "x": [float(v) for v in X_va[i]],
            "mean": [float(v) for v in pred_mean[i]],
            "total_std": [float(v) for v in pred_std[i]],
            "grad_y0_dx": grad_y0_dx,
        })

    parity_path = os.path.join(out_dir, schema.out_filename.replace(".json.gz", "_parity.json"))
    with open(parity_path, "w", encoding="utf-8") as pf:
        json.dump({"name": schema.model_name, "samples": parity_samples}, pf, indent=2)
    print(f"[{schema.model_name}] Wrote parity fixture {parity_path}", flush=True)


def find_dataset_file(data_dir: str, task_id: str) -> Optional[str]:
    candidates = [
        f"{task_id}.jsonl",
        f"{task_id}.jsonl.gz",
        f"{task_id}.csv",
        f"{task_id}_data.csv",
        f"{task_id}_data.jsonl",
    ]
    for name in candidates:
        p = os.path.join(data_dir, name)
        if os.path.exists(p):
            return p
    return None


def main() -> int:
    ap = argparse.ArgumentParser(description="Aperture Colab H100/A100/L4 Multi-Physics AI Suite Trainer")
    ap.add_argument("--task", default="all", help="task id or 'all' (stealth_rcs, propulsion_cycle, fbw_autotuner, structures_flutter, inverse_designer, airfoil, fighter_wing)")
    ap.add_argument("--data-dir", default=".", help="directory containing aperture-datagen .jsonl/.csv files")
    ap.add_argument("--data-file", default="", help="explicit dataset path (for single-task runs)")
    ap.add_argument("--out-dir", default="./weights", help="output directory for *_v1.json.gz checkpoints")
    ap.add_argument("--hidden-dim", type=int, default=160)
    ap.add_argument("--num-blocks", type=int, default=3)
    ap.add_argument("--ensemble-size", type=int, default=3)
    ap.add_argument("--epochs", type=int, default=200)
    ap.add_argument("--batch-size", type=int, default=256)
    ap.add_argument("--lr", type=float, default=2e-3)
    ap.add_argument("--seed", type=int, default=42)
    ap.add_argument("--no-bf16", action="store_true", help="disable bf16 autocast and train in pure fp32")
    args = ap.parse_args()

    os.makedirs(args.out_dir, exist_ok=True)
    tasks = list(TASK_SCHEMAS.keys()) if args.task == "all" else [args.task]

    trained = 0
    for idx, tid in enumerate(tasks):
        if tid not in TASK_SCHEMAS:
            raise SystemExit(f"Unknown task {tid!r}; expected one of {list(TASK_SCHEMAS.keys())} or 'all'")
        schema = TASK_SCHEMAS[tid]
        data_path = args.data_file if (args.data_file and len(tasks) == 1) else find_dataset_file(args.data_dir, tid)
        if not data_path:
            if args.task == "all":
                continue
            raise SystemExit(f"Dataset file for task {tid!r} not found in {args.data_dir!r}")
        train_task(
            schema=schema,
            data_path=data_path,
            out_dir=args.out_dir,
            hidden_dim=args.hidden_dim,
            num_blocks=args.num_blocks,
            ensemble_size=args.ensemble_size,
            epochs=args.epochs,
            batch_size=args.batch_size,
            lr=args.lr,
            seed=args.seed + idx * 100,
            use_bf16=not args.no_bf16,
        )
        trained += 1

    print(f"[Aperture AI Suite] Completed training {trained} model(s) -> {args.out_dir}", flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
