package api

import "testing"

func TestRankFor(t *testing.T) {
	for discs, want := range map[int32]battleRank{0: {0, 10, 0}, 9: {0, 1, 0}, 10: {1, 10, 0}, 11: {1, 10, 1},
		12: {1, 9, 0}, 29: {1, 1, 1}, 30: {2, 10, 0}, 89: {4, 1, 1}, 90: {5, 1, 0}} {
		if got := rankFor(discs); got != want {
			t.Errorf("rankFor(%d) = %+v, want %+v", discs, got, want)
		}
	}
}
