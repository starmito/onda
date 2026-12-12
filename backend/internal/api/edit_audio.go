package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// editProjectMaxBody is the maximum accepted JSON body for project create and
// update requests (1 MB).
const editProjectMaxBody = 1 << 20

// editProjectIDRE restricts project IDs to a safe, URL-friendly alphabet.
var editProjectIDRE = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// EditRegion is a time range inside a track with a playback action. Regions do
// not move audio: a "silence" region only changes the gain envelope.
type EditRegion struct {
	ID      string  `json:"id"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Action  string  `json:"action"`
	FadeIn  float64 `json:"fadeIn"`
	FadeOut float64 `json:"fadeOut"`
}

// EditTrackSource identifies the stem a track was imported from.
type EditTrackSource struct {
	Song     string  `json:"song"`
	Subgroup *string `json:"subgroup"`
	Stem     string  `json:"stem"`
}

// EditTrack is one synchronized lane of an Edit Audio project.
type EditTrack struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Source  EditTrackSource `json:"source"`
	GainDb  float64         `json:"gainDb"`
	Pan     float64         `json:"pan"`
	Mute    bool            `json:"mute"`
	Solo    bool            `json:"solo"`
	Regions []EditRegion    `json:"regions"`
}

// EditProject is the persisted Edit Audio project document.
type EditProject struct {
	Schema     int         `json:"schema"`
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	SampleRate int         `json:"sampleRate"`
	Duration   float64     `json:"duration"`
	Tracks     []EditTrack `json:"tracks"`
	CreatedAt  string      `json:"createdAt"`
	UpdatedAt  string      `json:"updatedAt"`
}

// EditProjectSummary is the compact entry returned by the project list.
type EditProjectSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	UpdatedAt string `json:"updatedAt"`
}

// EditSourceStem is one importable stem together with its duration and the
// browser URL that serves it.
type EditSourceStem struct {
	Stem     string  `json:"stem"`
	Duration float64 `json:"duration"`
	URL      string  `json:"url"`
}

// EditSourceSubgroup groups the stems of an "Original" or "_pitch<X>" subgroup.
type EditSourceSubgroup struct {
	Name  string           `json:"name"`
	Stems []EditSourceStem `json:"stems"`
}

// EditSourceSong lists all importable subgroups for a song.
type EditSourceSong struct {
	Song      string               `json:"song"`
	Subgroups []EditSourceSubgroup `json:"subgroups"`
}

// EditSourcesResponse is the payload of GET /api/edit-audio/sources.
type EditSourcesResponse struct {
	Songs []EditSourceSong `json:"songs"`
}

// editProjectsDir returns the directory where Edit Audio project JSON files are
// stored. It lives inside daw-data so it survives container recreations.
func editProjectsDir() string {
	return filepath.Join(mustSub("daw-data"), "projects")
}

// editAudioOutputURL builds a browser URL for a file under output/ using the
// same static route the server already exposes for that directory. It never
// hardcodes the data subdirectory name: the base segment is derived at runtime.
func editAudioOutputURL(parts ...string) string {
	segments := append([]string{filepath.Base(mustSub("output"))}, parts...)
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return "/" + strings.Join(segments, "/")
}

// validateEditProjectID rejects IDs that are empty, too long, contain path
// separators or traversal sequences, or use characters outside the allowed
// alphabet.
func validateEditProjectID(id string) error {
	if id == "" || len(id) > 64 || !editProjectIDRE.MatchString(id) {
		return fmt.Errorf("id inválido: solo se permiten [a-z0-9-] (1-64 caracteres)")
	}
	if strings.Contains(id, "..") || hasPathSeparator(id) {
		return fmt.Errorf("id inválido: no se permiten '..' ni separadores")
	}
	return nil
}

// normalizeEditProject fills server-controlled defaults before validation.
func normalizeEditProject(p *EditProject) {
	if p.Schema == 0 {
		p.Schema = 1
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = "Proyecto sin título"
	}
	if p.Tracks == nil {
		p.Tracks = []EditTrack{}
	}
	if p.SampleRate < 0 {
		p.SampleRate = 0
	}
}

// validateEditProject enforces the project contract described in the task:
// schema 1, a valid ID, a positive duration and regions that stay inside the
// track timeline.
func validateEditProject(p *EditProject) error {
	if p.Schema != 1 {
		return fmt.Errorf("schema no soportado: se esperaba 1")
	}
	if err := validateEditProjectID(p.ID); err != nil {
		return err
	}
	if math.IsNaN(p.Duration) || math.IsInf(p.Duration, 0) || p.Duration <= 0 {
		return fmt.Errorf("duration debe ser mayor que 0")
	}
	for i := range p.Tracks {
		track := &p.Tracks[i]
		if strings.TrimSpace(track.ID) == "" {
			return fmt.Errorf("la pista %d no tiene id", i)
		}
		if track.Regions == nil {
			track.Regions = []EditRegion{}
		}
		for j := range track.Regions {
			r := &track.Regions[j]
			if r.Action != "play" && r.Action != "silence" {
				return fmt.Errorf("región %d de la pista %q: acción inválida %q", j, track.ID, r.Action)
			}
			if math.IsNaN(r.Start) || math.IsNaN(r.End) || math.IsInf(r.Start, 0) || math.IsInf(r.End, 0) {
				return fmt.Errorf("región %d de la pista %q: tiempos no válidos", j, track.ID)
			}
			if r.Start < 0 || r.End <= r.Start {
				return fmt.Errorf("región %d de la pista %q: debe cumplir 0 <= start < end", j, track.ID)
			}
			if r.End > p.Duration+1e-9 {
				return fmt.Errorf("región %d de la pista %q: end supera la duración del proyecto", j, track.ID)
			}
			if r.FadeIn < 0 || r.FadeOut < 0 || math.IsNaN(r.FadeIn) || math.IsNaN(r.FadeOut) {
				return fmt.Errorf("región %d de la pista %q: fades no válidos", j, track.ID)
			}
		}
	}
	return nil
}

// readEditProjectBody reads and decodes a project body, enforcing the 1 MB cap.
func readEditProjectBody(w http.ResponseWriter, r *http.Request) (*EditProject, error) {
	r.Body = http.MaxBytesReader(w, r.Body, editProjectMaxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var p EditProject
	if err := dec.Decode(&p); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, fmt.Errorf("cuerpo demasiado grande (máximo 1 MB)")
		}
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("cuerpo vacío")
		}
		return nil, fmt.Errorf("JSON inválido: %v", err)
	}
	return &p, nil
}

// writeEditProject persists a project atomically inside the projects dir.
func writeEditProject(p *EditProject) error {
	dir := editProjectsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".tmp-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, filepath.Join(dir, p.ID+".json")); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// loadEditProject reads and decodes a single project by ID. It returns
// os.ErrNotExist when the file is missing.
func loadEditProject(id string) (*EditProject, error) {
	path := filepath.Join(editProjectsDir(), id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p EditProject
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("proyecto corrupto: %v", err)
	}
	return &p, nil
}

// newEditProjectID creates a unique, safe project ID.
func newEditProjectID() string {
	return "edit-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

func writeEditJSON(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeEditError(w http.ResponseWriter, status int, msg string) {
	writeEditJSON(w, status, map[string]string{"error": msg})
}

// handleEditAudioSources lists songs, subgroups and stems available for import.
// GET /api/edit-audio/sources
func (s *Server) handleEditAudioSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeEditError(w, http.StatusMethodNotAllowed, fmt.Sprintf("method %s not allowed", r.Method))
		return
	}

	catalog := collectStemsCatalog(resolveProjectRoot())
	root := resolveProjectRoot()

	// Build the set of synthetic "song (pitch X)" keys so they are not mistaken
	// for original song directories.
	pitchKeys := make(map[string]bool)
	for _, entry := range catalog.Pitch {
		pitchKeys[entry.Song+" (pitch "+entry.Pitch+")"] = true
	}

	songs := make([]EditSourceSong, 0)
	for song, stems := range catalog.Output {
		if pitchKeys[song] {
			continue
		}
		subgroup := EditSourceSubgroup{Name: "Original", Stems: make([]EditSourceStem, 0, len(stems))}
		for _, stem := range stems {
			abs := filepath.Join(root, "output", song, stem)
			duration, err := detectDuration(abs)
			if err != nil {
				duration = 0
			}
			subgroup.Stems = append(subgroup.Stems, EditSourceStem{
				Stem:     stem,
				Duration: duration,
				URL:      editAudioOutputURL(song, stem),
			})
		}
		songs = append(songs, EditSourceSong{Song: song, Subgroups: []EditSourceSubgroup{subgroup}})
	}

	// Attach pitch subgroups to the song they belong to.
	pitchIndex := make(map[string]int)
	for i := range songs {
		pitchIndex[songs[i].Song] = i
	}
	pitchGroups := make(map[string]map[string]bool)
	for _, entry := range catalog.Pitch {
		idx, ok := pitchIndex[entry.Song]
		if !ok {
			continue
		}
		name := "_pitch" + entry.Pitch
		if pitchGroups[entry.Song] == nil {
			pitchGroups[entry.Song] = make(map[string]bool)
		}
		if !pitchGroups[entry.Song][name] {
			pitchGroups[entry.Song][name] = true
			songs[idx].Subgroups = append(songs[idx].Subgroups, EditSourceSubgroup{Name: name, Stems: []EditSourceStem{}})
		}
	}

	// Fill pitch subgroup stems. They are served from
	// output/<song>/<song>_pitch<pitch>/<stem>.
	for i := range songs {
		for j := range songs[i].Subgroups {
			sg := &songs[i].Subgroups[j]
			if !strings.HasPrefix(sg.Name, "_pitch") {
				continue
			}
			pitch := strings.TrimPrefix(sg.Name, "_pitch")
			song := songs[i].Song
			dirName := song + "_pitch" + pitch
			for _, entry := range catalog.Pitch {
				if entry.Song != song || entry.Pitch != pitch {
					continue
				}
				abs := filepath.Join(root, "output", song, dirName, entry.Stem)
				duration, err := detectDuration(abs)
				if err != nil {
					duration = 0
				}
				sg.Stems = append(sg.Stems, EditSourceStem{
					Stem:     entry.Stem,
					Duration: duration,
					URL:      editAudioOutputURL(song, dirName, entry.Stem),
				})
			}
			sort.Slice(sg.Stems, func(a, b int) bool { return sg.Stems[a].Stem < sg.Stems[b].Stem })
		}
		// Keep Original first, then pitch subgroups in alphabetical order.
		sort.SliceStable(songs[i].Subgroups, func(a, b int) bool {
			an, bn := songs[i].Subgroups[a].Name, songs[i].Subgroups[b].Name
			if an == "Original" {
				return true
			}
			if bn == "Original" {
				return false
			}
			return an < bn
		})
	}

	sort.Slice(songs, func(i, j int) bool { return songs[i].Song < songs[j].Song })

	writeEditJSON(w, http.StatusOK, EditSourcesResponse{Songs: songs})
}

// handleEditAudioProjects lists or creates projects.
// GET|POST /api/edit-audio/projects
func (s *Server) handleEditAudioProjects(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		summaries, err := listEditProjects()
		if err != nil {
			writeEditError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeEditJSON(w, http.StatusOK, summaries)
	case http.MethodPost:
		project, err := readEditProjectBody(w, r)
		if err != nil {
			writeEditError(w, http.StatusBadRequest, err.Error())
			return
		}
		normalizeEditProject(project)
		if project.ID == "" {
			project.ID = newEditProjectID()
		}
		now := time.Now().UTC().Format(time.RFC3339)
		project.CreatedAt = now
		project.UpdatedAt = now
		if err := validateEditProject(project); err != nil {
			writeEditError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := writeEditProject(project); err != nil {
			writeEditError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeEditJSON(w, http.StatusCreated, project)
	default:
		writeEditError(w, http.StatusMethodNotAllowed, fmt.Sprintf("method %s not allowed", r.Method))
	}
}

// handleEditAudioProjectByID loads or updates a single project.
// GET|PUT /api/edit-audio/projects/{id}
func (s *Server) handleEditAudioProjectByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := validateEditProjectID(id); err != nil {
		writeEditError(w, http.StatusBadRequest, err.Error())
		return
	}

	switch r.Method {
	case http.MethodGet:
		project, err := loadEditProject(id)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeEditError(w, http.StatusNotFound, "proyecto no encontrado")
				return
			}
			writeEditError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeEditJSON(w, http.StatusOK, project)
	case http.MethodPut:
		project, err := readEditProjectBody(w, r)
		if err != nil {
			writeEditError(w, http.StatusBadRequest, err.Error())
			return
		}
		if project.ID != "" && project.ID != id {
			writeEditError(w, http.StatusBadRequest, "el id del cuerpo no coincide con el de la URL")
			return
		}
		project.ID = id
		normalizeEditProject(project)
		status := http.StatusOK
		existing, loadErr := loadEditProject(id)
		if loadErr == nil {
			project.CreatedAt = existing.CreatedAt
		} else if errors.Is(loadErr, os.ErrNotExist) {
			status = http.StatusCreated
			if project.CreatedAt == "" {
				project.CreatedAt = time.Now().UTC().Format(time.RFC3339)
			}
		}
		project.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if err := validateEditProject(project); err != nil {
			writeEditError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := writeEditProject(project); err != nil {
			writeEditError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeEditJSON(w, status, project)
	default:
		writeEditError(w, http.StatusMethodNotAllowed, fmt.Sprintf("method %s not allowed", r.Method))
	}
}

// listEditProjects reads every project JSON and returns compact summaries
// ordered by most recently updated first. Corrupt files are skipped.
func listEditProjects() ([]EditProjectSummary, error) {
	dir := editProjectsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []EditProjectSummary{}, nil
		}
		return nil, err
	}

	summaries := make([]EditProjectSummary, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		if validateEditProjectID(id) != nil {
			continue
		}
		project, err := loadEditProject(id)
		if err != nil {
			continue
		}
		summaries = append(summaries, EditProjectSummary{
			ID:        project.ID,
			Name:      project.Name,
			UpdatedAt: project.UpdatedAt,
		})
	}

	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].UpdatedAt != summaries[j].UpdatedAt {
			return summaries[i].UpdatedAt > summaries[j].UpdatedAt
		}
		return summaries[i].ID < summaries[j].ID
	})
	return summaries, nil
}
