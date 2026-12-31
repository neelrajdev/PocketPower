package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestBeaconRoundTrip(t *testing.T) {
	in := Beacon{
		Name:      "NEEL-LAPTOP",
		Port:      47824,
		IPs:       []string{"192.168.1.20", "10.0.0.5"},
		Tailscale: "100.101.102.103",
		Version:   "1.0.0",
	}
	raw := EncodeBeacon(in)
	if len(raw) > 160 {
		t.Fatalf("beacon is too big: %d bytes", len(raw))
	}
	out, err := DecodeBeacon(raw)
	if err != nil {
		t.Fatal(err)
	}
	if out.Protocol != ProtocolVersion || out.Name != in.Name || out.Port != in.Port ||
		out.Tailscale != in.Tailscale || out.Version != in.Version || len(out.IPs) != 2 || out.IPs[1] != "10.0.0.5" {
		t.Fatalf("round trip changed the beacon: %+v", out)
	}
}

func TestDecodeBeaconRejectsBadData(t *testing.T) {
	good := func() map[string]any {
		return map[string]any{
			"pp":   1,
			"name": "LAPTOP",
			"port": 47824,
			"ips":  []string{"192.168.1.20"},
			"ts":   "100.64.0.1",
			"ver":  "1.0.0",
		}
	}
	encode := func(m map[string]any) []byte {
		raw, _ := json.Marshal(m)
		return raw
	}
	longName := strings.Repeat("A", 65)
	tooMany := make([]string, 9)
	for i := range tooMany {
		tooMany[i] = "192.168.1.1"
	}

	cases := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"not json", []byte("POCKETPOWER_DISCOVER_V1")},
		{"too big", []byte(`{"pp":1,"name":"` + strings.Repeat("A", 600) + `","port":1}`)},
		{"wrong protocol", encode(func() map[string]any { m := good(); m["pp"] = 2; return m }())},
		{"missing protocol", encode(func() map[string]any { m := good(); delete(m, "pp"); return m }())},
		{"empty name", encode(func() map[string]any { m := good(); m["name"] = "   "; return m }())},
		{"long name", encode(func() map[string]any { m := good(); m["name"] = longName; return m }())},
		{"port zero", encode(func() map[string]any { m := good(); m["port"] = 0; return m }())},
		{"port too high", encode(func() map[string]any { m := good(); m["port"] = 70000; return m }())},
		{"port is a string", encode(func() map[string]any { m := good(); m["port"] = "47824"; return m }())},
		{"bad ip", encode(func() map[string]any { m := good(); m["ips"] = []string{"not-an-ip"}; return m }())},
		{"too many ips", encode(func() map[string]any { m := good(); m["ips"] = tooMany; return m }())},
		{"long tailscale", encode(func() map[string]any { m := good(); m["ts"] = strings.Repeat("t", 254); return m }())},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeBeacon(tc.data); err == nil {
				t.Fatalf("bad beacon accepted: %s", tc.data)
			}
		})
	}
}

func TestDecodeBeaconAllowsOptionalFields(t *testing.T) {
	out, err := DecodeBeacon([]byte(`{"pp":1,"name":"PC","port":47824}`))
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "PC" || out.Tailscale != "" || len(out.IPs) != 0 {
		t.Fatalf("unexpected result: %+v", out)
	}
}

func TestIsProbe(t *testing.T) {
	if !IsProbe([]byte(ProbeToken)) {
		t.Fatal("probe not recognised")
	}
	if IsProbe([]byte(ProbeToken+" ")) || IsProbe(nil) || IsProbe([]byte(`{"pp":1}`)) {
		t.Fatal("non-probe accepted as probe")
	}
}

func TestTailscaleRange(t *testing.T) {
	yes := []string{"100.64.0.1", "100.101.102.103", "100.127.255.254"}
	no := []string{"192.168.1.1", "100.63.255.255", "100.128.0.1", "10.0.0.1"}
	for _, s := range yes {
		if !isTailscaleRange(net.ParseIP(s).To4()) {
			t.Fatalf("%s should be in the Tailscale range", s)
		}
	}
	for _, s := range no {
		if isTailscaleRange(net.ParseIP(s).To4()) {
			t.Fatalf("%s should not be in the Tailscale range", s)
		}
	}
}

// TestProbeGetsUnicastBeacon uses a spare port and loopback, so it does not
// depend on a real network.
func TestProbeGetsUnicastBeacon(t *testing.T) {
	port := freeUDPPort(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	info := func() Beacon {
		return Beacon{Name: "TEST-PC", Port: 47824, IPs: []string{"127.0.0.1"}, Version: "1.0.0"}
	}
	if err := ListenAndAnnounce(ctx, port, time.Hour, info, t.Logf); err != nil {
		t.Skipf("cannot bind UDP port %d: %v", port, err)
	}
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	target := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
	if _, err := conn.WriteTo(probePacket, target); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 512)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			t.Fatalf("no beacon reply: %v", err)
		}
		b, err := DecodeBeacon(buf[:n])
		if err != nil {
			continue // own probe or stray packet
		}
		if b.Name != "TEST-PC" || b.Port != 47824 {
			t.Fatalf("unexpected beacon: %+v", b)
		}
		return
	}
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

var _ = fmt.Sprintf
