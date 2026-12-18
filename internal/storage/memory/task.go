// Package memory cài đặt repository lưu trong bộ nhớ (mất dữ liệu khi tắt app).
// Phù hợp cho dev và test; thay bằng database thật khi lên production.
package memory

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"goapp/internal/task"
)

// TaskRepository là task.Repository lưu trong map, an toàn khi dùng đồng thời.
type TaskRepository struct {
	mu    sync.RWMutex
	tasks map[string]task.Task
}

var _ task.Repository = (*TaskRepository)(nil)

// NewTaskRepository tạo repository rỗng.
func NewTaskRepository() *TaskRepository {
	return &TaskRepository{tasks: make(map[string]task.Task)}
}

func (r *TaskRepository) List(_ context.Context) ([]task.Task, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]task.Task, 0, len(r.tasks))
	for _, t := range r.tasks {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b task.Task) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (r *TaskRepository) Get(_ context.Context, id string) (task.Task, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	t, ok := r.tasks[id]
	if !ok {
		return task.Task{}, task.ErrNotFound
	}
	return t, nil
}

func (r *TaskRepository) Create(_ context.Context, t task.Task) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.tasks[t.ID] = t
	return nil
}

func (r *TaskRepository) Update(_ context.Context, t task.Task) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.tasks[t.ID]; !ok {
		return task.ErrNotFound
	}
	r.tasks[t.ID] = t
	return nil
}

func (r *TaskRepository) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.tasks[id]; !ok {
		return task.ErrNotFound
	}
	delete(r.tasks, id)
	return nil
}
