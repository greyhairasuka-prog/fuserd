package publichost

import "log/slog"

// NewIdle is a Manager that places players in slots but never runs a container, for tests outside this package.
func NewIdle(cfg Config, log *slog.Logger) *Manager {
	m := New(cfg, log)
	m.start = func(*Slot) { m.runWG.Done() }
	m.runningPorts = func() map[int]bool { return map[int]bool{} }
	return m
}

// SlotToken is a slot's registration token (what its container is given).
func (m *Manager) SlotToken(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.slots[id]; s != nil {
		return s.regToken
	}
	return ""
}
