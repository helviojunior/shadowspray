package spraydb

import (
	"strconv"
	"time"
)

// General-config setting keys (editable in the UI's General Config).
const (
	// SettingMaxDockers caps simultaneous processors (containers) overall.
	SettingMaxDockers = "spray.max_simultaneous_dockers"
	// SettingCredsPerDocker is the default credentials (lines) per container.
	SettingCredsPerDocker = "spray.creds_per_docker"
	// SettingPwdPerUserLimit is the anti-lockout distinct-passwords-per-user cap.
	SettingPwdPerUserLimit = "spray.pwd_per_user_limit"
	// SettingPwdPerUserWindowH is the anti-lockout window, in hours.
	SettingPwdPerUserWindowH = "spray.pwd_per_user_window_hours"
	// Per-container line counts, split by campaign mode (lines/docker).
	SettingUserEnumMinLines = "spray.userenum_min_lines"
	SettingUserEnumMaxLines = "spray.userenum_max_lines"
	SettingSprayMinLines    = "spray.spray_min_lines"
	SettingSprayMaxLines    = "spray.spray_max_lines"
)

// Default values for the General Config settings (used when unset).
var configDefaults = map[string]string{
	SettingMaxDockers:        "5",
	SettingCredsPerDocker:    "50",
	SettingPwdPerUserLimit:   "4",
	SettingPwdPerUserWindowH: "24",
	SettingUserEnumMinLines:  "50",
	SettingUserEnumMaxLines:  "50",
	SettingSprayMinLines:     "50",
	SettingSprayMaxLines:     "50",
}

// ConfigDefault returns the built-in default for a config key ("" if none).
func ConfigDefault(key string) string { return configDefaults[key] }

// SetGate configures the anti-lockout throttle in memory (limit <= 0 disables).
func (s *Store) SetGate(limit, windowHours int) {
	s.gateMu.Lock()
	defer s.gateMu.Unlock()
	s.gate = gateConfig{limit: limit, window: time.Duration(windowHours) * time.Hour}
}

// LoadGateFromSettings refreshes the gate from the persisted settings, using the
// built-in defaults (4 passwords / 24h) when unset — the gate is on by default.
func (s *Store) LoadGateFromSettings() {
	limit := s.settingInt(SettingPwdPerUserLimit, 4)
	windowH := s.settingInt(SettingPwdPerUserWindowH, 24)
	s.SetGate(limit, windowH)
}

func (s *Store) gateSnapshot() (int, time.Duration) {
	s.gateMu.RLock()
	defer s.gateMu.RUnlock()
	return s.gate.limit, s.gate.window
}

// settingInt reads an integer setting with a default.
func (s *Store) settingInt(key string, def int) int {
	v, ok, err := s.GetSetting(key)
	if err != nil || !ok || v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// SettingInt is the exported reader used by callers (campaign defaults, etc.).
func (s *Store) SettingInt(key string, def int) int { return s.settingInt(key, def) }
