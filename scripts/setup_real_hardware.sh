#!/usr/bin/env bash
set -e

echo "[+] Configuring Linux kernel for dual-NIC asymmetric UDP routing..."
sudo sysctl -w net.ipv4.conf.all.rp_filter=2 >/dev/null
sudo sysctl -w net.ipv4.conf.default.rp_filter=2 >/dev/null

# Clear any old virtual netem rules on lo
sudo tc qdisc del dev lo root 2>/dev/null || true

echo "[+] Active IPv4 Hardware Interfaces:"
ip -br -4 addr show | grep -vE "^(lo|veth|docker|br-)"