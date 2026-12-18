package game

import (
	"errors"
	"log/slog"
	mrand "math/rand/v2"
	"strconv"
	"sync"
	"time"

	"goapp/internal/quiz"
)

// ErrTooManyRooms được trả khi server đã đạt số phòng tối đa.
var ErrTooManyRooms = errors.New("too many rooms")

// Config chứa các giới hạn và thời gian của phần chơi realtime.
type Config struct {
	MaxRooms          int
	MaxPlayers        int           // số người chơi tối đa mỗi phòng
	IdleTimeout       time.Duration // phòng không còn ai kết nối quá lâu thì tự đóng
	IdleCheckInterval time.Duration
	HelloTimeout      time.Duration // thời gian chờ message "hello" sau khi kết nối
	PingInterval      time.Duration
	WriteTimeout      time.Duration
	SendBuffer        int           // số message tối đa chờ gửi cho mỗi client
	StartDelay        time.Duration // đếm ngược trước câu hỏi đầu tiên
	TimeLimitUnit     time.Duration // 1 đơn vị time_limit của câu hỏi; là 1 giây, test đặt nhỏ hơn để chạy nhanh
	// RevealDelay: công bố đáp án xong, chờ bấy lâu rồi tự sang câu tiếp theo (hoặc kết quả chung cuộc).
	// Chủ phòng vẫn bấm được để chuyển sớm. Đặt 0 thì tắt, luôn chờ chủ phòng bấm.
	RevealDelay time.Duration
	// ShuffleQuestions: xáo thứ tự câu hỏi mỗi khi bắt đầu ván (kể cả "Chơi lại").
	// Test tắt đi để biết trước câu nào đến trước.
	ShuffleQuestions bool
}

// DefaultConfig trả về cấu hình mặc định.
func DefaultConfig() Config {
	return Config{
		MaxRooms:          1000,
		MaxPlayers:        50,
		IdleTimeout:       10 * time.Minute,
		IdleCheckInterval: 30 * time.Second,
		HelloTimeout:      10 * time.Second,
		PingInterval:      20 * time.Second,
		WriteTimeout:      5 * time.Second,
		SendBuffer:        32,
		StartDelay:        3 * time.Second,
		TimeLimitUnit:     time.Second,
		RevealDelay:       8 * time.Second,
		ShuffleQuestions:  true,
	}
}

// Manager giữ danh sách các phòng đang mở, tra cứu theo mã phòng.
// Map rooms được nhiều goroutine (các HTTP request) dùng chung nên cần mutex.
type Manager struct {
	cfg Config
	log *slog.Logger

	mu    sync.Mutex
	rooms map[string]*Room
}

// NewManager tạo Manager mới.
func NewManager(log *slog.Logger, cfg Config) *Manager {
	return &Manager{cfg: cfg, log: log, rooms: make(map[string]*Room)}
}

// Create mở phòng mới cho bộ câu hỏi và khởi chạy goroutine của phòng.
func (m *Manager) Create(set quiz.Set) (*Room, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.rooms) >= m.cfg.MaxRooms {
		return nil, ErrTooManyRooms
	}
	// Mã phòng 4 chữ số, dễ đọc to cho cả phòng nghe. Thử lại nếu trùng.
	var code string
	for range 100 {
		c := strconv.Itoa(1000 + mrand.IntN(9000)) //nolint:gosec // mã 4 số vốn đoán được; quyền điều khiển phòng nằm ở token
		if _, taken := m.rooms[c]; !taken {
			code = c
			break
		}
	}
	if code == "" {
		return nil, ErrTooManyRooms
	}

	r := newRoom(code, set, m.cfg, m.log, m.remove)
	m.rooms[code] = r
	go r.run()
	return r, nil
}

// Get tìm phòng theo mã.
func (m *Manager) Get(code string) (*Room, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rooms[code]
	return r, ok
}

// Count trả về số phòng đang mở.
func (m *Manager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rooms)
}

// remove được Room gọi khi nó đóng.
func (m *Manager) remove(r *Room) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rooms[r.Code] == r {
		delete(m.rooms, r.Code)
	}
}

// CloseAll đóng mọi phòng và chờ chúng kết thúc (dùng khi tắt server).
func (m *Manager) CloseAll(reason string) {
	m.mu.Lock()
	rooms := make([]*Room, 0, len(m.rooms))
	for _, r := range m.rooms {
		rooms = append(rooms, r)
	}
	m.mu.Unlock() // nhả khoá trước khi chờ, vì Room.shutdown cũng gọi m.remove (cần khoá)

	for _, r := range rooms {
		r.Close(reason)
	}
	for _, r := range rooms {
		<-r.Done()
	}
}
