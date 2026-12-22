package game

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"goapp/internal/quiz"
)

const maxNicknameLen = 20

// JoinError là lý do không vào được phòng; Code để client hiển thị thông báo phù hợp.
type JoinError struct {
	Code    string
	Message string
}

func (e *JoinError) Error() string { return e.Message }

var errRoomClosed = &JoinError{"room_closed", "room is closed"}

type player struct {
	id       int
	nickname string
	token    string
	client   *client // nil khi người chơi đang mất kết nối
	score    int
	last     *answerResultData // kết quả câu vừa công bố, gửi lại nếu người chơi vào lại lúc đang công bố
}

// ---- Các sự kiện gửi vào Room ----

type event any

type joinEvent struct {
	c     *client
	hello helloData
	reply chan error // nil nghĩa là vào phòng thành công
}

type leaveEvent struct{ c *client }

type messageEvent struct {
	c    *client
	data []byte
}

type closeEvent struct{ reason string }

type infoEvent struct{ reply chan RoomInfo }

// Room là một phòng chơi.
type Room struct {
	// Các field này không đổi sau khi tạo, goroutine nào đọc cũng an toàn.
	Code      string
	hostToken string
	pool      []quiz.Question // mọi câu hỏi phòng này có thể dùng
	createdAt time.Time
	cfg       Config
	log       *slog.Logger
	onClose   func(*Room)

	events chan event
	done   chan struct{} // bị đóng khi phòng kết thúc

	// Trạng thái phòng: CHỈ goroutine run() được đọc/ghi, nên không cần mutex.
	state      string
	host       *client
	players    []*player
	clients    map[*client]bool // mọi kết nối đang thuộc phòng (host + người chơi)
	nextID     int
	lastActive time.Time

	// Trạng thái vòng chơi (xem game_flow.go).
	set          quiz.Set        // set.Questions là các câu của ván hiện tại
	deck         []quiz.Question // các câu đã xáo nhưng chưa hỏi, chỉ dùng khi set.PerGame > 0
	qIndex       int             // câu hỏi hiện tại, bắt đầu từ 0
	qStart       time.Time       // lúc câu hỏi hiện tại bắt đầu
	qLimit       time.Duration   // thời gian trả lời của câu hiện tại
	answers      map[int]answer  // playerID -> câu trả lời cho câu hiện tại
	timer        *time.Timer     // hẹn giờ chuyển trạng thái (hết đếm ngược, hết giờ trả lời, hết giờ xem đáp án)
	phaseEnd     time.Time       // lúc timer sẽ kêu
	lastReveal   *revealData     // nội dung "reveal" gần nhất, gửi lại cho người vào lại
	lastGameOver []byte          // message "game_over", gửi lại cho người vào lại
}

func newRoom(code string, set quiz.Set, cfg Config, log *slog.Logger, onClose func(*Room)) *Room {
	now := time.Now()
	return &Room{
		Code:       code,
		hostToken:  rand.Text(),
		set:        set,
		pool:       set.Questions,
		createdAt:  now,
		cfg:        cfg,
		log:        log.With("room", code),
		onClose:    onClose,
		events:     make(chan event, 64),
		done:       make(chan struct{}),
		state:      stateLobby,
		clients:    make(map[*client]bool),
		nextID:     1,
		lastActive: now,
	}
}

// post gửi sự kiện vào phòng. Trả về false nếu phòng đã đóng.
// Nếu không có nhánh <-r.done, goroutine gửi sẽ bị treo mãi mãi khi phòng đã đóng.
func (r *Room) post(e event) bool {
	select {
	case r.events <- e:
		return true
	case <-r.done:
		return false
	}
}

// Close yêu cầu đóng phòng (không chờ).
func (r *Room) Close(reason string) { r.post(closeEvent{reason}) }

// Done trả về channel bị đóng khi phòng kết thúc.
func (r *Room) Done() <-chan struct{} { return r.done }

// Info lấy thông tin phòng. ok = false nếu phòng đã đóng.
func (r *Room) Info() (info RoomInfo, ok bool) {
	reply := make(chan RoomInfo, 1)
	if !r.post(infoEvent{reply}) {
		return RoomInfo{}, false
	}
	select {
	case info = <-reply:
		return info, true
	case <-r.done:
		// Phòng có thể đã trả lời rồi mới đóng: kiểm tra reply thêm một lần.
		select {
		case info = <-reply:
			return info, true
		default:
			return RoomInfo{}, false
		}
	}
}

