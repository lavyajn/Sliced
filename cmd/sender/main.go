package main

import (
	"bytes"
	"flag"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"

	"github.com/lavya/multipath-webrtc-engine/internal/monitor"
	"github.com/lavya/multipath-webrtc-engine/internal/netif"
	"github.com/lavya/multipath-webrtc-engine/internal/protocol"
	"github.com/lavya/multipath-webrtc-engine/internal/slicer"
)

type SignalMsg struct {
	Type      string                     `json:"type"` // "offer", "answer", "candidate"
	Path      string                     `json:"path"` // "mp_primary", "mp_secondary", "single_baseline"
	SDP       *webrtc.SessionDescription `json:"sdp,omitempty"`
	Candidate *webrtc.ICECandidateInit   `json:"candidate,omitempty"`
}

type PeerLink struct {
	Name string
	PC   *webrtc.PeerConnection
	DC   *webrtc.DataChannel
}

func main() {
	iface1 := flag.String("iface1", "", "Primary interface name (e.g., wlan0 or veth0)")
	iface2 := flag.String("iface2", "", "Secondary interface name (e.g., usb0 or veth1)")
	sigURL := flag.String("sig", "ws://localhost:8080/ws", "Signaling server WebSocket URL")
	videoFile := flag.String("video", "", "Optional path to .mp4/.mkv file (uses FFmpeg test pattern if empty)")
	useWebcam := flag.Bool("webcam", false, "Capture live video from laptop webcam (/dev/video0)")
	webcamDev := flag.String("dev", "/dev/video0", "Webcam device path")
	flag.Parse()

	p1, p2 := *iface1, *iface2
	if p1 == "" || p2 == "" {
		auto1, auto2, err := netif.AutoSelectPaths()
		if err != nil {
			log.Fatalf("Interface discovery failed: %v", err)
		}
		if p1 == "" {
			p1 = auto1
		}
		if p2 == "" {
			p2 = auto2
		}
	}
	log.Printf("[SENDER] Binding Primary=%s | Secondary=%s", p1, p2)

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

	// Setup 3 PeerConnections: 2 for Multi-Path Engine, 1 for Single-Path Baseline
	links := map[string]*PeerLink{
		"mp_primary":      setupSenderLink("mp_primary", p1, sendSignal),
		"mp_secondary":    setupSenderLink("mp_secondary", p2, sendSignal),
		"single_baseline": setupSenderLink("single_baseline", p1, sendSignal),
	}

	// Initialize Slicer (80% Primary / 20% Secondary) and QoS Monitor
	sched := slicer.NewScheduler(80, 20)
	qos := monitor.NewQoSMonitor(sched, func(pathID uint8, probeBytes []byte) bool {
		target := links["mp_primary"]
		if pathID == 1 {
			target = links["mp_secondary"]
		}
		if target.DC != nil && target.DC.ReadyState() == webrtc.DataChannelStateOpen {
			return target.DC.Send(probeBytes) == nil
		}
		return false
	})

	// Handle incoming QoS ACKs from receiver on both multipath channels
	for _, key := range []string{"mp_primary", "mp_secondary"} {
		link := links[key]
		link.DC.OnMessage(func(msg webrtc.DataChannelMessage) {
			if pkt, err := protocol.Unmarshal(msg.Data); err == nil && (pkt.Flags&protocol.FlagQoSAck) != 0 {
				qos.HandleAck(pkt)
			}
		})
	}

	// Handle SDP Answers & ICE Candidates from Receiver
	go func() {
		for {
			var msg SignalMsg
			if err := wsConn.ReadJSON(&msg); err != nil {
				log.Println("Signaling read closed:", err)
				return
			}
			link, ok := links[msg.Path]
			if !ok {
				continue
			}
			if msg.Type == "answer" && msg.SDP != nil {
				_ = link.PC.SetRemoteDescription(*msg.SDP)
			} else if msg.Type == "candidate" && msg.Candidate != nil {
				_ = link.PC.AddICECandidate(*msg.Candidate)
			}
		}
	}()

	// Wait briefly for receiver to connect to signaling, then send Offers
	time.Sleep(1500 * time.Millisecond)
	for name, link := range links {
		offer, err := link.PC.CreateOffer(nil)
		if err != nil {
			log.Fatalf("Offer failed for %s: %v", name, err)
		}
		_ = link.PC.SetLocalDescription(offer)
		sendSignal(SignalMsg{Type: "offer", Path: name, SDP: &offer})
		log.Printf("[SENDER] Sent SDP Offer for %s", name)
	}

	// Start FFmpeg frame producer & stream over both engines
	streamVideoFrames(*videoFile, *useWebcam, *webcamDev, sched, links)
}

