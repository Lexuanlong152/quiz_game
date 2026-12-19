package game

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/coder/websocket"

	"goapp/internal/httpx"
	"goapp/internal/joinlink"
	"goapp/internal/qrsvg"
	"goapp/internal/quiz"
)

// QuizSource là thứ game cần từ quiz: lấy bộ câu hỏi kèm câu hỏi.
// Khai báo interface nhỏ ngay tại nơi dùng (thay vì phụ thuộc cả quiz.Service)
// giúp viết test dễ: chỉ cần một struct giả có các hàm này.
type QuizSource interface {
	GetSet(ctx context.Context, id int64) (quiz.Set, error)
	RandomSet(ctx context.Context) (quiz.Set, error)
}

// Handler phơi phần phòng chơi ra HTTP và WebSocket.
type Handler struct {
	mgr     *Manager
	quizzes QuizSource
	links   *joinlink.Builder
	log     *slog.Logger
}

// NewHandler tạo Handler mới. links tạo đường link (và mã QR) để người chơi vào phòng.
func NewHandler(mgr *Manager, quizzes QuizSource, links *joinlink.Builder, log *slog.Logger) *Handler {
	return &Handler{mgr: mgr, quizzes: quizzes, links: links, log: log}
}

// Register gắn các route vào mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/rooms", h.createRoom)
	mux.HandleFunc("GET /api/v1/rooms/{code}", h.getRoom)
	mux.HandleFunc("GET /api/v1/rooms/{code}/qr.svg", h.roomQR)
	mux.HandleFunc("GET /ws/rooms/{code}", h.serveWS)
}

type createRoomInput struct {
	QuizSetID int64 `json:"quiz_set_id"`
	Random    bool  `json:"random"` // true: bốc câu từ mọi bộ, bỏ qua quiz_set_id
}

type createRoomOutput struct {
	Code      string     `json:"code"`
	HostToken string     `json:"host_token"` // chỉ trả một lần, dùng để kết nối với vai trò chủ phòng
	QuizSet   SetSummary `json:"quiz_set"`
	JoinURL   string     `json:"join_url"`
}

// roomOutput là RoomInfo kèm link vào phòng. Nhúng (embed) struct thì JSON sẽ
// "trải phẳng" các field của RoomInfo ra cùng cấp với join_url.
type roomOutput struct {
	RoomInfo
	JoinURL string `json:"join_url"`
}

func (h *Handler) createRoom(w http.ResponseWriter, r *http.Request) {
	var in createRoomInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			httpx.WriteError(w, he.Status, he.Message)
			return
		}
		httpx.WriteError(w, http.StatusBadRequest, "invalid request")
		return
	}

	var set quiz.Set
	var err error
	if in.Random {
		set, err = h.quizzes.RandomSet(r.Context())
	} else {
		set, err = h.quizzes.GetSet(r.Context(), in.QuizSetID)
	}
	switch {
	case errors.Is(err, quiz.ErrNotFound):
		writeFieldError(w, "quiz_set_id", "quiz set not found")
		return
	case err != nil:
		h.log.ErrorContext(r.Context(), "load quiz set", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	case len(set.Questions) == 0:
		writeFieldError(w, "quiz_set_id", "quiz set has no questions")
		return
	}

	room, err := h.mgr.Create(set)
	if errors.Is(err, ErrTooManyRooms) {
		httpx.WriteError(w, http.StatusServiceUnavailable, "too many rooms, try again later")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, createRoomOutput{
		Code:      room.Code,
		HostToken: room.hostToken,
		QuizSet:   summarize(set),
		JoinURL:   h.links.URL(r, room.Code),
	})
}

func (h *Handler) getRoom(w http.ResponseWriter, r *http.Request) {
	room, ok := h.mgr.Get(r.PathValue("code"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "room not found")
		return
	}
	info, ok := room.Info()
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "room not found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, roomOutput{RoomInfo: info, JoinURL: h.links.URL(r, room.Code)})
}

