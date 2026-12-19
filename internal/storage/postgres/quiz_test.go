package postgres_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"goapp/internal/quiz"
	"goapp/internal/storage/postgres"
	"goapp/internal/storage/postgres/pgtest"
)

func TestQuizRepository(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewQuizRepository(pgtest.New(t))

	// Danh sách rỗng phải là [] chứ không phải nil.
	sets, err := repo.ListSets(ctx)
	if err != nil || sets == nil || len(sets) != 0 {
		t.Fatalf("ListSets on empty db = %v, %v", sets, err)
	}

	set, err := repo.CreateSet(ctx, quiz.Set{Title: "Địa lý", Description: "mô tả"})
	if err != nil {
		t.Fatal(err)
	}
	if set.ID == 0 || set.CreatedAt.IsZero() {
		t.Fatalf("CreateSet did not fill ID/CreatedAt: %+v", set)
	}

	// Thêm 2 câu hỏi: position phải tự tăng 1, 2.
	for i, text := range []string{"Câu 1", "Câu 2"} {
		q, err := repo.CreateQuestion(ctx, quiz.Question{
			SetID: set.ID, Text: text, Choices: []string{"A", "B", "C"}, Answer: 2, TimeLimit: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		if q.Position != i+1 {
			t.Errorf("%s: position = %d, want %d", text, q.Position, i+1)
		}
	}

	qs, err := repo.ListQuestions(ctx, set.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 2 || !slices.Equal(qs[0].Choices, []string{"A", "B", "C"}) || qs[0].Answer != 2 {
		t.Fatalf("ListQuestions = %+v", qs)
	}

	got, err := repo.GetSet(ctx, set.ID)
	if err != nil || got.QuestionCount != 2 {
		t.Fatalf("GetSet = %+v, %v; want QuestionCount 2", got, err)
	}

	// Cập nhật câu hỏi.
	q := qs[0]
	q.Text, q.Choices, q.Answer = "Câu 1 (sửa)", []string{"X", "Y"}, 0
	if _, err := repo.UpdateQuestion(ctx, q); err != nil {
		t.Fatal(err)
	}
	if q2, _ := repo.GetQuestion(ctx, q.ID); q2.Text != "Câu 1 (sửa)" || len(q2.Choices) != 2 {
		t.Errorf("after update: %+v", q2)
	}

	// Thêm câu hỏi vào bộ không tồn tại -> ErrNotFound (nhờ foreign key).
	_, err = repo.CreateQuestion(ctx, quiz.Question{SetID: 999999, Text: "?", Choices: []string{"a", "b"}, TimeLimit: 15})
	if !errors.Is(err, quiz.ErrNotFound) {
		t.Errorf("CreateQuestion on missing set: err = %v, want ErrNotFound", err)
	}

	// Xoá bộ câu hỏi thì câu hỏi bị xoá theo (ON DELETE CASCADE).
	if err := repo.DeleteSet(ctx, set.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetQuestion(ctx, q.ID); !errors.Is(err, quiz.ErrNotFound) {
		t.Errorf("question still exists after set deleted: err = %v", err)
	}
	if err := repo.DeleteSet(ctx, set.ID); !errors.Is(err, quiz.ErrNotFound) {
		t.Errorf("second DeleteSet: err = %v, want ErrNotFound", err)
	}
}

func TestImportSetIsAtomic(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewQuizRepository(pgtest.New(t))

	ok := quiz.Question{Text: "ok", Choices: []string{"a", "b"}, Answer: 0, TimeLimit: 15}
	bad := quiz.Question{Text: "bad", Choices: []string{"a", "b"}, Answer: 5, TimeLimit: 15} // vi phạm CHECK

	if _, err := repo.ImportSet(ctx, quiz.Set{Title: "Lỗi"}, []quiz.Question{ok, bad}); err == nil {
		t.Fatal("expected error from CHECK constraint")
	}
	// Transaction bị huỷ: không được còn sót bộ câu hỏi nào.
	if sets, _ := repo.ListSets(ctx); len(sets) != 0 {
		t.Fatalf("ImportSet left partial data: %+v", sets)
	}

	set, err := repo.ImportSet(ctx, quiz.Set{Title: "Tốt"}, []quiz.Question{ok, ok})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ImportSet(ctx, quiz.Set{Title: "Bộ khác"}, []quiz.Question{ok}); err != nil {
		t.Fatal(err)
	}
	if all, err := repo.ListAllQuestions(ctx); err != nil || len(all) != 3 {
		t.Fatalf("ListAllQuestions = %+v, %v; want 3 questions from both sets", all, err)
	}
	if qs, _ := repo.ListQuestions(ctx, set.ID); len(qs) != 2 || qs[1].Position != 2 {
		t.Fatalf("ImportSet questions = %+v", qs)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	pool := pgtest.New(t) // đã migrate một lần
	if err := postgres.Migrate(context.Background(), pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
}
