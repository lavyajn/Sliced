#!/usr/bin/env bash
MODE=${1:-degrade}

sudo tc qdisc del dev lo root 2>/dev/null || true

if [ "$MODE" == "degrade" ]; then
  echo "[!] Injecting 30% packet loss + 180ms latency on Path 0 (10.10.1.0/24)..."
  sudo tc qdisc add dev lo root handle 1: prio
  sudo tc qdisc add dev lo parent 1:3 handle 30: netem delay 180ms 30ms loss 30%
  sudo tc filter add dev lo protocol ip parent 1:0 prio 3 u32 match ip src 10.10.1.0/24 flowid 1:3
  sudo tc filter add dev lo protocol ip parent 1:0 prio 3 u32 match ip dst 10.10.1.0/24 flowid 1:3
elif [ "$MODE" == "blackout" ]; then
  echo "[X] Simulating 100% Wi-Fi drop on Path 0 (10.10.1.0/24)..."
  sudo tc qdisc add dev lo root handle 1: prio
  sudo tc qdisc add dev lo parent 1:3 handle 30: netem loss 100%
  sudo tc filter add dev lo protocol ip parent 1:0 prio 3 u32 match ip src 10.10.1.0/24 flowid 1:3
  sudo tc filter add dev lo protocol ip parent 1:0 prio 3 u32 match ip dst 10.10.1.0/24 flowid 1:3
else
  echo "[✓] Restoring healthy link on Path 0 (10.10.1.0/24)..."
fi