// roomQR trả về ảnh mã QR chứa link vào phòng: người chơi quét là vào thẳng trang nhập tên.
func (h *Handler) roomQR(w http.ResponseWriter, r *http.Request) {
	room, ok := h.mgr.Get(r.PathValue("code"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "room not found")
		return
	}
	svg, err := qrsvg.Render(h.links.URL(r, room.Code))
	if err != nil {
		h.log.ErrorContext(r.Context(), "render qr", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	// Link phụ thuộc vào địa chỉ trang đang mở, nên không cho trình duyệt dùng lại ảnh cũ.
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(svg) //nolint:gosec // SVG do qrsvg tự tạo, không chứa dữ liệu người dùng nhập
}

// serveWS nâng cấp request HTTP thành kết nối WebSocket rồi phục vụ nó tới khi ngắt.
func (h *Handler) serveWS(w http.ResponseWriter, r *http.Request) {
	room, ok := h.mgr.Get(r.PathValue("code"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "room not found")
		return
	}

	// Không cần lo ReadTimeout/WriteTimeout của http.Server: khi nâng cấp lên WebSocket
	// (hijack), net/http tự gỡ các deadline đó. Xem TestConnectionOutlivesHTTPTimeouts.
	//
	// Mặc định Accept chỉ nhận kết nối từ trang cùng domain (chống trang lạ kết nối hộ).
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept đã tự trả lỗi HTTP
	}
	ws.SetReadLimit(4096)

	h.serveClient(r.Context(), room, ws)
}

func (h *Handler) serveClient(ctx context.Context, room *Room, ws *websocket.Conn) {
	cfg := h.mgr.cfg

	// 1. Message đầu tiên phải là "hello".
	helloCtx, cancel := context.WithTimeout(ctx, cfg.HelloTimeout)
	hello, err := readHello(helloCtx, ws)
	cancel()
	if err != nil {
		_ = ws.Close(websocket.StatusPolicyViolation, "first message must be hello")
		return
	}

	// 2. Khởi chạy goroutine ghi.
	c := newClient(ws, cfg.SendBuffer)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		c.writeLoop(cfg.PingInterval, cfg.WriteTimeout)
	}()

	// 3. Xin vào phòng và chờ phòng trả lời.
	if err := h.join(room, c, hello); err != nil {
		// Phòng không nhận client này, nên handler (không phải phòng) đóng channel send.
		var je *JoinError
		if !errors.As(err, &je) {
			je = &JoinError{"internal", "internal error"}
		}
		c.send <- encode(msgError, errorData{Code: je.Code, Message: je.Message})
		close(c.send)
		<-writerDone
		return
	}

	// 4. Vòng đọc: chuyển mọi message cho phòng xử lý, tới khi kết nối đứt.
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			break
		}
		if !room.post(messageEvent{c, data}) {
			break
		}
	}

	// 5. Báo phòng là client đã đi; phòng sẽ đóng channel send và writeLoop kết thúc.
	room.post(leaveEvent{c})
	<-writerDone
}

// join gửi yêu cầu vào phòng và chờ kết quả.
func (h *Handler) join(room *Room, c *client, hello helloData) error {
	reply := make(chan error, 1)
	if !room.post(joinEvent{c: c, hello: hello, reply: reply}) {
		return errRoomClosed
	}
	select {
	case err := <-reply:
		return err
	case <-room.Done():
		// Phòng có thể đã nhận client rồi mới đóng: kiểm tra reply thêm một lần,
		// nếu không sẽ đóng channel send hai lần (panic).
		select {
		case err := <-reply:
			return err
		default:
			return errRoomClosed
		}
	}
}

func readHello(ctx context.Context, ws *websocket.Conn) (helloData, error) {
	_, data, err := ws.Read(ctx)
	if err != nil {
		return helloData{}, err
	}
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil || env.Type != msgHello {
		return helloData{}, errors.New("expected hello")
	}
	var h helloData
	if err := json.Unmarshal(env.Data, &h); err != nil {
		return helloData{}, err
	}
	return h, nil
}

func writeFieldError(w http.ResponseWriter, field, msg string) {
	httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": msg, "field": field})
}
