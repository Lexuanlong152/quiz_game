package game_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"goapp/internal/game"
	"goapp/internal/quiz"
)

// Bộ câu hỏi 2 câu dùng cho test vòng chơi. time_limit 20 x 10ms = 200ms mỗi câu.
var flowQuizzes = fakeQuizzes{
	1: {ID: 1, Title: "Test", Questions: []quiz.Question{
		{ID: 1, Text: "1 + 1 = ?", Choices: []string{"1", "2", "3"}, Answer: 1, TimeLimit: 20},
		{ID: 2, Text: "Thủ đô?", Choices: []string{"Huế", "Hà Nội"}, Answer: 1, TimeLimit: 20},
	}},
}

func flowConfig() game.Config {
	cfg := testConfig()
	cfg.StartDelay = 20 * time.Millisecond
	cfg.TimeLimitUnit = 10 * time.Millisecond
	return cfg
}

type questionMsg struct {
	Index       int      `json:"index"`
	Total       int      `json:"total"`
	Text        string   `json:"text"`
	Choices     []string `json:"choices"`
	RemainingMS int64    `json:"remaining_ms"`
	YourAnswer  *int     `json:"your_answer"`
}

type revealMsg struct {
	Index       int   `json:"index"`
	Correct     int   `json:"correct"`
	Counts      []int `json:"counts"`
	IsLast      bool  `json:"is_last"`
	RemainingMS int64 `json:"remaining_ms"`
	Leaderboard []struct {
		Nickname string `json:"nickname"`
		Score    int    `json:"score"`
		Rank     int    `json:"rank"`
	} `json:"leaderboard"`
}

type resultMsg struct {
	Answered bool `json:"answered"`
	Correct  bool `json:"correct"`
	Points   int  `json:"points"`
	Score    int  `json:"score"`
	Rank     int  `json:"rank"`
}

// waitFor bỏ qua các message "lobby" (cập nhật danh sách người chơi) cho tới khi gặp typ.
func (w *wsClient) waitFor(typ string, out any) json.RawMessage {
	w.t.Helper()
	for {
		m := w.next()
		if m.Type == "lobby" {
			continue
		}
		if m.Type != typ {
			w.t.Fatalf("got %q (%s), want %q", m.Type, m.Data, typ)
		}
		if out != nil {
			if err := json.Unmarshal(m.Data, out); err != nil {
				w.t.Fatal(err)
			}
		}
		return m.Data
	}
}

func setupGame(t *testing.T) (host *wsClient, players []*wsClient, code string) {
	t.Helper()
	srv, _ := newFlowServer(t)
	_, room := createRoom(t, srv, 1)
	host = dial(t, srv, room.Code)
	host.send("hello", map[string]string{"role": "host", "token": room.HostToken})
	host.expect("welcome", nil)
	for _, name := range []string{"An", "Bình"} {
		c, _ := joinPlayer(t, srv, room.Code, name, "")
		players = append(players, c)
	}
	host.waitLobby(players2)
	return host, players, room.Code
}

func players2(l lobby) bool { return len(l.Players) == 2 }

func newFlowServer(t *testing.T) (*httptest.Server, *game.Manager) {
	t.Helper()
	return newServerWith(t, flowConfig(), flowQuizzes)
}

