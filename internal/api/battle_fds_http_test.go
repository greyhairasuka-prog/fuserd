package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"fuseronline/internal/matchmaking"
	"fuseronline/internal/platform"
	"fuseronline/internal/publichost"
)

func TestBattleServerCalls(t *testing.T) {
	srv, api := newTestServerAndAPI(t, nil)
	api.public = publichost.NewIdle(publichost.Config{Image: "fds-server:test", GameRoot: "/srv/fuser",
		Address: "198.51.100.10", MaxServers: 8, BasePort: 7777, PortStep: 200, MaxPlayers: 2,
		RegisterURL: "http://127.0.0.1:8000/", PakKey: "k", Heartbeat: 10 * time.Second},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	fds := httptest.NewServer(api.FDSHandler())
	t.Cleanup(fds.Close)
	auth, a := login(t, srv, platform.Epic, "winner")
	_, b := login(t, srv, platform.Epic, "loser")

	match := func(queue string) (string, string) {
		s, err := api.public.ReserveBattle(queue, int64(a.UserID), "VenueA_MP", "night", nil)
		if err != nil {
			t.Fatal(err)
		}
		other, err := api.public.ReserveBattle(queue, int64(b.UserID), "VenueA_MP", "night", nil)
		if err != nil || other.ID != s.ID {
			t.Fatalf("second player: %v %s %s", err, s.ID, other.ID)
		}
		return s.ID, api.public.SlotToken(s.ID)
	}
	post := func(path, token string, body map[string]any) (int, map[string]any) {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", fds.URL+"/fds/v1/"+path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	discs := func(user any) float64 {
		id := user.(int64)
		rec, err := api.store.CurrentBattleRecord(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return float64(rec.NumDiscs)
	}

	slot, token := match(matchmaking.QueueBattleRanked)
	result := map[string]any{"slot_id": slot, "match_id": "m1", "winner": a.UserID, "loser": b.UserID}
	if status, _ := post("battle/result", "wrong", result); status != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", status)
	}
	if status, _ := post("battle/result", token, map[string]any{"slot_id": slot, "match_id": "m1",
		"winner": a.UserID, "loser": 9999}); status != http.StatusBadRequest {
		t.Fatalf("outsider: %d", status)
	}
	if status, out := post("battle/player", token, map[string]any{"slot_id": slot, "user_id": a.UserID}); status != http.StatusOK || out["num_discs"] != 0.0 {
		t.Fatalf("player: %d %v", status, out)
	}
	// The loser quits (their ticket is cancelled) before the result arrives.
	api.public.Unassign(slot, int64(b.UserID))
	for range 2 {
		if status, out := post("battle/result", token, result); status != http.StatusOK {
			t.Fatalf("result: %d %v", status, out)
		}
	}
	if discs(int64(a.UserID)) != 1 || discs(int64(b.UserID)) != 0 {
		t.Fatalf("discs: %v %v", discs(int64(a.UserID)), discs(int64(b.UserID)))
	}
	// The zeros the game sends at login do not overwrite the record.
	call(t, srv, "POST", "players/xp/", auth, map[string]any{"current_level": 1,
		"hype_profile": map[string]any{"num_discs": 0, "total_battle_wins": 0}})
	_, env := call(t, srv, "POST", "players/get/", auth, map[string]any{"user_id": a.UserID})
	if !bytes.Contains(env.Results, []byte(`"total_battle_wins":1`)) {
		t.Fatalf("players/get/: %s", env.Results)
	}

	// The hub reads the same record back.
	_, env = call(t, srv, "POST", "players/battle_stats/", auth, nil)
	var hub map[string]int
	if err := json.Unmarshal(env.Results, &hub); err != nil || hub["num_discs"] != 1 || hub["total_battle_wins"] != 1 {
		t.Fatalf("players/battle_stats/: %v %s", err, env.Results)
	}

	slot, token = match(matchmaking.QueueBattleCasual)
	if status, out := post("battle/result", token, map[string]any{"slot_id": slot, "match_id": "m2",
		"winner": b.UserID, "loser": a.UserID}); status != http.StatusOK || out["ranked"] != false {
		t.Fatalf("casual: %d %v", status, out)
	}
	if discs(int64(a.UserID)) != 1 {
		t.Fatal("a casual loss moved discs")
	}
}
