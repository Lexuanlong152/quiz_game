package game

import (
	"slices"
	"strconv"
	"testing"

	"goapp/internal/quiz"
)

func TestShuffled(t *testing.T) {
	orig := make([]quiz.Question, 20)
	for i := range orig {
		orig[i] = quiz.Question{ID: int64(i + 1), Text: "Câu " + strconv.Itoa(i+1)}
	}
	before := slices.Clone(orig)
	ids := func(qs []quiz.Question) []int64 {
		out := make([]int64, len(qs))
		for i, q := range qs {
			out[i] = q.ID
		}
		return out
	}

	changed := false
	for range 5 {
		got := shuffled(orig)

		// Vẫn đủ 20 câu, mỗi câu đúng một lần.
		sorted := ids(got)
		slices.Sort(sorted)
		if !slices.Equal(sorted, ids(before)) {
			t.Fatalf("shuffled lost or duplicated questions: %v", ids(got))
		}
		if !slices.Equal(ids(got), ids(before)) {
			changed = true
		}
	}
	// Xác suất 5 lần xáo đều ra đúng thứ tự cũ là (1/20!)^5: coi như không thể.
	if !changed {
		t.Error("order never changed after 5 shuffles")
	}
	if !slices.Equal(ids(orig), ids(before)) {
		t.Error("shuffled must not modify its input")
	}
}

// Bộ "Ngẫu nhiên": các ván trong cùng phòng không được trùng câu cho tới khi hết câu để chia.
func TestPickQuestionsPerGame(t *testing.T) {
	pool := make([]quiz.Question, 10)
	for i := range pool {
		pool[i].ID = int64(i + 1)
	}
	r := &Room{cfg: DefaultConfig(), pool: pool, set: quiz.Set{Questions: pool, PerGame: 3}}

	seen := map[int64]bool{}
	for game := range 3 { // 3 ván x 3 câu = 9 câu khác nhau
		qs := r.pickQuestions()
		if len(qs) != 3 {
			t.Fatalf("game %d: got %d questions, want 3", game, len(qs))
		}
		for _, q := range qs {
			if seen[q.ID] {
				t.Errorf("game %d: question %d repeated", game, q.ID)
			}
			seen[q.ID] = true
		}
	}
	// Còn 1 câu, không đủ chia: xáo lại từ đầu, vẫn phải đủ 3 câu.
	if qs := r.pickQuestions(); len(qs) != 3 {
		t.Errorf("after reshuffle: got %d questions, want 3", len(qs))
	}

	// Ít câu hơn PerGame thì hỏi hết.
	r = &Room{cfg: DefaultConfig(), pool: pool[:2], set: quiz.Set{PerGame: 3}}
	if qs := r.pickQuestions(); len(qs) != 2 {
		t.Errorf("small pool: got %d questions, want 2", len(qs))
	}
}
