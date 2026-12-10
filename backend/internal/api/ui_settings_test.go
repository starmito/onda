package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newUISettingsTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := newTestRoot(t, "ui-settings-")
	t.Setenv("ONDA_DATA_DIR", root)
	t.Setenv("ONDA_SETTINGS_FILE", filepath.Join(root, ".onda-settings.json"))

	configDir := filepath.Join(root, "config")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("failed to create config dir: %v", err)
	}

	uiSettingsMu.Lock()
	uiSettings = defaultUISettings()
	uiSettingsReady = true
	uiSettingsMu.Unlock()
	t.Cleanup(func() {
		uiSettingsMu.Lock()
		uiSettings = UISettings{}
		uiSettingsReady = false
		uiSettingsMu.Unlock()
	})

	s := &Server{mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /api/settings/ui", s.handleGetUISettings)
	s.mux.HandleFunc("POST /api/settings/ui", s.handleSaveUISettings)
	return s, configDir
}

func getUISettings(t *testing.T, s *Server) UISettings {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/settings/ui", nil)
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/settings/ui = %d, want 200: %s", rr.Code, rr.Body.String())
	}
	var got UISettings
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	return got
}

func postUISettings(t *testing.T, s *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/settings/ui", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)
	return rr
}

func TestUISettings_RoundTripMargins(t *testing.T) {
	s, _ := newUISettingsTestServer(t)

	rr := postUISettings(t, s, `{"accent":"#123456","theme":"light","fontSize":"large","scale":125,"vram_margin_pct":7,"ram_margin_pct":22}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST = %d, want 200: %s", rr.Code, rr.Body.String())
	}

	got := getUISettings(t, s)
	if got.Accent != "#123456" || got.Theme != "light" || got.FontSize != "large" || got.Scale != 125 {
		t.Errorf("UI fields not persisted: %+v", got)
	}
	if got.VramMarginPct != 7 {
		t.Errorf("VramMarginPct = %d, want 7", got.VramMarginPct)
	}
	if got.RamMarginPct != 22 {
		t.Errorf("RamMarginPct = %d, want 22", got.RamMarginPct)
	}
}

func TestUISettings_PartialSaveKeepsMargins(t *testing.T) {
	s, _ := newUISettingsTestServer(t)

	// Only the accent is sent: the margins must keep their defaults (10/15).
	rr := postUISettings(t, s, `{"accent":"#ff0000"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST = %d, want 200: %s", rr.Code, rr.Body.String())
	}

	got := getUISettings(t, s)
	if got.Accent != "#ff0000" {
		t.Errorf("Accent = %q, want #ff0000", got.Accent)
	}
	if got.VramMarginPct != defaultVramMarginPct {
		t.Errorf("VramMarginPct = %d, want %d after partial save", got.VramMarginPct, defaultVramMarginPct)
	}
	if got.RamMarginPct != defaultRamMarginPct {
		t.Errorf("RamMarginPct = %d, want %d after partial save", got.RamMarginPct, defaultRamMarginPct)
	}
}

func TestUISettings_RejectsOutOfRangeMargin(t *testing.T) {
	s, _ := newUISettingsTestServer(t)

	rr := postUISettings(t, s, `{"vram_margin_pct":31}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("POST vram 31 = %d, want 400: %s", rr.Code, rr.Body.String())
	}
	if got := getUISettings(t, s); got.VramMarginPct != defaultVramMarginPct {
		t.Errorf("VramMarginPct = %d after rejected save, want %d", got.VramMarginPct, defaultVramMarginPct)
	}

	rr = postUISettings(t, s, `{"ram_margin_pct":-1}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("POST ram -1 = %d, want 400: %s", rr.Code, rr.Body.String())
	}
	if got := getUISettings(t, s); got.RamMarginPct != defaultRamMarginPct {
		t.Errorf("RamMarginPct = %d after rejected save, want %d", got.RamMarginPct, defaultRamMarginPct)
	}
}

func TestUISettings_LoadLegacyFileUsesMarginDefaults(t *testing.T) {
	_, configDir := newUISettingsTestServer(t)

	// Simulate a file written by an older version without margin fields.
	legacy := `{"accent":"#00ff00","theme":"dark","fontSize":"medium","scale":100}`
	path := filepath.Join(configDir, "ui_settings.json")
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatalf("write legacy ui settings: %v", err)
	}
	if err := loadUISettings(); err != nil {
		t.Fatalf("loadUISettings: %v", err)
	}

	uiSettingsMu.RLock()
	got := uiSettings
	uiSettingsMu.RUnlock()
	if got.VramMarginPct != defaultVramMarginPct {
		t.Errorf("VramMarginPct = %d, want %d from legacy file", got.VramMarginPct, defaultVramMarginPct)
	}
	if got.RamMarginPct != defaultRamMarginPct {
		t.Errorf("RamMarginPct = %d, want %d from legacy file", got.RamMarginPct, defaultRamMarginPct)
	}
	if got.Accent != "#00ff00" {
		t.Errorf("Accent = %q, want #00ff00", got.Accent)
	}
}
