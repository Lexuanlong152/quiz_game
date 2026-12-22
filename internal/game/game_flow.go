package game

import (
	"cmp"
	mrand "math/rand/v2" // thứ tự câu hỏi không cần bí mật, rand thường là đủ
	"slices"
	"time"

	"goapp/internal/quiz"
)

// Các trạng thái của phòng và cách chuyển giữa chúng:
//
//	lobby ──start──▶ starting ──(hết đếm ngược)──▶ question ──(hết giờ / mọi người đã trả lời / next)──▶ reveal
//	  ▲                                              ▲                                                    │
//	  │                                              └───────(hết RevealDelay / next) còn câu─────────────┤
//	  └──play_again── finished ◀─────────────────────────────(hết RevealDelay / next) hết câu─────────────┘
const (
	stateLobby    = "lobby"
	stateStarting = "starting"
	stateQuestion = "question"
	stateReveal   = "reveal"
	stateFinished = "finished"
)

const (
	maxPoints = 1000
	minPoints = 500 // trả lời đúng ở giây cuối cùng vẫn được nửa số điểm
)

type answer struct {
	choice  int
	elapsed time.Duration
}

// Mọi hàm trong file này chỉ được gọi từ goroutine run() của Room.

// ---- Hẹn giờ ----

func (r *Room) setTimer(d time.Duration) {
	r.stopTimer()
	r.timer = time.NewTimer(d)
	r.phaseEnd = time.Now().Add(d)
}

