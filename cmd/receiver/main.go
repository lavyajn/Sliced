package main

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os/exec"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"

	"github.com/lavya/multipath-webrtc-engine/internal/monitor"
	"github.com/lavya/multipath-webrtc-engine/internal/netif"
	"github.com/lavya/multipath-webrtc-engine/internal/protocol"
	"github.com/lavya/multipath-webrtc-engine/internal/reassembler"
	"github.com/lavya/multipath-webrtc-engine/internal/telemetry"
)

type SignalMsg struct {
	Type      string                     `json:"type"`
	Path      string                     `json:"path"`
	SDP       *webrtc.SessionDescription `json:"sdp,omitempty"`
	Candidate *webrtc.ICECandidateInit   `json:"candidate,omitempty"`
}

type UIMessage struct {
	Type   string                    `json:"type"`   // "frame" or "stats"
	Stream string                    `json:"stream"` // "multipath" or "single"
	Image  string                    `json:"image,omitempty"`
	Stats  *telemetry.DashboardStats `json:"stats,omitempty"`
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type DashboardHub struct {
	mu      sync.Mutex
	clients map[*websocket.Conn]bool
}

func (h *DashboardHub) Broadcast(msg UIMessage) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if err := c.WriteMessage(websocket.TextMessage, data); err != nil {
			c.Close()
			delete(h.clients, c)
		}
	}
}

