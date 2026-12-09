package telemetry

import (
	"encoding/json"
	"sync"
	"time"
)

// DashboardStats holds live metrics serialized to JSON every 250ms for the React UI.
type DashboardStats struct {
	Timestamp           int64   `json:"timestamp"`
	Mode                string  `json:"mode"` // "NORMAL_WRR" or "FAILOVER_4G"
	PrimaryWeight       int     `json:"primary_weight"`
	SecondaryWeight     int     `json:"secondary_weight"`
	PrimaryThroughput   float64 `json:"primary_kbps"`
	SecondaryThroughput float64 `json:"secondary_kbps"`
	PrimaryRTTMs        float64 `json:"primary_rtt_ms"`
	SecondaryRTTMs      float64 `json:"secondary_rtt_ms"`
	PrimaryLossPct      float64 `json:"primary_loss_pct"`
	SecondaryLossPct    float64 `json:"secondary_loss_pct"`
	MultipathRecovered  uint64  `json:"mp_frames_recovered"`
	MultipathDropped    uint64  `json:"mp_frames_dropped"`
	SinglePathFrames    uint64  `json:"sp_frames_received"`
	SinglePathDropped   uint64  `json:"sp_frames_dropped"`
}

type Tracker struct {
	mu             sync.Mutex
	bytesPath0     uint64
	bytesPath1     uint64
	lastSampleTime time.Time
	Current        DashboardStats
}

func NewTracker() *Tracker {
	return &Tracker{
		lastSampleTime: time.Now(),
		Current: DashboardStats{
			Mode:            "NORMAL_WRR",
			PrimaryWeight:   80,
			SecondaryWeight: 20,
		},
	}
}

// AddBytes records transmitted or received bytes on Path 0 (Wi-Fi) or Path 1 (Cellular).
func (t *Tracker) AddBytes(pathID uint8, n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if pathID == 0 {
		t.bytesPath0 += uint64(n)
	} else {
		t.bytesPath1 += uint64(n)
	}
}

// ComputeRates calculates Kbps throughput since the last snapshot and returns JSON bytes.
func (t *Tracker) ComputeRates() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	elapsedSec := now.Sub(t.lastSampleTime).Seconds()
	if elapsedSec <= 0 {
		elapsedSec = 0.25
	}

	t.Current.Timestamp = now.UnixMilli()
	t.Current.PrimaryThroughput = (float64(t.bytesPath0) * 8.0) / (elapsedSec * 1000.0)
	t.Current.SecondaryThroughput = (float64(t.bytesPath1) * 8.0) / (elapsedSec * 1000.0)

	t.bytesPath0 = 0
	t.bytesPath1 = 0
	t.lastSampleTime = now

	data, _ := json.Marshal(t.Current)
	return data
}
