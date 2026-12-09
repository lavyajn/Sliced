package protocol

import (
	"encoding/binary"
	"errors"
	"time"
)

const (
	HeaderSize   = 16
	MaxChunkSize = 1100 // Safe below 1200-byte WebRTC SCTP/UDP MTU

	FlagKeyframe uint8 = 0x01 // Duplicate across both paths for resilience
	FlagQoSProbe uint8 = 0x02 // Heartbeat / RTT measurement packet
	FlagQoSAck   uint8 = 0x04 // Probe acknowledgement from receiver
)

// Packet represents a single sliced chunk of a video frame or a QoS control packet.
type Packet struct {
	FrameID     uint32
	SliceID     uint16
	TotalSlices uint16
	Flags       uint8
	PathID      uint8  // 0 = Primary (Wi-Fi), 1 = Secondary (Cellular/USB)
	TimestampMs uint32 // Sender monotonic timestamp in ms
	Payload     []byte
}

// Marshal serializes a Packet into a compact binary byte slice (16-byte header + payload).
func (p *Packet) Marshal() []byte {
	buf := make([]byte, HeaderSize+len(p.Payload))
	binary.BigEndian.PutUint32(buf[0:4], p.FrameID)
	binary.BigEndian.PutUint16(buf[4:6], p.SliceID)
	binary.BigEndian.PutUint16(buf[6:8], p.TotalSlices)
	buf[8] = p.Flags
	buf[9] = p.PathID
	binary.BigEndian.PutUint32(buf[10:14], p.TimestampMs)
	binary.BigEndian.PutUint16(buf[14:16], uint16(len(p.Payload)))
	copy(buf[HeaderSize:], p.Payload)
	return buf
}

// Unmarshal decodes raw bytes received from a WebRTC DataChannel into a Packet.
// Unmarshal decodes raw bytes received from a WebRTC DataChannel into a Packet.
func Unmarshal(raw []byte) (*Packet, error) {
	if len(raw) < HeaderSize {
		return nil, errors.New("packet shorter than 16-byte header")
	}
	payloadLen := int(binary.BigEndian.Uint16(raw[14:16]))
	if len(raw) < HeaderSize+payloadLen {
		return nil, errors.New("truncated packet payload")
	}

	payload := make([]byte, payloadLen)
	copy(payload, raw[HeaderSize:HeaderSize+payloadLen])

	return &Packet{
		FrameID:     binary.BigEndian.Uint32(raw[0:4]),
		SliceID:     binary.BigEndian.Uint16(raw[4:6]),
		TotalSlices: binary.BigEndian.Uint16(raw[6:8]),
		Flags:       raw[8],
		PathID:      raw[9],
		TimestampMs: binary.BigEndian.Uint32(raw[10:14]),
		Payload:     payload,
	}, nil
}

// NowMs returns a monotonic millisecond timestamp for RTT & jitter calculations.
func NowMs(start time.Time) uint32 {
	return uint32(time.Since(start).Milliseconds())
}
