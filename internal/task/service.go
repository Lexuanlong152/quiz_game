package task

import (
	"context"
	"crypto/rand"
	"strings"
	"time"
	"unicode/utf8"
)

const maxTitleLen = 200

// Service chứa business logic cho task.
type Service struct {
	repo  Repository
	now   func() time.Time
	newID func() string
}

// NewService tạo Service mới.
func NewService(repo Repository) *Service {
	return &Service{
		repo:  repo,
		now:   func() time.Time { return time.Now().UTC() },
		newID: rand.Text,
	}
}

// CreateInput là dữ liệu để tạo task.
type CreateInput struct {
	Title string `json:"title"`
}

// UpdateInput là dữ liệu cập nhật task; field nil nghĩa là giữ nguyên.
type UpdateInput struct {
	Title *string `json:"title"`
	Done  *bool   `json:"done"`
}

func (s *Service) List(ctx context.Context) ([]Task, error) {
	return s.repo.List(ctx)
}

func (s *Service) Get(ctx context.Context, id string) (Task, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) Create(ctx context.Context, in CreateInput) (Task, error) {
	title, err := normalizeTitle(in.Title)
	if err != nil {
		return Task{}, err
	}
	now := s.now()
	t := Task{
		ID:        s.newID(),
		Title:     title,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.repo.Create(ctx, t); err != nil {
		return Task{}, err
	}
	return t, nil
}

func (s *Service) Update(ctx context.Context, id string, in UpdateInput) (Task, error) {
	t, err := s.repo.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if in.Title != nil {
		title, err := normalizeTitle(*in.Title)
		if err != nil {
			return Task{}, err
		}
		t.Title = title
	}
	if in.Done != nil {
		t.Done = *in.Done
	}
	t.UpdatedAt = s.now()
	if err := s.repo.Update(ctx, t); err != nil {
		return Task{}, err
	}
	return t, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

func normalizeTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > maxTitleLen {
		return "", ErrInvalidTitle
	}
	return title, nil
}
