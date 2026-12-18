// Package joinlink tạo đường link để người chơi vào phòng (dùng cho mã QR).
//
// Khó nhất là chọn đúng địa chỉ: chủ phòng thường mở trang bằng http://localhost:8080,
// nhưng điện thoại không vào được "localhost" (localhost của điện thoại là chính nó).
// Nên khi trang được mở bằng localhost, ta thay bằng địa chỉ IP LAN của máy chủ.
package joinlink

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

// Builder tạo link vào phòng.
type Builder struct {
	publicURL string        // ví dụ "https://donhanh.example.com"; rỗng = tự đoán theo request
	lanIP     func() string // tìm IP LAN; tách ra thành field để test thay được
}

// New tạo Builder. publicURL (biến môi trường PUBLIC_URL) là địa chỉ công khai của app
// khi đã deploy; để rỗng khi chạy trong mạng LAN, Builder sẽ tự đoán.
func New(publicURL string) *Builder {
	return &Builder{publicURL: strings.TrimRight(publicURL, "/"), lanIP: LANIP}
}

// URL trả về link vào phòng, ví dụ "http://192.168.1.10:8080/play.html?code=1234".
func (b *Builder) URL(r *http.Request, code string) string {
	return b.Base(r) + "/play.html?code=" + url.QueryEscape(code)
}

// Base trả về phần đầu của link (scheme + host), không có "/" ở cuối.
func (b *Builder) Base(r *http.Request) string {
	if b.publicURL != "" {
		return b.publicURL
	}

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}

	host, port := splitHostPort(r.Host)
	if isLoopback(host) {
		if ip := b.lanIP(); ip != "" {
			host = ip
		}
	}
	return scheme + "://" + joinHostPort(host, port)
}

// splitHostPort tách "localhost:8080" thành ("localhost", "8080").
// Khác net.SplitHostPort ở chỗ chấp nhận cả Host không có cổng ("example.com").
func splitHostPort(hostport string) (host, port string) {
	if h, p, err := net.SplitHostPort(hostport); err == nil {
		return h, p
	}
	return strings.Trim(hostport, "[]"), ""
}

func joinHostPort(host, port string) string {
	if port == "" {
		if strings.Contains(host, ":") { // IPv6 phải nằm trong [...]
			return "[" + host + "]"
		}
		return host
	}
	return net.JoinHostPort(host, port)
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// LANIP tìm địa chỉ IPv4 của máy trong mạng LAN (ví dụ 192.168.1.10). Trả "" nếu không có.
func LANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var cands []candidate
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			prefix, err := netip.ParsePrefix(a.String()) // dạng "192.168.1.10/24"
			if err != nil {
				continue
			}
			cands = append(cands, candidate{iface: ifc.Name, ip: prefix.Addr()})
		}
	}
	return pick(cands)
}

type candidate struct {
	iface string
	ip    netip.Addr
}

// Card mạng ảo (Docker, WSL, máy ảo) có IP riêng mà điện thoại không vào được.
var virtualIfaces = []string{"vethernet", "docker", "br-", "veth", "virtualbox", "vmware", "wsl", "tailscale", "zerotier"}

// pick chọn IP hợp lý nhất: IPv4 riêng (private), bỏ card mạng ảo,
// ưu tiên 192.168.x.x (wifi gia đình) rồi tới 10.x.x.x, cuối cùng 172.16-31.x.x.
func pick(cands []candidate) string {
	rank := func(c candidate) int {
		ip := c.ip.Unmap()
		if !ip.Is4() || !ip.IsPrivate() {
			return -1
		}
		name := strings.ToLower(c.iface)
		for _, v := range virtualIfaces {
			if strings.Contains(name, v) {
				return -1
			}
		}
		switch ip.As4()[0] {
		case 192:
			return 3
		case 10:
			return 2
		default:
			return 1
		}
	}

	best := slices.MaxFunc(append([]candidate{{}}, cands...), func(a, b candidate) int {
		return rank(a) - rank(b)
	})
	if rank(best) < 0 {
		return ""
	}
	return best.ip.Unmap().String()
}