// run là vòng lặp chính của phòng: lần lượt xử lý từng sự kiện, mỗi lúc chỉ một.
func (r *Room) run() {
	ticker := time.NewTicker(r.cfg.IdleCheckInterval)
	defer ticker.Stop()
	r.log.Info("room opened", "quiz_set", r.set.Title)

	for {
		// Channel nil không bao giờ nhận được gì, nên khi không có timer, nhánh này tự "tắt".
		var timerC <-chan time.Time
		if r.timer != nil {
			timerC = r.timer.C
		}

		select {
		case e := <-r.events:
			r.handle(e)
		case <-timerC:
			r.timer = nil
			r.onTimer()
		case now := <-ticker.C:
			// Không còn ai kết nối trong một thời gian thì tự đóng, tránh phòng "ma" chiếm RAM.
			if len(r.clients) == 0 && now.Sub(r.lastActive) >= r.cfg.IdleTimeout {
				r.shutdown("idle")
			}
		}
		select {
		case <-r.done:
			return
		default:
		}
	}
}

func (r *Room) handle(e event) {
	switch e := e.(type) {
	case joinEvent:
		err := r.join(e.c, e.hello)
		e.reply <- err
		if err == nil {
			r.lastActive = time.Now()
			r.broadcastLobby()
			r.sendState(e.c) // vào lại giữa trò chơi: gửi màn hình hiện tại
		}
	case leaveEvent:
		if r.clients[e.c] {
			r.drop(e.c)
			r.lastActive = time.Now()
			// Người duy nhất chưa trả lời vừa rời đi: công bố luôn, không bắt mọi người chờ hết giờ.
			if !r.revealIfAllAnswered() {
				r.broadcastLobby()
			}
		}
	case messageEvent:
		r.handleMessage(e.c, e.data)
	case closeEvent:
		r.shutdown(e.reason)
	case infoEvent:
		e.reply <- r.info()
	}
}

// ---- Vào phòng ----

func (r *Room) join(c *client, h helloData) error {
	switch h.Role {
	case roleHost:
		return r.joinHost(c, h.Token)
	case rolePlayer:
		return r.joinPlayer(c, h)
	default:
		return &JoinError{"bad_request", `role must be "host" or "player"`}
	}
}

func (r *Room) joinHost(c *client, token string) error {
	// So sánh thời gian hằng (constant time) để không lộ token qua thời gian phản hồi.
	if subtle.ConstantTimeCompare([]byte(token), []byte(r.hostToken)) != 1 {
		return &JoinError{"bad_token", "invalid host token"}
	}
	if r.host != nil {
		// Chủ phòng mở ở tab mới: tab cũ bị thay thế.
		r.send(r.host, encode(msgReplaced, nil))
		r.drop(r.host)
	}
	c.isHost = true
	r.host = c
	r.clients[c] = true
	r.send(c, encode(msgWelcome, welcomeData{Role: roleHost}))
	return nil
}

func (r *Room) joinPlayer(c *client, h helloData) error {
	// Có token hợp lệ: người chơi cũ vào lại (tải lại trang, mất mạng rồi có lại...).
	if h.Token != "" {
		for _, p := range r.players {
			if subtle.ConstantTimeCompare([]byte(h.Token), []byte(p.token)) == 1 {
				if p.client != nil {
					r.send(p.client, encode(msgReplaced, nil))
					r.drop(p.client)
				}
				r.attach(c, p)
				return nil
			}
		}
		// Token không khớp (ví dụ phòng cũ đã đóng): coi như người mới.
	}

	if r.state != stateLobby {
		return &JoinError{"game_started", "the game has already started"}
	}
	nickname := strings.TrimSpace(h.Nickname)
	if n := utf8.RuneCountInString(nickname); n == 0 || n > maxNicknameLen {
		return &JoinError{"nickname_invalid", "nickname must be between 1 and 20 characters"}
	}
	for _, p := range r.players {
		if strings.EqualFold(p.nickname, nickname) {
			return &JoinError{"nickname_taken", "nickname is already taken"}
		}
	}
	if len(r.players) >= r.cfg.MaxPlayers {
		return &JoinError{"room_full", "room is full"}
	}

	p := &player{id: r.nextID, nickname: nickname, token: rand.Text()}
	r.nextID++
	r.players = append(r.players, p)
	r.attach(c, p)
	r.log.Info("player joined", "player_id", p.id, "nickname", p.nickname)
	return nil
}

func (r *Room) attach(c *client, p *player) {
	c.playerID = p.id
	p.client = c
	r.clients[c] = true
	r.send(c, encode(msgWelcome, welcomeData{
		Role: rolePlayer, PlayerID: p.id, Nickname: p.nickname, Token: p.token,
	}))
}

// ---- Message từ client ----

