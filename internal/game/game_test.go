package game_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"goapp/internal/game"
	"goapp/internal/joinlink"
	"goapp/internal/quiz"
	"goapp/internal/server"
)

// fakeQuizzes thay cho quiz.Service, để test không cần database.
type fakeQuizzes map[int64]quiz.Set

func (f fakeQuizzes) GetSet(_ context.Context, id int64) (quiz.Set, error) {
	s, ok := f[id]
	if !ok {
		return quiz.Set{}, quiz.ErrNotFound
	}
	return s, nil
}

// RandomSet gom câu hỏi của mọi bộ, mỗi ván bốc 1 câu.
func (f fakeQuizzes) RandomSet(context.Context) (quiz.Set, error) {
	set := quiz.Set{Title: "Ngẫu nhiên", PerGame: 1}
	for _, s := range f {
		set.Questions = append(set.Questions, s.Questions...)
	}
	return set, nil
}

var testQuizzes = fakeQuizzes{
	1: {ID: 1, Title: "Bộ 1", Questions: []quiz.Question{{ID: 1, Text: "?", Choices: []string{"a", "b"}}}},
	2: {ID: 2, Title: "Bộ rỗng"},
}

func testConfig() game.Config {
	cfg := game.DefaultConfig()
	cfg.MaxPlayers = 3
	cfg.HelloTimeout = time.Second
	cfg.ShuffleQuestions = false // test cần biết trước câu nào đến trước
	return cfg
}

func newTestServer(t *testing.T, cfg game.Config) (*httptest.Server, *game.Manager) {
	t.Helper()
	return newServerWith(t, cfg, testQuizzes)
}

func newServerWith(t *testing.T, cfg game.Config, quizzes game.QuizSource) (*httptest.Server, *game.Manager) {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	mgr := game.NewManager(log, cfg)
	// Chạy qua server.Routes để kiểm tra WebSocket hoạt động được cả khi có middleware.
	srv := httptest.NewServer(server.Routes(log, nil, game.NewHandler(mgr, quizzes, joinlink.New(testPublicURL), log)))
	t.Cleanup(func() {
		mgr.CloseAll("test_done")
		srv.Close()
	})
	return srv, mgr
}

// testPublicURL cố định địa chỉ trong link vào phòng, để test không phụ thuộc IP của máy.
const testPublicURL = "http://quiz.test"

type roomCreated struct {
	Code      string `json:"code"`
	HostToken string `json:"host_token"`
	JoinURL   string `json:"join_url"`
}

func createRoom(t *testing.T, srv *httptest.Server, setID int64) (int, roomCreated) {
	t.Helper()
	body := strings.NewReader(`{"quiz_set_id":` + jsonInt(setID) + `}`)
	res, err := http.Post(srv.URL+"/api/v1/rooms", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out roomCreated
	b, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(b, &out)
	return res.StatusCode, out
}

func jsonInt(n int64) string { b, _ := json.Marshal(n); return string(b) }

// ---- Client WebSocket giả lập trình duyệt ----

type wsClient struct {
	t *testing.T
	c *websocket.Conn
}

type message struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type lobby struct {
	Code          string `json:"code"`
	State         string `json:"state"`
	HostConnected bool   `json:"host_connected"`
	Players       []struct {
		ID        int    `json:"id"`
		Nickname  string `json:"nickname"`
		Connected bool   `json:"connected"`
		Score     int    `json:"score"`
		Answered  bool   `json:"answered"`
	} `json:"players"`
}

type welcome struct {
	Role     string `json:"role"`
	PlayerID int    `json:"player_id"`
	Nickname string `json:"nickname"`
	Token    string `json:"token"`
}

func dial(t *testing.T, srv *httptest.Server, code string) *wsClient {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/rooms/" + code
	c, _, err := websocket.Dial(t.Context(), url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return &wsClient{t: t, c: c}
}

func (w *wsClient) send(typ string, data any) {
	w.t.Helper()
	b, _ := json.Marshal(map[string]any{"type": typ, "data": data})
	if err := w.c.Write(w.t.Context(), websocket.MessageText, b); err != nil {
		w.t.Fatalf("write: %v", err)
	}
}

// next đọc message tiếp theo (chờ tối đa 2 giây).
func (w *wsClient) next() message {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 2*time.Second)
	defer cancel()
	_, b, err := w.c.Read(ctx)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	var m message
	if err := json.Unmarshal(b, &m); err != nil {
		w.t.Fatalf("decode %s: %v", b, err)
	}
	return m
}

// expect đọc message tiếp theo và kiểm tra loại của nó.
func (w *wsClient) expect(typ string, out any) {
	w.t.Helper()
	m := w.next()
	if m.Type != typ {
		w.t.Fatalf("got message %q (%s), want %q", m.Type, m.Data, typ)
	}
	if out != nil {
		if err := json.Unmarshal(m.Data, out); err != nil {
			w.t.Fatal(err)
		}
	}
}

// waitLobby đọc các message lobby cho tới khi cond đúng (bỏ qua các bản cập nhật trung gian).
func (w *wsClient) waitLobby(cond func(lobby) bool) lobby {
	w.t.Helper()
	for {
		m := w.next()
		if m.Type != "lobby" {
			w.t.Fatalf("got %q (%s) while waiting for lobby", m.Type, m.Data)
		}
		var l lobby
		_ = json.Unmarshal(m.Data, &l)
		if cond(l) {
			return l
		}
	}
}

// expectClosed kiểm tra server đã đóng kết nối.
func (w *wsClient) expectClosed() {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 2*time.Second)
	defer cancel()
	for {
		if _, _, err := w.c.Read(ctx); err != nil {
			if ctx.Err() != nil {
				w.t.Fatal("connection was not closed")
			}
			return
		}
	}
}