func TestFullGame(t *testing.T) {
	host, ps, _ := setupGame(t)
	an, binh := ps[0], ps[1]

	host.send("start", nil)
	for _, c := range []*wsClient{host, an, binh} {
		c.waitFor("starting", nil)
	}

	// Câu 1: không được lộ đáp án trong message câu hỏi.
	var q questionMsg
	raw := an.waitFor("question", &q)
	if q.Index != 0 || q.Total != 2 || len(q.Choices) != 3 || q.YourAnswer != nil {
		t.Fatalf("question = %+v", q)
	}
	if strings.Contains(string(raw), `"answer"`) {
		t.Fatalf("question message leaks the answer: %s", raw)
	}
	binh.waitFor("question", nil)
	host.waitFor("question", nil)

	// An đúng, Bình sai. Mọi người đều trả lời nên công bố ngay, không chờ hết giờ.
	an.send("answer", map[string]int{"question_index": 0, "choice": 1})
	an.waitFor("answer_ack", nil)
	binh.send("answer", map[string]int{"question_index": 0, "choice": 2})
	binh.waitFor("answer_ack", nil)

	var rv revealMsg
	host.waitFor("reveal", &rv)
	if rv.Correct != 1 || rv.Counts[1] != 1 || rv.Counts[2] != 1 || rv.IsLast {
		t.Errorf("reveal = %+v", rv)
	}
	if rv.Leaderboard[0].Nickname != "An" || rv.Leaderboard[0].Rank != 1 || rv.Leaderboard[1].Score != 0 {
		t.Errorf("leaderboard = %+v", rv.Leaderboard)
	}

	var anRes, binhRes resultMsg
	an.waitFor("reveal", nil)
	an.waitFor("answer_result", &anRes)
	binh.waitFor("reveal", nil)
	binh.waitFor("answer_result", &binhRes)
	if !anRes.Correct || anRes.Points < 500 || anRes.Points > 1000 || anRes.Rank != 1 {
		t.Errorf("An result = %+v", anRes)
	}
	if binhRes.Correct || binhRes.Points != 0 || binhRes.Rank != 2 {
		t.Errorf("Bình result = %+v", binhRes)
	}

	// Câu 2: không ai trả lời, server tự công bố khi hết giờ.
	host.send("next", nil)
	host.waitFor("question", &q)
	if q.Index != 1 {
		t.Fatalf("second question index = %d", q.Index)
	}
	start := time.Now()
	host.waitFor("reveal", &rv)
	if time.Since(start) < 100*time.Millisecond {
		t.Errorf("revealed too early (%v), should wait for the timer", time.Since(start))
	}
	if !rv.IsLast {
		t.Error("is_last should be true on the last question")
	}
	an.waitFor("question", nil)
	an.waitFor("reveal", nil)
	an.waitFor("answer_result", &anRes)
	if anRes.Answered || anRes.Points != 0 {
		t.Errorf("unanswered result = %+v", anRes)
	}

	// Hết câu: bảng xếp hạng cuối.
	host.send("next", nil)
	var over struct {
		Leaderboard []struct {
			Nickname string `json:"nickname"`
			Rank     int    `json:"rank"`
		} `json:"leaderboard"`
	}
	host.waitFor("game_over", &over)
	if over.Leaderboard[0].Nickname != "An" {
		t.Errorf("winner = %+v", over.Leaderboard)
	}

	// Chơi lại: quay về phòng chờ, điểm về 0.
	host.send("play_again", nil)
	l := host.waitLobby(func(l lobby) bool { return l.State == "lobby" })
	for _, p := range l.Players {
		if p.Score != 0 {
			t.Errorf("score not reset: %+v", l.Players)
		}
	}
}

// Công bố đáp án xong, phòng tự sang câu tiếp theo rồi tự kết thúc, chủ phòng không cần bấm gì.
func TestAutoAdvance(t *testing.T) {
	cfg := flowConfig()
	cfg.RevealDelay = 60 * time.Millisecond
	host, an := setupOnePlayer(t, cfg)

	host.send("start", nil)
	host.waitFor("starting", nil)

	var q questionMsg
	host.waitFor("question", &q)
	an.send("answer", map[string]int{"question_index": 0, "choice": 1})
	var rv revealMsg
	host.waitFor("reveal", &rv)
	if rv.RemainingMS <= 0 || rv.RemainingMS > 60 {
		t.Errorf("remaining_ms = %d, want 1..60", rv.RemainingMS)
	}

	// Không ai gửi "next": câu 2 tự đến sau RevealDelay.
	start := time.Now()
	host.waitFor("question", &q)
	if q.Index != 1 {
		t.Fatalf("auto-advanced to question %d, want 1", q.Index)
	}
	if time.Since(start) < 40*time.Millisecond {
		t.Errorf("next question came after %v, should wait for RevealDelay", time.Since(start))
	}

	// Câu cuối: tự sang kết quả chung cuộc.
	an.send("answer", map[string]int{"question_index": 1, "choice": 1})
	host.waitFor("reveal", &rv)
	if !rv.IsLast {
		t.Error("is_last should be true on the last question")
	}
	start = time.Now()
	host.waitFor("game_over", nil)
	if time.Since(start) < 40*time.Millisecond {
		t.Errorf("game over came after %v, should wait for RevealDelay", time.Since(start))
	}
}

