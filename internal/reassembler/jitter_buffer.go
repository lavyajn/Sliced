package reassembler

import (
	"sync"
	"time"

	"github.com/lavya/multipath-webrtc-engine/internal/protocol"
)

// ReassembledFrame represents a fully reconstructed video frame ready for playback.
type ReassembledFrame struct {
	FrameID    uint32
	Data       []byte
	IsKeyframe bool
	LatencyMs  uint32
}

type frameEntry struct {
	totalSlices uint16
	slices      map[uint16][]byte
	isKeyframe  bool
	firstSeen   time.Time
	sendTsMs    uint32
}

// JitterBuffer collects out-of-order slices across both paths, orders them by SliceID,
// and drops incomplete frames if they exceed the maxWait deadline (default 100ms).
type JitterBuffer struct {
	mu            sync.Mutex
	frames        map[uint32]*frameEntry
	lastEmittedID uint32
	maxWait       time.Duration
	onFrameReady  func(ReassembledFrame)

	// Metrics
	FramesRecovered uint64
	FramesDropped   uint64
	DuplicateSlices uint64
}

func NewJitterBuffer(maxWait time.Duration, onFrameReady func(ReassembledFrame)) *JitterBuffer {
	jb := &JitterBuffer{
		frames:       make(map[uint32]*frameEntry),
		maxWait:      maxWait,
		onFrameReady: onFrameReady,
	}
	go jb.evictionLoop()
	return jb
}

// Push inserts an incoming slice from either Path 0 or Path 1 into the buffer.
func (jb *JitterBuffer) Push(pkt *protocol.Packet) {
	jb.mu.Lock()
	defer jb.mu.Unlock()

	// Ignore stale frames that arrived after a newer frame was already played
	if pkt.FrameID <= jb.lastEmittedID {
		return
	}

	entry, exists := jb.frames[pkt.FrameID]
	if !exists {
		entry = &frameEntry{
			totalSlices: pkt.TotalSlices,
			slices:      make(map[uint16][]byte, pkt.TotalSlices),
			isKeyframe:  (pkt.Flags & protocol.FlagKeyframe) != 0,
			firstSeen:   time.Now(),
			sendTsMs:    pkt.TimestampMs,
		}
		jb.frames[pkt.FrameID] = entry
	}

	// Ignore duplicate slices (e.g., from keyframe duplication)
	if _, dup := entry.slices[pkt.SliceID]; dup {
		jb.DuplicateSlices++
		return
	}

	entry.slices[pkt.SliceID] = pkt.Payload

	// Check if all slices for this frame have arrived
	if uint16(len(entry.slices)) == entry.totalSlices {
		jb.assembleAndEmitLocked(pkt.FrameID, entry)
	}
}

func (jb *JitterBuffer) assembleAndEmitLocked(frameID uint32, entry *frameEntry) {
	totalLen := 0
	for i := uint16(0); i < entry.totalSlices; i++ {
		totalLen += len(entry.slices[i])
	}

	fullFrame := make([]byte, 0, totalLen)
	for i := uint16(0); i < entry.totalSlices; i++ {
		fullFrame = append(fullFrame, entry.slices[i]...)
	}

	delete(jb.frames, frameID)
	jb.lastEmittedID = frameID
	jb.FramesRecovered++

	if jb.onFrameReady != nil {
		// Emit asynchronously so buffer lock isn't held during rendering/WS broadcast
		go jb.onFrameReady(ReassembledFrame{
			FrameID:    frameID,
			Data:       fullFrame,
			IsKeyframe: entry.isKeyframe,
		})
	}
}

// evictionLoop purges frames whose slices exceed the maxWait deadline (preventing freezes).
func (jb *JitterBuffer) evictionLoop() {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for range ticker.C {
		jb.mu.Lock()
		now := time.Now()
		for id, entry := range jb.frames {
			if now.Sub(entry.firstSeen) > jb.maxWait {
				delete(jb.frames, id)
				if id > jb.lastEmittedID {
					jb.lastEmittedID = id
				}
				jb.FramesDropped++
			}
		}
		jb.mu.Unlock()
	}
}