func joinPlayer(t *testing.T, srv *httptest.Server, code, nickname, token string) (*wsClient, welcome) {
	t.Helper()
	c := dial(t, srv, code)
	c.send("hello", map[string]string{"role": "player", "nickname": nickname, "token": token})
	var w welcome
	c.expect("welcome", &w)
	return c, w
}

func players(n int) func(lobby) bool {
	return func(l lobby) bool { return len(l.Players) == n }
}

// ---- Test ----

func TestCreateRoom(t *testing.T) {
	srv, mgr := newTestServer(t, testConfig())

	if status, _ := createRoom(t, srv, 999); status != http.StatusUnprocessableEntity {
		t.Errorf("missing quiz set: status = %d, want 422", status)
	}
	if status, _ := createRoom(t, srv, 2); status != http.StatusUnprocessableEntity {
		t.Errorf("empty quiz set: status = %d, want 422", status)
	}

	status, room := createRoom(t, srv, 1)
	if status != http.StatusCreated || len(room.Code) != 4 || room.HostToken == "" {
		t.Fatalf("create: status = %d, room = %+v", status, room)
	}
	if mgr.Count() != 1 {
		t.Errorf("Count = %d, want 1", mgr.Count())
	}

	res, err := http.Get(srv.URL + "/api/v1/rooms/" + room.Code)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("get room: status = %d", res.StatusCode)
	}

	res, err = http.Get(srv.URL + "/api/v1/rooms/0000")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("get missing room: status = %d, want 404", res.StatusCode)
	}
}

func TestJoinLinkAndQR(t *testing.T) {
	srv, _ := newTestServer(t, testConfig())
	_, room := createRoom(t, srv, 1)

	want := testPublicURL + "/play.html?code=" + room.Code
	if room.JoinURL != want {
		t.Errorf("create: join_url = %q, want %q", room.JoinURL, want)
	}

	res, err := http.Get(srv.URL + "/api/v1/rooms/" + room.Code)
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Code    string `json:"code"`
		State   string `json:"state"`
		JoinURL string `json:"join_url"`
	}
	_ = json.NewDecoder(res.Body).Decode(&info)
	res.Body.Close()
	// RoomInfo được nhúng: các field của nó phải nằm cùng cấp với join_url.
	if info.Code != room.Code || info.State != "lobby" || info.JoinURL != want {
		t.Errorf("get room = %+v", info)
	}

	res, err = http.Get(srv.URL + "/api/v1/rooms/" + room.Code + "/qr.svg")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("qr: status = %d, content-type = %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if !strings.HasPrefix(string(body), "<svg") {
		t.Errorf("qr: body is not svg: %.40q", body)
	}

	res, err = http.Get(srv.URL + "/api/v1/rooms/0000/qr.svg")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("qr of missing room: status = %d, want 404", res.StatusCode)
	}
}

