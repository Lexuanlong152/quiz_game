package server

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"time"

	"goapp/internal/httpx"
	"goapp/internal/ratelimit"
)

type ctxKey int

const requestIDKey ctxKey = iota

const requestIDHeader = "X-Request-ID"

// RequestIDFrom lấy request ID từ context (rỗng nếu không có).
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// RequestID gắn ID cho mỗi request (dùng lại header X-Request-ID nếu client gửi).
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if id == "" || len(id) > 128 {
			id = rand.Text()
		}
		w.Header().Set(requestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

// Logger ghi log mỗi request: method, path, status, thời gian xử lý.
func Logger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			log.LogAttrs(r.Context(), slog.LevelInfo, "http request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", rec.status),
				slog.Int("bytes", rec.bytes),
				slog.Duration("duration", time.Since(start)),
				slog.String("request_id", RequestIDFrom(r.Context())),
				slog.String("ip", ratelimit.IP(r)),
			)
		})
	}
}

// RealIP thay IP của proxy bằng IP thật của người dùng. Khi chạy sau reverse proxy,
// r.RemoteAddr là IP của proxy chứ không phải của người dùng. Proxy ghi IP thật vào header
// X-Forwarded-For ("ip-gốc, proxy1, proxy2"), mỗi proxy nối thêm vào CUỐI. Phần tử cuối cùng
// là do chính proxy của ta ghi nên đáng tin; các phần tử phía trước thì người dùng tự điền
// được, không tin.
func RealIP(trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if !trustProxy {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ip, ok := lastForwardedFor(r.Header.Values("X-Forwarded-For")); ok {
				_, port, _ := net.SplitHostPort(r.RemoteAddr)
				r2 := *r // bản sao nông: middleware không nên sửa request gốc
				r2.RemoteAddr = net.JoinHostPort(ip.String(), port)
				r = &r2
			}
			next.ServeHTTP(w, r)
		})
	}
}

func lastForwardedFor(values []string) (netip.Addr, bool) {
	if len(values) == 0 {
		return netip.Addr{}, false
	}
	parts := strings.Split(values[len(values)-1], ",")
	ip, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1]))
	return ip, err == nil
}

// contentSecurityPolicy chỉ cho trang tải script, style, ảnh, kết nối từ chính domain của app.
// Kể cả khi kẻ xấu chèn được HTML vào trang (ví dụ qua tên người chơi), trình duyệt cũng
// không chạy script lạ đó. Vì vậy HTML không được dùng style="..." hay onclick="..." trực tiếp.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// SecurityHeaders thêm các header bảo mật cơ bản vào mọi response.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff") // không cho trình duyệt đoán sai loại file
		h.Set("X-Frame-Options", "DENY")           // không cho trang khác nhúng app vào iframe
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// rateLimit áp dụng luật giới hạn đầu tiên khớp với request.
func rateLimit(limits []Limit) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if len(limits) == 0 {
			return next
		}
		// Bọc sẵn next bằng middleware của từng luật, khỏi phải tạo lại mỗi request.
		limited := make([]http.Handler, len(limits))
		for i, l := range limits {
			limited[i] = l.Limiter.Middleware(next)
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for i, l := range limits {
				if (l.Method == "" || l.Method == r.Method) && strings.HasPrefix(r.URL.Path, l.Prefix) {
					limited[i].ServeHTTP(w, r)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Recover bắt panic trong handler, ghi log và trả 500 thay vì làm sập server.
func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if v := recover(); v != nil {
					if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
						panic(v)
					}
					log.ErrorContext(r.Context(), "panic recovered",
						"panic", v,
						"stack", string(debug.Stack()),
						"request_id", RequestIDFrom(r.Context()),
					)
					httpx.WriteError(w, http.StatusInternalServerError, "internal server error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status = code
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

// Unwrap cho phép http.ResponseController truy cập writer gốc (Flush, Hijack...).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
