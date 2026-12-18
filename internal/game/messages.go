// Package game quản lý phòng chơi realtime qua WebSocket.
//
// Mỗi phòng (Room) chạy trong MỘT goroutine riêng và chỉ goroutine đó được đọc/ghi
// trạng thái phòng. Các goroutine khác (mỗi kết nối WebSocket có 2 goroutine: đọc và ghi)
// muốn thay đổi gì thì gửi "sự kiện" vào channel của phòng. Cách này gọi là mô hình actor:
// không cần mutex cho trạng thái phòng, vì không bao giờ có hai goroutine cùng chạm vào nó.
package game

import (
	"encoding/json"
	"time"
)

// Mọi message (cả hai chiều) đều có dạng {"type": "...", "data": {...}}.
type envelope struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

func encode(typ string, data any) []byte {
	b, err := json.Marshal(struct {
		Type string `json:"type"`
		Data any    `json:"data,omitempty"`
	}{typ, data})
	if err != nil {
		panic(err) // chỉ encode các kiểu do mình định nghĩa, không thể lỗi
	}
	return b
}

// ---- Client gửi lên server ----

const (
	msgHello     = "hello"      // message đầu tiên, bắt buộc: cho biết là chủ phòng hay người chơi
	msgKick      = "kick"       // chủ phòng mời một người chơi ra
	msgCloseRoom = "close_room" // chủ phòng đóng phòng
	msgStart     = "start"      // chủ phòng bắt đầu trò chơi
	msgNext      = "next"       // chủ phòng: đang hỏi thì công bố đáp án ngay; đang công bố thì sang câu tiếp
	msgPlayAgain = "play_again" // chủ phòng: chơi xong, quay về phòng chờ
	msgLeave     = "leave"      // người chơi tự rời phòng
	msgAnswer    = "answer"     // người chơi trả lời
)

const (
	roleHost   = "host"
	rolePlayer = "player"
)

type helloData struct {
	Role     string `json:"role"`
	Nickname string `json:"nickname"`
	Token    string `json:"token"` // host: host_token; player: token để vào lại sau khi mất kết nối
}

type kickData struct {
	PlayerID int `json:"player_id"`
}

type answerData struct {
	QuestionIndex int `json:"question_index"` // để bỏ qua câu trả lời gửi muộn cho câu trước
	Choice        int `json:"choice"`
}

// ---- Server gửi xuống client ----

const (
	msgWelcome      = "welcome"       // vào phòng thành công
	msgLobby        = "lobby"         // trạng thái phòng + danh sách người chơi, gửi lại mỗi khi có thay đổi
	msgError        = "error"         // lỗi
	msgKicked       = "kicked"        // bạn bị mời ra khỏi phòng
	msgReplaced     = "replaced"      // bạn vừa mở phòng này ở tab/thiết bị khác
	msgRoomClosed   = "room_closed"   // phòng đã đóng
	msgStarting     = "starting"      // trò chơi sắp bắt đầu (đếm ngược)
	msgQuestion     = "question"      // câu hỏi mới (KHÔNG kèm đáp án)
	msgAnswerAck    = "answer_ack"    // server đã nhận câu trả lời của bạn
	msgReveal       = "reveal"        // hết giờ: đáp án đúng, thống kê, bảng xếp hạng
	msgAnswerResult = "answer_result" // kết quả riêng của từng người chơi cho câu vừa rồi
	msgGameOver     = "game_over"     // hết câu hỏi: bảng xếp hạng cuối
)

type welcomeData struct {
	Role     string `json:"role"`
	PlayerID int    `json:"player_id,omitempty"`
	Nickname string `json:"nickname,omitempty"`
	Token    string `json:"token,omitempty"`
}

type lobbyData struct {
	Code          string       `json:"code"`
	State         string       `json:"state"`
	QuizSet       SetSummary   `json:"quiz_set"`
	HostConnected bool         `json:"host_connected"`
	Players       []playerView `json:"players"`
}

type playerView struct {
	ID        int    `json:"id"`
	Nickname  string `json:"nickname"`
	Connected bool   `json:"connected"`
	Score     int    `json:"score"`
	Answered  bool   `json:"answered"` // đã trả lời câu hiện tại chưa (chỉ có nghĩa khi state = "question")
}

type startingData struct {
	RemainingMS   int64 `json:"remaining_ms"`
	QuestionCount int   `json:"question_count"`
}

type questionData struct {
	Index       int      `json:"index"` // bắt đầu từ 0
	Total       int      `json:"total"`
	Text        string   `json:"text"`
	Choices     []string `json:"choices"`
	TimeLimit   int      `json:"time_limit"`   // giây
	RemainingMS int64    `json:"remaining_ms"` // còn lại bao nhiêu (khác time_limit khi vào lại giữa chừng)
	YourAnswer  *int     `json:"your_answer"`  // null nếu chưa trả lời hoặc là chủ phòng
}

type answerAckData struct {
	Choice int `json:"choice"`
}

type leaderEntry struct {
	ID       int    `json:"id"`
	Nickname string `json:"nickname"`
	Score    int    `json:"score"`
	Rank     int    `json:"rank"`
}

// revealData kèm lại nội dung câu hỏi, để người vào lại đúng lúc công bố vẫn thấy đủ.
type revealData struct {
	Index       int           `json:"index"`
	Total       int           `json:"total"`
	Text        string        `json:"text"`
	Choices     []string      `json:"choices"`
	Correct     int           `json:"correct"` // vị trí đáp án đúng
	Counts      []int         `json:"counts"`  // số người chọn mỗi đáp án
	Leaderboard []leaderEntry `json:"leaderboard"`
	IsLast      bool          `json:"is_last"`
	// RemainingMS: còn bao lâu nữa thì tự sang câu tiếp theo (hoặc kết quả chung cuộc).
	// 0 nghĩa là không tự chuyển, chờ chủ phòng bấm.
	RemainingMS int64 `json:"remaining_ms"`
}

type answerResultData struct {
	Answered bool `json:"answered"`
	Choice   int  `json:"choice"` // -1 nếu không trả lời
	Correct  bool `json:"correct"`
	Points   int  `json:"points"` // điểm của câu này
	Score    int  `json:"score"`  // tổng điểm
	Rank     int  `json:"rank"`
}

type gameOverData struct {
	Leaderboard []leaderEntry `json:"leaderboard"`
}

type errorData struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type roomClosedData struct {
	Reason string `json:"reason"`
}

// SetSummary là thông tin tóm tắt bộ câu hỏi của phòng.
type SetSummary struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	QuestionCount int    `json:"question_count"`
}

// RoomInfo là thông tin công khai của phòng (trả qua REST API).
type RoomInfo struct {
	Code          string     `json:"code"`
	State         string     `json:"state"`
	QuizSet       SetSummary `json:"quiz_set"`
	PlayerCount   int        `json:"player_count"`
	HostConnected bool       `json:"host_connected"`
	CreatedAt     time.Time  `json:"created_at"`
}