func TestLobby(t *testing.T) {
	srv, _ := newTestServer(t, testConfig())
	_, room := createRoom(t, srv, 1)

	// Chủ phòng vào.
	host := dial(t, srv, room.Code)
	host.send("hello", map[string]string{"role": "host", "token": room.HostToken})
	host.expect("welcome", nil)
	host.waitLobby(players(0))

	// Hai người chơi vào: chủ phòng thấy danh sách cập nhật realtime.
	an, anWelcome := joinPlayer(t, srv, room.Code, "An", "")
	if anWelcome.PlayerID == 0 || anWelcome.Token == "" {
		t.Fatalf("welcome = %+v", anWelcome)
	}
	_, binhWelcome := joinPlayer(t, srv, room.Code, "  Bình  ", "")
	if binhWelcome.Nickname != "Bình" {
		t.Errorf("nickname not trimmed: %q", binhWelcome.Nickname)
	}
	l := host.waitLobby(players(2))
	if l.Players[0].Nickname != "An" || l.Players[1].Nickname != "Bình" {
		t.Errorf("players = %+v", l.Players)
	}
	an.waitLobby(players(2))

	t.Run("duplicate nickname", func(t *testing.T) {
		c := dial(t, srv, room.Code)
		c.send("hello", map[string]string{"role": "player", "nickname": "an"})
		var e struct{ Code string }
		c.expect("error", &e)
		if e.Code != "nickname_taken" {
			t.Errorf("code = %q", e.Code)
		}
		c.expectClosed()
	})

	t.Run("wrong host token", func(t *testing.T) {
		c := dial(t, srv, room.Code)
		c.send("hello", map[string]string{"role": "host", "token": "sai"})
		var e struct{ Code string }
		c.expect("error", &e)
		if e.Code != "bad_token" {
			t.Errorf("code = %q", e.Code)
		}
	})

	t.Run("first message must be hello", func(t *testing.T) {
		c := dial(t, srv, room.Code)
		c.send("kick", nil)
		c.expectClosed()
	})

	// An mất kết nối: vẫn trong danh sách nhưng connected = false.
	_ = an.c.Close(websocket.StatusNormalClosure, "")
	host.waitLobby(func(l lobby) bool { return len(l.Players) == 2 && !l.Players[0].Connected })

	// An vào lại bằng token: cùng player_id, connected = true.
	an, again := joinPlayer(t, srv, room.Code, "", anWelcome.Token)
	if again.PlayerID != anWelcome.PlayerID {
		t.Errorf("rejoin: player_id = %d, want %d", again.PlayerID, anWelcome.PlayerID)
	}
	host.waitLobby(func(l lobby) bool { return l.Players[0].Connected })

	// Phòng tối đa 3 người: người thứ 3 vào được, người thứ 4 bị từ chối.
	joinPlayer(t, srv, room.Code, "Chi", "")
	host.waitLobby(players(3))
	full := dial(t, srv, room.Code)
	full.send("hello", map[string]string{"role": "player", "nickname": "Dũng"})
	var e struct{ Code string }
	full.expect("error", &e)
	if e.Code != "room_full" {
		t.Errorf("4th player: code = %q, want room_full", e.Code)
	}

	// Chủ phòng mời Bình ra: Bình nhận "kicked" và bị ngắt.
	binh := dial(t, srv, room.Code) // Bình vào lại bằng token
	binh.send("hello", map[string]string{"role": "player", "token": binhWelcome.Token})
	binh.expect("welcome", nil)
	host.send("kick", map[string]int{"player_id": binhWelcome.PlayerID})
	binh.waitLobbyThen("kicked")
	binh.expectClosed()
	host.waitLobby(players(2))

	// Chủ phòng đóng phòng: mọi người nhận "room_closed", phòng biến mất.
	host.send("close_room", nil)
	an.waitLobbyThen("room_closed")
	an.expectClosed()

	res, err := http.Get(srv.URL + "/api/v1/rooms/" + room.Code)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("room after close: status = %d, want 404", res.StatusCode)
	}
}

// waitLobbyThen bỏ qua các message lobby cho tới khi gặp message loại typ.
func (w *wsClient) waitLobbyThen(typ string) {
	w.t.Helper()
	for {
		m := w.next()
		if m.Type == typ {
			return
		}
		if m.Type != "lobby" {
			w.t.Fatalf("got %q (%s), want %q", m.Type, m.Data, typ)
		}
	}
}

