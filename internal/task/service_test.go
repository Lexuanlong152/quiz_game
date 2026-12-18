package task_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"goapp/internal/storage/memory"
	"goapp/internal/task"
)

func newService() *task.Service {
	return task.NewService(memory.NewTaskRepository())
}

func TestServiceCreate(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name      string
		title     string
		wantTitle string
		wantErr   error
	}{
		{name: "valid", title: "Learn Go", wantTitle: "Learn Go"},
		{name: "trims spaces", title: "  Learn Go  ", wantTitle: "Learn Go"},
		{name: "empty", title: "", wantErr: task.ErrInvalidTitle},
		{name: "only spaces", title: "   ", wantErr: task.ErrInvalidTitle},
		{name: "too long", title: strings.Repeat("a", 201), wantErr: task.ErrInvalidTitle},
		{name: "200 unicode chars ok", title: strings.Repeat("ệ", 200), wantTitle: strings.Repeat("ệ", 200)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newService().Create(ctx, task.CreateInput{Title: tt.title})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if got.Title != tt.wantTitle {
				t.Errorf("title = %q, want %q", got.Title, tt.wantTitle)
			}
			if got.ID == "" || got.CreatedAt.IsZero() || got.Done {
				t.Errorf("unexpected task: %+v", got)
			}
		})
	}
}

func TestServiceUpdate(t *testing.T) {
	ctx := context.Background()
	svc := newService()

	created, err := svc.Create(ctx, task.CreateInput{Title: "Old"})
	if err != nil {
		t.Fatal(err)
	}

	title, done := "New", true
	updated, err := svc.Update(ctx, created.ID, task.UpdateInput{Title: &title, Done: &done})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "New" || !updated.Done {
		t.Errorf("unexpected task: %+v", updated)
	}
	if updated.UpdatedAt.Before(created.UpdatedAt) {
		t.Errorf("UpdatedAt went backwards")
	}

	// Chỉ cập nhật Done, Title phải giữ nguyên.
	notDone := false
	updated, err = svc.Update(ctx, created.ID, task.UpdateInput{Done: &notDone})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "New" || updated.Done {
		t.Errorf("unexpected task: %+v", updated)
	}

	if _, err := svc.Update(ctx, "missing", task.UpdateInput{Done: &done}); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}

	empty := ""
	if _, err := svc.Update(ctx, created.ID, task.UpdateInput{Title: &empty}); !errors.Is(err, task.ErrInvalidTitle) {
		t.Errorf("err = %v, want ErrInvalidTitle", err)
	}
}

func TestServiceDelete(t *testing.T) {
	ctx := context.Background()
	svc := newService()

	created, err := svc.Create(ctx, task.CreateInput{Title: "Delete me"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, created.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if err := svc.Delete(ctx, created.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}
