package slicer

import (
	"sync"
	"time"

	"github.com/lavya/multipath-webrtc-engine/internal/protocol"
)

// ScheduledSlice pairs a serialized packet with its target path (0 = Primary, 1 = Secondary).
type ScheduledSlice struct {
	PathID uint8
	Data   []byte
}

// Scheduler slices encoded video frames and assigns them across two network paths
// using dynamic Weighted Round-Robin (WRR).
type Scheduler struct {
	mu              sync.RWMutex
	primaryWeight   int // e.g., 80 (out of 100)
	secondaryWeight int // e.g., 20 (out of 100)
	counter         int
	nextFrameID     uint32
	startTime       time.Time
}

func NewScheduler(primaryWeight, secondaryWeight int) *Scheduler {
	return &Scheduler{
		primaryWeight:   primaryWeight,
		secondaryWeight: secondaryWeight,
		nextFrameID:     1,
		startTime:       time.Now(),
	}
}

// UpdateWeights dynamically shifts traffic ratios when the QoS monitor detects lag/loss.
// Example: (0, 100) on primary failover; (80, 20) during healthy operation.
func (s *Scheduler) UpdateWeights(primary, secondary int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.primaryWeight = primary
	s.secondaryWeight = secondary
}

// GetWeights returns the current traffic split percentages.
func (s *Scheduler) GetWeights() (int, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.primaryWeight, s.secondaryWeight
}

// SliceAndSchedule splits a full encoded frame into MTU-sized packets and assigns paths.
// If isKeyframe is true, critical slices are duplicated across both paths (Risk 3 mitigation).
func (s *Scheduler) SliceAndSchedule(frameBytes []byte, isKeyframe bool) []ScheduledSlice {
	if len(frameBytes) == 0 {
		return nil
	}

	s.mu.Lock()
	frameID := s.nextFrameID
	s.nextFrameID++
	pWeight := s.primaryWeight
	sWeight := s.secondaryWeight
	s.mu.Unlock()

	totalWeight := pWeight + sWeight
	if totalWeight <= 0 {
		pWeight, totalWeight = 100, 100
	}

	totalSlices := (len(frameBytes) + protocol.MaxChunkSize - 1) / protocol.MaxChunkSize
	ts := protocol.NowMs(s.startTime)

	var flags uint8
	if isKeyframe {
		flags |= protocol.FlagKeyframe
	}

	out := make([]ScheduledSlice, 0, totalSlices)

	for i := 0; i < totalSlices; i++ {
		start := i * protocol.MaxChunkSize
		end := start + protocol.MaxChunkSize
		if end > len(frameBytes) {
			end = len(frameBytes)
		}

		// Pick path via Weighted Round-Robin
		targetPath := s.pickPath(pWeight, totalWeight)

		pkt := &protocol.Packet{
			FrameID:     frameID,
			SliceID:     uint16(i),
			TotalSlices: uint16(totalSlices),
			Flags:       flags,
			PathID:      targetPath,
			TimestampMs: ts,
			Payload:     frameBytes[start:end],
		}
		out = append(out, ScheduledSlice{
			PathID: targetPath,
			Data:   pkt.Marshal(),
		})

		// Duplicate keyframe slices onto the backup path when both paths are active
		if isKeyframe && pWeight > 0 && sWeight > 0 {
			backupPath := uint8(1 - targetPath)
			dupPkt := *pkt
			dupPkt.PathID = backupPath
			out = append(out, ScheduledSlice{
				PathID: backupPath,
				Data:   dupPkt.Marshal(),
			})
		}
	}

	return out
}

func (s *Scheduler) pickPath(pWeight, totalWeight int) uint8 {
	if pWeight <= 0 {
		return 1 // 100% Secondary (Failover mode)
	}
	if pWeight >= totalWeight {
		return 0 // 100% Primary
	}

	s.mu.Lock()
	slot := s.counter % totalWeight
	s.counter++
	s.mu.Unlock()

	if slot < pWeight {
		return 0
	}
	return 1
}
