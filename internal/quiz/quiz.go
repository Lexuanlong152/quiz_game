// Package quiz chứa domain "bộ câu hỏi": model, business logic (Service) và HTTP handler.
package quiz

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound được trả khi bộ câu hỏi hoặc câu hỏi không tồn tại.
var ErrNotFound = errors.New("not found")

// ValidationError là lỗi dữ liệu đầu vào không hợp lệ, gắn với một field cụ thể.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

// Set là một bộ câu hỏi, ví dụ "Địa lý Việt Nam".
type Set struct {
	ID            int64      `json:"id"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	QuestionCount int        `json:"question_count"`
	Questions     []Question `json:"questions,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	// PerGame: mỗi ván chỉ bốc bấy nhiêu câu trong Questions. 0 nghĩa là hỏi hết.
	// Không lưu trong database, chỉ dùng cho bộ "Ngẫu nhiên" (xem Service.RandomSet).
	PerGame int `json:"-"`
}

// Question là một câu hỏi trắc nghiệm thuộc một bộ.
type Question struct {
	ID        int64     `json:"id"`
	SetID     int64     `json:"quiz_set_id"`
	Text      string    `json:"text"`
	Choices   []string  `json:"choices"`
	Answer    int       `json:"answer"`     // vị trí đáp án đúng trong Choices, bắt đầu từ 0
	TimeLimit int       `json:"time_limit"` // số giây để trả lời
	Position  int       `json:"position"`   // thứ tự câu trong bộ
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Repository là interface lưu trữ. Bản cài đặt thật nằm ở internal/storage/postgres.
type Repository interface {
	ListSets(ctx context.Context) ([]Set, error)
	GetSet(ctx context.Context, id int64) (Set, error)
	CreateSet(ctx context.Context, s Set) (Set, error)
	UpdateSet(ctx context.Context, s Set) (Set, error)
	DeleteSet(ctx context.Context, id int64) error

	ListQuestions(ctx context.Context, setID int64) ([]Question, error)
	ListAllQuestions(ctx context.Context) ([]Question, error) // câu hỏi của mọi bộ
	GetQuestion(ctx context.Context, id int64) (Question, error)
	CreateQuestion(ctx context.Context, q Question) (Question, error)
	UpdateQuestion(ctx context.Context, q Question) (Question, error)
	DeleteQuestion(ctx context.Context, id int64) error

	// ImportSet tạo bộ câu hỏi cùng toàn bộ câu hỏi trong một transaction:
	// hoặc lưu hết, hoặc không lưu gì.
	ImportSet(ctx context.Context, s Set, qs []Question) (Set, error)
}