func (r *Room) handleMessage(c *client, data []byte) {
	if !r.clients[c] {
		return // kết nối đã bị loại khỏi phòng, bỏ qua
	}
	r.lastActive = time.Now()

	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		r.sendError(c, "bad_message", "message must be JSON")
		return
	}

	switch {
	case c.isHost && env.Type == msgKick:
		var k kickData
		if err := json.Unmarshal(env.Data, &k); err != nil {
			r.sendError(c, "bad_message", "invalid kick data")
			return
		}
		if p := r.findPlayer(k.PlayerID); p != nil {
			if p.client != nil {
				r.send(p.client, encode(msgKicked, nil))
			}
			r.removePlayer(p)
			r.log.Info("player kicked", "player_id", p.id, "nickname", p.nickname)
			if !r.revealIfAllAnswered() {
				r.broadcastLobby()
			}
		} else {
			r.sendError(c, "player_not_found", "player not found")
		}

	case c.isHost && env.Type == msgCloseRoom:
		r.shutdown("closed_by_host")

	case c.isHost && env.Type == msgStart:
		r.startGame(c)

	case c.isHost && env.Type == msgNext:
		r.next(c)

	case c.isHost && env.Type == msgPlayAgain:
		r.playAgain(c)

	case !c.isHost && env.Type == msgAnswer:
		var a answerData
		if err := json.Unmarshal(env.Data, &a); err != nil {
			r.sendError(c, "bad_message", "invalid answer data")
			return
		}
		r.submitAnswer(c, a)

	case !c.isHost && env.Type == msgLeave:
		if p := r.findPlayer(c.playerID); p != nil {
			r.removePlayer(p)
			r.log.Info("player left", "player_id", p.id, "nickname", p.nickname)
			if !r.revealIfAllAnswered() {
				r.broadcastLobby()
			}
		}

	default:
		r.sendError(c, "unknown_type", "unknown message type: "+env.Type)
	}
}

// ---- Tiện ích nội bộ (chỉ gọi từ goroutine run) ----

func (r *Room) findPlayer(id int) *player {
	for _, p := range r.players {
		if p.id == id {
			return p
		}
	}
	return nil
}

func (r *Room) removePlayer(p *player) {
	if p.client != nil {
		r.drop(p.client)
	}
	delete(r.answers, p.id)
	r.players = slices.DeleteFunc(r.players, func(x *player) bool { return x == p })
}

// send bỏ message vào hàng đợi của client mà KHÔNG chờ.
// Hàng đợi đầy nghĩa là client quá chậm: ngắt kết nối nó thay vì làm cả phòng chờ theo.
func (r *Room) send(c *client, msg []byte) {
	select {
	case c.send <- msg:
	default:
		r.log.Warn("client too slow, disconnecting", "player_id", c.playerID, "host", c.isHost)
		r.drop(c)
	}
}

func (r *Room) sendError(c *client, code, message string) {
	r.send(c, encode(msgError, errorData{Code: code, Message: message}))
}

// drop loại một kết nối khỏi phòng và đóng channel send của nó (writeLoop sẽ kết thúc).
// Người chơi vẫn còn trong danh sách, chỉ bị đánh dấu mất kết nối, để có thể vào lại.
func (r *Room) drop(c *client) {
	if !r.clients[c] {
		return
	}
	delete(r.clients, c)
	close(c.send)
	if c == r.host {
		r.host = nil
		return
	}
	for _, p := range r.players {
		if p.client == c {
			p.client = nil
		}
	}
}

func (r *Room) broadcastLobby() {
	// Nếu trong lúc gửi có client bị ngắt vì quá chậm, danh sách vừa gửi đã cũ: gửi lại.
	for range 3 {
		before := len(r.clients)
		msg := encode(msgLobby, r.lobby())
		for c := range r.clients {
			r.send(c, msg)
		}
		if len(r.clients) == before {
			return
		}
	}
}

func (r *Room) lobby() lobbyData {
	players := make([]playerView, len(r.players))
	for i, p := range r.players {
		_, answered := r.answers[p.id]
		players[i] = playerView{
			ID:        p.id,
			Nickname:  p.nickname,
			Connected: p.client != nil,
			Score:     p.score,
			Answered:  answered && r.state == stateQuestion,
		}
	}
	return lobbyData{
		Code:          r.Code,
		State:         r.state,
		QuizSet:       summarize(r.set),
		HostConnected: r.host != nil,
		Players:       players,
	}
}

func (r *Room) info() RoomInfo {
	return RoomInfo{
		Code:          r.Code,
		State:         r.state,
		QuizSet:       summarize(r.set),
		PlayerCount:   len(r.players),
		HostConnected: r.host != nil,
		CreatedAt:     r.createdAt,
	}
}

func (r *Room) shutdown(reason string) {
	r.stopTimer()
	msg := encode(msgRoomClosed, roomClosedData{Reason: reason})
	for c := range r.clients {
		select {
		case c.send <- msg:
		default:
		}
		close(c.send)
	}
	clear(r.clients)
	r.host = nil
	close(r.done)
	r.onClose(r)
	r.log.Info("room closed", "reason", reason)
}

func summarize(s quiz.Set) SetSummary {
	n := s.QuestionCount
	if len(s.Questions) > 0 {
		n = len(s.Questions)
	}
	if s.PerGame > 0 {
		n = min(n, s.PerGame)
	}
	return SetSummary{ID: s.ID, Title: s.Title, QuestionCount: n}
}
