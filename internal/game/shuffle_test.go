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
