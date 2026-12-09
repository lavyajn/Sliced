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
	WindowSize       = 20    // Last 20 probes = 1.0 second sliding window
	LossThresholdPct = 15.0  // Failover if loss > 15% (more than 3 of last 20 probes lost)
	RTTThresholdMs   = 150.0 // Failover if smoothed RTT > 150ms
	PathTimeoutMs    = 250   // Failover immediately if silent > 250ms
)

type QoSSnapshot struct {
	Mode             string  `json:"mode"`
	PrimaryWeight    int     `json:"primary_weight"`
	SecondaryWeight  int     `json:"secondary_weight"`
	PrimaryRTTMs     float64 `json:"primary_rtt_ms"`
	SecondaryRTTMs   float64 `json:"secondary_rtt_ms"`
	PrimaryLossPct   float64 `json:"primary_loss_pct"`
	SecondaryLossPct float64 `json:"secondary_loss_pct"`
}

type PathMetrics struct {
	window        [WindowSize]bool
	windowIdx     int
	windowFilled  int
	seqToSlot     map[uint32]int
	LastAckTime   time.Time
	SmoothedRTTMs float64
	PacketLossPct float64
	IsHealthy     bool
}

type QoSMonitor struct {
	mu           sync.RWMutex
	paths        [2]*PathMetrics
	pending      map[uint32]time.Time
	nextProbeSeq uint32
	scheduler    *slicer.Scheduler
	sendProbeFn  func(pathID uint8, data []byte) bool
	startTime    time.Time
	failoverMode bool
}

func NewQoSMonitor(sched *slicer.Scheduler, sendProbeFn func(pathID uint8, data []byte) bool) *QoSMonitor {
	now := time.Now()
	m := &QoSMonitor{
		paths: [2]*PathMetrics{
			{LastAckTime: now, SmoothedRTTMs: 15.0, IsHealthy: true, seqToSlot: make(map[uint32]int)},
			{LastAckTime: now, SmoothedRTTMs: 45.0, IsHealthy: true, seqToSlot: make(map[uint32]int)},
		},
		pending:     make(map[uint32]time.Time),
		scheduler:   sched,
		sendProbeFn: sendProbeFn,
		startTime:   now,
	}
	go m.probeLoop()
	return m
}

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
			pm := m.paths[pathID]
			slot := pm.windowIdx
			pm.window[slot] = false // Mark unacked until ACK arrives
			pm.seqToSlot[seq] = slot
			pm.windowIdx = (pm.windowIdx + 1) % WindowSize
			if pm.windowFilled < WindowSize {
				pm.windowFilled++
			}
		}
	}

	for k, sentAt := range m.pending {
		if now.Sub(sentAt) > time.Second {
			delete(m.pending, k)
			delete(m.paths[0].seqToSlot, k)
			delete(m.paths[1].seqToSlot, k)
		}
	}
	m.mu.Unlock()
}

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
	pm.LastAckTime = time.Now()

	if slot, exists := pm.seqToSlot[pkt.FrameID]; exists {
		pm.window[slot] = true
		delete(pm.seqToSlot, pkt.FrameID)
	}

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
		if pm.windowFilled > 0 {
			acked := 0
			for j := 0; j < pm.windowFilled; j++ {
				if pm.window[j] {
					acked++
				}
			}
			pm.PacketLossPct = float64(pm.windowFilled-acked) / float64(pm.windowFilled) * 100.0
		}

		silenceMs := now.Sub(pm.LastAckTime).Milliseconds()
		pm.IsHealthy = silenceMs < PathTimeoutMs &&
			pm.PacketLossPct <= LossThresholdPct &&
			pm.SmoothedRTTMs <= RTTThresholdMs
	}

	p0, p1 := m.paths[0], m.paths[1]
	if !p0.IsHealthy && p1.IsHealthy {
		m.failoverMode = true
		m.scheduler.UpdateWeights(0, 100)
	} else if p0.IsHealthy && !p1.IsHealthy {
		m.failoverMode = false
		m.scheduler.UpdateWeights(100, 0)
	} else if p0.IsHealthy && p1.IsHealthy {
		m.failoverMode = false
		m.scheduler.UpdateWeights(80, 20)
	}
}