func (r *Room) stopTimer() {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

// onTimer được gọi khi hết thời gian của trạng thái hiện tại.
func (r *Room) onTimer() {
	switch r.state {
	case stateStarting:
		r.beginQuestion(0)
	case stateQuestion:
		r.revealAnswer()
	case stateReveal:
		r.advance()
	}
}

func (r *Room) remaining() int64 {
	return max(0, time.Until(r.phaseEnd).Milliseconds())
}

// ---- Lệnh của chủ phòng ----

func (r *Room) startGame(host *client) {
	if r.state != stateLobby && r.state != stateFinished {
		r.sendError(host, "bad_state", "the game is already running")
		return
	}
	if r.connectedPlayers() == 0 {
		r.sendError(host, "no_players", "at least one player must be connected")
		return
	}
	r.resetScores()
	r.set.Questions = r.pickQuestions()
	r.state = stateStarting
	r.setTimer(r.cfg.StartDelay)
	r.log.Info("game started", "players", len(r.players))
	r.broadcast(encode(msgStarting, startingData{RemainingMS: r.remaining(), QuestionCount: len(r.set.Questions)}))
	r.broadcastLobby()
}

func (r *Room) next(host *client) {
	switch r.state {
	case stateQuestion:
		r.revealAnswer() // bỏ qua thời gian còn lại
	case stateReveal:
		r.advance() // không chờ hết RevealDelay
	default:
		r.sendError(host, "bad_state", "nothing to advance")
	}
}

// advance rời màn hình công bố đáp án: sang câu tiếp theo, hoặc kết thúc nếu đã hết câu.
func (r *Room) advance() {
	if r.qIndex+1 < len(r.set.Questions) {
		r.beginQuestion(r.qIndex + 1)
	} else {
		r.finish()
	}
}

func (r *Room) playAgain(host *client) {
	if r.state != stateFinished {
		r.sendError(host, "bad_state", "the game is not finished")
		return
	}
	r.resetScores()
	r.state = stateLobby
	r.broadcastLobby()
}

// ---- Vòng chơi ----

func (r *Room) beginQuestion(i int) {
	q := r.set.Questions[i]
	r.state = stateQuestion
	r.qIndex = i
	r.answers = make(map[int]answer)
	r.qLimit = time.Duration(q.TimeLimit) * r.cfg.TimeLimitUnit
	r.qStart = time.Now()
	r.setTimer(r.qLimit)

	for c := range r.clients {
		r.send(c, r.questionMsg(c))
	}
	r.broadcastLobby()
}

func (r *Room) questionMsg(c *client) []byte {
	q := r.set.Questions[r.qIndex]
	data := questionData{
		Index:       r.qIndex,
		Total:       len(r.set.Questions),
		Text:        q.Text,
		Choices:     q.Choices,
		TimeLimit:   q.TimeLimit,
		RemainingMS: r.remaining(),
	}
	if a, ok := r.answers[c.playerID]; ok && !c.isHost {
		data.YourAnswer = &a.choice
	}
	return encode(msgQuestion, data)
}

func (r *Room) submitAnswer(c *client, a answerData) {
	switch {
	case r.state != stateQuestion:
		r.sendError(c, "not_accepting", "not accepting answers right now")
		return
	case a.QuestionIndex != r.qIndex:
		r.sendError(c, "wrong_question", "answer is for a different question")
		return
	case a.Choice < 0 || a.Choice >= len(r.set.Questions[r.qIndex].Choices):
		r.sendError(c, "bad_choice", "choice is out of range")
		return
	}
	if _, done := r.answers[c.playerID]; done {
		r.sendError(c, "already_answered", "you have already answered")
		return
	}

	// Thời gian tính ở server, không tin thời gian client gửi lên (client có thể gian lận).
	r.answers[c.playerID] = answer{choice: a.Choice, elapsed: time.Since(r.qStart)}
	r.send(c, encode(msgAnswerAck, answerAckData{Choice: a.Choice}))

	if !r.revealIfAllAnswered() {
		r.broadcastLobby() // cập nhật "đã trả lời" cho chủ phòng
	}
}

// revealIfAllAnswered công bố đáp án ngay nếu mọi người chơi đang kết nối đã trả lời.
func (r *Room) revealIfAllAnswered() bool {
	if r.state != stateQuestion || len(r.answers) == 0 {
		return false
	}
	for _, p := range r.players {
		if _, ok := r.answers[p.id]; p.client != nil && !ok {
			return false
		}
	}
	r.revealAnswer()
	return true
}

func (r *Room) revealAnswer() {
	r.stopTimer()
	r.state = stateReveal
	q := r.set.Questions[r.qIndex]

	// Chấm điểm.
	counts := make([]int, len(q.Choices))
	for _, p := range r.players {
		res := &answerResultData{Choice: -1}
		if a, ok := r.answers[p.id]; ok {
			counts[a.choice]++
			res.Answered = true
			res.Choice = a.choice
			if a.choice == q.Answer {
				res.Correct = true
				res.Points = points(a.elapsed, r.qLimit)
				p.score += res.Points
			}
		}
		p.last = res
	}

	// Xếp hạng sau khi đã cộng điểm.
	board := r.leaderboard()
	rank := make(map[int]int, len(board))
	for _, e := range board {
		rank[e.ID] = e.Rank
	}
	for _, p := range r.players {
		p.last.Score = p.score
		p.last.Rank = rank[p.id]
	}

	if r.cfg.RevealDelay > 0 {
		r.setTimer(r.cfg.RevealDelay) // hết giờ thì onTimer tự gọi advance()
	}
	r.lastReveal = &revealData{
		Index:       r.qIndex,
		Total:       len(r.set.Questions),
		Text:        q.Text,
		Choices:     q.Choices,
		Correct:     q.Answer,
		Counts:      counts,
		Leaderboard: board,
		IsLast:      r.qIndex == len(r.set.Questions)-1,
	}
	r.broadcast(r.revealMsg())
	for _, p := range r.players {
		if p.client != nil {
			r.send(p.client, encode(msgAnswerResult, *p.last))
		}
	}
	r.broadcastLobby()
}

func (r *Room) finish() {
	r.stopTimer()
	r.state = stateFinished
	r.lastGameOver = encode(msgGameOver, gameOverData{Leaderboard: r.leaderboard()})
	r.log.Info("game finished")
	r.broadcast(r.lastGameOver)
	r.broadcastLobby()
}

// sendState gửi cho client vừa (vào lại) phòng màn hình đúng với trạng thái hiện tại.
func (r *Room) sendState(c *client) {
	switch r.state {
	case stateStarting:
		r.send(c, encode(msgStarting, startingData{RemainingMS: r.remaining(), QuestionCount: len(r.set.Questions)}))
	case stateQuestion:
		r.send(c, r.questionMsg(c))
	case stateReveal:
		r.send(c, r.revealMsg())
		if p := r.findPlayer(c.playerID); p != nil && !c.isHost && p.last != nil {
			r.send(c, encode(msgAnswerResult, *p.last))
		}
	case stateFinished:
		r.send(c, r.lastGameOver)
	}
}

// ---- Tiện ích ----

// pickQuestions chọn câu hỏi cho ván mới.
//
// Bộ thường: hỏi hết, xáo thứ tự. Bộ "Ngẫu nhiên" (PerGame > 0): bốc tiếp từ deck như chia bài,
// nên các ván "Chơi lại" trong cùng phòng không gặp lại câu cũ cho tới khi không đủ câu để chia.
func (r *Room) pickQuestions() []quiz.Question {
	fresh := func() []quiz.Question {
		if r.cfg.ShuffleQuestions {
			return shuffled(r.pool)
		}
		return r.pool
	}
	n := r.set.PerGame
	if n <= 0 || n >= len(r.pool) {
		return fresh()
	}
	if len(r.deck) < n {
		r.deck = fresh()
	}
	picked := r.deck[:n]
	r.deck = r.deck[n:]
	return picked
}

// shuffled trả về bản sao của qs đã xáo thứ tự ngẫu nhiên; qs giữ nguyên.
// Chép ra bản mới để không đụng vào slice có thể đang được nơi khác dùng chung.
func shuffled(qs []quiz.Question) []quiz.Question {
	out := slices.Clone(qs)
	mrand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// revealMsg tạo message "reveal" với thời gian còn lại tính tại lúc gửi,
// để người vào lại giữa chừng thấy đúng số giây trước khi sang câu mới.
func (r *Room) revealMsg() []byte {
	d := *r.lastReveal
	if r.timer != nil {
		d.RemainingMS = r.remaining()
	}
	return encode(msgReveal, d)
}

// points: đúng ngay lập tức được 1000 điểm, đúng ở giây cuối được 500.
func points(elapsed, limit time.Duration) int {
	if limit <= 0 {
		return maxPoints
	}
	elapsed = min(max(elapsed, 0), limit)
	return maxPoints - int(int64(maxPoints-minPoints)*int64(elapsed)/int64(limit))
}

// leaderboard xếp người chơi theo điểm giảm dần. Bằng điểm thì cùng hạng (1, 1, 3...).
func (r *Room) leaderboard() []leaderEntry {
	board := make([]leaderEntry, len(r.players))
	for i, p := range r.players {
		board[i] = leaderEntry{ID: p.id, Nickname: p.nickname, Score: p.score}
	}
	slices.SortStableFunc(board, func(a, b leaderEntry) int {
		return cmp.Compare(b.Score, a.Score) // b trước a: giảm dần
	})
	for i := range board {
		if i > 0 && board[i].Score == board[i-1].Score {
			board[i].Rank = board[i-1].Rank
		} else {
			board[i].Rank = i + 1
		}
	}
	return board
}

func (r *Room) resetScores() {
	for _, p := range r.players {
		p.score = 0
		p.last = nil
	}
	r.answers = nil
	r.lastReveal = nil
	r.lastGameOver = nil
}

func (r *Room) connectedPlayers() int {
	n := 0
	for _, p := range r.players {
		if p.client != nil {
			n++
		}
	}
	return n
}

func (r *Room) broadcast(msg []byte) {
	for c := range r.clients {
		r.send(c, msg)
	}
}
