#!/usr/bin/env python3
"""
Aperture Pretrained Neural Surrogate Trainer for Google Colab L4 / A100 GPU.

Trains 5-member Pre-Norm ResNet-MLP Deep Ensembles (HiddenDim=128, NumBlocks=3,
LayerNorm eps=1e-5, SiLU, Residual Skips, Final LayerNorm, Heteroscedastic
Gaussian NLL + Huber loss, AdamW + CosineAnnealingLR, gradient clipping) that
match `pkg/evo/neural/resnet.go` bit-for-bit (<1e-5 forward-pass parity).

Outputs:
  - airfoil_surrogate_v1.json.gz       + airfoil_surrogate_v1_parity.json
  - fighter_wing_surrogate_v1.json.gz  + fighter_wing_surrogate_v1_parity.json
"""

import argparse
import csv
import gzip
import json
import math
import os
import time
from typing import Dict, List, Tuple

import numpy as np
import torch
import torch.nn as nn
import torch.nn.functional as F


class PreNormResBlock(nn.Module):
    def __init__(self, hidden_dim: int, eps: float = 1e-5):
        super().__init__()
        self.ln = nn.LayerNorm(hidden_dim, eps=eps)
        self.fc1 = nn.Linear(hidden_dim, hidden_dim)
        self.fc2 = nn.Linear(hidden_dim, hidden_dim)

    def forward(self, h: torch.Tensor) -> torch.Tensor:
        r = self.fc2(F.silu(self.fc1(self.ln(h))))
        return h + r


class PreNormResNetMLP(nn.Module):
    def __init__(self, in_dim: int, out_dim: int, hidden_dim: int = 128, num_blocks: int = 3, eps: float = 1e-5):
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
        "w": [float(v) for v in layer.weight.detach().cpu().numpy().reshape(-1)],
        "b": [float(v) for v in layer.bias.detach().cpu().numpy().reshape(-1)],
    }


