package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"fuseronline/internal/matchmaking"
	"fuseronline/internal/store"
)

// The Battle server's two calls (slot token, like /fds/v1/status):
//
//	POST /fds/v1/battle/player {"slot_id", "user_id"} -> the player's record and rank
//	POST /fds/v1/battle/result {"slot_id", "winner", "loser"} -> both players' changes

// errOr is err, or why a call with a good token was refused anyway.
func errOr(err error) error {
	if err != nil {
		return err
	}
	return errNotInBattle // not 401: the token is good
}

var errNotInBattle = errors.New("player is not in this battle")

// battleRank is a place on the season rank table (DT_BattleSeason2RankRows): 10 Beginner ranks of 1 disc each, then
// Bronze to Platinum with 10 ranks of 2 discs, then Legend. Tiers are EBattleRankingTier.
type battleRank struct {
	Tier   int `json:"tier"`
	Rank   int `json:"rank"`
	InRank int `json:"discs_in_rank"`
}

func rankFor(discs int32) battleRank {
	d := int(max(discs, 0))
	if d < 10 {
		return battleRank{Tier: 0, Rank: 10 - d}
	}
	d -= 10
	if d >= 80 {
		return battleRank{Tier: 5, Rank: 1, InRank: d - 80}
	}
	return battleRank{Tier: 1 + d/20, Rank: 10 - (d%20)/2, InRank: d % 2}
}

func (s *Server) fdsBattlePlayer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UserID int64 `json:"user_id"`
	}
	slot, token, ok := s.fdsCall(w, r, &body)
	if !ok {
		return
	}
	_, players, err := s.public.Battle(slot, token)
	if err != nil || !slices.Contains(players, body.UserID) {
		s.fdsFail(w, slot, "battle/player", errOr(err))
		return
	}
	rec, err := s.store.CurrentBattleRecord(r.Context(), body.UserID)
	if err != nil {
		s.fdsFail(w, slot, "battle/player", err)
		return
	}
	out, _ := json.Marshal(rec)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) fdsBattleResult(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MatchID string `json:"match_id"`
		Winner  int64  `json:"winner"`
		Loser   int64  `json:"loser"`
	}
	slot, token, ok := s.fdsCall(w, r, &body)
	if !ok {
		return
	}
	queue, players, err := s.public.Battle(slot, token)
	if err != nil || body.Winner == body.Loser || !slices.Contains(players, body.Winner) ||
		!slices.Contains(players, body.Loser) {
		s.fdsFail(w, slot, "battle/result", errOr(err))
		return
	}
	ranked := queue == matchmaking.QueueBattleRanked
	changes, err := s.store.RecordBattle(r.Context(), slot+"/"+body.MatchID, body.Winner, body.Loser, ranked)
	if err != nil {
		s.fdsFail(w, slot, "battle/result", err)
		return
	}
	type player struct {
		UserID        int64      `json:"user_id"`
		Winner        bool       `json:"winner"`
		PreviousDiscs int32      `json:"previous_discs"`
		Previous      battleRank `json:"previous"`
		Now           battleRank `json:"now"`
		NumDiscs      int32      `json:"num_discs"`
		MMR           int32      `json:"mmr"`
		Wins          int32      `json:"wins"`
		Losses        int32      `json:"losses"`
		StreakWin     int32      `json:"streak_win"`
		StreakLoss    int32      `json:"streak_loss"`
	}
	reply := struct {
		Ranked  bool     `json:"ranked"`
		Players []player `json:"players"`
	}{Ranked: ranked}
	for _, c := range changes {
		reply.Players = append(reply.Players, player{c.UserID, c.Winner, c.PreviousDiscs, rankFor(c.PreviousDiscs),
			rankFor(c.NumDiscs), c.NumDiscs, c.MMR, c.Wins, c.Losses, c.StreakWin, c.StreakLoss})
	}
	s.mmLog().Info("battle result", "slot", slot, "queue", queue, "winner", s.logs.TagID(body.Winner),
		"loser", s.logs.TagID(body.Loser))
	out, _ := json.Marshal(reply)
	writeJSON(w, http.StatusOK, out)
}

// battleStats is players/battle_stats/, which the Battle hub asks each time it opens. The results are a flat
// FHypeProfile: the game reads num_discs (the rank), matchmaking_rating, streak_win_count and the two totals
// (FUN_14076c2b0); a field left out reads as -1.
func (s *Server) battleStats(q *request) (any, error) {
	id := q.playerID()
	if id == 0 {
		return nil, nil
	}
	rec, ok, err := s.store.BattleRecord(q.Context(), id)
	if err != nil {
		return nil, err
	}
	if !ok {
		stats, err := s.store.PlayerStats(q.Context(), id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		rec = store.BattleRecord{NumDiscs: stats.NumDiscs, MMR: stats.MatchmakingRating,
			Wins: stats.TotalBattleWins, Losses: stats.TotalBattleLosses}
	}
	return map[string]any{
		"num_discs":           rec.NumDiscs,
		"matchmaking_rating":  rec.MMR,
		"streak_win_count":    rec.StreakWin,
		"streak_loss_count":   rec.StreakLoss,
		"total_battle_wins":   rec.Wins,
		"total_battle_losses": rec.Losses,
	}, nil
}