func main() {
	sigURL := flag.String("sig", "ws://localhost:8080/ws", "Signaling server WebSocket URL")
	uiAddr := flag.String("ui", ":8081", "Local WebSocket port for React Dashboard")
	jitterMs := flag.Int("jitter", 100, "Max jitter buffer wait deadline in ms")
	logScenario := flag.String("log", "", "Optional scenario name to export CSV metrics (e.g., '30pct_loss' or 'blackout')")
	flag.Parse()

	hub := &DashboardHub{clients: make(map[*websocket.Conn]bool)}
	tracker := telemetry.NewTracker()
	if *logScenario != "" {
		if err := tracker.EnableCSVLogging(*logScenario); err != nil {
			log.Printf("[RECEIVER] Warning: CSV logging failed: %v", err)
		} else {
			log.Printf("[RECEIVER] Recording Stage II evaluation metrics to benchmarks/eval_%s_*.csv", *logScenario)
		}
	}

	// Start local WebSocket server for React Dashboard
	http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		hub.mu.Lock()
		hub.clients[conn] = true
		hub.mu.Unlock()
		log.Println("[RECEIVER] React Dashboard connected")
	})
	go func() {
		log.Printf("[RECEIVER] Dashboard WebSocket bridge listening on %s/ws", *uiAddr)
		// HTTP endpoint for one-click network chaos control from the React Dashboard
		http.HandleFunc("/netem", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusOK)
				return
			}

			mode := r.URL.Query().Get("mode")
			if mode != "degrade" && mode != "blackout" && mode != "restore" {
				http.Error(w, "invalid mode", http.StatusBadRequest)
				return
			}

			cmd := exec.Command("./scripts/apply_netem.sh", mode)
			out, err := cmd.CombinedOutput()
			if err != nil {
				log.Printf("[RECEIVER] netem error (%s): %v | %s", mode, err, string(out))
				http.Error(w, string(out), http.StatusInternalServerError)
				return
			}

			log.Printf("[RECEIVER] Applied network profile: %s", mode)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","mode":"` + mode + `"}`))
		})
		log.Fatal(http.ListenAndServe(*uiAddr, nil))
	}()

	// Multi-Path Jitter Buffer (100ms deadline)
	mpBuffer := reassembler.NewJitterBuffer(time.Duration(*jitterMs)*time.Millisecond, func(frame reassembler.ReassembledFrame) {
		hub.Broadcast(UIMessage{
			Type:   "frame",
			Stream: "multipath",
			Image:  base64.StdEncoding.EncodeToString(frame.Data),
		})
	})

	// Single-Path Baseline Buffer (for fair comparison)
	spBuffer := reassembler.NewJitterBuffer(time.Duration(*jitterMs)*time.Millisecond, func(frame reassembler.ReassembledFrame) {
		hub.Broadcast(UIMessage{
			Type:   "frame",
			Stream: "single",
			Image:  base64.StdEncoding.EncodeToString(frame.Data),
		})
	})

	wsConn, _, err := websocket.DefaultDialer.Dial(*sigURL, nil)
	if err != nil {
		log.Fatalf("Signaling dial failed: %v", err)
	}
	defer wsConn.Close()

	var wsMu sync.Mutex
	sendSignal := func(msg SignalMsg) {
		wsMu.Lock()
		defer wsMu.Unlock()
		_ = wsConn.WriteJSON(msg)
	}

	pcs := make(map[string]*webrtc.PeerConnection)
	var (
		qosMu        sync.RWMutex
		latestQoS    = monitor.QoSSnapshot{Mode: "NORMAL_WRR", PrimaryWeight: 80, SecondaryWeight: 20}
		lastProbeRx0 = time.Now()
	)

	for _, pathName := range []string{"mp_primary", "mp_secondary", "single_baseline"} {
		pName := pathName
		bindIface := ""
		if _, err := net.InterfaceByName("veth0_peer"); err == nil {
			if pName == "mp_secondary" {
				bindIface = "veth1_peer"
			} else {
				bindIface = "veth0_peer"
			}
		}
		pc, err := netif.NewBoundPeerConnection(bindIface)
		if err != nil {
			log.Fatalf("Receiver PC failed (%s): %v", pName, err)
		}
		pcs[pName] = pc

		pc.OnICECandidate(func(c *webrtc.ICECandidate) {
			if c != nil {
				init := c.ToJSON()
				sendSignal(SignalMsg{Type: "candidate", Path: pName, Candidate: &init})
			}
		})

		pc.OnDataChannel(func(dc *webrtc.DataChannel) {
			log.Printf("[RECEIVER] DataChannel OPEN for %s", pName)
			dc.OnMessage(func(msg webrtc.DataChannelMessage) {
				pkt, err := protocol.Unmarshal(msg.Data)
				if err != nil {
					return
				}

				// Echo QoS Probes back immediately as ACKs
				if (pkt.Flags & protocol.FlagQoSProbe) != 0 {
					if len(pkt.Payload) > 0 {
						var snap monitor.QoSSnapshot
						if err := json.Unmarshal(pkt.Payload, &snap); err == nil {
							qosMu.Lock()
							latestQoS = snap
							if pkt.PathID == 0 {
								lastProbeRx0 = time.Now()
							}
							qosMu.Unlock()
						}
					}
					ack := *pkt
					ack.Flags = protocol.FlagQoSAck
					_ = dc.Send(ack.Marshal())
					return
				}
				if pName == "single_baseline" {
					spBuffer.Push(pkt)
					return
				}

				// Record per-path bytes for throughput telemetry
				if pName == "mp_primary" {
					tracker.AddBytes(0, len(msg.Data))
				} else {
					tracker.AddBytes(1, len(msg.Data))
				}
				mpBuffer.Push(pkt)
			})
		})
	}

	// Periodically push telemetry JSON to React Dashboard every 250ms
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			qosMu.RLock()
			q := latestQoS
			p0Silent := time.Since(lastProbeRx0) > 300*time.Millisecond
			qosMu.RUnlock()

			tracker.Current.MultipathRecovered = mpBuffer.FramesRecovered
			tracker.Current.MultipathDropped = mpBuffer.FramesDropped
			tracker.Current.SinglePathFrames = spBuffer.FramesRecovered
			tracker.Current.SinglePathDropped = spBuffer.FramesDropped
			tracker.Current.PrimaryRTTMs = q.PrimaryRTTMs
			tracker.Current.SecondaryRTTMs = q.SecondaryRTTMs
			tracker.Current.PrimaryLossPct = q.PrimaryLossPct
			tracker.Current.SecondaryLossPct = q.SecondaryLossPct

			raw := tracker.ComputeRates()
			var snap telemetry.DashboardStats
			_ = json.Unmarshal(raw, &snap)

			if p0Silent && snap.SecondaryThroughput > 10.0 {
				snap.Mode = "FAILOVER_4G"
				snap.PrimaryWeight = 0
				snap.SecondaryWeight = 100
				snap.PrimaryLossPct = 100.0
			} else {
				snap.Mode = q.Mode
				snap.PrimaryWeight = q.PrimaryWeight
				snap.SecondaryWeight = q.SecondaryWeight
			}

			tracker.WriteCSVRow(snap)
			hub.Broadcast(UIMessage{Type: "stats", Stats: &snap})
		}
	}()

	// Signaling loop
	for {
		var msg SignalMsg
		if err := wsConn.ReadJSON(&msg); err != nil {
			log.Fatal("Signaling connection lost:", err)
		}
		pc, ok := pcs[msg.Path]
		if !ok {
			continue
		}
		if msg.Type == "offer" && msg.SDP != nil {
			_ = pc.SetRemoteDescription(*msg.SDP)
			answer, err := pc.CreateAnswer(nil)
			if err == nil {
				_ = pc.SetLocalDescription(answer)
				sendSignal(SignalMsg{Type: "answer", Path: msg.Path, SDP: &answer})
				log.Printf("[RECEIVER] Sent SDP Answer for %s", msg.Path)
			}
		} else if msg.Type == "candidate" && msg.Candidate != nil {
			_ = pc.AddICECandidate(*msg.Candidate)
		}
	}
}
