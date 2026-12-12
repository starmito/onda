package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Default safety margins, expressed as a percentage on top of the estimate.
const (
	defaultVramMarginPct = 10
	defaultRamMarginPct  = 15
)

// UI settings margins allowed range.
const (
	minUIMarginPct = 0
	maxUIMarginPct = 30
)

// UISettings holds persisted UI configuration (accent, theme, font size, scale)
// plus the safety margins used by the VRAM and RAM guards.
type UISettings struct {
	Accent        string `json:"accent"`
	Theme         string `json:"theme"`
	FontSize      string `json:"fontSize"`
	Scale         int    `json:"scale"`
	VramMarginPct int    `json:"vram_margin_pct"`
	RamMarginPct  int    `json:"ram_margin_pct"`
}

// uiSettingsPatch is the partial payload accepted by handleSaveUISettings. All
// fields are pointers so a missing field can be distinguished from an explicit
// zero and the current value is preserved (merge semantics).
type uiSettingsPatch struct {
	Accent        *string `json:"accent"`
	Theme         *string `json:"theme"`
	FontSize      *string `json:"fontSize"`
	Scale         *int    `json:"scale"`
	VramMarginPct *int    `json:"vram_margin_pct"`
	RamMarginPct  *int    `json:"ram_margin_pct"`
}

var (
	uiSettings      UISettings
	uiSettingsReady bool
	uiSettingsMu    sync.RWMutex
)

func defaultUISettings() UISettings {
	return UISettings{
		Accent:        "#6c5ce7",
		Theme:         "dark",
		FontSize:      "medium",
		Scale:         100,
		VramMarginPct: defaultVramMarginPct,
		RamMarginPct:  defaultRamMarginPct,
	}
}

func uiSettingsFile() string {
	return filepath.Join(mustConfigDir(), "ui_settings.json")
}

func loadUISettings() error {
	data, err := readConfigFile(uiSettingsFile())
	if err != nil {
		if os.IsNotExist(err) {
			// File does not exist in primary or legacy — use defaults
			uiSettingsMu.Lock()
			uiSettings = defaultUISettings()
			uiSettingsReady = true
			uiSettingsMu.Unlock()
			return nil
		}
		return fmt.Errorf("read ui settings: %w", err)
	}

	// Decode into pointers so files written by older versions (which lack the
	// margin fields) fall back to the defaults instead of an accidental zero.
	var stored uiSettingsPatch
	if err := json.Unmarshal(data, &stored); err != nil {
		return fmt.Errorf("unmarshal ui settings: %w", err)
	}

	settings := defaultUISettings()
	settings.applyPatch(&stored)

	uiSettingsMu.Lock()
	uiSettings = settings
	uiSettingsReady = true
	uiSettingsMu.Unlock()
	return nil
}

// applyPatch copies the fields present in the patch onto the receiver, leaving
// the rest untouched.
func (s *UISettings) applyPatch(p *uiSettingsPatch) {
	if p.Accent != nil {
		s.Accent = *p.Accent
	}
	if p.Theme != nil {
		s.Theme = *p.Theme
	}
	if p.FontSize != nil {
		s.FontSize = *p.FontSize
	}
	if p.Scale != nil {
		s.Scale = *p.Scale
	}
	if p.VramMarginPct != nil {
		s.VramMarginPct = *p.VramMarginPct
	}
	if p.RamMarginPct != nil {
		s.RamMarginPct = *p.RamMarginPct
	}
}

func saveUISettings(settings *UISettings) error {
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal ui settings: %w", err)
	}
	if err := os.WriteFile(uiSettingsFile(), data, 0644); err != nil {
		return fmt.Errorf("write ui settings: %w", err)
	}
	return nil
}

func marginInRange(pct *int) bool {
	if pct == nil {
		return true
	}
	return *pct >= minUIMarginPct && *pct <= maxUIMarginPct
}

// currentVramMarginPct returns the configured VRAM safety margin percentage.
// It falls back to the default when settings were never loaded so callers that
// run before startup (and tests) get the documented 10 % margin.
func currentVramMarginPct() int {
	if raw, ok := os.LookupEnv("ONDA_VRAM_MARGIN"); ok {
		if pct, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			return clampMarginPct(pct)
		}
	}
	uiSettingsMu.RLock()
	defer uiSettingsMu.RUnlock()
	if !uiSettingsReady {
		return defaultVramMarginPct
	}
	return clampMarginPct(uiSettings.VramMarginPct)
}

// currentRamMarginPct returns the configured RAM safety margin percentage,
// defaulting to 15 % when settings were never loaded.
func currentRamMarginPct() int {
	uiSettingsMu.RLock()
	defer uiSettingsMu.RUnlock()
	if !uiSettingsReady {
		return defaultRamMarginPct
	}
	return clampMarginPct(uiSettings.RamMarginPct)
}

func clampMarginPct(pct int) int {
	if pct < minUIMarginPct {
		return minUIMarginPct
	}
	if pct > maxUIMarginPct {
		return maxUIMarginPct
	}
	return pct
}

func (s *Server) handleGetUISettings(w http.ResponseWriter, r *http.Request) {
	uiSettingsMu.RLock()
	settings := uiSettings
	if !uiSettingsReady {
		settings = defaultUISettings()
	}
	uiSettingsMu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(settings)
}

func (s *Server) handleSaveUISettings(w http.ResponseWriter, r *http.Request) {
	var patch uiSettingsPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "invalid JSON"})
		return
	}

	if !marginInRange(patch.VramMarginPct) || !marginInRange(patch.RamMarginPct) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "margin percentage must be between 0 and 30"})
		return
	}

	// Merge with the current settings instead of replacing them, so a client
	// that only sends a subset of fields (e.g. the interface accent) does not
	// reset the margins to zero.
	uiSettingsMu.Lock()
	merged := uiSettings
	if !uiSettingsReady {
		merged = defaultUISettings()
	}
	uiSettingsMu.Unlock()
	merged.applyPatch(&patch)

	if err := saveUISettings(&merged); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	uiSettingsMu.Lock()
	uiSettings = merged
	uiSettingsReady = true
	uiSettingsMu.Unlock()

	Log("backend", "success", "UI settings saved")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
