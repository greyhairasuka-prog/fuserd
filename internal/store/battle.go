package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Battle records, kept by fuserd from the match servers' results. Once a player has one it replaces the battle
// values the client reports in players/xp/ (which sends zeros at login before it has read its own).
const battleSchema = `
CREATE TABLE IF NOT EXISTS battle_records (
	player_id    INTEGER NOT NULL PRIMARY KEY,
	num_discs    INTEGER NOT NULL,
	mmr          INTEGER NOT NULL,
	wins         INTEGER NOT NULL,
	losses       INTEGER NOT NULL,
	streak_win   INTEGER NOT NULL,
	streak_loss  INTEGER NOT NULL,
	updated_at   INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS battle_matches (
	match_id   TEXT    NOT NULL PRIMARY KEY,
	winner_id  INTEGER NOT NULL,
	loser_id   INTEGER NOT NULL,
	ranked     INTEGER NOT NULL,
	result     TEXT    NOT NULL,
	created_at INTEGER NOT NULL
);
`

type BattleRecord struct {
	NumDiscs   int32 `json:"num_discs"`
	MMR        int32 `json:"mmr"`
	Wins       int32 `json:"wins"`
	Losses     int32 `json:"losses"`
	StreakWin  int32 `json:"streak_win"`
	StreakLoss int32 `json:"streak_loss"`
}

// BattleChange is one player's part of a match result.
type BattleChange struct {
	UserID       int64 `json:"user_id"`
	Winner       bool  `json:"winner"`
	PreviousDiscs int32 `json:"previous_discs"`
	BattleRecord
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// tierFloor is the crowns at which the tier holding discs begins: Novice 0, then 10, and every 20 to Legend at 90.
func tierFloor(discs int32) int32 {
	if discs < 10 {
		return 0
	}
	return min(10+(discs-10)/20*20, 90)
}

func battleRecord(ctx context.Context, q queryer, id int64) (BattleRecord, bool, error) {
	var r BattleRecord
	err := q.QueryRowContext(ctx, `SELECT num_discs, mmr, wins, losses, streak_win, streak_loss FROM battle_records
		WHERE player_id = ?`, id).Scan(&r.NumDiscs, &r.MMR, &r.Wins, &r.Losses, &r.StreakWin, &r.StreakLoss)
	if errors.Is(err, sql.ErrNoRows) {
		return BattleRecord{}, false, nil
	}
	return r, err == nil, err
}

// seededRecord is the player's battle record, or, before their first match, the history their game last reported.
func seededRecord(ctx context.Context, q queryer, id int64) (BattleRecord, error) {
	r, ok, err := battleRecord(ctx, q, id)
	if err != nil || ok {
		return r, err
	}
	var n [4]sql.NullInt32
	err = q.QueryRowContext(ctx, `SELECT num_discs, matchmaking_rating, total_battle_wins, total_battle_losses
		FROM player_stats WHERE player_id = ?`, id).Scan(&n[0], &n[1], &n[2], &n[3])
	if errors.Is(err, sql.ErrNoRows) {
		return BattleRecord{}, nil
	}
	return BattleRecord{NumDiscs: n[0].Int32, MMR: n[1].Int32, Wins: n[2].Int32, Losses: n[3].Int32}, err
}

// BattleRecord returns the stored record; false before the player's first recorded match.
func (s *Store) BattleRecord(ctx context.Context, id int64) (BattleRecord, bool, error) {
	return battleRecord(ctx, s.db, id)
}

// CurrentBattleRecord is the stored record, or the seed it would start from.
func (s *Store) CurrentBattleRecord(ctx context.Context, id int64) (BattleRecord, error) {
	return seededRecord(ctx, s.db, id)
}

// RecordBattle counts one match, once: a repeat of the same match id returns the stored result. A ranked win is a
// disc more and a ranked loss a disc less (NumGoldDiscsForWin / NumGoldDiscsLostForLoser), never below none.
func (s *Store) RecordBattle(ctx context.Context, matchID string, winner, loser int64, ranked bool) ([]BattleChange, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var stored string
	err = tx.QueryRowContext(ctx, "SELECT result FROM battle_matches WHERE match_id = ?", matchID).Scan(&stored)
	if err == nil {
		var out []BattleChange
		return out, json.Unmarshal([]byte(stored), &out)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := time.Now().Unix()
	var out []BattleChange
	for _, id := range []int64{winner, loser} {
		r, err := seededRecord(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		c := BattleChange{UserID: id, Winner: id == winner, PreviousDiscs: r.NumDiscs}
		if c.Winner {
			r.Wins, r.StreakWin, r.StreakLoss = r.Wins+1, r.StreakWin+1, 0
			if ranked {
				r.NumDiscs++
			}
		} else {
			r.Losses, r.StreakLoss, r.StreakWin = r.Losses+1, r.StreakLoss+1, 0
			// A tier once reached is kept ("You can no longer fall below this tier").
			if ranked && r.NumDiscs > tierFloor(r.NumDiscs) {
				r.NumDiscs--
			}
		}
		c.BattleRecord = r
		out = append(out, c)
		if _, err := tx.ExecContext(ctx, `INSERT INTO battle_records (player_id, num_discs, mmr, wins, losses,
			streak_win, streak_loss, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(player_id) DO UPDATE SET num_discs = excluded.num_discs, wins = excluded.wins,
			losses = excluded.losses, streak_win = excluded.streak_win, streak_loss = excluded.streak_loss,
			updated_at = excluded.updated_at`,
			id, r.NumDiscs, r.MMR, r.Wins, r.Losses, r.StreakWin, r.StreakLoss, now); err != nil {
			return nil, err
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO battle_matches (match_id, winner_id, loser_id, ranked, result, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, matchID, winner, loser, ranked, string(raw), now); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}
