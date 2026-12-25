package publichost

import (
	"strings"
	"testing"
)

func TestReserveBattle(t *testing.T) {
	m := newFDSManager(t, 8, 11)
	a, err := m.ReserveBattle("battle_ranked", 1, "VenueA_MP", "night", nil)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := m.ReserveBattle("battle_ranked", 1, "VenueA_MP", "night", nil); again != a {
		t.Fatal("a retry before connecting should keep its server, not fill it")
	}
	if b, _ := m.ReserveBattle("battle_ranked", 2, "VenueA_MP", "night", nil); b != a {
		t.Fatal("the opponent should get the waiting server")
	}
	if c, _ := m.ReserveBattle("battle_ranked", 3, "VenueA_MP", "night", nil); c == a {
		t.Fatal("a third player needs a new server")
	}
	if d, _ := m.ReserveBattle("battle_casual", 4, "VenueA_MP", "night", nil); d == a || d.Battle != "battle_casual" {
		t.Fatal("queues must not mix")
	}
	if free, _ := m.ReserveAnyFor([]Key{{Rounds: 3, Measures: 32}}, "", ""); free.Battle != "" {
		t.Fatal("Freestyle landed on a Battle server")
	}
	line := strings.Join(fdsRunArgs(a, m.cfg, m.cfg.Heartbeat), " ")
	for _, want := range []string{"FDS_BATTLE=1", "FDS_MAX_PLAYERS=2", "FDS_VENUE=VenueA_MP", "FDS_TIME_OF_DAY=night"} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in %q", want, line)
		}
	}
}
