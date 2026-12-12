package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newEditAudioTestServer(t *testing.T) *Server {
	t.Helper()
	s := &Server{mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /api/edit-audio/sources", s.handleEditAudioSources)
	s.mux.HandleFunc("GET /api/edit-audio/projects", s.handleEditAudioProjects)
	s.mux.HandleFunc("POST /api/edit-audio/projects", s.handleEditAudioProjects)
	s.mux.HandleFunc("GET /api/edit-audio/projects/{id}", s.handleEditAudioProjectByID)
	s.mux.HandleFunc("PUT /api/edit-audio/projects/{id}", s.handleEditAudioProjectByID)
	return s
}

func validEditProject() EditProject {
	return EditProject{
		Schema:     1,
		ID:         "demo-1",
		Name:       "Demo",
		SampleRate: 44100,
		Duration:   10,
		Tracks: []EditTrack{
			{
				ID:   "track-1",
				Name: "Vocals",
				Source: EditTrackSource{
					Song: "cancion",
					Stem: "vocals.wav",
				},
				Regions: []EditRegion{
					{ID: "r1", Start: 1, End: 2, Action: "silence", FadeIn: 0.008, FadeOut: 0.008},
				},
			},
		},
	}
}

func doEditJSON(t *testing.T, s *Server, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)
	return rr
}

