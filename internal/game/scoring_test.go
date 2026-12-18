package game

import (
	"testing"
	"time"
)

func TestPoints(t *testing.T) {
	limit := 20 * time.Second
	tests := []struct {
		elapsed time.Duration
		want    int
	}{
		{0, 1000},
		{5 * time.Second, 875},
		{10 * time.Second, 750},
		{20 * time.Second, 500},
		{25 * time.Second, 500}, // trả lời sát giờ, đến server hơi muộn: vẫn tối thiểu 500
		{-time.Second, 1000},
	}
	for _, tt := range tests {
		if got := points(tt.elapsed, limit); got != tt.want {
			t.Errorf("points(%v) = %d, want %d", tt.elapsed, got, tt.want)
		}
	}
}

func TestLeaderboardTies(t *testing.T) {
	r := &Room{players: []*player{
		{id: 1, nickname: "An", score: 800},
		{id: 2, nickname: "Bình", score: 1500},
		{id: 3, nickname: "Chi", score: 800},
		{id: 4, nickname: "Dũng", score: 0},
	}}
	got := r.leaderboard()
	want := []struct {
		name string
		rank int
	}{{"Bình", 1}, {"An", 2}, {"Chi", 2}, {"Dũng", 4}}

	for i, w := range want {
		if got[i].Nickname != w.name || got[i].Rank != w.rank {
			t.Errorf("leaderboard[%d] = %s #%d, want %s #%d", i, got[i].Nickname, got[i].Rank, w.name, w.rank)
		}
	}
}
