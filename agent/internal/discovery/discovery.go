// Package discovery contains the tiny UDP beacon that lets the phone find the
// laptop on the same Wi-Fi network or on the phone's hotspot.
//
// The laptop sends a small JSON beacon to the broadcast address and to the
// multicast group from every IPv4 interface. It also answers a probe packet
// ("POCKETPOWER_DISCOVER_V1") with a unicast beacon, so the phone finds the
// laptop even when broadcasts are filtered.
package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	// UDPPort is the port for beacons and probes on both apps.
	UDPPort = 47823

	// MulticastGroup is the IPv4 multicast address used for beacons.
	MulticastGroup = "239.255.47.82"

	// ProbeToken is the exact payload a phone sends to ask for a beacon.
	ProbeToken = "POCKETPOWER_DISCOVER_V1"

	// ProtocolVersion is the value of the "pp" field.
	ProtocolVersion = 1

	maxBeaconSize = 512
	maxIPs        = 8
)

var probePacket = []byte(ProbeToken)

// Beacon is the small announcement the laptop sends.
type Beacon struct {
	Protocol  int      `json:"pp"`
	Name      string   `json:"name"`
	Port      int      `json:"port"`
	IPs       []string `json:"ips,omitempty"`
	Tailscale string   `json:"ts,omitempty"`
	Version   string   `json:"ver,omitempty"`
}

// EncodeBeacon turns a beacon into compact JSON.
func EncodeBeacon(b Beacon) []byte {
	b.Protocol = ProtocolVersion
	if len(b.IPs) > maxIPs {
		b.IPs = b.IPs[:maxIPs]
	}
	raw, _ := json.Marshal(b)
	return raw
}

// DecodeBeacon parses and checks a received datagram.
func DecodeBeacon(data []byte) (Beacon, error) {
	var b Beacon
	if len(data) == 0 || len(data) > maxBeaconSize {
		return Beacon{}, errors.New("beacon size out of range")
	}
	if err := json.Unmarshal(data, &b); err != nil {
		return Beacon{}, errors.New("beacon is not valid JSON")
	}
	if b.Protocol != ProtocolVersion {
		return Beacon{}, errors.New("unknown beacon protocol")
	}
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" || len(b.Name) > 64 {
		return Beacon{}, errors.New("beacon name missing or too long")
	}
	if b.Port < 1 || b.Port > 65535 {
		return Beacon{}, errors.New("beacon port out of range")
	}
	if len(b.Version) > 24 {
		return Beacon{}, errors.New("beacon version too long")
	}
	if len(b.IPs) > maxIPs {
		return Beacon{}, errors.New("too many beacon addresses")
	}
	for _, ip := range b.IPs {
		if net.ParseIP(ip) == nil {
			return Beacon{}, errors.New("beacon has a bad address")
		}
	}
	if b.Tailscale != "" && len(b.Tailscale) > 253 {
		return Beacon{}, errors.New("beacon tailscale name too long")
	}
	return b, nil
}

// IsProbe reports whether a datagram is a discovery probe.
func IsProbe(data []byte) bool {
	return string(data) == ProbeToken
}

// TailscaleIP returns the laptop's Tailscale IPv4 address, or "".
// Tailscale uses addresses in 100.64.0.0/10.
func TailscaleIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		byName := strings.Contains(strings.ToLower(iface.Name), "tailscale")
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil {
				continue
			}
			if byName || isTailscaleRange(ip4) {
				return ip4.String()
			}
		}
	}
	return ""
}

func isTailscaleRange(ip4 net.IP) bool {
	return ip4[0] == 100 && ip4[1]&0xC0 == 64
}

// LocalIPv4s returns the non-loopback IPv4 addresses of the laptop.
func LocalIPv4s() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLinkLocalUnicast() {
				continue
			}
			out = append(out, ip4.String())
			if len(out) >= maxIPs {
				return out
			}
		}
	}
	return out
}

// ListenAndAnnounce starts the UDP listener (probe replies) and the periodic
// beacon sender. It returns when the socket is bound; both loops stop when ctx
// is cancelled.
func ListenAndAnnounce(ctx context.Context, udpPort int, interval time.Duration, info func() Beacon, logf func(string, ...any)) error {
	if interval <= 0 {
		interval = 3 * time.Second
	}
	conn, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", udpPort))
	if err != nil {
		return err
	}
	if uc, ok := conn.(*net.UDPConn); ok {
		_ = uc.SetReadBuffer(16 << 10)
		_ = uc.SetWriteBuffer(16 << 10)
	}
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()
	go answerProbes(ctx, conn, info)
	go announceLoop(ctx, udpPort, interval, info, logf)
	return nil
}

type rateLimiter struct {
	mu     sync.Mutex
	window time.Time
	count  int
}

func (r *rateLimiter) allow(now time.Time, max int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now.Sub(r.window) >= time.Second {
		r.window = now
		r.count = 0
	}
	if r.count >= max {
		return false
	}
	r.count++
	return true
}

func answerProbes(ctx context.Context, conn net.PacketConn, info func() Beacon) {
	buf := make([]byte, 256)
	var limiter rateLimiter
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		if !IsProbe(buf[:n]) {
			continue
		}
		if !limiter.allow(time.Now(), 20) {
			continue
		}
		reply := EncodeBeacon(info())
		_, _ = conn.WriteTo(reply, addr)
	}
}

type target struct {
	ip   net.IP
	port int
}

func announceLoop(ctx context.Context, udpPort int, interval time.Duration, info func() Beacon, logf func(string, ...any)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		beacon := EncodeBeacon(info())
		sendBeacon(udpPort, beacon, logf)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sendBeacon(udpPort int, beacon []byte, logf func(string, ...any)) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return
	}
	sent := false
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLinkLocalUnicast() {
				continue
			}
			mask := ipNet.Mask
			if len(mask) == net.IPv6len {
				mask = mask[12:]
			}
			if len(mask) != net.IPv4len {
				continue
			}
			// Directed broadcast of this subnet (for example 192.168.43.255).
			bcast := make(net.IP, net.IPv4len)
			for i := 0; i < net.IPv4len; i++ {
				bcast[i] = ip4[i] | ^mask[i]
			}
			sendTo(net.IPv4zero, &net.UDPAddr{IP: bcast, Port: udpPort}, beacon)
			sent = true
			// Multicast, with this interface as the source.
			sendMulticast(ip4, udpPort, beacon)
		}
	}
	_ = sent
	// Limited broadcast, for networks where the directed address is filtered.
	sendTo(net.IPv4zero, &net.UDPAddr{IP: net.IPv4bcast, Port: udpPort}, beacon)
}

func sendTo(local net.IP, dst *net.UDPAddr, payload []byte) {
	conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: local, Port: 0}, dst)
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = conn.Write(payload)
}

func sendMulticast(local net.IP, udpPort int, payload []byte) {
	dst := &net.UDPAddr{IP: net.ParseIP(MulticastGroup).To4(), Port: udpPort}
	sendTo(local, dst, payload)
}
