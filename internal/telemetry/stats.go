package telemetry

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	csvFile        *os.File
	csvWriter      *csv.Writer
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

// EnableCSVLogging opens a timestamped CSV file in benchmarks/ to record evaluation metrics.
func (t *Tracker) EnableCSVLogging(scenarioLabel string) error {
	if err := os.MkdirAll("benchmarks", 0755); err != nil {
		return err
	}
	filename := filepath.Join("benchmarks", fmt.Sprintf("eval_%s_%s.csv", scenarioLabel, time.Now().Format("20060102_150405")))
	f, err := os.Create(filename)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	_ = w.Write([]string{
		"timestamp_ms",
		"mode",
		"primary_weight_pct",
		"secondary_weight_pct",
		"primary_kbps",
		"secondary_kbps",
		"primary_rtt_ms",
		"secondary_rtt_ms",
		"primary_loss_pct",
		"secondary_loss_pct",
		"mp_frames_recovered",
		"mp_frames_dropped",
		"sp_frames_received",
		"sp_frames_dropped",
	})
	w.Flush()

	t.mu.Lock()
	t.csvFile = f
	t.csvWriter = w
	t.mu.Unlock()
	return nil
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

// WriteCSVRow appends one 250ms metrics snapshot to the active CSV benchmark log.
func (t *Tracker) WriteCSVRow(s DashboardStats) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.csvWriter == nil {
		return
	}
	_ = t.csvWriter.Write([]string{
		fmt.Sprintf("%d", s.Timestamp),
		s.Mode,
		fmt.Sprintf("%d", s.PrimaryWeight),
		fmt.Sprintf("%d", s.SecondaryWeight),
		fmt.Sprintf("%.2f", s.PrimaryThroughput),
		fmt.Sprintf("%.2f", s.SecondaryThroughput),
		fmt.Sprintf("%.2f", s.PrimaryRTTMs),
		fmt.Sprintf("%.2f", s.SecondaryRTTMs),
		fmt.Sprintf("%.2f", s.PrimaryLossPct),
		fmt.Sprintf("%.2f", s.SecondaryLossPct),
		fmt.Sprintf("%d", s.MultipathRecovered),
		fmt.Sprintf("%d", s.MultipathDropped),
		fmt.Sprintf("%d", s.SinglePathFrames),
		fmt.Sprintf("%d", s.SinglePathDropped),
	})
	t.csvWriter.Flush()
}