func TestPlayerLeave(t *testing.T) {
	srv, _ := newTestServer(t, testConfig())
	_, room := createRoom(t, srv, 1)

	an, _ := joinPlayer(t, srv, room.Code, "An", "")
	binh, _ := joinPlayer(t, srv, room.Code, "Bình", "")
	an.waitLobby(players(2))

	binh.send("leave", nil)
	l := an.waitLobby(players(1))
	if l.Players[0].Nickname != "An" {
		t.Errorf("players = %+v", l.Players)
	}
}

func TestIdleRoomIsClosed(t *testing.T) {
	cfg := testConfig()
	cfg.IdleTimeout = 50 * time.Millisecond
	cfg.IdleCheckInterval = 10 * time.Millisecond
	srv, mgr := newTestServer(t, cfg)

	createRoom(t, srv, 1)
	deadline := time.Now().Add(2 * time.Second)
	for mgr.Count() > 0 {
		if time.Now().After(deadline) {
			t.Fatal("idle room was not closed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCloseAllNotifiesPlayers(t *testing.T) {
	srv, mgr := newTestServer(t, testConfig())
	_, room := createRoom(t, srv, 1)
	an, _ := joinPlayer(t, srv, room.Code, "An", "")
	an.waitLobby(players(1))

	mgr.CloseAll("server_shutdown")
	var closed struct{ Reason string }
	an.expect("room_closed", &closed)
	if closed.Reason != "server_shutdown" {
		t.Errorf("reason = %q", closed.Reason)
	}
	if mgr.Count() != 0 {
		t.Errorf("Count = %d after CloseAll", mgr.Count())
	}
}

// http.Server có ReadTimeout/WriteTimeout cho request thường. Kết nối WebSocket phải sống
// lâu hơn các timeout đó (net/http tự gỡ deadline khi hijack; test này giữ cho điều đó luôn đúng).
func TestConnectionOutlivesHTTPTimeouts(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	mgr := game.NewManager(log, testConfig())
	srv := httptest.NewUnstartedServer(server.Routes(log, nil, game.NewHandler(mgr, testQuizzes, joinlink.New(testPublicURL), log)))
	srv.Config.ReadTimeout = 200 * time.Millisecond
	srv.Config.WriteTimeout = 200 * time.Millisecond
	srv.Start()
	t.Cleanup(func() { mgr.CloseAll("test_done"); srv.Close() })

	_, room := createRoom(t, srv, 1)
	host := dial(t, srv, room.Code)
	host.send("hello", map[string]string{"role": "host", "token": room.HostToken})
	host.expect("welcome", nil)
	host.waitLobby(players(0))

	time.Sleep(600 * time.Millisecond) // lâu hơn cả hai timeout

	joinPlayer(t, srv, room.Code, "An", "")
	host.waitLobby(players(1))
	host.send("close_room", nil)
	host.expect("room_closed", nil)
}

// Nhiều người vào cùng lúc: kiểm tra không có lỗi đồng thời (chạy với -race để chắc chắn).
func TestManyPlayersJoinConcurrently(t *testing.T) {
	cfg := testConfig()
	cfg.MaxPlayers = 30
	srv, _ := newTestServer(t, cfg)
	_, room := createRoom(t, srv, 1)

	host := dial(t, srv, room.Code)
	host.send("hello", map[string]string{"role": "host", "token": room.HostToken})
	host.expect("welcome", nil)

	done := make(chan struct{})
	for i := range 30 {
		go func() {
			defer func() { done <- struct{}{} }()
			url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/rooms/" + room.Code
			c, _, err := websocket.Dial(context.Background(), url, nil)
			if err != nil {
				t.Errorf("dial: %v", err)
				return
			}
			defer c.CloseNow()
			b, _ := json.Marshal(map[string]any{"type": "hello", "data": map[string]string{
				"role": "player", "nickname": "P" + jsonInt(int64(i)),
			}})
			_ = c.Write(context.Background(), websocket.MessageText, b)
			_, _, _ = c.Read(context.Background()) // chờ welcome
		}()
	}
	host.waitLobby(func(l lobby) bool { return len(l.Players) == 30 })
	for range 30 {
		<-done
	}
}
