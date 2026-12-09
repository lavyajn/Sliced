package monitor

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/lavya/multipath-webrtc-engine/internal/protocol"
	"github.com/lavya/multipath-webrtc-engine/internal/slicer"
)

const (
	ProbeInterval    = 50 * time.Millisecond
	LossThresholdPct = 15.0  // Failover if primary packet loss > 15%
	RTTThresholdMs   = 150.0 // Failover if primary RTT > 150ms
	PathTimeoutMs    = 250   // Failover immediately if no probe ack in 250ms
)

type PathMetrics struct {
	ProbesSent    uint64
	ProbesAcked   uint64
	LastAckTime   time.Time
	SmoothedRTTMs float64
	PacketLossPct float64
	IsHealthy     bool
}

// QoSMonitor tracks path health via 50ms probes and updates the WRR scheduler weights.
type QoSMonitor struct {
	mu           sync.RWMutex
	paths        [2]*PathMetrics
	pending      map[uint32]time.Time // Probe seq -> send time
	nextProbeSeq uint32
	scheduler    *slicer.Scheduler
	sendProbeFn  func(pathID uint8, data []byte) bool
	startTime    time.Time
	failoverMode bool
}

// Add "encoding/json" to imports in internal/monitor/qos.go, then add this struct:
type QoSSnapshot struct {
	Mode             string  `json:"mode"`
	PrimaryWeight    int     `json:"primary_weight"`
	SecondaryWeight  int     `json:"secondary_weight"`
	PrimaryRTTMs     float64 `json:"primary_rtt_ms"`
	SecondaryRTTMs   float64 `json:"secondary_rtt_ms"`
	PrimaryLossPct   float64 `json:"primary_loss_pct"`
	SecondaryLossPct float64 `json:"secondary_loss_pct"`
}

func NewQoSMonitor(sched *slicer.Scheduler, sendProbeFn func(pathID uint8, data []byte) bool) *QoSMonitor {
	now := time.Now()
	m := &QoSMonitor{
		paths: [2]*PathMetrics{
			{LastAckTime: now, SmoothedRTTMs: 15.0, IsHealthy: true},
			{LastAckTime: now, SmoothedRTTMs: 45.0, IsHealthy: true},
		},
		pending:     make(map[uint32]time.Time),
		scheduler:   sched,
		sendProbeFn: sendProbeFn,
		startTime:   now,
	}
	go m.probeLoop()
	return m
}

// probeLoop dispatches heartbeat probes every 50ms and evaluates failover rules.
func (m *QoSMonitor) probeLoop() {
	ticker := time.NewTicker(ProbeInterval)
	defer ticker.Stop()

	for range ticker.C {
		m.sendProbes()
		m.evaluateHealth()
	}
}

func (m *QoSMonitor) sendProbes() {
	m.mu.Lock()
	seq := m.nextProbeSeq
	m.nextProbeSeq++
	now := time.Now()
	m.pending[seq] = now
	ts := protocol.NowMs(m.startTime)

	w0, w1 := m.scheduler.GetWeights()
	mode := "NORMAL_WRR"
	if m.failoverMode {
		mode = "FAILOVER_4G"
	}
	snapBytes, _ := json.Marshal(QoSSnapshot{
		Mode:             mode,
		PrimaryWeight:    w0,
		SecondaryWeight:  w1,
		PrimaryRTTMs:     m.paths[0].SmoothedRTTMs,
		SecondaryRTTMs:   m.paths[1].SmoothedRTTMs,
		PrimaryLossPct:   m.paths[0].PacketLossPct,
		SecondaryLossPct: m.paths[1].PacketLossPct,
	})

	for pathID := uint8(0); pathID < 2; pathID++ {
		pkt := &protocol.Packet{
			FrameID:     seq,
			SliceID:     0,
			TotalSlices: 1,
			Flags:       protocol.FlagQoSProbe,
			PathID:      pathID,
			TimestampMs: ts,
			Payload:     snapBytes,
		}
		if m.sendProbeFn != nil && m.sendProbeFn(pathID, pkt.Marshal()) {
			m.paths[pathID].ProbesSent++
		}
	}

	for k, sentAt := range m.pending {
		if now.Sub(sentAt) > time.Second {
			delete(m.pending, k)
		}
	}
	m.mu.Unlock()
}

// HandleAck processes a returning FlagQoSAck packet from the receiver.
func (m *QoSMonitor) HandleAck(pkt *protocol.Packet) {
	if pkt.PathID > 1 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	sentAt, ok := m.pending[pkt.FrameID]
	if !ok {
		return
	}

	rttMs := float64(time.Since(sentAt).Microseconds()) / 1000.0
	pm := m.paths[pkt.PathID]
	pm.ProbesAcked++
	pm.LastAckTime = time.Now()

	// Exponentially Weighted Moving Average (EWMA) for smooth RTT
	if pm.SmoothedRTTMs == 0 {
		pm.SmoothedRTTMs = rttMs
	} else {
		pm.SmoothedRTTMs = 0.8*pm.SmoothedRTTMs + 0.2*rttMs
	}
}

func (m *QoSMonitor) evaluateHealth() {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	for i := 0; i < 2; i++ {
		pm := m.paths[i]
		if pm.ProbesSent > 5 {
			lost := float64(pm.ProbesSent - pm.ProbesAcked)
			// Windowed approximation using recent probes
			rawLoss := (lost / float64(pm.ProbesSent)) * 100.0
			pm.PacketLossPct = 0.7*pm.PacketLossPct + 0.3*rawLoss
		}

		// Reset counters periodically so old losses don't permanently stick
		if pm.ProbesSent >= 40 {
			pm.ProbesSent = 10
			pm.ProbesAcked = uint64(10.0 * (1.0 - pm.PacketLossPct/100.0))
		}

		silenceMs := now.Sub(pm.LastAckTime).Milliseconds()
		pm.IsHealthy = silenceMs < PathTimeoutMs &&
			pm.PacketLossPct <= LossThresholdPct &&
			pm.SmoothedRTTMs <= RTTThresholdMs
	}

	p0 := m.paths[0]
	p1 := m.paths[1]

	// Dynamic Scheduler Weight Adjustment
	if !p0.IsHealthy && p1.IsHealthy {
		// Failover: divert 100% traffic to Secondary (4G)
		m.failoverMode = true
		m.scheduler.UpdateWeights(0, 100)
	} else if p0.IsHealthy && !p1.IsHealthy {
		// Secondary degraded: keep 100% on Primary (Wi-Fi)
		m.failoverMode = false
		m.scheduler.UpdateWeights(100, 0)
	} else if p0.IsHealthy && p1.IsHealthy {
		// Both healthy: standard Weighted Round-Robin (80% Wi-Fi / 20% 4G)
		m.failoverMode = false
		m.scheduler.UpdateWeights(80, 20)
	}
}

// Snapshot returns current RTT, loss, health, and failover status for telemetry.
func (m *QoSMonitor) Snapshot() (PathMetrics, PathMetrics, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return *m.paths[0], *m.paths[1], m.failoverMode
}