func TestEditProjectSaveLoadList(t *testing.T) {
	setTestRoot(t, "edit-audio-projects-")
	srv := newEditAudioTestServer(t)

	project := validEditProject()
	rr := doEditJSON(t, srv, http.MethodPost, "/api/edit-audio/projects", project)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var created EditProject
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.ID != "demo-1" || created.Name != "Demo" {
		t.Fatalf("unexpected created project: %+v", created)
	}
	if created.CreatedAt == "" || created.UpdatedAt == "" {
		t.Fatalf("expected timestamps, got %+v", created)
	}
	if _, err := os.Stat(filepath.Join(mustSub("daw-data"), "projects", "demo-1.json")); err != nil {
		t.Fatalf("project file not written: %v", err)
	}

	// Load it back.
	rr = doEditJSON(t, srv, http.MethodGet, "/api/edit-audio/projects/demo-1", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("get: expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var loaded EditProject
	if err := json.Unmarshal(rr.Body.Bytes(), &loaded); err != nil {
		t.Fatalf("decode loaded: %v", err)
	}
	if loaded.Duration != 10 || len(loaded.Tracks) != 1 || len(loaded.Tracks[0].Regions) != 1 {
		t.Fatalf("unexpected loaded project: %+v", loaded)
	}

	// List it.
	rr = doEditJSON(t, srv, http.MethodGet, "/api/edit-audio/projects", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list: expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var summaries []EditProjectSummary
	if err := json.Unmarshal(rr.Body.Bytes(), &summaries); err != nil {
		t.Fatalf("decode summaries: %v", err)
	}
	if len(summaries) != 1 || summaries[0].ID != "demo-1" || summaries[0].Name != "Demo" {
		t.Fatalf("unexpected summaries: %+v", summaries)
	}

	// Update (autosave) keeps the id and changes the name.
	updated := validEditProject()
	updated.Name = "Demo renombrado"
	rr = doEditJSON(t, srv, http.MethodPut, "/api/edit-audio/projects/demo-1", updated)
	if rr.Code != http.StatusOK {
		t.Fatalf("update: expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	rr = doEditJSON(t, srv, http.MethodGet, "/api/edit-audio/projects/demo-1", nil)
	if err := json.Unmarshal(rr.Body.Bytes(), &loaded); err != nil {
		t.Fatalf("decode reloaded: %v", err)
	}
	if loaded.Name != "Demo renombrado" {
		t.Fatalf("expected updated name, got %q", loaded.Name)
	}
}

func TestEditProjectRejectsTraversalID(t *testing.T) {
	setTestRoot(t, "edit-audio-traversal-")
	srv := newEditAudioTestServer(t)

	for _, id := range []string{"../evil", "a/b", "..", "Bad_ID"} {
		project := validEditProject()
		project.ID = id
		rr := doEditJSON(t, srv, http.MethodPost, "/api/edit-audio/projects", project)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("id %q: expected 400, got %d: %s", id, rr.Code, rr.Body.String())
		}
	}
}

func TestEditProjectRejectsInvalidDocument(t *testing.T) {
	setTestRoot(t, "edit-audio-invalid-")
	srv := newEditAudioTestServer(t)

	cases := []struct {
		name   string
		mutate func(*EditProject)
	}{
		{"zero duration", func(p *EditProject) { p.Duration = 0 }},
		{"negative duration", func(p *EditProject) { p.Duration = -1 }},
		{"wrong schema", func(p *EditProject) { p.Schema = 2 }},
		{"region past end", func(p *EditProject) {
			p.Tracks[0].Regions[0].End = p.Duration + 5
		}},
		{"region inverted", func(p *EditProject) {
			p.Tracks[0].Regions[0].Start = 5
			p.Tracks[0].Regions[0].End = 4
		}},
		{"invalid action", func(p *EditProject) {
			p.Tracks[0].Regions[0].Action = "mute"
		}},
	}
	for _, tc := range cases {
		project := validEditProject()
		tc.mutate(&project)
		rr := doEditJSON(t, srv, http.MethodPost, "/api/edit-audio/projects", project)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d: %s", tc.name, rr.Code, rr.Body.String())
		}
	}

	// Unknown fields are rejected to catch schema drift early.
	raw := []byte(`{"schema":1,"id":"demo-1","name":"x","duration":10,"unknown":true}`)
	req := httptest.NewRequest(http.MethodPost, "/api/edit-audio/projects", bytes.NewReader(raw))
	rr := httptest.NewRecorder()
	srv.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: expected 400, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestEditProjectRejectsOversizedBody(t *testing.T) {
	setTestRoot(t, "edit-audio-oversize-")
	srv := newEditAudioTestServer(t)

	huge := strings.Repeat("x", editProjectMaxBody+64)
	body := `{"schema":1,"id":"demo-1","name":"` + huge + `","duration":10}`
	req := httptest.NewRequest(http.MethodPost, "/api/edit-audio/projects", strings.NewReader(body))
	rr := httptest.NewRecorder()
	srv.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for oversized body, got %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "demasiado grande") {
		t.Fatalf("expected size error message, got %s", rr.Body.String())
	}
}

func TestEditAudioSourcesListsStemsAndSubgroups(t *testing.T) {
	root := setupDAWTestRoot(t)
	writeTestFile(t, filepath.Join(root, "output", "cancion1", "vocals.wav"), []byte("not-real-audio"))
	writeTestFile(t, filepath.Join(root, "output", "cancion1", "instrumental.wav"), []byte("not-real-audio"))
	writeTestFile(t, filepath.Join(root, "output", "cancion1", "cancion1_pitch-1", "vocals.wav"), []byte("not-real-audio"))

	srv := newEditAudioTestServer(t)
	rr := doEditJSON(t, srv, http.MethodGet, "/api/edit-audio/sources", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("sources: expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp EditSourcesResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode sources: %v", err)
	}
	if len(resp.Songs) != 1 {
		t.Fatalf("expected 1 song, got %+v", resp.Songs)
	}
	song := resp.Songs[0]
	if song.Song != "cancion1" {
		t.Fatalf("unexpected song %q", song.Song)
	}
	if len(song.Subgroups) != 2 {
		t.Fatalf("expected Original + pitch subgroup, got %+v", song.Subgroups)
	}
	if song.Subgroups[0].Name != "Original" {
		t.Fatalf("expected Original first, got %q", song.Subgroups[0].Name)
	}
	if len(song.Subgroups[0].Stems) != 2 {
		t.Fatalf("expected 2 original stems, got %+v", song.Subgroups[0].Stems)
	}
	if song.Subgroups[1].Name != "_pitch-1" {
		t.Fatalf("expected _pitch-1, got %q", song.Subgroups[1].Name)
	}
	if got := song.Subgroups[1].Stems[0].URL; !strings.Contains(got, "cancion1_pitch-1") || !strings.HasPrefix(got, "/") {
		t.Fatalf("unexpected pitch stem URL %q", got)
	}
}

func TestEditProjectGetMissingReturns404(t *testing.T) {
	setTestRoot(t, "edit-audio-missing-")
	srv := newEditAudioTestServer(t)
	rr := doEditJSON(t, srv, http.MethodGet, "/api/edit-audio/projects/nope", nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rr.Code, rr.Body.String())
	}
}
