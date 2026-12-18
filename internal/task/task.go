// Package task chứa domain "task": model, business logic (Service) và HTTP handler.
package task

import (
	"context"
	"errors"
	"time"
)

// Các lỗi nghiệp vụ. Handler ánh xạ chúng sang HTTP status code.
var (
	ErrNotFound     = errors.New("task not found")
	ErrInvalidTitle = errors.New("title must be between 1 and 200 characters")
)

// Task là một công việc cần làm.
type Task struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Done      bool      `json:"done"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Repository là interface lưu trữ task. Có thể thay bản in-memory
// bằng PostgreSQL, MySQL... mà không phải sửa Service hay Handler.
type Repository interface {
	List(ctx context.Context) ([]Task, error)
	Get(ctx context.Context, id string) (Task, error)
	Create(ctx context.Context, t Task) error
	Update(ctx context.Context, t Task) error
	Delete(ctx context.Context, id string) error
}