def export_ln(ln: nn.LayerNorm) -> Dict:
    return {
        "gamma": [float(v) for v in ln.weight.detach().cpu().numpy().reshape(-1)],
        "beta": [float(v) for v in ln.bias.detach().cpu().numpy().reshape(-1)],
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


def load_csv(path: str, n_in: int, n_out: int) -> Tuple[List[str], List[str], np.ndarray, np.ndarray]:
    with open(path, "r", newline="") as f:
        reader = csv.reader(f)
        header = next(reader)
        rows = [[float(v) for v in r] for r in reader if len(r) == n_in + n_out]
    data = np.asarray(rows, dtype=np.float64)
    return header[:n_in], header[n_in:], data[:, :n_in], data[:, n_in:]


def train_ensemble(
    name: str,
    csv_path: str,
    n_in: int,
    n_out: int,
    out_gz: str,
    parity_json: str,
    hidden_dim: int = 128,
    num_blocks: int = 3,
    ensemble_size: int = 5,
    epochs: int = 180,
    batch_size: int = 256,
    lr: float = 2e-3,
    seed: int = 42,
) -> None:
    t0 = time.time()
    device = torch.device("cuda" if torch.cuda.is_available() else "cpu")
    gpu_name = torch.cuda.get_device_name(0) if torch.cuda.is_available() else "cpu"
    print(f"[{name}] Loading {csv_path} on device={gpu_name} ...", flush=True)

    in_names, out_names, X, Y = load_csv(csv_path, n_in, n_out)
    N = len(X)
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
        for ep in range(epochs):
            model.train()
            idx = torch.randperm(n_tr, device=device)
            for start in range(0, n_tr, batch_size):
                b = idx[start : start + batch_size]
                bx, by = X_tr_n[b], Y_tr_n[b]
                opt.zero_grad()
                mu, logvar = model(bx)
                # Heteroscedastic Gaussian NLL + Huber stabilization
                nll = 0.5 * (torch.exp(-logvar) * (by - mu) ** 2 + logvar).mean()
                huber = F.smooth_l1_loss(mu, by, beta=0.5)
                loss = nll + 0.5 * huber
                loss.backward()
                torch.nn.utils.clip_grad_norm_(model.parameters(), 2.0)
                opt.step()
            sched.step()
        model.eval()
        members.append(model)
        print(f"[{name}] Member {mi+1}/{ensemble_size} finished ({time.time()-t0:.1f}s)", flush=True)

    # Ensemble validation evaluation
    with torch.no_grad():
        mus = []
        lvs = []
        for m in members:
            mu, lv = m(X_va_n)
            mus.append(mu.cpu().numpy())
            lvs.append(lv.cpu().numpy())
        mus_arr = np.stack(mus, axis=0)  # (M, N_va, O)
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

    print(f"[{name}] Val Mean R2={val_r2:.4f} MAE={val_mae:.5f} Cov95={cov95*100:.2f}%", flush=True)
    for d, oname in enumerate(out_names):
        print(f"  - {oname:16s}: R2={r2_per[d]:.4f}  MAE={mae_per[d]:.5f}", flush=True)

    ckpt = {
        "name": name,
        "version": "1.0.0",
        "architecture": "prenorm_resnet_mlp_ensemble_v1",
        "trained_on_gpu": gpu_name,
        "num_samples": int(N),
        "input_names": in_names,
        "output_names": out_names,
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
        "members": [export_member(m) for m in members],
    }

    with gzip.open(out_gz, "wt", encoding="utf-8", compresslevel=9) as gz:
        json.dump(ckpt, gz, separators=(",", ":"))
    print(f"[{name}] Wrote {out_gz} ({os.path.getsize(out_gz)/1024:.1f} KiB)", flush=True)

    # 10-sample Go-vs-PyTorch numerical parity fixture (<1e-5 check)
    k = min(10, len(X_va))
    fixture = {
        "name": name,
        "samples": [
            {
                "x": [float(v) for v in X_va[i]],
                "mean": [float(v) for v in pred_mean[i]],
                "total_std": [float(v) for v in pred_std[i]],
            }
            for i in range(k)
        ],
    }
    with open(parity_json, "w", encoding="utf-8") as pf:
        json.dump(fixture, pf, indent=2)
    print(f"[{name}] Wrote parity fixture {parity_json}", flush=True)


def main() -> int:
    ap = argparse.ArgumentParser(description="Aperture Colab L4 Pre-Norm ResNet-MLP Surrogate Trainer")
    ap.add_argument("--airfoil-csv", default="airfoil_data.csv")
    ap.add_argument("--fighter-wing-csv", default="fighter_wing_data.csv")
    ap.add_argument("--out-dir", default=".")
    ap.add_argument("--hidden-dim", type=int, default=128)
    ap.add_argument("--num-blocks", type=int, default=3)
    ap.add_argument("--ensemble-size", type=int, default=5)
    ap.add_argument("--epochs", type=int, default=180)
    ap.add_argument("--seed", type=int, default=42)
    args = ap.parse_args()

    os.makedirs(args.out_dir, exist_ok=True)
    if os.path.exists(args.airfoil_csv):
        train_ensemble(
            name="AirfoilSurrogate-v1",
            csv_path=args.airfoil_csv,
            n_in=12,
            n_out=6,
            out_gz=os.path.join(args.out_dir, "airfoil_surrogate_v1.json.gz"),
            parity_json=os.path.join(args.out_dir, "airfoil_surrogate_v1_parity.json"),
            hidden_dim=args.hidden_dim,
            num_blocks=args.num_blocks,
            ensemble_size=args.ensemble_size,
            epochs=args.epochs,
            seed=args.seed,
        )
    if os.path.exists(args.fighter_wing_csv):
        train_ensemble(
            name="FighterWingStealthSurrogate-v1",
            csv_path=args.fighter_wing_csv,
            n_in=10,
            n_out=7,
            out_gz=os.path.join(args.out_dir, "fighter_wing_surrogate_v1.json.gz"),
            parity_json=os.path.join(args.out_dir, "fighter_wing_surrogate_v1_parity.json"),
            hidden_dim=args.hidden_dim,
            num_blocks=args.num_blocks,
            ensemble_size=args.ensemble_size,
            epochs=args.epochs,
            seed=args.seed + 100,
        )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
