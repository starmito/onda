package api

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// WhatsNewSection es un grupo de novedades con su titulo y sus viñetas.
type WhatsNewSection struct {
	Title string   `json:"title"`
	Items []string `json:"items"`
}

// WhatsNewResponse es la respuesta de GET /api/whatsnew.
type WhatsNewResponse struct {
	Version  string            `json:"version"`
	Date     string            `json:"date,omitempty"`
	Sections []WhatsNewSection `json:"sections"`
}

const (
	maxWhatsNewItems        = 8
	maxWhatsNewItemRunes    = 400
	defaultWhatsNewTitleTag = "Novedades"
)

var (
	changelogHeadingRe = regexp.MustCompile(`^##\s+\[([^\]]+)\]\s*(?:-\s*(.+?))?\s*$`)
	sectionHeadingRe   = regexp.MustCompile(`^###\s+(.+?)\s*$`)
	mdLinkRe           = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

	// sectionTitleMap traduce las secciones tecnicas del CHANGELOG a titulos
	// para el usuario cuando no existe una seccion "### Novedades".
	sectionTitleMap = map[string]string{
		"added":   "Novedades",
		"fixed":   "Arreglos",
		"changed": "Cambios",
		"removed": "Retirado",
	}
)

// normalizeReleaseVersion quita sufijos de desarrollo: v3.5.19-prueba -> v3.5.19.
func normalizeReleaseVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimSuffix(v, "-prueba")
	v = strings.TrimSuffix(v, "-dev")
	return v
}

// whatsNewPath resuelve el fichero CHANGELOG de la imagen o del arbol de trabajo.
func whatsNewPath() string {
	if p := strings.TrimSpace(os.Getenv("ONDA_CHANGELOG")); p != "" {
		return p
	}
	candidates := []string{
		"/app/CHANGELOG.md",
		filepath.Join(appDir(), "CHANGELOG.md"),
		"CHANGELOG.md",
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "/app/CHANGELOG.md"
}

// loadWhatsNew lee el CHANGELOG y devuelve la seccion de esa version.
// Si no encuentra la version, devuelve Sections vacio y un error descriptivo.
func loadWhatsNew(path, version string) (WhatsNewResponse, error) {
	ver := normalizeReleaseVersion(version)
	resp := WhatsNewResponse{Version: ver, Sections: []WhatsNewSection{}}

	data, err := os.ReadFile(path)
	if err != nil {
		return resp, fmt.Errorf("whatsnew: no se pudo leer el CHANGELOG %q: %w", path, err)
	}

	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	base := strings.TrimPrefix(ver, "v")

	start := -1
	for i, line := range lines {
		m := changelogHeadingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if strings.TrimPrefix(strings.TrimSpace(m[1]), "v") != base {
			continue
		}
		start = i
		resp.Date = strings.TrimSpace(m[2])
		break
	}
	if start < 0 {
		return resp, fmt.Errorf("whatsnew: version %q no encontrada en %s", ver, path)
	}

	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "## [") {
			end = i
			break
		}
	}

	raw := parseWhatsNewSections(lines[start+1 : end])

	hasNovedades := false
	for _, s := range raw {
		if strings.EqualFold(strings.TrimSpace(s.title), defaultWhatsNewTitleTag) {
			hasNovedades = true
			break
		}
	}

	out := make([]WhatsNewSection, 0)
	for _, s := range raw {
		title := strings.TrimSpace(s.title)
		if hasNovedades {
			if !strings.EqualFold(title, defaultWhatsNewTitleTag) {
				continue
			}
			title = defaultWhatsNewTitleTag
		} else {
			mapped, ok := sectionTitleMap[strings.ToLower(title)]
			if !ok {
				continue
			}
			title = mapped
		}

		items := make([]string, 0)
		for _, item := range s.items {
			cleaned := cleanWhatsNewItem(item)
			if cleaned == "" {
				continue
			}
			items = append(items, cleaned)
			if len(items) >= maxWhatsNewItems {
				break
			}
		}
		if len(items) == 0 {
			continue
		}
		out = append(out, WhatsNewSection{Title: title, Items: items})
	}

	resp.Sections = out
	return resp, nil
}

type rawWhatsNewSection struct {
	title string
	items []string
}

// parseWhatsNewSections agrupa las viñetas por titulo "### ..." y une las
// lineas de continuacion (con sangria) a la viñeta anterior.
func parseWhatsNewSections(lines []string) []rawWhatsNewSection {
	sections := make([]rawWhatsNewSection, 0)
	current := -1
	openItem := -1

	for _, line := range lines {
		if m := sectionHeadingRe.FindStringSubmatch(line); m != nil {
			sections = append(sections, rawWhatsNewSection{title: strings.TrimSpace(m[1])})
			current = len(sections) - 1
			openItem = -1
			continue
		}
		if current < 0 {
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			openItem = -1
			continue
		}
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			sections[current].items = append(sections[current].items, strings.TrimSpace(line[2:]))
			openItem = len(sections[current].items) - 1
			continue
		}
		if openItem >= 0 && (strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")) {
			sections[current].items[openItem] += " " + trimmed
			continue
		}
		openItem = -1
	}

	return sections
}

// cleanWhatsNewItem limpia Markdown y limita la longitud de la viñeta.
func cleanWhatsNewItem(s string) string {
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "`", "")
	s = strings.Join(strings.Fields(s), " ")
	return truncateRunes(s, maxWhatsNewItemRunes)
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

type whatsNewCacheState struct {
	once sync.Once
	resp WhatsNewResponse
}

var whatsNewCache whatsNewCacheState

// handleWhatsNew sirve las novedades de la version en marcha leyendo el
// CHANGELOG copiado en la imagen. Si falta el fichero o la version, responde
// 200 con secciones vacias para no romper la app.
func (s *Server) handleWhatsNew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	whatsNewCache.once.Do(func() {
		resp, err := loadWhatsNew(whatsNewPath(), Version)
		if err != nil {
			log.Printf("whatsnew: %v", err)
			resp = WhatsNewResponse{
				Version:  normalizeReleaseVersion(Version),
				Sections: []WhatsNewSection{},
			}
		}
		if resp.Sections == nil {
			resp.Sections = []WhatsNewSection{}
		}
		whatsNewCache.resp = resp
	})

	writeJSON(w, http.StatusOK, whatsNewCache.resp)
}
