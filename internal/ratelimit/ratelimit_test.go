package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeClock là đồng hồ giả: test tự tua thời gian, không phải ngủ thật.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time      { return c.t }
func (c *fakeClock) add(d time.Duration) { c.t = c.t.Add(d) }
func newTestLimiter(rate float64, burst int) (*Limiter, *fakeClock) {
	c := &fakeClock{t: time.Unix(1_000_000, 0)}
	l := New(rate, burst)
	l.now = c.now
	return l, c
}

func TestAllowBurstThenRate(t *testing.T) {
	l, clock := newTestLimiter(2, 3) // 3 request dồn dập, sau đó 2 request/giây

	for i := range 3 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d trong burst bị từ chối", i+1)
		}
	}
	ok, wait := l.Allow("a")
	if ok {
		t.Fatal("request thứ 4 lẽ ra bị từ chối")
	}
	if wait != 500*time.Millisecond {
		t.Errorf("wait = %v, want 500ms", wait)
	}

	// IP khác có xô riêng.
	if ok, _ := l.Allow("b"); !ok {
		t.Error("IP khác bị chặn oan")
	}

	clock.add(500 * time.Millisecond) // tích được 1 xu
	if ok, _ := l.Allow("a"); !ok {
		t.Error("sau 0.5s lẽ ra có 1 xu mới")
	}
	if ok, _ := l.Allow("a"); ok {
		t.Error("chỉ có 1 xu mới, request thứ hai phải bị chặn")
	}

	clock.add(time.Hour) // xô đầy lại nhưng không vượt quá burst
	for i := range 3 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("sau 1 giờ, request %d bị từ chối", i+1)
		}
	}
	if ok, _ := l.Allow("a"); ok {
		t.Error("xô không được chứa quá burst")
	}
}

func TestCleanupRemovesIdleBuckets(t *testing.T) {
	l, clock := newTestLimiter(1, 1)
	for i := range 1023 {
		l.Allow(string(rune('A' + i%50)))
	}
	clock.add(time.Minute) // mọi xô đã đầy lại
	l.Allow("z")           // lần gọi thứ 1024 kích hoạt dọn dẹp
	if n := len(l.buckets); n != 1 {
		t.Errorf("còn %d xô sau khi dọn, want 1 (chỉ xô của z vừa dùng)", n)
	}
}

func TestMiddleware(t *testing.T) {
	l, _ := newTestLimiter(1, 2)
	h := l.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	codes := make([]int, 3)
	for i := range codes {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/rooms", nil)
		r.RemoteAddr = "203.0.113.7:51000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		codes[i] = w.Code
		if w.Code == http.StatusTooManyRequests && w.Header().Get("Retry-After") != "1" {
			t.Errorf("Retry-After = %q, want 1", w.Header().Get("Retry-After"))
		}
	}
	if codes[0] != 200 || codes[1] != 200 || codes[2] != http.StatusTooManyRequests {
		t.Errorf("codes = %v, want [200 200 429]", codes)
	}
}
