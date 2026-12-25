package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestTierFloor(t *testing.T) {
	for discs, want := range map[int32]int32{0: 0, 9: 0, 10: 10, 29: 10, 30: 30, 89: 70, 90: 90, 120: 90} {
		if got := tierFloor(discs); got != want {
			t.Errorf("tierFloor(%d) = %d, want %d", discs, got, want)
		}
	}
}

func TestRecordBattle(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first, err := s.RecordBattle(ctx, "m1", 1, 2, true)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.RecordBattle(ctx, "m1", 1, 2, true)
	if err != nil || len(again) != 2 || again[0] != first[0] {
		t.Fatalf("repeat: %v %+v", err, again)
	}
	w, _, _ := s.BattleRecord(ctx, 1)
	l, _, _ := s.BattleRecord(ctx, 2)
	if w.Wins != 1 || w.NumDiscs != 1 || l.Losses != 1 || l.NumDiscs != 0 {
		t.Fatalf("winner %+v loser %+v", w, l)
	}
	if _, err := s.RecordBattle(ctx, "m2", 2, 1, false); err != nil {
		t.Fatal(err)
	}
	if w, _, _ = s.BattleRecord(ctx, 1); w.NumDiscs != 1 || w.Losses != 1 {
		t.Fatalf("casual loss changed discs: %+v", w)
	}
}
