package joinlink

import (
	"crypto/tls"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestURL(t *testing.T) {
	tests := []struct {
		name   string
		public string
		host   string
		tls    bool
		lan    string
		want   string
	}{
		{"public url wins", "https://quiz.example.com/", "localhost:8080", false, "192.168.1.9", "https://quiz.example.com/play.html?code=1234"},
		{"lan address kept", "", "192.168.1.5:8080", false, "192.168.1.9", "http://192.168.1.5:8080/play.html?code=1234"},
		{"domain kept", "", "quiz.example.com", true, "192.168.1.9", "https://quiz.example.com/play.html?code=1234"},
		{"localhost replaced", "", "localhost:8080", false, "192.168.1.9", "http://192.168.1.9:8080/play.html?code=1234"},
		{"127.0.0.1 replaced", "", "127.0.0.1:8080", false, "10.0.0.7", "http://10.0.0.7:8080/play.html?code=1234"},
		{"ipv6 loopback replaced", "", "[::1]:8080", false, "192.168.1.9", "http://192.168.1.9:8080/play.html?code=1234"},
		{"no lan found", "", "localhost:8080", false, "", "http://localhost:8080/play.html?code=1234"},
		{"ipv6 without port", "", "[fe80::1]", false, "", "http://[fe80::1]/play.html?code=1234"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := New(tt.public)
			b.lanIP = func() string { return tt.lan }
			r := httptest.NewRequest("GET", "/", nil)
			r.Host = tt.host
			if tt.tls {
				r.TLS = &tls.ConnectionState{}
			}
			if got := b.URL(r, "1234"); got != tt.want {
				t.Errorf("URL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPick(t *testing.T) {
	c := func(iface, ip string) candidate { return candidate{iface, netip.MustParseAddr(ip)} }
	tests := []struct {
		name  string
		cands []candidate
		want  string
	}{
		{"empty", nil, ""},
		{"only public and ipv6", []candidate{c("eth0", "8.8.8.8"), c("eth0", "fe80::1")}, ""},
		{"prefer 192.168 over 10 and 172", []candidate{c("a", "172.20.0.2"), c("b", "10.1.2.3"), c("Wi-Fi", "192.168.1.10")}, "192.168.1.10"},
		{"skip virtual adapters", []candidate{c("vEthernet (WSL)", "192.168.80.1"), c("Ethernet", "10.0.0.5")}, "10.0.0.5"},
		{"first wins on tie", []candidate{c("Wi-Fi", "192.168.1.10"), c("Ethernet", "192.168.1.11")}, "192.168.1.10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pick(tt.cands); got != tt.want {
				t.Errorf("pick() = %q, want %q", got, tt.want)
			}
		})
	}
}
