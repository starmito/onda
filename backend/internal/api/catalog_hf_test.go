package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestReadImageFile_PriorityAndFallback(t *testing.T) {
	appDir := t.TempDir()
	dataDir := t.TempDir()
	t.Setenv("ONDA_APP_DIR", appDir)
	t.Setenv("ONDA_DATA_DIR", dataDir)

	// Image path takes precedence.
	if err := os.WriteFile(filepath.Join(appDir, "hf_models.json"), []byte(`{"source":"app"}`), 0o644); err != nil {
		t.Fatalf("failed to write app file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "hf_models.json"), []byte(`{"source":"data"}`), 0o644); err != nil {
		t.Fatalf("failed to write data file: %v", err)
	}

	data, err := readImageFile("hf_models.json")
	if err != nil {
		t.Fatalf("readImageFile failed: %v", err)
	}
	if string(data) != `{"source":"app"}` {
		t.Errorf("expected app file, got %q", string(data))
	}

	// Fallback to data root when file is missing from image path.
	if err := os.Remove(filepath.Join(appDir, "hf_models.json")); err != nil {
		t.Fatalf("failed to remove app file: %v", err)
	}
	data, err = readImageFile("hf_models.json")
	if err != nil {
		t.Fatalf("readImageFile fallback failed: %v", err)
	}
	if string(data) != `{"source":"data"}` {
		t.Errorf("expected data file, got %q", string(data))
	}
}

func TestHandleModelsCatalogHF(t *testing.T) {
	setTestRoot(t, "hf-catalog-")

	// Write a minimal HF catalog into the app directory so the endpoint has
	// content to serve even without the real bundled file.
	appDir := t.TempDir()
	t.Setenv("ONDA_APP_DIR", appDir)
	catalog := map[string]any{
		"source": "hf",
		"repo":   "test/repo",
		"categories": map[string]any{
			"test-category": map[string]any{
				"parent": "test-parent",
				"models": []map[string]any{
					{"name": "model-a", "filename": "model-a.pth", "hf_path": "model-a.pth", "size_mb": 1.5},
				},
			},
		},
	}
	b, err := json.Marshal(catalog)
	if err != nil {
		t.Fatalf("failed to marshal catalog: %v", err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "hf_models.json"), b, 0o644); err != nil {
		t.Fatalf("failed to write hf_models.json: %v", err)
	}

	s := &Server{mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /api/models/catalog/hf", s.handleModelsCatalogHF)
	srv := httptest.NewServer(s.mux)
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/api/models/catalog/hf")
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if result["source"] != "hf" {
		t.Errorf("source = %v, want hf", result["source"])
	}
	if result["repo"] != "test/repo" {
		t.Errorf("repo = %v, want test/repo", result["repo"])
	}
}

func TestHandleModelsCatalogHF_NotFound(t *testing.T) {
	setTestRoot(t, "hf-catalog-missing-")

	// Ensure neither app dir nor data root has the file.
	appDir := t.TempDir()
	t.Setenv("ONDA_APP_DIR", appDir)

	s := &Server{mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /api/models/catalog/hf", s.handleModelsCatalogHF)
	srv := httptest.NewServer(s.mux)
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/api/models/catalog/hf")
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestHFCatalog_PolarFormerEntry(t *testing.T) {
	repoRoot, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatalf("failed to resolve repo root: %v", err)
	}
	t.Setenv("ONDA_APP_DIR", repoRoot)

	data, err := loadHFCatalog()
	if err != nil {
		t.Fatalf("loadHFCatalog failed: %v", err)
	}
	var catalog hfCatalogRoot
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatalf("failed to parse catalog: %v", err)
	}

	cat, ok := catalog.Categories["PolarFormer"]
	if !ok {
		t.Fatal("catalog is missing the PolarFormer category")
	}
	if cat.Repo != "bgkb/bs_polarformer" {
		t.Errorf("category repo = %q, want bgkb/bs_polarformer", cat.Repo)
	}
	if cat.TargetDir != "VR_Models/BS_PolarFormer" {
		t.Errorf("category target_dir = %q, want VR_Models/BS_PolarFormer", cat.TargetDir)
	}
	if len(cat.Models) != 1 {
		t.Fatalf("expected 1 model, got %d", len(cat.Models))
	}
	model := cat.Models[0]
	if model.Name != "BS_PolarFormer" {
		t.Errorf("model name = %q", model.Name)
	}
	if model.Filename != "bs_polarformer_fp16.onnx" || model.HFPath != "bs_polarformer_fp16.onnx" {
		t.Errorf("unexpected model files: %+v", model)
	}
	if len(model.ExtraFiles) != 1 || model.ExtraFiles[0] != "model_bs_polarformer_float16.yaml" {
		t.Errorf("unexpected extra_files: %v", model.ExtraFiles)
	}
}

func TestHFCatalog_RepoAndTargetDirFallback(t *testing.T) {
	setTestRoot(t, "hf-catalog-fallback-")

	appDir := t.TempDir()
	t.Setenv("ONDA_APP_DIR", appDir)
	catalog := map[string]any{
		"source": "hf",
		"repo":   "root/repo",
		"categories": map[string]any{
			"cat-repo": map[string]any{
				"parent": "test-parent",
				"repo":   "cat/repo",
				"models": []map[string]any{
					{"name": "a", "filename": "a.onnx", "hf_path": "a.onnx", "size_mb": 1},
					{"name": "b", "filename": "b.onnx", "hf_path": "b.onnx", "size_mb": 1, "repo": "entry/repo", "target_dir": "VR_Models/B"},
				},
			},
			"cat-root": map[string]any{
				"parent": "test-parent",
				"models": []map[string]any{
					{"name": "c", "filename": "c.onnx", "hf_path": "c.onnx", "size_mb": 1},
				},
			},
		},
	}
	b, _ := json.Marshal(catalog)
	if err := os.WriteFile(filepath.Join(appDir, "hf_models.json"), b, 0o644); err != nil {
		t.Fatalf("failed to write catalog: %v", err)
	}

	s := &Server{mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /api/models/catalog/hf", s.handleModelsCatalogHF)
	srv := httptest.NewServer(s.mux)
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/api/models/catalog/hf")
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	defer resp.Body.Close()

	var result hfCatalogRoot
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	a := result.Categories["cat-repo"].Models[0]
	if a.Repo != "cat/repo" {
		t.Errorf("entry a repo = %q, want category fallback cat/repo", a.Repo)
	}
	bModel := result.Categories["cat-repo"].Models[1]
	if bModel.Repo != "entry/repo" || bModel.TargetDir != "VR_Models/B" {
		t.Errorf("entry b overrides not respected: %+v", bModel)
	}
	c := result.Categories["cat-root"].Models[0]
	if c.Repo != "root/repo" {
		t.Errorf("entry c repo = %q, want root fallback root/repo", c.Repo)
	}
}

func TestIsHFCatalogEntryDownloaded_TargetDir(t *testing.T) {
	root := setTestRoot(t, "hf-catalog-downloaded-")

	entry := hfCatalogModel{
		Filename:  "bs_polarformer_fp16.onnx",
		TargetDir: "VR_Models/BS_PolarFormer",
	}
	if isHFCatalogEntryDownloaded(entry) {
		t.Fatal("entry should not be reported downloaded before the file exists")
	}

	dir := filepath.Join(root, "models", "VR_Models", "BS_PolarFormer")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("failed to create dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bs_polarformer_fp16.onnx"), []byte("onnx"), 0o644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}
	if !isHFCatalogEntryDownloaded(entry) {
		t.Error("entry should be reported downloaded from target_dir")
	}
}
