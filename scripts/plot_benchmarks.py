#!/usr/bin/env python3
import glob
import os
import sys
import pandas as pd
import matplotlib.pyplot as plt

def find_latest_csv():
    files = sorted(glob.glob("benchmarks/eval_*.csv"), key=os.path.getmtime)
    if not files:
        print("Error: No CSV files found in benchmarks/eval_*.csv")
        sys.exit(1)
    return files[-1]

def main():
    csv_path = sys.argv[1] if len(sys.argv) > 1 else find_latest_csv()
    print(f"[+] Analyzing benchmark file: {csv_path}")

    df = pd.read_csv(csv_path)

    # Trim initial rows before the WebRTC stream starts transmitting
    active = df[(df["primary_kbps"] > 0) | (df["secondary_kbps"] > 0)].copy()
    if active.empty:
        print("Error: CSV contains no active throughput rows.")
        sys.exit(1)

    # Normalize timestamps to elapsed seconds from stream start
    t0 = active["timestamp_ms"].iloc[0]
    active["elapsed_s"] = (active["timestamp_ms"] - t0) / 1000.0

    # Compute summary statistics for Stage II Report Table
    mp_rec = int(active["mp_frames_recovered"].iloc[-1])
    mp_drop = int(active["mp_frames_dropped"].iloc[-1])
    sp_rec = int(active["sp_frames_received"].iloc[-1])
    sp_drop = int(active["sp_frames_dropped"].iloc[-1])

    mp_delivery_pct = (mp_rec / max(1, mp_rec + mp_drop)) * 100.0
    sp_delivery_pct = (sp_rec / max(1, mp_rec + mp_drop)) * 100.0

    print("\n=== STAGE II REPORT SUMMARY METRICS ===")
    print(f"Duration Analyzed       : {active['elapsed_s'].iloc[-1]:.1f} s")
    print(f"Multi-Path Recovered    : {mp_rec} frames ({mp_delivery_pct:.2f}% continuity)")
    print(f"Single-Path Received    : {sp_rec} frames ({sp_delivery_pct:.2f}% continuity)")
    print(f"Avg Path 0 (Wi-Fi) RTT  : {active['primary_rtt_ms'].mean():.2f} ms")
    print(f"Avg Path 1 (4G) RTT     : {active['secondary_rtt_ms'].mean():.2f} ms")
    print("=======================================\n")

    # Configure clean publication-ready styling
    plt.style.use("seaborn-v0_8-whitegrid")
    fig, axes = plt.subplots(3, 1, figsize=(10, 10), sharex=True, dpi=300)

    # Shade Failover regions in light amber across all subplots
    failover_mask = active["mode"] == "FAILOVER_4G"
    for ax in axes:
        ax.fill_between(
            active["elapsed_s"],
            0,
            1,
            where=failover_mask,
            color="#f59e0b",
            alpha=0.18,
            transform=ax.get_xaxis_transform(),
            label="Failover Active (100% Cellular)",
        )

    # Panel 1: Per-Path Throughput (Kbps)
    axes[0].plot(active["elapsed_s"], active["primary_kbps"], label="Path 0: Primary (Wi-Fi)", color="#2563eb", linewidth=2)
    axes[0].plot(active["elapsed_s"], active["secondary_kbps"], label="Path 1: Secondary (4G USB)", color="#d97706", linewidth=2)
    axes[0].set_ylabel("Throughput (Kbps)", fontweight="bold")
    axes[0].set_title("Multi-Path WebRTC Data Slicing Engine — Live Failover & Recovery Evaluation", fontsize=13, fontweight="bold", pad=12)
    axes[0].legend(loc="upper right", frameon=True)

    # Panel 2: Cumulative Video Frames Delivered (Multi-Path vs Single-Path Baseline)
    axes[1].plot(active["elapsed_s"], active["mp_frames_recovered"], label="Multi-Path Slicing Engine (Ours)", color="#059669", linewidth=2.2)
    axes[1].plot(active["elapsed_s"], active["sp_frames_received"], label="Standard Single-Path WebRTC (Baseline)", color="#dc2626", linestyle="--", linewidth=2)
    axes[1].set_ylabel("Cumulative Frames", fontweight="bold")
    axes[1].legend(loc="upper left", frameon=True)

    # Panel 3: Probe RTT Latency (ms) & Packet Loss (%)
    axes[2].plot(active["elapsed_s"], active["primary_rtt_ms"], label="Path 0 RTT (ms)", color="#0284c7", linewidth=1.8)
    axes[2].plot(active["elapsed_s"], active["secondary_rtt_ms"], label="Path 1 RTT (ms)", color="#ea580c", linewidth=1.8)
    axes[2].set_ylabel("Probe RTT (ms)", fontweight="bold")
    axes[2].set_xlabel("Elapsed Time (seconds)", fontweight="bold")
    axes[2].legend(loc="upper right", frameon=True)

    plt.tight_layout()
    base_name = os.path.splitext(os.path.basename(csv_path))[0]
    out_path = os.path.join("benchmarks", f"{base_name}_plot.png")
    plt.savefig(out_path)
    print(f"[✓] Saved high-resolution report graph to: {out_path}")

if __name__ == "__main__":
    main()