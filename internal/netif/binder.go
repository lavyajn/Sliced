package netif

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"
)

// InterfaceInfo holds details of an active IPv4 network interface.
type InterfaceInfo struct {
	Name string
	IP   string
}

// DiscoverInterfaces lists all active, non-loopback IPv4 interfaces on the machine.
func DiscoverInterfaces() ([]InterfaceInfo, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	var active []InterfaceInfo
	for _, iface := range ifaces {
		// Skip down interfaces or loopback
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP.To4() == nil {
				continue
			}
			active = append(active, InterfaceInfo{
				Name: iface.Name,
				IP:   ipNet.IP.String(),
			})
		}
	}
	return active, nil
}

// AutoSelectPaths finds a primary (Wi-Fi/Ethernet) and secondary (USB tether/veth) interface.
// AutoSelectPaths finds a primary (Wi-Fi) and secondary (USB-tethered cellular) interface.
func AutoSelectPaths() (primary string, secondary string, err error) {
	ifaces, err := DiscoverInterfaces()
	if err != nil {
		return "", "", err
	}

	for _, inf := range ifaces {
		name := strings.ToLower(inf.Name)
		// Skip virtual/container bridges during hardware auto-detection
		if strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") {
			continue
		}
		if primary == "" && (strings.HasPrefix(name, "wl")) {
			primary = inf.Name
			continue
		}
		if secondary == "" && (strings.HasPrefix(name, "usb") || strings.HasPrefix(name, "rndis") || strings.HasPrefix(name, "enx")) {
			secondary = inf.Name
		}
	}

	// Fallback to any two non-loopback interfaces if standard prefixes aren't matched
	if primary == "" && len(ifaces) > 0 {
		primary = ifaces[0].Name
	}
	if secondary == "" {
		for _, inf := range ifaces {
			if inf.Name != primary {
				secondary = inf.Name
				break
			}
		}
	}

	if primary == "" || secondary == "" {
		return primary, secondary, fmt.Errorf("need 2 active interfaces, found primary=%q secondary=%q", primary, secondary)
	}
	return primary, secondary, nil
}

// NewBoundPeerConnection creates a Pion WebRTC PeerConnection locked strictly to targetIface.
// Passing targetIface == "" allows standard OS routing (used on the Receiver side).
func NewBoundPeerConnection(targetIface string) (*webrtc.PeerConnection, error) {
	se := webrtc.SettingEngine{}
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetICETimeouts(15*time.Second, 30*time.Second, 2*time.Second)

	if targetIface != "" {
		se.SetInterfaceFilter(func(ifaceName string) bool {
			return ifaceName == targetIface
		})
	}

	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))

	// Use empty ICE servers for local/LAN/namespace tests; add STUN for internet tests
	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{URLs: []string{"stun:stun.l.google.com:19302"}},
		},
	}

	return api.NewPeerConnection(config)
}
