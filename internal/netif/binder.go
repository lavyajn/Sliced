package netif

import (
	"fmt"
	"net"
	"strings"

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
func AutoSelectPaths() (primary string, secondary string, err error) {
	ifaces, err := DiscoverInterfaces()
	if err != nil {
		return "", "", err
	}

	for _, inf := range ifaces {
		name := strings.ToLower(inf.Name)
		if primary == "" && (strings.HasPrefix(name, "wl") || strings.HasPrefix(name, "en") || strings.HasPrefix(name, "eth") || strings.Contains(name, "veth0")) {
			primary = inf.Name
			continue
		}
		if secondary == "" && (strings.HasPrefix(name, "usb") || strings.HasPrefix(name, "rndis") || strings.Contains(name, "veth1") || inf.Name != primary) {
			secondary = inf.Name
		}
	}

	if primary == "" {
		return "", "", fmt.Errorf("no primary network interface found")
	}
	return primary, secondary, nil
}

// NewBoundPeerConnection creates a Pion WebRTC PeerConnection locked strictly to targetIface.
// Passing targetIface == "" allows standard OS routing (used on the Receiver side).
func NewBoundPeerConnection(targetIface string) (*webrtc.PeerConnection, error) {
	se := webrtc.SettingEngine{}
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})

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
