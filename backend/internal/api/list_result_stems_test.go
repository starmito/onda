package api

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/starmito/onda/internal/cli"
)

// writeStemFiles creates the given files (and any parent directories) inside
// the output directory of song under the current data root.
func writeStemFiles(t *testing.T, song string, files ...string) {
	t.Helper()
	outputDir := filepath.Join(mustSub("output"), song)
	for _, name := range files {
		path := filepath.Join(outputDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("failed to create dir for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}
}

// resultStemNames returns the sorted names of the entries returned by
// listResultStems.
func resultStemNames(entries []FileEntry) []string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	slices.Sort(names)
	return names
}

func TestListResultStems(t *testing.T) {
	const song = "cancion"

	baseFiles := []string{"vocals.wav", "instrumental.wav", "drums.wav"}

	t.Run("filtra intermedios", func(t *testing.T) {
		t.Setenv("ONDA_DATA_DIR", t.TempDir())
		writeStemFiles(t, song, baseFiles...)

		steps := []cli.PipelineStep{{
			Stems: map[string]cli.StemRoute{
				"vocals":       {Action: cli.StemSave, Target: "result"},
				"instrumental": {Action: cli.ActionRoute, Target: "step:2"},
			},
		}}

		got := resultStemNames(listResultStems(song, steps))
		want := []string{"vocals.wav"}
		if !slices.Equal(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("legacy sin metadatos", func(t *testing.T) {
		t.Setenv("ONDA_DATA_DIR", t.TempDir())
		writeStemFiles(t, song, baseFiles...)

		steps := []cli.PipelineStep{{Stems: nil}}

		got := resultStemNames(listResultStems(song, steps))
		want := []string{"drums.wav", "instrumental.wav", "vocals.wav"}
		if !slices.Equal(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("sin ningun save result", func(t *testing.T) {
		t.Setenv("ONDA_DATA_DIR", t.TempDir())
		writeStemFiles(t, song, baseFiles...)

		steps := []cli.PipelineStep{{
			Stems: map[string]cli.StemRoute{
				"vocals":       {Action: cli.ActionRoute, Target: "step:2"},
				"instrumental": {Action: cli.ActionRoute, Target: "step:2"},
			},
		}}

		got := resultStemNames(listResultStems(song, steps))
		want := []string{"drums.wav", "instrumental.wav", "vocals.wav"}
		if !slices.Equal(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("extensiones", func(t *testing.T) {
		t.Setenv("ONDA_DATA_DIR", t.TempDir())
		writeStemFiles(t, song,
			"vocals.wav",
			"vocals.flac",
			"vocals.txt",
			filepath.Join("vocals-dir", "ignore.wav"),
		)

		steps := []cli.PipelineStep{{
			Stems: map[string]cli.StemRoute{
				"vocals": {Action: cli.StemSave, Target: "result"},
			},
		}}

		got := resultStemNames(listResultStems(song, steps))
		want := []string{"vocals.flac", "vocals.wav"}
		if !slices.Equal(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})
}
