package server_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"goapp/internal/ratelimit"
	"goapp/internal/server"
)

// echoIP là module giả: trả về IP mà handler nhìn thấy.
type echoIP struct{}

func (echoIP) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(ratelimit.IP(r)))
	})
	mux.HandleFunc("POST /api/v1/rooms", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
}

func serve(h http.Handler, method, path, remote string, header http.Header) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.RemoteAddr = remote
	for k, v := range header {
		r.Header[k] = v
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestRealIP(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	tests := []struct {
		name  string
		trust bool
		xff   []string
		want  string
	}{
		{"no proxy: header ignored", false, []string{"1.1.1.1"}, "10.0.0.2"},
		{"proxy: single entry", true, []string{"203.0.113.9"}, "203.0.113.9"},
		// Người dùng tự gửi "6.6.6.6" để giả IP; proxy nối IP thật vào cuối.
		{"proxy: spoofed entry ignored", true, []string{"6.6.6.6, 203.0.113.9"}, "203.0.113.9"},
		{"proxy: several headers, last wins", true, []string{"6.6.6.6", "203.0.113.9"}, "203.0.113.9"},
		{"proxy: garbage keeps remote addr", true, []string{"not-an-ip"}, "10.0.0.2"},
		{"proxy: no header", true, nil, "10.0.0.2"},
		{"proxy: ipv6", true, []string{"2001:db8::1"}, "2001:db8::1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := server.Handler(server.Options{TrustProxy: tt.trust}, log, nil, echoIP{})
			header := http.Header{}
			if tt.xff != nil {
				header["X-Forwarded-For"] = tt.xff
			}
			w := serve(h, http.MethodGet, "/api/ip", "10.0.0.2:4000", header)
			if got := w.Body.String(); got != tt.want {
				t.Errorf("ip = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := server.Routes(slog.New(slog.DiscardHandler), nil)
	w := serve(h, http.MethodGet, "/healthz", "10.0.0.2:4000", nil)
	for _, k := range []string{"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy"} {
		if w.Header().Get(k) == "" {
			t.Errorf("missing header %s", k)
		}
	}
}

func TestRateLimitPerIPAndPath(t *testing.T) {
	opts := server.Options{
		TrustProxy: true,
		Limits: []server.Limit{
			{Method: http.MethodPost, Prefix: "/api/v1/rooms", Limiter: ratelimit.New(0.001, 2)},
		},
	}
	h := server.Handler(opts, slog.New(slog.DiscardHandler), nil, echoIP{})
	from := func(ip string) http.Header { return http.Header{"X-Forwarded-For": {ip}} }

	for i, want := range []int{201, 201, 429} {
		if w := serve(h, http.MethodPost, "/api/v1/rooms", "10.0.0.1:1", from("198.51.100.1")); w.Code != want {
			t.Errorf("create %d: status = %d, want %d", i+1, w.Code, want)
		}
	}
	// IP khác (qua cùng một proxy) không bị ảnh hưởng: chứng tỏ khoá theo IP thật, không theo IP proxy.
	if w := serve(h, http.MethodPost, "/api/v1/rooms", "10.0.0.1:1", from("198.51.100.2")); w.Code != 201 {
		t.Errorf("other ip: status = %d, want 201", w.Code)
	}
	// Đường dẫn không có luật thì không bị giới hạn.
	for range 5 {
		if w := serve(h, http.MethodGet, "/api/ip", "10.0.0.1:1", from("198.51.100.1")); w.Code != 200 {
			t.Fatalf("unlimited path: status = %d", w.Code)
		}
	}
}
