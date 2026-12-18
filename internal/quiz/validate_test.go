package quiz

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateQuestion(t *testing.T) {
	valid := func() Question {
		return Question{Text: "2 + 2 = ?", Choices: []string{"3", "4", "5"}, Answer: 1}
	}

	tests := []struct {
		name      string
		modify    func(q *Question)
		wantField string // rỗng nghĩa là hợp lệ
	}{
		{"valid", func(*Question) {}, ""},
		{"empty text", func(q *Question) { q.Text = "  " }, "text"},
		{"text too long", func(q *Question) { q.Text = strings.Repeat("a", 501) }, "text"},
		{"one choice", func(q *Question) { q.Choices = []string{"4"}; q.Answer = 0 }, "choices"},
		{"five choices", func(q *Question) { q.Choices = []string{"1", "2", "3", "4", "5"} }, "choices"},
		{"empty choice", func(q *Question) { q.Choices[2] = " " }, "choices[2]"},
		{"duplicate choice", func(q *Question) { q.Choices = []string{"Hà Nội", "hà nội"}; q.Answer = 0 }, "choices[1]"},
		{"answer negative", func(q *Question) { q.Answer = -1 }, "answer"},
		{"answer out of range", func(q *Question) { q.Answer = 3 }, "answer"},
		{"time limit too short", func(q *Question) { q.TimeLimit = 2 }, "time_limit"},
		{"time limit too long", func(q *Question) { q.TimeLimit = 121 }, "time_limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := valid()
			tt.modify(&q)
			err := validateQuestion(&q)

			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %v, want ValidationError", err)
			}
			if ve.Field != tt.wantField {
				t.Errorf("field = %q, want %q", ve.Field, tt.wantField)
			}
		})
	}
}

func TestValidateQuestionNormalizes(t *testing.T) {
	q := Question{Text: "  Thủ đô?  ", Choices: []string{" Hà Nội ", "Huế"}, Answer: 0}
	if err := validateQuestion(&q); err != nil {
		t.Fatal(err)
	}
	if q.Text != "Thủ đô?" || q.Choices[0] != "Hà Nội" {
		t.Errorf("not trimmed: %+v", q)
	}
	if q.TimeLimit != defaultTimeLimit {
		t.Errorf("TimeLimit = %d, want default %d", q.TimeLimit, defaultTimeLimit)
	}
}

func TestValidateSet(t *testing.T) {
	s := Set{Title: "  Địa lý  "}
	if err := validateSet(&s); err != nil || s.Title != "Địa lý" {
		t.Fatalf("got %+v, %v", s, err)
	}
	for _, s := range []Set{
		{Title: ""},
		{Title: strings.Repeat("a", 201)},
		{Title: "ok", Description: strings.Repeat("a", 1001)},
	} {
		if err := validateSet(&s); err == nil {
			t.Errorf("expected error for %+v", s)
		}
	}
}

func TestQuestionFromInputRequiresAnswer(t *testing.T) {
	_, err := questionFromInput(QuestionInput{Text: "?", Choices: []string{"a", "b"}})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "answer" {
		t.Fatalf("err = %v, want answer required", err)
	}
}
