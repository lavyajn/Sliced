#!/usr/bin/env bash
set -e

echo "[+] Setting up virtual dual-path interfaces (veth0 & veth1)..."
sudo ip link del veth0 2>/dev/null || true
sudo ip link del veth1 2>/dev/null || true

sudo ip link add veth0 type veth peer name veth0_peer
sudo ip link add veth1 type veth peer name veth1_peer

sudo ip addr add 10.10.1.1/24 dev veth0
sudo ip addr add 10.10.1.2/24 dev veth0_peer
sudo ip addr add 10.10.2.1/24 dev veth1
sudo ip addr add 10.10.2.2/24 dev veth1_peer

sudo ip link set veth0 up
sudo ip link set veth0_peer up
sudo ip link set veth1 up
sudo ip link set veth1_peer up

echo "[✓] Virtual interfaces ready: veth0 (10.10.1.1) & veth1 (10.10.2.1)"