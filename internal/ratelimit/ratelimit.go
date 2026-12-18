// Package ratelimit giới hạn số request của mỗi địa chỉ IP, theo thuật toán "token bucket".
//
// Hình dung mỗi IP có một cái xô chứa tối đa Burst đồng xu. Mỗi request lấy đi một đồng;
// xô hết xu thì request bị từ chối (HTTP 429). Xu được thêm lại đều đặn, Rate đồng mỗi giây.
// Nhờ vậy người dùng bình thường bấm nhanh vài cái vẫn được (nhờ Burst), còn kẻ spam liên tục
// thì bị chặn lại ở tốc độ Rate.
package ratelimit

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"goapp/internal/httpx"
)

// Limiter giữ một xô cho mỗi khoá (thường là IP). Dùng được từ nhiều goroutine cùng lúc.
type Limiter struct {
	rate  float64 // số đồng xu thêm vào mỗi giây
	burst float64 // sức chứa tối đa của xô

	mu      sync.Mutex
	buckets map[string]*bucket
	calls   int
	now     func() time.Time // thay được trong test
}

type bucket struct {
	tokens float64
	last   time.Time // lần cuối cập nhật số xu
}

// New tạo Limiter: tối đa burst request dồn dập, sau đó perSecond request mỗi giây.
func New(perSecond float64, burst int) *Limiter {
	return &Limiter{rate: perSecond, burst: float64(burst), buckets: map[string]*bucket{}, now: time.Now}
}

// Allow trả về true nếu key còn được phép gửi request. Nếu không, wait cho biết
// phải chờ bao lâu nữa mới có xu mới.
func (l *Limiter) Allow(key string) (ok bool, wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	// Dọn trước khi lấy xô, để không xoá nhầm xô của chính request này.
	l.calls++
	if l.calls%1024 == 0 {
		l.cleanup(now)
	}

	b, found := l.buckets[key]
	if !found {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	// Không chạy goroutine nào để "đổ thêm xu": chỉ cần tính xem từ lần trước tới giờ
	// đã tích được bao nhiêu xu.
	b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
	b.last = now

	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	return false, time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
}

// cleanup xoá xô của những IP lâu không quay lại (xô đã đầy trở lại thì giữ cũng như không),
// để map không phình to mãi.
func (l *Limiter) cleanup(now time.Time) {
	for key, b := range l.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*l.rate >= l.burst {
			delete(l.buckets, key)
		}
	}
}

// Middleware từ chối request (HTTP 429) khi IP đã vượt giới hạn.
// IP lấy từ r.RemoteAddr; nếu app chạy sau reverse proxy thì middleware RealIP của
// package server đã thay RemoteAddr bằng IP thật của người dùng.
func (l *Limiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, wait := l.Allow(IP(r))
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			httpx.WriteError(w, http.StatusTooManyRequests, "too many requests, slow down")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// IP trả về phần địa chỉ IP trong r.RemoteAddr ("1.2.3.4:5678" -> "1.2.3.4").
func IP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
