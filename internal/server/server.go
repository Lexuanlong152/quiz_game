// Package server lắp ráp router, middleware và http.Server.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"goapp/internal/config"
	"goapp/internal/httpx"
	"goapp/internal/ratelimit"
)

// Module là một nhóm route tự đăng ký vào mux, ví dụ task.Handler, quiz.Handler.
type Module interface {
	Register(mux *http.ServeMux)
}

// Pinger kiểm tra một dependency còn sống không (ví dụ database).
type Pinger interface {
	Ping(ctx context.Context) error
}

// Options là các tuỳ chọn khi chạy thật trên Internet.
type Options struct {
	// TrustProxy: tin header X-Forwarded-For để biết IP thật của người dùng.
	// Chỉ bật khi app nằm sau reverse proxy (Caddy, Nginx...) và không ai gọi thẳng vào app được;
	// nếu không, kẻ xấu tự điền header này để giả IP, lách giới hạn tần suất.
	TrustProxy bool
	// Limits: giới hạn số request mỗi IP, xét theo thứ tự, áp dụng luật đầu tiên khớp.
	Limits []Limit
}

// Limit áp dụng một Limiter cho các request khớp Method (rỗng = mọi method) và bắt đầu bằng Prefix.
type Limit struct {
	Method  string
	Prefix  string
	Limiter *ratelimit.Limiter
}

// DefaultLimits là giới hạn dùng khi chạy thật. Lưu ý cả lớp học dùng chung wifi thường
// ra Internet bằng cùng một IP, nên giới hạn cho WebSocket phải rộng rãi.
func DefaultLimits() []Limit {
	return []Limit{
		// Tạo phòng: tối đa 10 phòng liền một lúc, sau đó 1 phòng mỗi 10 giây.
		{Method: http.MethodPost, Prefix: "/api/v1/rooms", Limiter: ratelimit.New(0.1, 10)},
		// Kết nối vào phòng: 100 kết nối dồn dập (cả lớp cùng vào), sau đó 2 kết nối mỗi giây.
		{Prefix: "/ws/", Limiter: ratelimit.New(2, 100)},
		// Các API khác: 100 request dồn dập, sau đó 10 request mỗi giây.
		{Prefix: "/api/", Limiter: ratelimit.New(10, 100)},
	}
}

// New tạo http.Server với đầy đủ route và middleware, cấu hình cho chạy thật.
func New(cfg config.Config, log *slog.Logger, db Pinger, modules ...Module) *http.Server {
	opts := Options{TrustProxy: cfg.TrustProxy, Limits: DefaultLimits()}
	return &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           Handler(opts, log, db, modules...),
		ReadTimeout:       cfg.ReadTimeout,
		ReadHeaderTimeout: cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError),
	}
}

// Routes trả về handler gốc không giới hạn tần suất (dùng trong test). db có thể nil.
func Routes(log *slog.Logger, db Pinger, modules ...Module) http.Handler {
	return Handler(Options{}, log, db, modules...)
}

// Handler trả về handler gốc của ứng dụng: mux + chuỗi middleware.
func Handler(opts Options, log *slog.Logger, db Pinger, modules ...Module) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if db != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := db.Ping(ctx); err != nil {
				log.WarnContext(r.Context(), "health check failed", "error", err)
				httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "database": "down"})
				return
			}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	for _, m := range modules {
		m.Register(mux)
	}

	// Thứ tự, từ ngoài vào trong:
	// RealIP -> RequestID -> Logger -> Recover -> SecurityHeaders -> RateLimit -> mux.
	// RealIP đứng đầu để mọi lớp sau (log, giới hạn tần suất) đều thấy IP thật;
	// Logger đứng trước RateLimit để request bị chặn (429) vẫn được ghi log.
	var h http.Handler = mux
	h = rateLimit(opts.Limits)(h)
	h = SecurityHeaders(h)
	h = Recover(log)(h)
	h = Logger(log)(h)
	h = RequestID(h)
	h = RealIP(opts.TrustProxy)(h)
	return h
}