// RevealDelay = 0 thì không tự chuyển: reveal báo remaining_ms = 0, chủ phòng bấm "next" mới đi tiếp.
func TestRevealDelayDisabled(t *testing.T) {
	cfg := flowConfig()
	cfg.RevealDelay = 0
	host, an := setupOnePlayer(t, cfg)

	host.send("start", nil)
	host.waitFor("starting", nil)
	host.waitFor("question", nil)
	an.send("answer", map[string]int{"question_index": 0, "choice": 1})
	var rv revealMsg
	host.waitFor("reveal", &rv)
	if rv.RemainingMS != 0 {
		t.Errorf("remaining_ms = %d, want 0 when auto-advance is off", rv.RemainingMS)
	}

	// Đợi lâu hơn nhiều so với lúc tự chuyển (nếu có), rồi mới bấm "next".
	// Nếu server đã lỡ tự sang câu 2 thì "next" này sẽ công bố luôn câu 2 khi chưa ai trả lời,
	// câu trả lời của An bị từ chối và counts bên dưới sẽ là 0.
	time.Sleep(100 * time.Millisecond)
	host.send("next", nil)
	var q questionMsg
	host.waitFor("question", &q)
	if q.Index != 1 {
		t.Fatalf("question index = %d, want 1", q.Index)
	}
	an.send("answer", map[string]int{"question_index": 1, "choice": 1})
	host.waitFor("reveal", &rv)
	if rv.Index != 1 || rv.Counts[1] != 1 {
		t.Errorf("reveal = %+v, want question 1 with An's answer counted", rv)
	}
}

// setupOnePlayer mở phòng với cấu hình cfg, có chủ phòng và một người chơi "An".
func setupOnePlayer(t *testing.T, cfg game.Config) (host, an *wsClient) {
	t.Helper()
	srv, _ := newServerWith(t, cfg, flowQuizzes)
	_, room := createRoom(t, srv, 1)
	host = dial(t, srv, room.Code)
	host.send("hello", map[string]string{"role": "host", "token": room.HostToken})
	host.expect("welcome", nil)
	an, _ = joinPlayer(t, srv, room.Code, "An", "")
	host.waitLobby(func(l lobby) bool { return len(l.Players) == 1 })
	return host, an
}

func TestAnswerValidation(t *testing.T) {
	host, ps, _ := setupGame(t)
	an := ps[0]

	// Trả lời khi chưa bắt đầu.
	an.send("answer", map[string]int{"question_index": 0, "choice": 0})
	expectError(t, an, "not_accepting")

	host.send("start", nil)
	an.waitFor("starting", nil)
	an.waitFor("question", nil)

	an.send("answer", map[string]int{"question_index": 0, "choice": 9})
	expectError(t, an, "bad_choice")
	an.send("answer", map[string]int{"question_index": 5, "choice": 0})
	expectError(t, an, "wrong_question")

	an.send("answer", map[string]int{"question_index": 0, "choice": 0})
	an.waitFor("answer_ack", nil)
	an.send("answer", map[string]int{"question_index": 0, "choice": 1})
	expectError(t, an, "already_answered")

	// Người chơi không được dùng lệnh của chủ phòng.
	an.send("next", nil)
	expectError(t, an, "unknown_type")
}

func TestStartNeedsPlayers(t *testing.T) {
	srv, _ := newFlowServer(t)
	_, room := createRoom(t, srv, 1)
	host := dial(t, srv, room.Code)
	host.send("hello", map[string]string{"role": "host", "token": room.HostToken})
	host.expect("welcome", nil)

	host.send("start", nil)
	expectError(t, host, "no_players")
}