func setupSenderLink(pathName, iface string, sendSignal func(SignalMsg)) *PeerLink {
	pc, err := netif.NewBoundPeerConnection(iface)
	if err != nil {
		log.Fatalf("Failed creating PC for %s (%s): %v", pathName, iface, err)
	}

	ordered := false
	maxRetransmits := uint16(0)
	dc, err := pc.CreateDataChannel("media", &webrtc.DataChannelInit{
		Ordered:        &ordered,
		MaxRetransmits: &maxRetransmits,
	})
	if err != nil {
		log.Fatalf("DataChannel error on %s: %v", pathName, err)
	}

	dc.OnOpen(func() {
		log.Printf("[SENDER] DataChannel OPEN on %s (interface: %s)", pathName, iface)
	})

	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			init := c.ToJSON()
			sendSignal(SignalMsg{Type: "candidate", Path: pathName, Candidate: &init})
		}
	})

	return &PeerLink{Name: pathName, PC: pc, DC: dc}
}

// streamVideoFrames spawns FFmpeg to emit 25fps MJPEG frames and dispatches them.
func streamVideoFrames(videoFile string, useWebcam bool, webcamDev string, sched *slicer.Scheduler, links map[string]*PeerLink) {
	baseSched := slicer.NewScheduler(100, 0)
	soi := []byte{0xFF, 0xD8} // JPEG Start Of Image
	eoi := []byte{0xFF, 0xD9} // JPEG End Of Image
	frameCount := 0

	for {
		var args []string
		if useWebcam {
			args = []string{
				"-thread_queue_size", "512",
				"-f", "v4l2",
				"-framerate", "25",
				"-video_size", "640x360",
				"-i", webcamDev,
			}
		} else if videoFile != "" {
			args = []string{"-re", "-stream_loop", "-1", "-i", videoFile}
		} else {
			args = []string{"-re", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25"}
		}
		args = append(args, "-vf", "scale=640:360", "-q:v", "10", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")

		cmd := exec.Command("ffmpeg", args...)
		cmd.Stderr = os.Stderr // Show FFmpeg errors in terminal if webcam disconnects
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			log.Printf("[SENDER] FFmpeg pipe error: %v (retrying in 1s...)", err)
			time.Sleep(time.Second)
			continue
		}
		if err := cmd.Start(); err != nil {
			log.Printf("[SENDER] FFmpeg start error: %v (retrying in 1s...)", err)
			time.Sleep(time.Second)
			continue
		}
		log.Println("[SENDER] FFmpeg video pipeline started (640x360 @ 25fps)")

		buf := make([]byte, 0, 256*1024)
		tmp := make([]byte, 32*1024)

		for {
			n, err := stdout.Read(tmp)
			if n > 0 {
				buf = append(buf, tmp[:n]...)
				for {
					startIdx := bytes.Index(buf, soi)
					if startIdx == -1 {
						buf = buf[:0]
						break
					}
					endIdx := bytes.Index(buf[startIdx+2:], eoi)
					if endIdx == -1 {
						break
					}
					endIdx += startIdx + 4
					jpegFrame := make([]byte, endIdx-startIdx)
					copy(jpegFrame, buf[startIdx:endIdx])
					buf = buf[endIdx:]

					frameCount++
					isKey := (frameCount % 25) == 1

					// 1. Multi-Path Slicing Engine dispatch
					slices := sched.SliceAndSchedule(jpegFrame, isKey)
					for _, sl := range slices {
						target := links["mp_primary"]
						if sl.PathID == 1 {
							target = links["mp_secondary"]
						}
						if target.DC.ReadyState() == webrtc.DataChannelStateOpen {
							_ = target.DC.Send(sl.Data)
						}
					}

					// 2. Single-Path Baseline dispatch
					baseLink := links["single_baseline"]
					if baseLink.DC.ReadyState() == webrtc.DataChannelStateOpen {
						baseSlices := baseSched.SliceAndSchedule(jpegFrame, false)
						for _, sl := range baseSlices {
							_ = baseLink.DC.Send(sl.Data)
						}
					}
				}
			}
			if err != nil {
				if err != io.EOF {
					log.Println("[SENDER] FFmpeg read error:", err)
				}
				break
			}
		}
		_ = cmd.Wait()
		log.Println("[SENDER] FFmpeg stream ended — restarting pipeline in 500ms...")
		time.Sleep(500 * time.Millisecond)
	}
}
