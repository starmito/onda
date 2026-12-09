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

const whatsNewFixture = `# Changelog

## [v3.5.19] - 2026-12-08

### Novedades
- **Desde la 3.5.17: separación en 6 stems.** Nuevo modelo ` + "`BS-Roformer`" + ` (ver [catálogo](https://example.com)).
  Descargable desde el catálogo.
- Acentos y ñ: separación, canción, modelización.

### Added
- No debe aparecer.

## [v3.5.18] - 2026-12-07

### Added
- Añadido uno.
### Fixed
- Arreglado dos.
### Changed
- Cambiado tres.
### Removed
- Retirado cuatro.

## [v3.5.17] - 2026-09-25

### Added
- viejo
`

func writeWhatsNewFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if err := os.WriteFile(path, []byte(whatsNewFixture), 0o644); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	return path
}

func TestNormalizeReleaseVersion(t *testing.T) {
	cases := map[string]string{
		"v3.5.19":        "v3.5.19",
		"v3.5.19-prueba": "v3.5.19",
		"v3.5.19-dev":    "v3.5.19",
		"  v3.5.19  ":    "v3.5.19",
		"":               "",
	}
	for in, want := range cases {
		if got := normalizeReleaseVersion(in); got != want {
			t.Errorf("normalizeReleaseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoadWhatsNew(t *testing.T) {
	path := writeWhatsNewFixture(t)

	t.Run("prefiere la seccion Novedades", func(t *testing.T) {
		resp, err := loadWhatsNew(path, "v3.5.19")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.Version != "v3.5.19" {
			t.Errorf("version = %q, want v3.5.19", resp.Version)
		}
		if resp.Date != "2026-12-08" {
			t.Errorf("date = %q, want 2026-12-08", resp.Date)
		}
		if len(resp.Sections) != 1 {
			t.Fatalf("sections = %d, want 1: %+v", len(resp.Sections), resp.Sections)
		}
		sec := resp.Sections[0]
		if sec.Title != "Novedades" {
			t.Errorf("title = %q, want Novedades", sec.Title)
		}
		if len(sec.Items) != 2 {
			t.Fatalf("items = %d, want 2: %+v", len(sec.Items), sec.Items)
		}
		wantFirst := "Desde la 3.5.17: separación en 6 stems. Nuevo modelo BS-Roformer (ver catálogo). Descargable desde el catálogo."
		if sec.Items[0] != wantFirst {
			t.Errorf("item[0] = %q, want %q", sec.Items[0], wantFirst)
		}
		wantSecond := "Acentos y ñ: separación, canción, modelización."
		if sec.Items[1] != wantSecond {
			t.Errorf("item[1] = %q, want %q", sec.Items[1], wantSecond)
		}
	})

	t.Run("mapea secciones tecnicas sin Novedades", func(t *testing.T) {
		resp, err := loadWhatsNew(path, "v3.5.18")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(resp.Sections) != 4 {
			t.Fatalf("sections = %d, want 4: %+v", len(resp.Sections), resp.Sections)
		}
		wantTitles := []string{"Novedades", "Arreglos", "Cambios", "Retirado"}
		for i, want := range wantTitles {
			if resp.Sections[i].Title != want {
				t.Errorf("sections[%d].Title = %q, want %q", i, resp.Sections[i].Title, want)
			}
		}
		if got := resp.Sections[0].Items[0]; got != "Añadido uno." {
			t.Errorf("Novedades item = %q, want Añadido uno.", got)
		}
	})

	t.Run("version inexistente devuelve error y secciones vacias", func(t *testing.T) {
		resp, err := loadWhatsNew(path, "v9.9.9")
		if err == nil {
			t.Fatalf("expected an error for a missing version")
		}
		if len(resp.Sections) != 0 {
			t.Errorf("sections = %d, want 0", len(resp.Sections))
		}
		if resp.Version != "v9.9.9" {
			t.Errorf("version = %q, want v9.9.9", resp.Version)
		}
	})

	t.Run("normaliza sufijo prueba", func(t *testing.T) {
		resp, err := loadWhatsNew(path, "v3.5.19-prueba")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.Version != "v3.5.19" {
			t.Errorf("version = %q, want v3.5.19", resp.Version)
		}
		if len(resp.Sections) != 1 {
			t.Errorf("sections = %d, want 1", len(resp.Sections))
		}
	})

	t.Run("linea de continuacion se une y limpia Markdown", func(t *testing.T) {
		resp, err := loadWhatsNew(path, "v3.5.19")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		item := resp.Sections[0].Items[0]
		if strings.Contains(item, "**") || strings.Contains(item, "`") || strings.Contains(item, "](http") {
			t.Errorf("item still has Markdown: %q", item)
		}
		if !strings.Contains(item, "Descargable desde el catálogo.") {
			t.Errorf("continuation line was not joined: %q", item)
		}
	})
}

func TestLoadWhatsNew_MissingFile(t *testing.T) {
	resp, err := loadWhatsNew(filepath.Join(t.TempDir(), "nope.md"), "v3.5.19")
	if err == nil {
		t.Fatalf("expected an error for a missing file")
	}
	if len(resp.Sections) != 0 {
		t.Errorf("sections = %d, want 0", len(resp.Sections))
	}
}

func TestLoadWhatsNew_Limits(t *testing.T) {
	long := ""
	for i := 0; i < 500; i++ {
		long += "á"
	}
	content := "# Changelog\n\n## [v1.0.0] - 2026-01-01\n\n### Novedades\n"
	content += "- " + long + "\n"
	for i := 0; i < 12; i++ {
		content += "- viñeta " + string(rune('a'+i)) + "\n"
	}

	path := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	resp, err := loadWhatsNew(path, "v1.0.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Sections) != 1 {
		t.Fatalf("sections = %d, want 1", len(resp.Sections))
	}
	items := resp.Sections[0].Items
	if len(items) != maxWhatsNewItems {
		t.Errorf("items = %d, want %d", len(items), maxWhatsNewItems)
	}
	if got := len([]rune(items[0])); got != maxWhatsNewItemRunes {
		t.Errorf("first item runes = %d, want %d", got, maxWhatsNewItemRunes)
	}
}

func TestHandleWhatsNew(t *testing.T) {
	path := writeWhatsNewFixture(t)

	t.Run("200 con version y secciones", func(t *testing.T) {
		whatsNewCache = whatsNewCacheState{}
		t.Setenv("ONDA_CHANGELOG", path)
		oldVersion := Version
		Version = "v3.5.19"
		defer func() { Version = oldVersion }()

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/whatsnew", nil)
		(&Server{}).handleWhatsNew(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var got WhatsNewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decoding response: %v", err)
		}
		if got.Version != "v3.5.19" {
			t.Errorf("version = %q, want v3.5.19", got.Version)
		}
		if len(got.Sections) != 1 || len(got.Sections[0].Items) == 0 {
			t.Errorf("unexpected sections: %+v", got.Sections)
		}
	})

	t.Run("version sin seccion devuelve 200 y sections vacio", func(t *testing.T) {
		whatsNewCache = whatsNewCacheState{}
		t.Setenv("ONDA_CHANGELOG", path)
		oldVersion := Version
		Version = "v9.9.9"
		defer func() { Version = oldVersion }()

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/whatsnew", nil)
		(&Server{}).handleWhatsNew(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var got WhatsNewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decoding response: %v", err)
		}
		if got.Version != "v9.9.9" {
			t.Errorf("version = %q, want v9.9.9", got.Version)
		}
		if got.Sections == nil {
			t.Errorf("sections should be an empty array, got nil")
		}
		if len(got.Sections) != 0 {
			t.Errorf("sections = %d, want 0", len(got.Sections))
		}
	})

	t.Run("metodo no permitido", func(t *testing.T) {
		whatsNewCache = whatsNewCacheState{}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/whatsnew", nil)
		(&Server{}).handleWhatsNew(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", rec.Code)
		}
	})
}