func TestRejoinDuringQuestion(t *testing.T) {
	cfg := flowConfig()
	cfg.TimeLimitUnit = 100 * time.Millisecond // câu hỏi kéo dài 2 giây
	srv, _ := newServerWith(t, cfg, flowQuizzes)
	_, room := createRoom(t, srv, 1)
	host := dial(t, srv, room.Code)
	host.send("hello", map[string]string{"role": "host", "token": room.HostToken})
	host.expect("welcome", nil)
	an, w := joinPlayer(t, srv, room.Code, "An", "")
	joinPlayer(t, srv, room.Code, "Bình", "") // Bình không trả lời, để câu hỏi chưa kết thúc

	host.send("start", nil)
	an.waitFor("starting", nil)
	an.waitFor("question", nil)
	an.send("answer", map[string]int{"question_index": 0, "choice": 1})
	an.waitFor("answer_ack", nil)

	// An tải lại trang giữa câu hỏi: vào lại bằng token, nhận lại câu hỏi kèm đáp án đã chọn.
	_ = an.c.CloseNow()
	an2, again := joinPlayer(t, srv, room.Code, "", w.Token)
	if again.PlayerID != w.PlayerID {
		t.Fatalf("rejoined as a different player")
	}
	var q questionMsg
	an2.waitFor("question", &q)
	if q.YourAnswer == nil || *q.YourAnswer != 1 || q.RemainingMS <= 0 {
		t.Errorf("question after rejoin = %+v", q)
	}

	// Người mới không vào được khi đang chơi.
	c := dial(t, srv, room.Code)
	c.send("hello", map[string]string{"role": "player", "nickname": "Chi"})
	expectError(t, c, "game_started")
}

func expectError(t *testing.T, c *wsClient, code string) {
	t.Helper()
	var e struct{ Code string }
	c.waitFor("error", &e)
	if e.Code != code {
		t.Errorf("error code = %q, want %q", e.Code, code)
	}
}

// Tạo phòng với {"random": true}, chơi 2 ván: mỗi ván 1 câu và hai ván khác câu nhau.
func TestRandomRoom(t *testing.T) {
	quizzes := fakeQuizzes{
		1: {ID: 1, Questions: []quiz.Question{{ID: 1, Text: "Câu bộ 1", Choices: []string{"a", "b"}, TimeLimit: 10}}},
		2: {ID: 2, Questions: []quiz.Question{{ID: 2, Text: "Câu bộ 2", Choices: []string{"a", "b"}, TimeLimit: 10}}},
	}
	cfg := testConfig()
	cfg.StartDelay = time.Millisecond
	srv, _ := newServerWith(t, cfg, quizzes)

	res, err := http.Post(srv.URL+"/api/v1/rooms", "application/json", strings.NewReader(`{"random": true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var room struct {
		roomCreated
		QuizSet game.SetSummary `json:"quiz_set"`
	}
	if err := json.NewDecoder(res.Body).Decode(&room); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusCreated || room.QuizSet.QuestionCount != 1 {
		t.Fatalf("create random room: status %d, %+v", res.StatusCode, room)
	}

	host := dial(t, srv, room.Code)
	host.send("hello", map[string]string{"role": "host", "token": room.HostToken})
	host.expect("welcome", nil)
	joinPlayer(t, srv, room.Code, "An", "")
	host.waitLobby(func(l lobby) bool { return len(l.Players) == 1 })

	var texts []string
	for range 2 {
		host.send("start", nil)
		host.waitFor("starting", nil)
		var q struct {
			Text  string `json:"text"`
			Total int    `json:"total"`
		}
		host.waitFor("question", &q)
		if q.Total != 1 {
			t.Errorf("total = %d, want 1", q.Total)
		}
		texts = append(texts, q.Text)
		host.send("next", nil) // công bố
		host.waitFor("reveal", nil)
		host.send("next", nil) // hết câu -> kết thúc
		host.waitFor("game_over", nil)
	}
	if texts[0] == texts[1] {
		t.Errorf("both games asked %q", texts[0])
	}
}
