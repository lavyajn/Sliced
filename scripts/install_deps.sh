#!/usr/bin/env bash
set -e

echo "============================================================"
echo "  SETU — Multi-Path WebRTC Slicing Engine Setup"
echo "============================================================"

echo "[1/5] Installing system dependencies (Go, Node.js, FFmpeg, iproute2, python3-venv)..."
sudo apt update
sudo apt install -y golang-go nodejs npm ffmpeg iproute2 python3-venv

echo "[2/5] Setting up Python virtual environment and plotting libraries..."
if [ ! -d "venv" ]; then
  python3 -m venv venv
fi
source venv/bin/activate
pip install --upgrade pip
pip install -r requirements.txt
deactivate

echo "[3/5] Downloading Go backend modules..."
go mod tidy
go build ./...

echo "[4/5] Installing React Control Room Dashboard dependencies..."
cd dashboard
npm install
cd ..

echo "[5/5] Configuring passwordless sudo for /usr/sbin/tc (fault-injection controls)..."
TC_PATH=$(which tc || echo "/usr/sbin/tc")
echo "$USER ALL=(ALL) NOPASSWD: $TC_PATH" | sudo tee /etc/sudoers.d/multipath-tc > /dev/null
sudo chmod 0440 /etc/sudoers.d/multipath-tc

echo "Making scripts executable..."
chmod +x scripts/*.sh scripts/*.py 2>/dev/null || true

echo ""
echo "[✓] SETU setup complete! Next steps:"
echo "    1. Terminal 1: ./scripts/setup_virtual_net.sh && go run cmd/signaling/main.go"
echo "    2. Terminal 2: go run cmd/receiver/main.go -log demo"
echo "    3. Terminal 3: go run cmd/sender/main.go -iface1 veth0 -iface2 veth1 -webcam"
echo "    4. Terminal 4: cd dashboard && npm run dev"
