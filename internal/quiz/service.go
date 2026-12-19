package quiz

import (
	"context"
	"fmt"
)

// Service chứa business logic cho bộ câu hỏi và câu hỏi.
type Service struct {
	repo Repository
}

// NewService tạo Service mới.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// SetInput là dữ liệu để tạo bộ câu hỏi.
type SetInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// SetPatch là dữ liệu cập nhật bộ câu hỏi; field nil nghĩa là giữ nguyên.
type SetPatch struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
}

// QuestionInput là dữ liệu để tạo câu hỏi.
// Answer là con trỏ để phân biệt "không gửi" (nil, báo lỗi) với "gửi 0" (đáp án đầu tiên).
type QuestionInput struct {
	Text      string   `json:"text"`
	Choices   []string `json:"choices"`
	Answer    *int     `json:"answer"`
	TimeLimit int      `json:"time_limit"`
}

// QuestionPatch là dữ liệu cập nhật câu hỏi; field nil nghĩa là giữ nguyên.
type QuestionPatch struct {
	Text      *string   `json:"text"`
	Choices   *[]string `json:"choices"`
	Answer    *int      `json:"answer"`
	TimeLimit *int      `json:"time_limit"`
}

// ---- Bộ câu hỏi ----

func (s *Service) ListSets(ctx context.Context) ([]Set, error) {
	return s.repo.ListSets(ctx)
}

// GetSet trả về bộ câu hỏi kèm danh sách câu hỏi bên trong.
func (s *Service) GetSet(ctx context.Context, id int64) (Set, error) {
	set, err := s.repo.GetSet(ctx, id)
	if err != nil {
		return Set{}, err
	}
	if set.Questions, err = s.repo.ListQuestions(ctx, id); err != nil {
		return Set{}, err
	}
	return set, nil
}

// randomPerGame là số câu mỗi ván khi chơi bộ "Ngẫu nhiên".
const randomPerGame = 15

// RandomSet trả về bộ "Ngẫu nhiên": gom câu hỏi của mọi bộ, mỗi ván chỉ bốc một phần.
// Bộ này không có trong database nên ID = 0.
func (s *Service) RandomSet(ctx context.Context) (Set, error) {
	qs, err := s.repo.ListAllQuestions(ctx)
	if err != nil {
		return Set{}, err
	}
	return Set{Title: "Ngẫu nhiên", Questions: qs, PerGame: randomPerGame}, nil
}

func (s *Service) CreateSet(ctx context.Context, in SetInput) (Set, error) {
	set := Set{Title: in.Title, Description: in.Description}
	if err := validateSet(&set); err != nil {
		return Set{}, err
	}
	return s.repo.CreateSet(ctx, set)
}

func (s *Service) UpdateSet(ctx context.Context, id int64, p SetPatch) (Set, error) {
	set, err := s.repo.GetSet(ctx, id)
	if err != nil {
		return Set{}, err
	}
	if p.Title != nil {
		set.Title = *p.Title
	}
	if p.Description != nil {
		set.Description = *p.Description
	}
	if err := validateSet(&set); err != nil {
		return Set{}, err
	}
	return s.repo.UpdateSet(ctx, set)
}

// DeleteSet xoá bộ câu hỏi; các câu hỏi bên trong bị xoá theo (ON DELETE CASCADE).
func (s *Service) DeleteSet(ctx context.Context, id int64) error {
	return s.repo.DeleteSet(ctx, id)
}

// ImportSet tạo bộ câu hỏi cùng nhiều câu hỏi một lúc (dùng cho seed và import file).
func (s *Service) ImportSet(ctx context.Context, in SetInput, questions []QuestionInput) (Set, error) {
	set := Set{Title: in.Title, Description: in.Description}
	if err := validateSet(&set); err != nil {
		return Set{}, err
	}
	qs := make([]Question, len(questions))
	for i, in := range questions {
		q, err := questionFromInput(in)
		if err != nil {
			return Set{}, fmt.Errorf("question %d: %w", i+1, err)
		}
		qs[i] = q
	}
	return s.repo.ImportSet(ctx, set, qs)
}

// ---- Câu hỏi ----

func (s *Service) ListQuestions(ctx context.Context, setID int64) ([]Question, error) {
	// Kiểm tra bộ câu hỏi tồn tại, để trả 404 thay vì danh sách rỗng.
	if _, err := s.repo.GetSet(ctx, setID); err != nil {
		return nil, err
	}
	return s.repo.ListQuestions(ctx, setID)
}

func (s *Service) GetQuestion(ctx context.Context, id int64) (Question, error) {
	return s.repo.GetQuestion(ctx, id)
}

func (s *Service) CreateQuestion(ctx context.Context, setID int64, in QuestionInput) (Question, error) {
	q, err := questionFromInput(in)
	if err != nil {
		return Question{}, err
	}
	q.SetID = setID
	return s.repo.CreateQuestion(ctx, q)
}

func (s *Service) UpdateQuestion(ctx context.Context, id int64, p QuestionPatch) (Question, error) {
	q, err := s.repo.GetQuestion(ctx, id)
	if err != nil {
		return Question{}, err
	}
	if p.Text != nil {
		q.Text = *p.Text
	}
	if p.Choices != nil {
		q.Choices = *p.Choices
	}
	if p.Answer != nil {
		q.Answer = *p.Answer
	}
	if p.TimeLimit != nil {
		q.TimeLimit = *p.TimeLimit
	}
	// Kiểm tra lại toàn bộ câu hỏi sau khi ghép, vì ví dụ đổi Choices còn 2 đáp án
	// có thể làm Answer cũ (= 3) không còn hợp lệ.
	if err := validateQuestion(&q); err != nil {
		return Question{}, err
	}
	return s.repo.UpdateQuestion(ctx, q)
}

func (s *Service) DeleteQuestion(ctx context.Context, id int64) error {
	return s.repo.DeleteQuestion(ctx, id)
}

func questionFromInput(in QuestionInput) (Question, error) {
	if in.Answer == nil {
		return Question{}, &ValidationError{"answer", "is required"}
	}
	q := Question{
		Text:      in.Text,
		Choices:   in.Choices,
		Answer:    *in.Answer,
		TimeLimit: in.TimeLimit,
	}
	if err := validateQuestion(&q); err != nil {
		return Question{}, err
	}
	return q, nil
}
