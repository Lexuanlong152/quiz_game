package seed_test

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"

	"goapp/internal/quiz"
	"goapp/internal/seed"
	"goapp/internal/storage/postgres"
	"goapp/internal/storage/postgres/pgtest"
)

// TestDataFiles kiểm tra mọi file câu hỏi mẫu, không cần database: thêm câu hỏi
// sai định dạng (thiếu đáp án, đáp án trùng, chỉ số đáp án vượt quá...) là test báo ngay.
func TestDataFiles(t *testing.T) {
	sets, err := seed.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) < 10 {
		t.Fatalf("chỉ có %d bộ câu hỏi mẫu", len(sets))
	}

	titles := map[string]string{}
	texts := map[string]string{} // nội dung câu hỏi -> file chứa nó
	for _, s := range sets {
		if s.Title == "" || s.Description == "" {
			t.Errorf("%s: thiếu title hoặc description", s.File)
		}
		if other, dup := titles[s.Title]; dup {
			t.Errorf("%s: trùng tên bộ với %s", s.File, other)
		}
		titles[s.Title] = s.File
		if len(s.Questions) < 10 {
			t.Errorf("%s: chỉ có %d câu, nên có ít nhất 10", s.File, len(s.Questions))
		}

		for i, q := range s.Questions {
			where := fmt.Sprintf("%s câu %d (%s)", s.File, i+1, q.Text)
			if n := utf8.RuneCountInString(strings.TrimSpace(q.Text)); n == 0 || n > 500 {
				t.Errorf("%s: độ dài câu hỏi %d ký tự", where, n)
			}
			if other, dup := texts[q.Text]; dup {
				t.Errorf("%s: trùng câu hỏi với %s", where, other)
			}
			texts[q.Text] = s.File

			if len(q.Choices) < 2 || len(q.Choices) > 4 {
				t.Errorf("%s: có %d đáp án, cần 2 đến 4", where, len(q.Choices))
			}
			seen := map[string]bool{}
			for _, c := range q.Choices {
				key := strings.ToLower(strings.TrimSpace(c))
				if key == "" || utf8.RuneCountInString(key) > 200 {
					t.Errorf("%s: đáp án %q rỗng hoặc quá dài", where, c)
				}
				if seen[key] {
					t.Errorf("%s: đáp án %q bị trùng", where, c)
				}
				seen[key] = true
			}
			if q.Answer == nil || *q.Answer < 0 || *q.Answer >= len(q.Choices) {
				t.Errorf("%s: thiếu answer hoặc answer nằm ngoài danh sách đáp án", where)
			}
			if q.TimeLimit != 0 && (q.TimeLimit < 5 || q.TimeLimit > 120) {
				t.Errorf("%s: time_limit %d nằm ngoài 5–120", where, q.TimeLimit)
			}
		}
	}
}

// TestRun chạy seed thật với PostgreSQL (cần TEST_DATABASE_URL).
func TestRun(t *testing.T) {
	db := pgtest.New(t)
	svc := quiz.NewService(postgres.NewQuizRepository(db))
	log := slog.New(slog.DiscardHandler)
	ctx := t.Context()

	files, err := seed.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{}
	for _, f := range files {
		want[f.Title] = len(f.Questions)
	}

	count := func() map[string]quiz.Set {
		t.Helper()
		sets, err := svc.ListSets(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]quiz.Set{}
		for _, s := range sets {
			got[s.Title] = s
		}
		return got
	}
	check := func(step string) map[string]quiz.Set {
		t.Helper()
		got := count()
		if len(got) != len(want) {
			t.Fatalf("%s: có %d bộ, want %d", step, len(got), len(want))
		}
		for title, n := range want {
			if got[title].QuestionCount != n {
				t.Errorf("%s: bộ %q có %d câu, want %d", step, title, got[title].QuestionCount, n)
			}
		}
		return got
	}

	// Lần 1: database trống -> tạo đủ mọi bộ.
	if err := seed.Run(ctx, svc, log); err != nil {
		t.Fatal(err)
	}
	sets := check("lần 1")

	// Lần 2: không có gì mới -> không nhân đôi.
	if err := seed.Run(ctx, svc, log); err != nil {
		t.Fatal(err)
	}
	check("lần 2")

	// Giả lập database cũ chỉ có một phần câu hỏi (như khi file mẫu vừa được bổ sung câu mới):
	// xoá 3 câu của bộ đầu tiên, chạy seed lại thì 3 câu đó phải được thêm vào.
	first := sets[files[0].Title]
	qs, err := svc.ListQuestions(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range qs[len(qs)-3:] {
		if err := svc.DeleteQuestion(ctx, q.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := seed.Run(ctx, svc, log); err != nil {
		t.Fatal(err)
	}
	check("sau khi bổ sung")
}
