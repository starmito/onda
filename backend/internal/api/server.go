package api

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/starmito/onda/internal/audio"
	"github.com/starmito/onda/internal/cli"
	"gopkg.in/yaml.v3"
)

//go:embed dist/index.html
//go:embed dist/icon.png
//go:embed dist/icon-*.png
//go:embed dist/icon.svg
//go:embed dist/favicon.ico
//go:embed dist/apple-touch-icon.png
//go:embed dist/manifest.webmanifest
//go:embed dist/assets/*
var frontendAssets embed.FS

var frontendFS fs.FS

func init() {
	var err error
	frontendFS, err = fs.Sub(frontendAssets, "dist")
	if err != nil {
		panic("failed to create frontend sub-FS: " + err.Error())
	}
}

// resolveProjectRoot is an alias for dataRoot so callers that need the
// effective data root can use a consistent name without duplicating logic.
func resolveProjectRoot() string {
	return dataRoot()
}

// FileEntry describes a generated stem file.
type FileEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// UVRModelEntry represents a model entry from the UVR catalog (uvr_models.json).
type UVRModelEntry struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Category    string `json:"category"`
	Filename    string `json:"filename"`
	DownloadURL string `json:"download_url"`
	SizeMB      int64  `json:"size_mb"`
	Description string `json:"description,omitempty"`
	Downloaded  bool   `json:"downloaded"`
	Source      string `json:"source"`
}

// JobRequest represents a queued separation job.
type JobRequest struct {
	Song   string          `json:"song"`
	Args   []string        `json:"args"`
	Config SeparateRequest `json:"config"`
	// Steps for multi-step pipeline chaining (v2.8.0+)
	Steps     []cli.PipelineStep `json:"steps,omitempty"`
	StepIndex int                `json:"step_index"` // current step being executed (for multi-step)
	// Extra environment variables for the pipeline subprocess (e.g. ONDA_CHUNK_SIZE).
	Env []string `json:"env,omitempty"`
}

// Step describes a single pipeline step as exposed to clients.
type Step struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Status   string  `json:"status"`
	Progress float64 `json:"progress"`
	ETA      int     `json:"eta"`
	Elapsed  int     `json:"elapsed"`
}

// JobState tracks the status of a separation job.
type JobState struct {
	Song             string      `json:"song"`
	Status           string      `json:"status"` // waiting, processing, done, error, blocked_no_gpu
	Progress         int         `json:"progress"`
	ETA              *int        `json:"eta,omitempty"`
	Elapsed          int         `json:"elapsed"`
	Error            string                `json:"error,omitempty"`
	FailureDetails   *FailureDiagnostics   `json:"failure_details,omitempty"`
	Files            []FileEntry           `json:"files,omitempty"`
	Index            int         `json:"index"`
	CurrentStep      int         `json:"current_step"`
	TotalSteps       int         `json:"total_steps"`
	StepName         string      `json:"step_name"`
	Device           string      `json:"device,omitempty"`
	GPUType          string      `json:"gpu_type,omitempty"`
	RanOnCPU         bool        `json:"ran_on_cpu,omitempty"`
	CurrentModel     string      `json:"current_model,omitempty"`
	CurrentFlags     string      `json:"current_flags,omitempty"`
	BlockedReason    string      `json:"blocked_reason,omitempty"`
	BlockedReasonMsg string      `json:"blocked_reason_msg,omitempty"`
	StartedAt        time.Time   `json:"started_at,omitempty"`
	// BlockedRetries counts how many times a blocked_no_gpu job has been
	// requeued for retry. It is exposed so the UI can show the attempt number.
	BlockedRetries int `json:"blocked_retries,omitempty"`
	// VRAMRequired is the peak VRAM requirement in MiB (including safety
	// margin) computed when the job is enqueued. It lets the worker validate
	// the whole queue with a single GPU scan without reconstructing the
	// request from the UI state.
	VRAMRequired int `json:"-"`
	// Request is the original queued request. It is kept private so the
	// worker can re-run the exact VRAM check during the initial queue scan.
	Request JobRequest `json:"-"`
	// Steps records the pipeline steps so the server can tell final result
	// stems apart from intermediate ones when deciding whether a done job
	// should be kept or dropped. Not exposed in the API response.
	Steps []cli.PipelineStep `json:"-"`
	// StepList is the runtime list of steps with progress reported by the
	// pipeline_status.json tracker. Exposed as "steps" to clients.
	StepList []Step `json:"steps,omitempty"`
}

// Server wraps the HTTP server with routes, middleware, and a sequential job queue.
type Server struct {
	mux           *http.ServeMux
	jobQueue      chan JobRequest
	jobs          map[string]*JobState
	jobsMu        sync.RWMutex
	nextIndex     int
	currentCancel context.CancelFunc
	currentCmd    *exec.Cmd
	currentPID    int
	// currentDone is closed when the command currently assigned to the worker
	// finishes (cmd.Wait returns). Queue deletion uses it to guarantee the
	// process is truly dead before touching files.
	currentDone chan struct{}
	// Queue-wide VRAM validation: one scan at the start of the queue, then
	// pure chaining without re-measuring. New jobs that need more than the
	// already-validated maximum trigger a single additional check.
	queueVramMu          sync.Mutex
	queueVramChecked     bool
	queueVramMaxRequired int
}

// killProcess sends SIGTERM to a single process. It is a variable so tests can
// substitute a mock implementation and verify which PIDs are targeted.
var killProcess = func(pid int) error {
	if pid <= 0 {
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

// killProcessGroup sends SIGTERM followed by SIGKILL to every process in the
// process group identified by pgid (which must be a negated PID, e.g. -pid).
// It is a variable so tests can substitute a mock implementation and verify
// that the group leader is targeted.
var killProcessGroup = func(pgid int) error {
	if pgid >= 0 {
		return fmt.Errorf("killProcessGroup expects a negated process group ID, got %d", pgid)
	}
	if err := syscall.Kill(pgid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	// Brief grace period for a clean shutdown, then force-kill stragglers so
	// cmd.Wait() returns and the worker can pick up the next job.
	time.Sleep(300 * time.Millisecond)
	_ = syscall.Kill(pgid, syscall.SIGKILL)
	return nil
}

// pipelineWaitTimeout is the maximum time the worker will wait for cmd.Wait()
// after the pipeline context has been cancelled. If Wait() does not return,
// the job is abandoned so the worker never gets stuck.
const pipelineWaitTimeout = 5 * time.Second

// queueDeleteWaitTimeout is how long queue deletion waits for a cancelled
// processing job to actually exit before refusing to delete any file.
var queueDeleteWaitTimeout = pipelineWaitTimeout

// waitForClose reports whether done is closed within timeout. A nil channel is
// treated as already closed (there is no process to wait for).
func waitForClose(done <-chan struct{}, timeout time.Duration) bool {
	if done == nil {
		return true
	}
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// waitCmdResult waits for cmd.Wait() to return. If ctx is cancelled, it waits
// up to pipelineWaitTimeout for Wait() to return; if it still hasn't, it
// returns a descriptive error so the worker can abandon the job instead of
// hanging forever.
func waitCmdResult(ctx context.Context, cmd *exec.Cmd) error {
	return waitWithTimeout(ctx, cmd.Wait, pipelineWaitTimeout)
}

// waitWithTimeout waits for wait() to return. If ctx is cancelled, it waits up
// to timeout for wait() to return; if it still hasn't, it returns a descriptive
// error. It is split out from waitCmdResult so tests can exercise the timeout
// path with fast, in-memory mocks instead of real processes.
func waitWithTimeout(ctx context.Context, wait func() error, timeout time.Duration) error {
	type waitResult struct {
		err error
	}
	done := make(chan waitResult, 1)
	go func() {
		done <- waitResult{err: wait()}
	}()

	select {
	case r := <-done:
		return r.err
	case <-ctx.Done():
		select {
		case r := <-done:
			return r.err
		case <-time.After(timeout):
			return errors.New("pipeline process did not exit after cancellation (cmd.Wait timeout)")
		}
	}
}

// NewServer creates a new http.Server with CORS middleware and routes registered.
func NewServer(addr string) *http.Server {
	s := &Server{
		mux:      http.NewServeMux(),
		jobQueue: make(chan JobRequest, 20),
		jobs:     make(map[string]*JobState),
	}

	// Load persisted UI settings (uses defaults if file doesn't exist)
	if err := loadUISettings(); err != nil {
		Log("backend", "warn", "Failed to load UI settings: "+err.Error())
	}
	// Load persisted audio export profiles (uses defaults if file doesn't exist)
	if err := loadExportProfiles(); err != nil {
		Log("backend", "warn", "Failed to load export profiles: "+err.Error())
	}
	// Migrate legacy UVR JSON configs to the new YAML schema once, idempotently.
	migrateLegacyModelConfigs()
	s.mux.HandleFunc("/api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/whatsnew", s.handleWhatsNew)
	s.mux.HandleFunc("GET /api/queue/status", s.handleQueueStatus)
	s.mux.HandleFunc("GET /api/processes/status", s.handleProcessStatus)
	s.mux.HandleFunc("DELETE /api/queue", s.handleQueueClear)
	s.mux.HandleFunc("DELETE /api/queue/{song}", s.handleQueueRemoveSong)
	s.mux.HandleFunc("POST /api/queue/cancel", s.handleQueueCancel)
	s.mux.HandleFunc("GET /api/results", s.handleResults)
	s.mux.HandleFunc("GET /api/inputs", s.handleInputs)
	// Presets API (must be BEFORE /api/models catch-all)
	s.mux.HandleFunc("GET /api/presets", s.handleGetPresets)
	s.mux.HandleFunc("POST /api/presets", s.handleSavePreset)
	s.mux.HandleFunc("DELETE /api/presets/{name}", s.handleDeletePreset)
	s.mux.HandleFunc("POST /api/presets/restore-defaults", s.handleRestoreDefaultPresets)
	s.mux.HandleFunc("GET /api/presets/default", s.handleGetDefaultPreset)
	s.mux.HandleFunc("POST /api/presets/default", s.handleSetDefaultPreset)
	// UI Settings API
	s.mux.HandleFunc("GET /api/settings/ui", s.handleGetUISettings)
	s.mux.HandleFunc("POST /api/settings/ui", s.handleSaveUISettings)
	// Export Profiles API
	s.mux.HandleFunc("GET /api/export/profiles", s.handleGetExportProfiles)
	s.mux.HandleFunc("POST /api/export/profiles", s.handleSaveExportProfiles)
	// Storage API
	s.mux.HandleFunc("GET /api/storage/usage", s.handleStorageUsage)
	s.mux.HandleFunc("POST /api/storage/clean", s.handleStorageClean)
	s.mux.HandleFunc("POST /api/storage/exports/clean", s.handleStorageExportsClean)
	s.mux.HandleFunc("GET /api/storage/config", s.handleStorageConfigGet)
	s.mux.HandleFunc("POST /api/storage/config", s.handleStorageConfigPost)
	s.mux.HandleFunc("GET /api/export/files/{file}", s.handleExportFileServe)
	s.mux.HandleFunc("GET /api/logs", s.handleGetLogs)
	s.mux.HandleFunc("GET /api/logs/services", s.handleGetServiceLogs)
	s.mux.HandleFunc("/api/models", s.handleModels)
	s.mux.HandleFunc("GET /api/models/list", s.handleModelsList)
	s.mux.HandleFunc("GET /api/models/uploads", s.handleModelsUploads)
	s.mux.HandleFunc("POST /api/models/upload", s.handleModelsUpload)
	s.mux.HandleFunc("POST /api/models/resolve", s.handleModelsResolve)
	s.mux.HandleFunc("POST /api/models/download", s.handleModelsDownload)
	s.mux.HandleFunc("POST /api/models/download-hf", s.handleModelsDownloadHF)
	s.mux.HandleFunc("GET /api/models/download/status", s.handleModelsDownloadStatus)
	s.mux.HandleFunc("DELETE /api/models/download", s.handleModelsDownloadCancel)
	s.mux.HandleFunc("GET /api/models/{name}/config", s.handleModelsConfig)
	s.mux.HandleFunc("POST /api/models/{name}/config", s.handleModelsConfig)
	s.mux.HandleFunc("POST /api/models/{name}/vram-test", s.handleModelsVRAMTest)
	s.mux.HandleFunc("GET /api/models/vram-test/status", s.handleVRAMTestStatus)
	s.mux.HandleFunc("GET /api/models/catalog", s.handleModelsCatalog)
	s.mux.HandleFunc("GET /api/models/catalog/hf", s.handleModelsCatalogHF)
	s.mux.HandleFunc("GET /api/models/catalog/demucs", s.handleModelsCatalogDemucs)
	s.mux.HandleFunc("/api/gpu", s.handleGPU)
	s.mux.HandleFunc("GET /api/gpu/info", s.handleGPUInfo)
	s.mux.HandleFunc("GET /api/gpu/vram-calculator", s.handleVRAMCalculator)
	s.mux.HandleFunc("/api/separate", s.handleSeparate)
	s.mux.HandleFunc("POST /api/pitch", s.handlePitchShift)
	s.mux.HandleFunc("GET /api/audio/tempo", s.handleTempo)
	s.mux.HandleFunc("GET /api/audio/tempo-grid", s.handleTempoGrid)
	s.mux.HandleFunc("POST /api/audio/tempo", s.handleTempoShift)
	s.mux.HandleFunc("/api/key", s.handleKeyDetect)
	s.mux.HandleFunc("POST /api/audio/tempo-per-bar", s.handleTempoPerBar)
	s.mux.HandleFunc("POST /api/audio/trim", s.handleTrim)
	s.mux.HandleFunc("POST /api/audio/fade", s.handleFade)
	s.mux.HandleFunc("POST /api/audio/export", s.handleExport)
	s.mux.HandleFunc("POST /api/stems/merge", s.handleStemsMerge)
	s.mux.HandleFunc("GET /api/daw/stems", s.handleListStems)
	s.mux.HandleFunc("DELETE /api/daw/songs/{song}", s.handleDeleteDAWSong)
	s.mux.HandleFunc("POST /api/daw/import", s.handleImportStem)
	s.mux.HandleFunc("POST /api/daw/upload", s.handleUploadAudio)
	s.mux.HandleFunc("POST /api/daw/eq", s.handleEQ)
	s.mux.HandleFunc("POST /api/daw/compressor", s.handleCompressor)
	s.mux.HandleFunc("POST /api/daw/reverb", s.handleReverb)
	s.mux.HandleFunc("POST /api/daw/delay", s.handleDelay)
	s.mux.HandleFunc("POST /api/daw/chorus", s.handleChorus)
	s.mux.HandleFunc("POST /api/daw/flanger", s.handleFlanger)
	s.mux.HandleFunc("POST /api/daw/phaser", s.handlePhaser)
	s.mux.HandleFunc("POST /api/daw/tremolo", s.handleTremolo)
	s.mux.HandleFunc("POST /api/daw/noisegate", s.handleNoiseGate)
	s.mux.HandleFunc("POST /api/daw/midi/parse", s.handleMidiParse)
	s.mux.HandleFunc("POST /api/daw/midi/export", s.handleMidiExport)
	s.mux.HandleFunc("GET /api/daw/midi/devices", s.handleMidiDevices)
	s.mux.HandleFunc("GET /api/daw/audio", s.handleServeAudio)
	// Edit Audio (F1): sources listing and project persistence.
	s.mux.HandleFunc("GET /api/edit-audio/sources", s.handleEditAudioSources)
	s.mux.HandleFunc("GET /api/edit-audio/projects", s.handleEditAudioProjects)
	s.mux.HandleFunc("POST /api/edit-audio/projects", s.handleEditAudioProjects)
	s.mux.HandleFunc("GET /api/edit-audio/projects/{id}", s.handleEditAudioProjectByID)
	s.mux.HandleFunc("PUT /api/edit-audio/projects/{id}", s.handleEditAudioProjectByID)
	s.mux.HandleFunc("GET /api/pitch/{song}", s.handleListPitchSubgroups)
	s.mux.HandleFunc("DELETE /api/pitch/{song}/{pitch}", s.handleDeletePitchSubgroup)
	s.mux.HandleFunc("DELETE /api/pitch/{song}/{pitch}/{file}", s.handleDeletePitchStem)
	s.mux.HandleFunc("GET /api/pitch/files/{song}/{pitch}/{file}", s.handlePitchFileServe)
	s.mux.HandleFunc("POST /api/upload", s.handleUpload)
	s.mux.HandleFunc("POST /api/upload/pitch", s.handleUploadPitch)
	s.mux.HandleFunc("GET /api/uploads/pitch", s.handleListPitchUploads)
	s.mux.HandleFunc("POST /api/pitch/file", s.handlePitchFile)
	s.mux.HandleFunc("GET /api/files/{song}/{file}", s.handleFileServe)
	s.mux.HandleFunc("POST /api/backend/start", s.handleBackendStart)
	s.mux.HandleFunc("POST /api/backend/stop", s.handleBackendStop)
	s.mux.HandleFunc("POST /api/backend/restart", s.handleBackendRestart)
	s.mux.HandleFunc("DELETE /api/files/{song}", s.handleDeleteSong)
	s.mux.HandleFunc("DELETE /api/delete", s.handleDeleteFile)
	s.mux.HandleFunc("DELETE /api/models/{name}", s.handleDeleteModel)
	s.mux.HandleFunc("DELETE /api/inputs/{name}", s.handleDeleteInput)
	s.mux.HandleFunc("DELETE /api/uploads/pitch/{name}", s.handleDeletePitchUpload)

	// Servir archivos estaticos de audio (relativos al project root para no depender de rutas de contenedor)
	outputDir := mustSub("output")
	inputRubberbandDir := mustSub("input_rubberband")
	dawDataDir := mustSub("daw-data")
	os.MkdirAll(outputDir, 0o755)
	os.MkdirAll(inputRubberbandDir, 0o755)
	os.MkdirAll(dawDataDir, 0o755)
	outputRoute := "/" + filepath.Base(outputDir) + "/"
	inputRubberbandRoute := "/" + filepath.Base(inputRubberbandDir) + "/"
	dawDataRoute := "/" + filepath.Base(dawDataDir) + "/"
	s.mux.Handle("GET "+outputRoute, http.StripPrefix(outputRoute, http.FileServer(http.Dir(outputDir))))
	s.mux.Handle("GET "+inputRubberbandRoute, http.StripPrefix(inputRubberbandRoute, http.FileServer(http.Dir(inputRubberbandDir))))
	s.mux.Handle("GET "+dawDataRoute, http.StripPrefix(dawDataRoute, http.FileServer(http.Dir(dawDataDir))))

	// Servir frontend Svelte embebido (catch-all — debe ir al final)
	s.mux.Handle("/", http.FileServer(http.FS(frontendFS)))

	// Clean up stale DAW temporary files before accepting traffic. No jobs exist
	// yet, so the only protection is the minimum-age check.
	s.autoCleanTmpFiles("startup")

	go s.worker()

	return &http.Server{
		Addr:    addr,
		Handler: s.corsMiddleware(s.mux),
	}
}

// corsOrigins returns the configured allowed CORS origins. If none are
// configured, it returns a slice containing "*" to preserve backward
// compatibility.
func corsOrigins() []string {
	env := strings.TrimSpace(os.Getenv("ONDA_CORS_ORIGINS"))
	if env == "" {
		return []string{"*"}
	}
	parts := strings.Split(env, ",")
	origins := make([]string, 0, len(parts))
	for _, o := range parts {
		o = strings.TrimSpace(o)
		if o != "" {
			origins = append(origins, o)
		}
	}
	if len(origins) == 0 {
		return []string{"*"}
	}
	return origins
}

// corsMiddleware adds CORS headers and handles OPTIONS preflight.
// Allowed origins are read from ONDA_CORS_ORIGINS (comma-separated). If the
// variable is unset, the legacy behavior (Access-Control-Allow-Origin: *) is
// preserved. If the request origin is not in the configured list, no CORS
// headers are sent.
func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	origins := corsOrigins()
	wildcard := len(origins) == 1 && origins[0] == "*"

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := wildcard
		if !wildcard {
			for _, o := range origins {
				if o == origin {
					allowed = true
					break
				}
			}
		}

		if allowed {
			if wildcard {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else {
				w.Header().Set("Access-Control-Allow-Origin", origin)
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}

		if r.Method == http.MethodOptions {
			if allowed {
				w.WriteHeader(http.StatusNoContent)
			} else {
				w.WriteHeader(http.StatusForbidden)
			}
			return
		}

		// Wrap response writer to catch 404s
		lw := &loggingResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(lw, r)
		if lw.statusCode == http.StatusNotFound {
			// Distinguish missing API routes from missing static assets so the log is actionable.
			kind := "static"
			if strings.HasPrefix(r.URL.Path, "/api/") {
				kind = "api"
			}
			Log("backend", "warn", fmt.Sprintf("404 %s: %s %s (from: %s)", kind, r.Method, r.URL.String(), r.UserAgent()))
		}
	})
}

// loggingResponseWriter wraps http.ResponseWriter to capture the status code.
type loggingResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (lw *loggingResponseWriter) WriteHeader(code int) {
	lw.statusCode = code
	lw.ResponseWriter.WriteHeader(code)
}

// handleHealth returns the health status of the Onda service.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	gpuAvailable, _, gpuErr := checkGPU()
	gpuType := detectGPUType()
	gpuDevice := gpuInfoProvider()

	// ── ONNX Runtime info ──
	onnxInfo, onnxErr := checkONNXRuntime()
	if onnxInfo == nil {
		onnxInfo = map[string]interface{}{
			"available": false,
			"error":     "could not query onnxruntime",
		}
		if onnxErr != nil {
			onnxInfo["error"] = onnxErr.Error()
		}
	}

	// ── Read frontend version ──
	frontendVersion := ""
	if data, err := os.ReadFile("/usr/share/nginx/html/VERSION"); err == nil {
		frontendVersion = strings.TrimSpace(string(data))
	}

	// ── Read pipeline version ──
	pipelineVersion := ""
	if data, err := os.ReadFile("/VERSION"); err == nil {
		pipelineVersion = strings.TrimSpace(string(data))
	}

	// ── Version mismatch detection ──
	var mismatches []map[string]string
	if frontendVersion != "" && frontendVersion != Version {
		mismatches = append(mismatches, map[string]string{
			"component": "frontend",
			"expected":  Version,
			"actual":    frontendVersion,
		})
	}
	if pipelineVersion != "" && pipelineVersion != Version {
		mismatches = append(mismatches, map[string]string{
			"component": "pipeline",
			"expected":  Version,
			"actual":    pipelineVersion,
		})
	}

	// ── Overall status ──
	status := "ok"
	if (!gpuAvailable && gpuType == "cpu") || len(mismatches) > 0 {
		status = "degraded"
	}

	// ── Build components ──
	// gpuDevice.OK means "the hardware is readable" (nvidia-smi works).
	// gpuAvailable means "torch can run CUDA kernels".
	gpuObj := map[string]interface{}{
		"ok":              gpuDevice.OK,
		"usable_by_torch": gpuAvailable,
		"type":            gpuType,
	}
	if gpuDevice.OK {
		gpuObj["name"] = gpuDevice.Name
		gpuObj["detail"] = fmt.Sprintf("%s, %d MiB used, %d MiB free, %d MiB total",
			gpuDevice.Name, gpuDevice.VRAMUsedMB, gpuDevice.VRAMFreeMB, gpuDevice.VRAMTotalMB)
		gpuObj["total_mb"] = gpuDevice.VRAMTotalMB
		gpuObj["used_mb"] = gpuDevice.VRAMUsedMB
		gpuObj["free_mb"] = gpuDevice.VRAMFreeMB
		if gpuDevice.UtilizationGPUPct > 0 {
			gpuObj["utilization_gpu_pct"] = gpuDevice.UtilizationGPUPct
		}
		if gpuDevice.TemperatureC > 0 {
			gpuObj["temperature_c"] = gpuDevice.TemperatureC
		}
	} else {
		gpuObj["code"] = "E3"
		detail := "no se puede leer la VRAM del dispositivo; revisa el driver / nvidia-smi"
		if gpuDevice.Error != "" {
			detail = gpuDevice.Error
		} else if gpuErr != nil {
			detail = gpuErr.Error()
		}
		gpuObj["detail"] = detail
	}
	if !gpuAvailable {
		gpuObj["warning"] = "PyTorch no ve CUDA; el runtime no puede lanzar kernels en la GPU."
	}
	if gpuType == "cpu" {
		gpuObj["warning"] = "No GPU detected — running on CPU. Performance may be degraded."
	}

	frontendOK := frontendVersion == Version
	frontendObj := map[string]interface{}{
		"ok":      frontendOK,
		"version": frontendVersion,
	}
	if !frontendOK && frontendVersion != "" {
		frontendObj["detail"] = fmt.Sprintf("version mismatch: expected %s, got %s", Version, frontendVersion)
	}

	pipelineOK := pipelineVersion == Version
	pipelineObj := map[string]interface{}{
		"ok":      pipelineOK,
		"version": pipelineVersion,
	}
	if !pipelineOK && pipelineVersion != "" {
		pipelineObj["detail"] = fmt.Sprintf("version mismatch: expected %s, got %s", Version, pipelineVersion)
	}

	mismatchObj := map[string]interface{}{"ok": true}
	if len(mismatches) > 0 {
		mismatchObj = map[string]interface{}{
			"ok":     false,
			"detail": mismatches,
		}
	}

	resp := map[string]interface{}{
		"status":  status,
		"version": Version,
		"backend": map[string]interface{}{
			"ok":      true,
			"detail":  "unified container running",
			"version": Version,
		},
		"frontend":         frontendObj,
		"pipeline":         pipelineObj,
		"gpu":              gpuObj,
		"disk":             checkDisk(),
		"version_mismatch": mismatchObj,
		"onnxruntime":      onnxInfo,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}

// ResultsGroup groups stem files by song.
type ResultsGroup struct {
	Song  string      `json:"song"`
	Files []FileEntry `json:"files"`
}

// resultFilesForSong returns the audio files for a song.  When the backend has
// recorded pipeline steps for that song, it uses the step stem configuration to
// keep only stems explicitly saved as results; routed/discarded intermediates
// (e.g. an instrumental sent to a Demucs step) are omitted even if they are
// still on disk.  Otherwise it falls back to listing every audio file in the
// output directory.
func (s *Server) resultFilesForSong(song string) []FileEntry {
	outputDir := mustSub("output")
	stemDir := filepath.Join(outputDir, song)
	stemEntries, err := os.ReadDir(stemDir)
	if err != nil {
		return nil
	}

	var steps []cli.PipelineStep
	s.jobsMu.RLock()
	if job, ok := s.jobs[song]; ok {
		steps = job.Steps
	}
	s.jobsMu.RUnlock()

	var files []FileEntry
	hasFinalNames := len(steps) > 0 && hasConfiguredResultStems(steps)
	for _, stemEntry := range stemEntries {
		if stemEntry.IsDir() {
			continue
		}
		name := stemEntry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".wav" && ext != ".mp3" && ext != ".flac" && ext != ".ogg" && ext != ".m4a" {
			continue
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if hasFinalNames {
			finalNames := make(map[string]struct{})
			for _, step := range steps {
				for stem, route := range step.Stems {
					if route.Action == cli.StemSave && route.Target == "result" {
						finalNames[stem] = struct{}{}
					}
				}
			}
			if _, ok := finalNames[base]; !ok {
				continue
			}
		}
		files = append(files, FileEntry{
			Name: name,
			Path: "/api/files/" + song + "/" + name,
		})
	}
	return files
}

// handleResults lists all songs and their stems from the output directory.
// GET /api/results
func (s *Server) handleResults(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	outputDir := mustSub("output")
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode([]ResultsGroup{})
		return
	}

	results := make([]ResultsGroup, 0)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		song := entry.Name()
		files := s.resultFilesForSong(song)
		if len(files) > 0 {
			results = append(results, ResultsGroup{Song: song, Files: files})
		}
	}
	// Sort by song name for deterministic output
	sort.Slice(results, func(i, j int) bool {
		return results[i].Song < results[j].Song
	})

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(results)
}

// InputEntry describes an uploaded input file.
type InputEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Source    string `json:"source"`
	Song      string `json:"song,omitempty"`
	Processed bool   `json:"processed,omitempty"`
}

// audioFileExts lists the extensions considered uploaded audio files.
var audioFileExts = map[string]bool{
	".wav":  true,
	".mp3":  true,
	".flac": true,
	".ogg":  true,
	".m4a":  true,
}

// dawAudioSubdirs lists the subdirectories inside each daw-data/{song}/ tree
// that may contain listable audio files.
var dawAudioSubdirs = []string{dawOriginalSubdir, dawImportsSubdir, dawEditsSubdir}

// handleInputs lists uploaded audio files from input/ and, when requested,
// from the daw-data/{song}/ tree. The "include" query parameter accepts
// "input" (default), "daw-data" or "all". Each entry includes its source
// directory, the song folder and whether it is an edited output.
// GET /api/inputs
func (s *Server) handleInputs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	include := r.URL.Query().Get("include")
	if include == "" {
		include = "input"
	}
	includeInput := include == "input" || include == "all"
	includeDaw := include == "daw-data" || include == "all"

	inputDir := mustSub("input")
	dawDir := mustSub("daw-data")

	var inputs []InputEntry

	if includeInput {
		entries, err := os.ReadDir(inputDir)
		if err != nil {
			// Preserve the legacy 404 behaviour when only input/ was requested.
			if include == "input" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				json.NewEncoder(w).Encode([]InputEntry{})
				return
			}
		} else {
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				name := entry.Name()
				if !audioFileExts[strings.ToLower(filepath.Ext(name))] {
					continue
				}
				inputs = append(inputs, InputEntry{
					Name:   name,
					Path:   filepath.Join(inputDir, name),
					Source: "input",
				})
			}
		}
	}

	if includeDaw {
		songDirs, err := os.ReadDir(dawDir)
		if err == nil {
			for _, songDir := range songDirs {
				if !songDir.IsDir() {
					continue
				}
				song := songDir.Name()
				for _, subdir := range dawAudioSubdirs {
					subDirPath := filepath.Join(dawDir, song, subdir)
					entries, err := os.ReadDir(subDirPath)
					if err != nil {
						continue
					}
					for _, entry := range entries {
						if entry.IsDir() {
							continue
						}
						name := entry.Name()
						if !audioFileExts[strings.ToLower(filepath.Ext(name))] {
							continue
						}
						inputs = append(inputs, InputEntry{
							Name:      name,
							Path:      filepath.Join(dawDataDirName, song, subdir, name),
							Source:    "daw-data",
							Song:      song,
							Processed: subdir == dawEditsSubdir,
						})
					}
				}
			}
		}
	}

	// Originals (non-edits) first, then most recently modified first.
	sort.Slice(inputs, func(i, j int) bool {
		if inputs[i].Processed != inputs[j].Processed {
			return !inputs[i].Processed
		}
		return inputEntryModTime(inputs[i]).After(inputEntryModTime(inputs[j]))
	})

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(inputs)
}

// inputEntryModTime returns the modification time for an input entry. It is
// used by handleInputs for deterministic ordering; if stat fails it returns
// the zero time so the entry sorts to the end.
func inputEntryModTime(entry InputEntry) time.Time {
	var p string
	switch entry.Source {
	case "input":
		p = filepath.Join(mustSub("input"), entry.Name)
	case "daw-data":
		if entry.Path != "" && !filepath.IsAbs(entry.Path) {
			p = filepath.Join(dataRoot(), entry.Path)
		} else {
			p = filepath.Join(mustSub("daw-data"), entry.Name)
		}
	default:
		return time.Time{}
	}
	if info, err := os.Stat(p); err == nil {
		return info.ModTime()
	}
	return time.Time{}
}

const blockedAutoFailSeconds = 120

// maxBlockedRetries is the number of times a blocked_no_gpu job is requeued
// for retry before it is finally marked as error.
const maxBlockedRetries = 3

// shouldAutoFailBlocked reports whether a blocked_no_gpu job has waited
// longer than the allowed window and should be automatically failed.
func shouldAutoFailBlocked(elapsedSec int) bool {
	return elapsedSec > blockedAutoFailSeconds
}

// expireBlockedJobs requeues blocked_no_gpu jobs when their retry window has
// elapsed. If another job is currently processing, blocked jobs are left alone
// so they can be retried once the worker becomes free. Otherwise, each blocked
// job is moved back to waiting and its original request is reinserted into the
// queue, up to maxBlockedRetries times. After exhausting the retries the job
// finally transitions to error.
//
// It must be called with s.jobsMu unlocked; it acquires the lock internally.
func (s *Server) expireBlockedJobs() {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()

	// If any job is currently processing, wait: the worker will pick up the
	// blocked jobs again once it finishes the current work.
	for _, job := range s.jobs {
		if job.Status == "processing" {
			return
		}
	}

	var toRetry []*JobState
	for _, job := range s.jobs {
		if job.Status != "blocked_no_gpu" || job.StartedAt.IsZero() {
			continue
		}
		elapsed := int(time.Since(job.StartedAt).Seconds())
		if !shouldAutoFailBlocked(elapsed) {
			continue
		}
		if job.BlockedRetries < maxBlockedRetries {
			toRetry = append(toRetry, job)
		} else {
			job.Status = "error"
			if job.BlockedReason == "insufficient_ram" {
				job.Error = "Cancelado automáticamente: RAM insuficiente durante 2 min"
			} else {
				job.Error = "Cancelado automáticamente: VRAM insuficiente durante 2 min"
			}
			job.BlockedReason = ""
			job.BlockedReasonMsg = ""
			job.Progress = 0
			Log("backend", "warn", "Auto-failed blocked job after retries: "+job.Song)
		}
	}

	if len(toRetry) == 0 {
		return
	}

	// Reset the queue-wide VRAM scan so the retry re-reads the available GPU
	// memory instead of relying on the previous snapshot.
	s.resetQueueVRAMScan()

	for _, job := range toRetry {
		// Re-enqueue without blocking the polling path. If the channel is full
		// leave the job blocked; it will be retried on the next poll.
		select {
		case s.jobQueue <- job.Request:
			job.Status = "waiting"
			job.BlockedRetries++
			job.StartedAt = time.Now()
			job.Progress = 0
		default:
			// Channel is full: revert so the next poll retries.
		}
	}
}

// pipelineStatusJSON mirrors the fields of a single song's
// output/<song>/pipeline_status.json that the API exposes to clients.
type pipelineStatusJSON struct {
	Status          string  `json:"status"`
	Step            string  `json:"step"`
	Progress        float64 `json:"progress"`
	OverallProgress float64 `json:"overall_progress"`
	ETA             float64 `json:"eta"`
	Elapsed         float64 `json:"elapsed"`
	Song            string  `json:"song"`
	Device          string  `json:"device"`
	GPUType         string  `json:"gpu_type"`
	Steps           []Step  `json:"steps"`
}

// readPipelineStatusForSong reads the per-song pipeline_status.json that the
// pipeline writes (output/<song>/pipeline_status.json). If that file does not
// exist, it falls back to the legacy shared output/pipeline_status.json only
// when its "song" field matches the requested song, so stale shared state from
// a later job does not corrupt finished jobs.
func readPipelineStatusForSong(outputDir, song string) pipelineStatusJSON {
	var st pipelineStatusJSON
	perSongPath := filepath.Join(outputDir, song, "pipeline_status.json")
	if data, err := os.ReadFile(perSongPath); err == nil {
		json.Unmarshal(data, &st)
		return st
	}
	sharedPath := filepath.Join(outputDir, "pipeline_status.json")
	if data, err := os.ReadFile(sharedPath); err == nil {
		json.Unmarshal(data, &st)
		if st.Song == "" || st.Song == song {
			return st
		}
	}
	return pipelineStatusJSON{}
}

// normalizeSteps applies the honesty rules to the per-step progress values
// read from pipeline_status.json:
//   - progress is clamped to [0, 100]
//   - eta and elapsed are non-negative
//   - a step that is not "done" is never reported at 100%
func normalizeSteps(steps []Step, jobStatus string) []Step {
	if len(steps) == 0 {
		return nil
	}
	out := make([]Step, len(steps))
	for i, s := range steps {
		s.Progress = math.Max(0, math.Min(100, s.Progress))
		if s.ETA < 0 {
			s.ETA = 0
		}
		if s.Elapsed < 0 {
			s.Elapsed = 0
		}
		if s.Status != "done" && s.Progress >= 100 {
			s.Progress = 99.99
		}
		out[i] = s
	}
	return out
}

// computeJobProgress returns the global progress percentage for a job.
//
// When the pipeline exposes a per-step list, the global progress is the simple
// arithmetic mean of the normalized step progresses. Each step weighs the same,
// so the global bar moves honestly as steps advance and cannot get stuck at 99
// just because the active step has not finished yet.
//
// Without step data we fall back to the live single-step progress reported by
// the pipeline (st.Progress / st.OverallProgress). While the job is not done,
// the result is clamped below 100 so the UI never shows "100%" before the job
// is actually complete.
func computeJobProgress(steps []Step, liveProgress float64, jobStatus string) int {
	var progress int
	if len(steps) > 0 {
		var sum float64
		for _, s := range steps {
			sum += s.Progress
		}
		progress = int(math.Round(sum / float64(len(steps))))
	} else {
		progress = int(math.Round(liveProgress * 100))
	}
	if progress < 0 {
		progress = 0
	}
	if jobStatus != "done" && progress >= 100 {
		progress = 99
	}
	return progress
}

// computeQueueProgress returns the proportional global progress for the whole
// queue. Every song weighs the same: finished jobs count as 100, waiting jobs
// as 0, and the processing job contributes its current per-step progress.
// The result is rounded to the nearest integer and clamped below 100 until all
// jobs are done.
func computeQueueProgress(jobs []*JobState) int {
	if len(jobs) == 0 {
		return 0
	}
	var sum int
	allDone := true
	for _, j := range jobs {
		p := j.Progress
		if p < 0 {
			p = 0
		}
		if p > 100 {
			p = 100
		}
		sum += p
		if j.Status != "done" {
			allDone = false
		}
	}
	global := int(math.Round(float64(sum) / float64(len(jobs))))
	if global < 0 {
		global = 0
	}
	if !allDone && global >= 100 {
		global = 99
	}
	return global
}

// collectQueueJobs returns the current list of jobs ordered by status priority.
// It mirrors the internal logic of handleQueueStatus so it can be reused by
// the real-time process status endpoint.
func (s *Server) collectQueueJobs() []*JobState {
	// Auto-fail blocked_no_gpu jobs that have exceeded the retry window.
	s.expireBlockedJobs()

	outputDir := mustSub("output")

	// ── Disk is the source of truth for completed jobs ──
	// Filter out files that no longer exist on disk and drop done jobs only when
	// none of their *result* stems remain. Intermediate stems that the pipeline
	// cleans up on purpose must not cause a finished job to disappear.
	type fileCheck struct {
		existing []FileEntry
		remove   bool
	}
	checks := make(map[string]fileCheck)
	s.jobsMu.RLock()
	for song, job := range s.jobs {
		if job.Status != "done" {
			continue
		}

		// Determine the result stems we care about. When the job was created from
		// a preset with step metadata, use that; otherwise fall back to the files
		// recorded in the job for backwards compatibility.
		resultFiles := job.Files
		hasConfiguredResults := false
		if len(job.Steps) > 0 {
			hasConfiguredResults = hasConfiguredResultStems(job.Steps)
			if hasConfiguredResults {
				resultFiles = listResultStems(song, job.Steps)
			}
		}

		var existing []FileEntry
		for _, f := range resultFiles {
			diskPath := f.Path
			if strings.HasPrefix(diskPath, "/api/files/") {
				diskPath = filepath.Join(outputDir, strings.TrimPrefix(diskPath, "/api/files/"))
			}
			if info, err := os.Stat(diskPath); err == nil && !info.IsDir() {
				existing = append(existing, f)
			}
		}
		// Only drop a done job if we know its result files and none of them are
		// still on disk. Jobs without recorded files are kept so the queue status
		// reflects all known jobs.
		checks[song] = fileCheck{existing: existing, remove: (len(resultFiles) > 0 || hasConfiguredResults) && len(existing) == 0}
	}
	s.jobsMu.RUnlock()

	s.jobsMu.Lock()
	for song, check := range checks {
		if job, ok := s.jobs[song]; ok && job.Status == "done" {
			job.Files = check.existing
			if check.remove {
				delete(s.jobs, song)
			}
		}
	}
	s.jobsMu.Unlock()

	// Step name mapping and ordering
	stepOrder := map[string]int{"vocal": 1, "demucs": 2, "rubberband": 3}

	s.jobsMu.RLock()
	defer s.jobsMu.RUnlock()

	var jobList []*JobState
	for _, j := range s.jobs {
		// Read the per-song pipeline_status.json so the UI can see the effective
		// device and GPU type for every job, not only the one in progress.
		st := readPipelineStatusForSong(outputDir, j.Song)

		// Expose the runtime step list written by the pipeline tracker.
		j.StepList = normalizeSteps(st.Steps, j.Status)

		// For the processing job, inject live step/progress/eta/elapsed from pipeline_status.json
		if j.Status == "processing" && st.Status != "" {
			j.StepName = capitalizeStep(st.Step)
			j.CurrentStep = stepOrder[st.Step]
			if j.CurrentStep == 0 {
				j.CurrentStep = 1
			}
			// Prefer the per-step progress field; fall back to the multi-step overall
			// progress reported by chained pipelines.
			liveProgress := st.Progress
			if liveProgress == 0 && st.OverallProgress > 0 {
				// multi-step mode reports overall_progress as a 0-100 integer, so
				// normalize it to the 0-1 fraction used by the rest of the handler.
				liveProgress = st.OverallProgress / 100.0
			}
			if liveProgress < 0 {
				liveProgress = 0
			}
			if liveProgress > 1 {
				liveProgress = 1
			}
		j.Progress = computeJobProgress(j.StepList, liveProgress, j.Status)
		// Only publish an ETA once the tracker has a real estimate. A value of
		// zero while the step is running means "not enough data yet"; omit the
		// field so the API does not advertise a fake "almost done" ETA.
		if st.ETA > 0 {
			eta := int(st.ETA)
			j.ETA = &eta
		} else {
			j.ETA = nil
		}
		j.Elapsed = int(st.Elapsed)
		// Ensure total_steps is at least current_step
		if j.TotalSteps < j.CurrentStep {
			j.TotalSteps = j.CurrentStep
		}
	} else if j.Status == "done" {
		j.Progress = 100
		zero := 0
		j.ETA = &zero
		j.Elapsed = 0
		j.StepName = "Completado"
		j.CurrentStep = j.TotalSteps
	} else if j.Status == "error" {
		j.FailureDetails = readFailureDiagnostics(outputDir, j.Song)
		zero := 0
		j.ETA = &zero
		j.Elapsed = 0
	} else {
		zero := 0
		j.ETA = &zero
		j.Elapsed = 0
	}
		j.Device = st.Device
		j.GPUType = st.GPUType
		j.RanOnCPU = strings.EqualFold(st.Device, "cpu")
		jobList = append(jobList, j)
	}
	sort.Slice(jobList, func(i, j int) bool {
		order := map[string]int{"processing": 0, "waiting": 1, "blocked_no_gpu": 2, "done": 3, "error": 4}
		if order[jobList[i].Status] != order[jobList[j].Status] {
			return order[jobList[i].Status] < order[jobList[j].Status]
		}
		return jobList[i].Index < jobList[j].Index
	})

	return jobList
}

// handleQueueStatus returns all jobs ordered by status priority.
// GET /api/queue/status
func (s *Server) handleQueueStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	jobList := s.collectQueueJobs()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"jobs":             jobList,
		"overall_progress": computeQueueProgress(jobList),
	})
}

// cancelCurrentJob stops the running pipeline subprocess and its whole process
// group. It must be called with s.jobsMu held. It first cancels the context,
// then kills the process group (so children such as python or sleep cannot keep
// stdout/stderr open and block cmd.Wait()), and finally falls back to killing
// the tracked PID alone in case Setpgid did not apply.
func (s *Server) cancelCurrentJob() {
	// Log the currently processing song before tearing the job down.
	for _, job := range s.jobs {
		if job.Status == "processing" {
			Log("backend", "info", "Cancelled job: "+job.Song)
			break
		}
	}

	if s.currentCancel != nil {
		s.currentCancel()
	}
	if s.currentPID != 0 {
		// Kill the whole process group so children (python, sleep) that hold
		// stdout/stderr descriptors cannot keep cmd.Wait() blocked after the
		// bash parent exits.
		killProcessGroup(-s.currentPID)
		// Fallback in case Setpgid wasn't applied.
		killProcess(s.currentPID)
		// Sweep any orphaned pipeline processes that survived the group kill.
		// Specific patterns avoid killing unrelated python processes such as
		// the backend itself.
		sweepOrphanPipelineProcesses()
	}
	s.currentCancel = nil
	s.currentCmd = nil
	s.currentPID = 0
}

// handleQueueClear cancels the current job and removes all jobs from the queue.
// DELETE /api/queue
func (s *Server) handleQueueClear(w http.ResponseWriter, r *http.Request) {
	s.jobsMu.Lock()

	s.cancelCurrentJob()

	// Clear all jobs
	s.jobs = make(map[string]*JobState)
	s.nextIndex = 0

	s.jobsMu.Unlock()
	s.resetQueueVRAMScan()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "cleared"})
}

// handleQueueRemoveSong removes a single queued job by song name. If that song
// is the one currently processing, its pipeline process is cancelled.
//
// By default no user files are deleted. When the request includes
// ?delete_files=1 the original input file (named by ?input=<basename>) and the
// output/{song} stems directory are removed too. A processing job is cancelled
// and waited on; if it does not stop in time the request fails with 409 and no
// file is touched.
// DELETE /api/queue/{song}
func (s *Server) handleQueueRemoveSong(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	song := r.PathValue("song")
	if song == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "missing song"})
		return
	}

	query := r.URL.Query()
	deleteFiles := query.Get("delete_files") == "1" || strings.EqualFold(query.Get("delete_files"), "true")
	inputName := query.Get("input")

	if deleteFiles {
		if _, err := safeDataSubPath("output", song); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid song name"})
			return
		}
		if inputName != "" {
			if _, err := safeDataSubPath("input", inputName); err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": "invalid input name"})
				return
			}
		}
	}

	s.jobsMu.Lock()
	job, ok := s.jobs[song]

	// Without delete_files a missing job is an error: the endpoint only removes
	// queued jobs. With delete_files the UI may list files from input/ that
	// never had a job, so the deletion is idempotent and must still clean disk.
	if !ok && !deleteFiles {
		s.jobsMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"error": "song not found in queue"})
		return
	}

	var done chan struct{}
	if ok && job.Status == "processing" {
		done = s.currentDone
		s.cancelCurrentJob()
	}

	if !deleteFiles {
		delete(s.jobs, song)
		s.jobsMu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "removed", "song": song})
		return
	}

	// The caller asked to delete files on disk: make sure the pipeline process
	// is really gone before touching its input/output. Cancelling is not enough
	// if the process is stuck, so wait for cmd.Wait to return (or time out).
	if ok && job.Status == "processing" {
		s.jobsMu.Unlock()
		if !waitForClose(done, queueDeleteWaitTimeout) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{
				"error": "el proceso no terminó a tiempo; no se borra nada",
			})
			return
		}
		s.jobsMu.Lock()
	}

	delete(s.jobs, song)
	s.jobsMu.Unlock()
	s.resetQueueVRAMScan()

	deleted := make([]string, 0, 2)
	missing := make([]string, 0, 2)

	deleteCandidate := func(subdir, name, kind string) error {
		path, err := safeDataSubPath(subdir, name)
		if err != nil {
			return err
		}
		files, bytes, existed, err := deletePathWithStats(path)
		if err != nil {
			return err
		}
		rel := subdir + "/" + name
		if !existed {
			missing = append(missing, rel)
			return nil
		}
		logDeletion(r, kind, rel, int64(files), bytes)
		deleted = append(deleted, rel)
		return nil
	}

	var deleteErr error
	if inputName != "" {
		if err := deleteCandidate("input", inputName, "queue-input"); err != nil {
			deleteErr = err
		}
	}
	if deleteErr == nil {
		if err := deleteCandidate("output", song, "queue-output"); err != nil {
			deleteErr = err
		}
	}

	w.Header().Set("Content-Type", "application/json")
	if deleteErr != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": deleteErr.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "removed",
		"song":    song,
		"deleted": deleted,
		"missing": missing,
	})
}

// handleQueueCancel cancels the currently running job and removes it from the queue.
// POST /api/queue/cancel
func (s *Server) handleQueueCancel(w http.ResponseWriter, r *http.Request) {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()

	s.cancelCurrentJob()

	// Remove all jobs — cancel means "stop everything and start fresh"
	s.jobs = make(map[string]*JobState)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "cancelled"})
}

// capitalizeStep returns a display-friendly step name.
func capitalizeStep(step string) string {
	switch step {
	case "vocal":
		return "Vocal"
	case "demucs":
		return "Demucs"
	case "rubberband":
		return "Pitch"
	default:
		return step
	}
}

// worker processes jobs sequentially from the queue.
// markJobBlockedNoGPU updates a job state to blocked_no_gpu with the given
// reason. It returns the reason so callers can log it consistently.
func markJobBlockedNoGPU(state *JobState, reason string) string {
	state.Status = "blocked_no_gpu"
	state.Error = reason
	state.BlockedReason = "insufficient_vram"
	if strings.Contains(reason, "driver") || strings.Contains(reason, "nvidia-smi") || strings.Contains(reason, "no se puede leer") {
		state.BlockedReason = "gpu_unreadable"
	}
	state.BlockedReasonMsg = reason
	state.Progress = 0
	return reason
}

// resetQueueVRAMScan clears the queue-wide VRAM validation state so the next
// queue starts with a fresh GPU reading.
func (s *Server) resetQueueVRAMScan() {
	s.queueVramMu.Lock()
	s.queueVramChecked = false
	s.queueVramMaxRequired = 0
	s.queueVramMu.Unlock()
}

// validateJobVRAM decides whether a job may run under the queue-wide VRAM
// contract. The first job of the queue triggers a single GPU scan that
// validates every waiting job at once. Subsequent jobs run without measuring
// unless their requirement exceeds the maximum already validated. The job
// state is updated directly when it is blocked.
//
// This function never holds jobsMu and queueVramMu at the same time, which
// prevents an ABBA deadlock with expireBlockedJobs.
func (s *Server) validateJobVRAM(job JobRequest) (proceed bool, blockedReason string) {
	if job.Config.ForceVRAM {
		return true, ""
	}

	required := jobVRAMRequirement(job)

	s.queueVramMu.Lock()
	checked := s.queueVramChecked
	maxRequired := s.queueVramMaxRequired
	s.queueVramMu.Unlock()
	if checked && required <= maxRequired {
		return true, ""
	}

	// We need a fresh GPU reading. This is the only call for the whole queue
	// when queueVramChecked is false, or the single additional call for a
	// more demanding new job.
	gpu := gpuInfoProvider()

	// Fast path for the current job when the queue has already been scanned.
	s.queueVramMu.Lock()
	if s.queueVramChecked {
		blocked, reason, req := checkJobVRAM(job, gpu)
		if blocked {
			s.queueVramMu.Unlock()
			s.jobsMu.Lock()
			if state, ok := s.jobs[job.Song]; ok {
				markJobBlockedNoGPU(state, reason)
			}
			s.jobsMu.Unlock()
			return false, reason
		}
		if req > s.queueVramMaxRequired {
			s.queueVramMaxRequired = req
		}
		s.queueVramMu.Unlock()
		return true, ""
	}

	if !gpu.OK {
		reason := "no se puede leer la VRAM del dispositivo; revisa el driver / nvidia-smi"
		if gpu.Error != "" {
			reason = gpu.Error
		}
		s.queueVramMu.Unlock()
		s.jobsMu.Lock()
		if state, ok := s.jobs[job.Song]; ok {
			markJobBlockedNoGPU(state, reason)
		}
		s.jobsMu.Unlock()
		return false, reason
	}

	// Initial scan: copy waiting jobs under jobsMu, compute and update the
	// queue-wide state under queueVramMu, then apply blocked markings under
	// jobsMu. The locks are never nested, preventing an ABBA deadlock with
	// expireBlockedJobs.
	s.queueVramMu.Unlock()

	type jobSnapshot struct {
		song    string
		request JobRequest
	}
	s.jobsMu.Lock()
	waiting := make([]jobSnapshot, 0, len(s.jobs))
	for _, state := range s.jobs {
		if state.Status == "waiting" {
			waiting = append(waiting, jobSnapshot{song: state.Song, request: state.Request})
		}
	}
	s.jobsMu.Unlock()

	s.queueVramMu.Lock()
	// Another goroutine may have scanned the queue while we copied; if so,
	// fall back to the single-job check without re-scanning.
	if s.queueVramChecked {
		s.queueVramMu.Unlock()
		blocked, reason, req := checkJobVRAM(job, gpu)
		if blocked {
			s.jobsMu.Lock()
			if state, ok := s.jobs[job.Song]; ok {
				markJobBlockedNoGPU(state, reason)
			}
			s.jobsMu.Unlock()
			return false, reason
		}
		s.queueVramMu.Lock()
		if req > s.queueVramMaxRequired {
			s.queueVramMaxRequired = req
		}
		s.queueVramMu.Unlock()
		return true, ""
	}

	maxReq := 0
	blockedSongs := make(map[string]string)
	for _, snap := range waiting {
		blocked, reason, req := checkJobVRAM(snap.request, gpu)
		if blocked {
			blockedSongs[snap.song] = reason
			continue
		}
		if req > maxReq {
			maxReq = req
		}
	}
	currentBlocked, currentReason, currentReq := checkJobVRAM(job, gpu)
	if currentBlocked {
		blockedSongs[job.Song] = currentReason
	} else if currentReq > maxReq {
		maxReq = currentReq
	}
	s.queueVramChecked = true
	s.queueVramMaxRequired = maxReq
	s.queueVramMu.Unlock()

	s.jobsMu.Lock()
	for song, reason := range blockedSongs {
		if state, ok := s.jobs[song]; ok && state.Status == "waiting" {
			markJobBlockedNoGPU(state, reason)
		}
	}
	s.jobsMu.Unlock()

	return !currentBlocked, currentReason
}

func (s *Server) worker() {
	for job := range s.jobQueue {
		s.jobsMu.Lock()
		state, ok := s.jobs[job.Song]
		if !ok {
			// Job was cleared/cancelled — skip this channel item entirely
			s.jobsMu.Unlock()
			continue
		}
		s.jobsMu.Unlock()

		// VRAM validation: one scan at the start of the queue, then pure
		// chaining. ForceVRAM skips the guard entirely. validateJobVRAM updates
		// the job state directly when it blocks.
		if !job.Config.ForceVRAM {
			proceed, reason := s.validateJobVRAM(job)
			if !proceed {
				Log("pipeline", "warn", fmt.Sprintf("Job blocked for %s: %s", job.Song, reason))
				continue
			}
		}

		s.jobsMu.Lock()
		state, ok = s.jobs[job.Song]
		if !ok {
			s.jobsMu.Unlock()
			continue
		}
		state.Status = "processing"
		s.jobsMu.Unlock()

		// Remove the per-song pipeline_status.json so no field from a previous job
		// bleeds into the new one. The pipeline will recreate it with a complete,
		// honest state as soon as it starts.
		statusPath := filepath.Join(mustSub("output"), job.Song, "pipeline_status.json")
		os.Remove(statusPath)
		os.Remove(statusPath + ".tmp")
		os.Remove(statusPath + ".tracker.json")
		os.Remove(statusPath + ".tracker.json.tmp")

		// Handle multi-step pipeline chaining
		steps := job.Steps
		if len(steps) > 1 {
			// Multi-step chaining: execute each step sequentially
			s.runMultiStepPipeline(job, steps, state)
		} else {
			// Single step (or old format): execute once
			s.runSinglePipeline(job, state)
		}

		// Clean up stale DAW temporary files after the job finishes. The song
		// whose job just ended is no longer active, but its fresh files are
		// protected by the minimum-age check; active jobs for other songs are
		// skipped entirely.
		s.autoCleanTmpFiles("job-finish")
	}
}

// stepModelName returns the model name to use for VRAM estimation for a
// pipeline step. It mirrors the default model selection in buildStepPipelineArgs.
func stepModelName(step cli.PipelineStep) string {
	if step.Type == "demucs" {
		if step.Model != "" {
			return step.Model
		}
		return "htdemucs_ft"
	}
	if step.Model != "" {
		return step.Model
	}
	return "BS_Roformer_Viperx"
}

// audioDurationSeconds returns the audio duration in seconds for the given
// input path, or 0 if it cannot be determined. It is a best-effort helper for
// VRAM estimation so short songs are not rejected with a peak calibrated for
// long audio.
func audioDurationSeconds(inputPath string) int {
	if inputPath == "" {
		return 0
	}
	d, err := detectDuration(inputPath)
	if err != nil {
		return 0
	}
	sec := int(math.Round(d))
	if sec < 1 {
		sec = 1
	}
	return sec
}

// oomRetryDelay is the short wait between an OOM-detected launch failure and
// the single retry allowed before giving up.
const oomRetryDelay = 500 * time.Millisecond

// oomSignalPhrases are matched (case-insensitively) against a failed launch
// output to detect a CUDA out-of-memory condition even when the process
// started but was killed immediately.
var oomSignalPhrases = []string{
	"cuda out of memory",
	"out of memory",
	"oom",
	"cudamalloc",
	"cannot allocate memory",
}

// isOOMError reports whether an error or its output indicates that the launch
// failed because the GPU ran out of memory.
func isOOMError(err error, output string) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.ENOMEM) {
		return true
	}
	lowerOut := strings.ToLower(output)
	for _, phrase := range oomSignalPhrases {
		if strings.Contains(lowerOut, phrase) {
			return true
		}
	}
	lowerErr := strings.ToLower(err.Error())
	for _, phrase := range oomSignalPhrases {
		if strings.Contains(lowerErr, phrase) {
			return true
		}
	}
	return false
}

// vramConfigForStep builds a VRAMConfig for a multi-step pipeline step.
func vramConfigForStep(step cli.PipelineStep, inputPath string) VRAMConfig {
	step.Model = resolveModelAlias(step.Model)
	cfg := readModelConfigFromYaml(step.Model)
	base := VRAMConfig{
		SegmentSize: cfg.SegmentSize,
		ChunkSize:   cfg.ChunkSize,
		BatchSize:   cfg.BatchSize,
		NumOverlap:  cfg.NumOverlap,
		Shifts:      cfg.Shifts,
		Jobs:        cfg.Jobs,
		Duration:    audioDurationSeconds(inputPath),
	}
	if step.Type == "demucs" && isDemucsModel(stepModelName(step)) {
		seg := int(roundDemucsSegment(cfg.Segment))
		if seg <= 0 {
			seg = 7
		}
		base.DemucsSegment = seg
		return base
	}
	return base
}

// vramConfigForModel builds a VRAMConfig for the legacy single-step path
// from the effective model name. All inference flags come from the saved
// model configuration (Ajustes → Modelos); the request cannot override them.
func vramConfigForModel(modelName, stepType string, inputPath string) VRAMConfig {
	modelName = resolveModelAlias(modelName)
	cfg := readModelConfigFromYaml(modelName)
	base := VRAMConfig{
		SegmentSize: cfg.SegmentSize,
		ChunkSize:   cfg.ChunkSize,
		BatchSize:   cfg.BatchSize,
		NumOverlap:  cfg.NumOverlap,
		Shifts:      cfg.Shifts,
		Jobs:        cfg.Jobs,
		Duration:    audioDurationSeconds(inputPath),
	}
	if stepType == "demucs" {
		seg := int(roundDemucsSegment(cfg.Segment))
		if seg <= 0 {
			seg = 7
		}
		base.DemucsSegment = seg
		return base
	}
	return base
}

// stepTypeForSinglePipeline guesses the step type for a legacy single-step job
// from the request fields. It defaults to "vocal" when nothing is conclusive.
func stepTypeForSinglePipeline(job JobRequest) string {
	if len(job.Steps) == 1 {
		return job.Steps[0].Type
	}
	if job.Config.VocalModel != "" {
		return "vocal"
	}
	if job.Config.StemModel != "" || job.Config.DemucsModel != "" {
		return "demucs"
	}
	return "vocal"
}

// jobVRAMRequirement returns the peak VRAM requirement in MiB for a job,
// accounting for all enabled steps. Because steps run sequentially, the peak
// is the maximum requirement across steps, not the sum.
func jobVRAMRequirement(job JobRequest) int {
	device := deviceFromArgs(job.Args)
	if len(job.Steps) > 1 {
		maxReq := 0
		for _, step := range job.Steps {
			if !step.Enabled {
				continue
			}
			modelName := stepModelName(step)
			vramCfg := vramConfigForStep(step, job.Config.Input)
			_, required, _, _ := checkVramHeadroom(0, 0, modelName, deriveRealStepType(step), device, vramCfg, step.Model)
			if required > maxReq {
				maxReq = required
			}
		}
		return maxReq
	}

	// Single-step (or legacy) path.
	stepType := stepTypeForSinglePipeline(job)
	if len(job.Steps) == 1 {
		stepType = deriveRealStepType(job.Steps[0])
	}
	modelName := job.Config.VocalModel
	if modelName == "" {
		modelName = job.Config.StemModel
	}
	if modelName == "" {
		modelName = job.Config.DemucsModel
	}
	if modelName == "" && len(job.Steps) == 1 {
		modelName = stepModelName(job.Steps[0])
	}
	if modelName == "" && job.Config.Preset != "" {
		modelName = job.Config.Preset
	}
	if modelName == "" {
		modelName = "unknown"
	}
	vramCfg := vramConfigForModel(modelName, stepType, job.Config.Input)
	_, required, _, _ := checkVramHeadroom(0, 0, modelName, stepType, device, vramCfg, modelName)
	return required
}

// checkJobVRAM checks a single job against the provided GPU reading. It returns
// blocked, the human-readable reason and the peak requirement in MiB.
func checkJobVRAM(job JobRequest, gpu GPUInfoResponse) (bool, string, int) {
	if !gpu.OK {
		reason := "no se puede leer la VRAM del dispositivo; revisa el driver / nvidia-smi"
		if gpu.Error != "" {
			reason = gpu.Error
		}
		return true, reason, 0
	}

	device := deviceFromArgs(job.Args)
	if len(job.Steps) > 1 {
		maxReq := 0
		for _, step := range job.Steps {
			if !step.Enabled {
				continue
			}
			modelName := stepModelName(step)
			vramCfg := vramConfigForStep(step, job.Config.Input)
			ok, required, reason, _ := checkVramHeadroom(gpu.VRAMFreeMB, gpu.VRAMTotalMB, modelName, deriveRealStepType(step), device, vramCfg, step.Model)
			if required > maxReq {
				maxReq = required
			}
			if !ok {
				return true, reason, maxReq
			}
		}
		return false, "", maxReq
	}

	stepType := stepTypeForSinglePipeline(job)
	if len(job.Steps) == 1 {
		stepType = deriveRealStepType(job.Steps[0])
	}
	modelName := job.Config.VocalModel
	if modelName == "" {
		modelName = job.Config.StemModel
	}
	if modelName == "" {
		modelName = job.Config.DemucsModel
	}
	if modelName == "" && len(job.Steps) == 1 {
		modelName = stepModelName(job.Steps[0])
	}
	if modelName == "" && job.Config.Preset != "" {
		modelName = job.Config.Preset
	}
	if modelName == "" {
		modelName = "unknown"
	}
	vramCfg := vramConfigForModel(modelName, stepType, job.Config.Input)
	ok, required, reason, _ := checkVramHeadroom(gpu.VRAMFreeMB, gpu.VRAMTotalMB, modelName, stepType, device, vramCfg, modelName)
	return !ok, reason, required
}

// compactFlags returns a concise, single-space-separated representation of the
// pipeline arguments, omitting the output directory, the input file and the
// --no-clean flag so the result is suitable for logs and UI status.
//
// When a model flag (--vocal-model, --stem-model or --demucs-model) appears
// more than once, only one occurrence is kept and the
// shortest value is preferred (typically the model name rather than its
// resolved directory path).
func compactFlags(args []string) string {
	modelFlags := map[string]string{
		"--vocal-model":  "",
		"--stem-model":   "",
		"--demucs-model": "",
	}

	// First pass: for repeated model flags keep the shortest value (name over path).
	for i, a := range args {
		if _, ok := modelFlags[a]; ok && i+1 < len(args) {
			val := args[i+1]
			if existing := modelFlags[a]; existing == "" || len(val) < len(existing) {
				modelFlags[a] = val
			}
		}
	}

	var parts []string
	skip := false
	seenModel := map[string]bool{}
	for i, a := range args {
		if skip {
			skip = false
			continue
		}
		if a == "--output" {
			skip = true
			continue
		}
		if a == "--no-clean" {
			continue
		}
		// The input file is the last positional argument; skip it.
		if i == len(args)-1 && !strings.HasPrefix(a, "--") {
			continue
		}
		if _, ok := modelFlags[a]; ok {
			if seenModel[a] {
				skip = true
				continue
			}
			seenModel[a] = true
			val := modelFlags[a]
			if val == "" {
				skip = true
				continue
			}
			parts = append(parts, a, val)
			skip = true
			continue
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// deviceFromArgs returns the device declared by a --device flag in an already
// built argument list. It is used after buildPipelineArgs so the worker can
// report the effective device without exposing a request-level override.
func deviceFromArgs(args []string) string {
	for i, a := range args {
		if a == "--device" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return "cuda"
}

// resolvePipelineScript returns the path to the pipeline.sh entrypoint.
// Production images use /app/pipeline.sh. For local development (go run from
// the repo) we fall back to a pipeline.sh found in the current working tree.
func resolvePipelineScript() string {
	if path := os.Getenv("ONDA_PIPELINE_SCRIPT"); path != "" {
		return path
	}
	if _, err := os.Stat("/app/pipeline.sh"); err == nil {
		return "/app/pipeline.sh"
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "/app/pipeline.sh"
	}
	for dir := cwd; dir != "/" && dir != "."; dir = filepath.Dir(dir) {
		candidate := filepath.Join(dir, "pipeline.sh")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return "/app/pipeline.sh"
}

// buildPipelineEnv returns the environment slice for a pipeline subprocess.
// It starts with the current process environment, forces PYTHONUNBUFFERED, and
// forwards the cache/config variables that the pipeline needs. The extra slice
// is appended last so callers can override or add step-specific variables.
func buildPipelineEnv(extra []string) []string {
	env := append([]string(nil), os.Environ()...)
	env = append(env, "PYTHONUNBUFFERED=1")
	if cfgDir := configDir(); cfgDir != "" {
		env = append(env, fmt.Sprintf("ONDA_CONFIG_DIR=%s", cfgDir))
	}
	for _, key := range []string{"HF_HOME", "TORCH_HOME", "NUMBA_CACHE_DIR", "XDG_CACHE_HOME"} {
		if v := os.Getenv(key); v != "" {
			env = append(env, fmt.Sprintf("%s=%s", key, v))
		}
	}
	if len(extra) > 0 {
		env = append(env, extra...)
	}
	return env
}

// runPipelineWithVRAMSampler waits for an already-started pipeline process,
// samples VRAM during its lifetime and reports success/failure to the sampler.
// startErr is the error returned by cmd.Start(); when it is non-nil the helper
// returns it immediately without sampling. The caller is responsible for
// creating cmd, passing its context, setting server-wide process tracking and
// cancelling the pipeline context after this helper returns.
func runPipelineWithVRAMSampler(ctx context.Context, cmd *exec.Cmd, startErr error, modelName, device string, cfg VRAMConfig) error {
	samplerCtx, samplerCancel := context.WithCancel(context.Background())
	defer samplerCancel()

	var successCh chan bool
	if startErr == nil {
		successCh = make(chan bool, 1)
		go func() {
			recordMeasuredVRAMPeak(samplerCtx, modelName, device, cfg, successCh)
		}()
	}

	var err error
	if startErr != nil {
		err = startErr
	} else {
		err = waitCmdResult(ctx, cmd)
	}

	stepSucceeded := err == nil
	samplerCancel()
	if successCh != nil {
		select {
		case successCh <- stepSucceeded:
		case <-time.After(2 * time.Second):
		}
	}
	return err
}

// runSinglePipeline executes a single pipeline.sh invocation.
func (s *Server) runSinglePipeline(job JobRequest, state *JobState) {
	stepType := stepTypeForSinglePipeline(job)
	if len(job.Steps) == 1 {
		stepType = deriveRealStepType(job.Steps[0])
	}
	modelName := job.Config.VocalModel
	if modelName == "" {
		modelName = job.Config.StemModel
	}
	if modelName == "" {
		modelName = job.Config.DemucsModel
	}
	if modelName == "" && len(job.Steps) == 1 {
		// When the job came from a single-step preset, the real model lives in
		// the step definition (not in the request fields or the preset name).
		modelName = stepModelName(job.Steps[0])
	}
	if modelName == "" && job.Config.Preset != "" {
		// Fall back to the preset name so the user sees something useful
		// (e.g. "insufficient VRAM: model \"fast\" needs ...") instead of
		// the generic "unknown" placeholder.
		modelName = job.Config.Preset
	}
	if modelName == "" {
		modelName = "unknown"
	}
	vramCfg := vramConfigForModel(modelName, stepType, job.Config.Input)
	device := deviceFromArgs(job.Args)

	stepName := "pipeline"
	if len(job.Steps) == 1 {
		stepName = stepDisplayName(job.Steps[0])
	}

	songDir := filepath.Join(mustSub("output"), job.Song)
	_ = cleanupOldFailedDirs(songDir, maxFailedDiagnosticsDirs, "")

	// RAM headroom is informational only; the VRAM guard is handled once for
	// the whole queue by the worker before chaining jobs.
	if !job.Config.ForceRAM {
		if _, availableMB, ok := hostMemoryProvider(); ok {
			if ok, _, reason := checkRamHeadroom(availableMB, modelName, stepType); !ok {
				Log("pipeline", "warn", fmt.Sprintf("Job %s: %s", job.Song, reason))
			}
		}
	}

	if state.TotalSteps < 1 {
		state.TotalSteps = 1
	}
	state.CurrentStep = 1
	state.StepName = stepName
	state.Device = device
	state.CurrentModel = modelName

	var err error
	var output []byte
	for attempt := 0; attempt < 2; attempt++ {
		ctx, cancel := context.WithCancel(context.Background())
		script := resolvePipelineScript()
		pipelineArgs := job.Args
		// Tests may pass an explicit fake script as the first argument.
		if len(job.Args) > 0 && strings.HasSuffix(job.Args[0], ".sh") {
			if info, infoErr := os.Stat(job.Args[0]); infoErr == nil && !info.IsDir() {
				script = job.Args[0]
				pipelineArgs = job.Args[1:]
			}
		}
		args := append([]string{script}, pipelineArgs...)
		state.CurrentFlags = compactFlags(pipelineArgs)
		Log("pipeline", "info", fmt.Sprintf("Step %d/%d start: step=%s model=%s flags=\"%s\"", state.CurrentStep, state.TotalSteps, stepName, state.CurrentModel, state.CurrentFlags))

		cmd := exec.CommandContext(ctx, "bash", args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Env = buildPipelineEnv(job.Env)

		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out

		done := make(chan struct{})
		s.jobsMu.Lock()
		s.currentCancel = cancel
		s.currentCmd = cmd
		s.currentDone = done
		var startErr error
		if sErr := cmd.Start(); sErr != nil {
			startErr = sErr
		} else {
			s.currentPID = cmd.Process.Pid
		}
		s.jobsMu.Unlock()

		err = runPipelineWithVRAMSampler(ctx, cmd, startErr, modelName, device, vramCfg)

		s.jobsMu.Lock()
		s.currentCancel = nil
		s.currentCmd = nil
		s.currentPID = 0
		s.currentDone = nil
		s.jobsMu.Unlock()
		close(done)
		cancel()

		output = out.Bytes()
		// Log all pipeline output to ring buffer with distinct timestamps
		logPipelineOutput(string(output))

		if err == nil {
			break
		}
		if attempt == 0 && isOOMError(err, string(output)) {
			Log("pipeline", "warn", fmt.Sprintf("Launch failed with OOM for %s, retrying once", job.Song))
			time.Sleep(oomRetryDelay)
			continue
		}
		break
	}

	duration := time.Since(state.StartedAt)
	exitCode, signalName, _ := extractExitInfo(err)

	s.jobsMu.Lock()
	if state, ok := s.jobs[job.Song]; ok {
		if err != nil {
			state.Status = "error"
			state.CurrentModel = ""
			state.CurrentFlags = ""
			errMsg := strings.TrimSpace(string(output))
			if errMsg == "" {
				errMsg = err.Error()
				if errMsg == "" {
					errMsg = "pipeline failed"
				}
			}
			tail := tailOutput(errMsg, 40, 8192)
			state.Error = tail
			statusPath := filepath.Join(songDir, "pipeline_status.json")
			writePipelineStatusFailed(statusPath, stepName, exitCode, signalName)
			_ = cleanupOldFailedDirs(songDir, maxFailedDiagnosticsDirs, stepName)
			logMsg := fmt.Sprintf("Pipeline failed for %s (step=%s, exit=%d, signal=%s, duration=%.1fs): %s",
				job.Song, stepName, exitCode, signalName, duration.Seconds(), tail)
			Log("pipeline", "error", logMsg)
		} else {
			state.Status = "done"
			state.Files = listResultStems(job.Song, job.Steps)
			state.CurrentModel = ""
			state.CurrentFlags = ""
			Log("pipeline", "success", fmt.Sprintf("Pipeline completed: %s (%d stems, duration=%.1fs)", job.Song, len(state.Files), duration.Seconds()))
		}
	}
	s.jobsMu.Unlock()
}

// runMultiStepPipeline executes multiple pipeline.sh invocations, one per step,
// chaining outputs from each step to the next.
func (s *Server) runMultiStepPipeline(job JobRequest, steps []cli.PipelineStep, state *JobState) {
	song := job.Song
	outputDir := filepath.Join(mustSub("output"), song)
	containerOutput := outputDir

	// Ensure output directory exists
	os.MkdirAll(outputDir, 0o755)
	_ = cleanupOldFailedDirs(outputDir, maxFailedDiagnosticsDirs, "")

	currentInput := job.Config.Input
	allStems := make([]FileEntry, 0)
	device := deviceFromArgs(job.Args)

	// Build stable step metadata so each separate pipeline.sh invocation knows
	// its position in the full chain and preserves completed steps.
	stepIDs := make([]string, len(steps))
	stepNames := make([]string, len(steps))
	for i, s := range steps {
		id := s.ID
		if id == "" {
			id = s.Type
		}
		stepIDs[i] = id
		stepNames[i] = stepDisplayName(s)
	}

	for i, step := range steps {
		if !step.Enabled {
			Log("pipeline", "info", fmt.Sprintf("Step %d/%d (%s) disabled, skipping", i+1, len(steps), step.ID))
			continue
		}

		// Resource headroom checks before launching this step.
		// VRAM is validated once for the whole queue by the worker; only RAM
		// is checked here as an informational guard.
		modelName := stepModelName(step)
		vramCfg := vramConfigForStep(step, job.Config.Input)
		if !job.Config.ForceRAM {
			if _, availableMB, ok := hostMemoryProvider(); ok {
				if ok, _, reason := checkRamHeadroom(availableMB, modelName, deriveRealStepType(step)); !ok {
					Log("pipeline", "warn", fmt.Sprintf("Job %s at step %d: %s", job.Song, i+1, reason))
				}
			}
		}

		// Build args for this specific step
		stepArgs, stepEnv, stepErr := buildStepPipelineArgs(step, currentInput, containerOutput, device)
		if stepErr != nil {
			s.jobsMu.Lock()
			if state, ok := s.jobs[job.Song]; ok {
				state.Status = "error"
				state.Error = stepErr.Error()
				Log("pipeline", "error", fmt.Sprintf("Step %d/%d failed for %s: %v", i+1, len(steps), job.Song, stepErr))
			}
			s.jobsMu.Unlock()
			return
		}
		stepArgs = append(stepArgs, "--output", containerOutput)

		// For steps after the first, add --no-clean to preserve previous outputs
		if i > 0 {
			stepArgs = append(stepArgs, "--no-clean")
		}

		stepArgs = append(stepArgs, currentInput)

		// Update job state with the effective model/flags for this step.
		if state.TotalSteps < len(steps) {
			state.TotalSteps = len(steps)
		}
		state.CurrentStep = i + 1
		state.StepName = stepDisplayName(step)
		state.Device = device
		state.CurrentModel = modelName

		var execErr error
		var output []byte
		for attempt := 0; attempt < 2; attempt++ {
			ctx, cancel := context.WithCancel(context.Background())
			script := resolvePipelineScript()
			// Tests may pass an explicit fake script as the first argument.
			if len(job.Args) > 0 && strings.HasSuffix(job.Args[0], ".sh") {
				if info, infoErr := os.Stat(job.Args[0]); infoErr == nil && !info.IsDir() {
					script = job.Args[0]
				}
			}
			pipelineArgs := append([]string{script}, stepArgs...)
			state.CurrentFlags = compactFlags(stepArgs)
			Log("pipeline", "info", fmt.Sprintf("Step %d/%d start: step=%s model=%s flags=\"%s\"", state.CurrentStep, state.TotalSteps, state.StepName, state.CurrentModel, state.CurrentFlags))

			cmd := exec.CommandContext(ctx, "bash", pipelineArgs...)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			cmd.Env = buildPipelineEnv(append(stepEnv,
				fmt.Sprintf("ONDA_STEP_IDS=%s", strings.Join(stepIDs, ",")),
				fmt.Sprintf("ONDA_STEP_NAMES=%s", strings.Join(stepNames, ",")),
				fmt.Sprintf("ONDA_CURRENT_STEP_INDEX=%d", i),
				fmt.Sprintf("ONDA_TOTAL_STEPS=%d", len(steps)),
			))

			var out bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &out

			done := make(chan struct{})
			s.jobsMu.Lock()
			s.currentCancel = cancel
			s.currentCmd = cmd
			s.currentDone = done
			var startErr error
			if sErr := cmd.Start(); sErr != nil {
				startErr = sErr
			} else {
				s.currentPID = cmd.Process.Pid
			}
			s.jobsMu.Unlock()

			execErr = runPipelineWithVRAMSampler(ctx, cmd, startErr, modelName, device, vramCfg)

			s.jobsMu.Lock()
			s.currentCancel = nil
			s.currentCmd = nil
			s.currentPID = 0
			s.currentDone = nil
			s.jobsMu.Unlock()
			close(done)
			cancel()

			output = out.Bytes()
			// Log pipeline output
			logPipelineOutput(string(output))

			if execErr == nil {
				break
			}
			if attempt == 0 && isOOMError(execErr, string(output)) {
				Log("pipeline", "warn", fmt.Sprintf("Launch failed with OOM for %s at step %d, retrying once", job.Song, i+1))
				time.Sleep(oomRetryDelay)
				continue
			}
			break
		}

		// Check for errors
		if execErr != nil {
			duration := time.Since(state.StartedAt)
			exitCode, signalName, _ := extractExitInfo(execErr)
			errMsg := strings.TrimSpace(string(output))
			if errMsg == "" {
				errMsg = execErr.Error()
			}
			tail := tailOutput(errMsg, 40, 8192)
			statusPath := filepath.Join(outputDir, "pipeline_status.json")
			writePipelineStatusFailed(statusPath, step.ID, exitCode, signalName)
			_ = cleanupOldFailedDirs(outputDir, maxFailedDiagnosticsDirs, step.ID)
			s.jobsMu.Lock()
			if state, ok := s.jobs[job.Song]; ok {
				state.Status = "error"
				state.CurrentModel = ""
				state.CurrentFlags = ""
				state.Error = fmt.Sprintf("Step %d (%s) failed (exit=%d, signal=%s): %s", i+1, step.ID, exitCode, signalName, tail)
				Log("pipeline", "error", fmt.Sprintf("Pipeline step %d/%d failed for %s (exit=%d, signal=%s, duration=%.1fs): %s",
					i+1, len(steps), job.Song, exitCode, signalName, duration.Seconds(), tail))
			}
			s.jobsMu.Unlock()
			return
		}

		// After step completes, find output stems for chaining to next step
		if i < len(steps)-1 {
			// Look for the routed stem to use as input for the next step
			routedInput := findChainedInput(outputDir, step)
			if routedInput != "" {
				// With a single data root the host path is already the path the
				// pipeline uses, so chain it unchanged.
				currentInput = routedInput
				Log("pipeline", "info", fmt.Sprintf("Chaining: step %d output → input for step %d: %s", i+1, i+2, currentInput))
			} else {
				// Fallback: if no routed stem found, use the original input
				Log("pipeline", "warn", fmt.Sprintf("No routed stem found for step %d, using original input", i+1))
				currentInput = job.Config.Input
			}
		}

		// Collect stems from this step
		stepStems := listStems(song)
		for _, f := range stepStems {
			// Only add if not already in the list
			found := false
			for _, existing := range allStems {
				if existing.Name == f.Name {
					found = true
					break
				}
			}
			if !found {
				allStems = append(allStems, f)
			}
		}
	}

	// Clean up intermediate / discarded stems so the final result contains only
	// stems explicitly routed to the result target.
	cleanupIntermediateStems(outputDir, steps)

	// Finalize: mark job as done
	s.jobsMu.Lock()
	if state, ok := s.jobs[job.Song]; ok {
		state.Status = "done"
		state.Files = listResultStems(song, steps)
		state.CurrentStep = len(steps)
		state.CurrentModel = ""
		state.CurrentFlags = ""
		Log("pipeline", "success", fmt.Sprintf("Pipeline completed: %s (%d stems, %d steps)", job.Song, len(state.Files), len(steps)))
	}
	s.jobsMu.Unlock()
}

// cleanupIntermediateStems removes audio files from the output directory that
// are not part of the final result set (intermediate or discarded stems).
// After a successful multi-step pipeline, only stems explicitly marked
// StemSave with Target="result" remain.
func cleanupIntermediateStems(outputDir string, steps []cli.PipelineStep) {
	finalNames := make(map[string]struct{})
	for _, step := range steps {
		for stem, route := range step.Stems {
			if route.Action == cli.StemSave && route.Target == "result" {
				finalNames[stem] = struct{}{}
			}
		}
	}

	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".wav" && ext != ".flac" && ext != ".mp3" && ext != ".m4a" &&
			ext != ".ogg" && ext != ".aac" && ext != ".wma" {
			continue
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if _, ok := finalNames[base]; ok {
			continue
		}
		path := filepath.Join(outputDir, name)
		if err := os.Remove(path); err != nil {
			Log("pipeline", "warn", fmt.Sprintf("Failed to remove intermediate stem %s: %v", path, err))
		} else {
			Log("pipeline", "info", fmt.Sprintf("Removed intermediate stem: %s", path))
		}
	}
}

// stepTypeDisplay returns a human-readable name for a step type.
func stepTypeDisplay(stepType string) string {
	switch stepType {
	case "vocal":
		return "Vocal"
	case "demucs":
		return "Demucs"
	default:
		return stepType
	}
}

// isPolarformerModel reports whether a model name/path refers to a BS
// PolarFormer ONNX model. It checks the name and inspects any YAML/JSON config
// for the canonical ``model.use_pope: true`` flag.
func isPolarformerModel(name string) bool {
	if name == "" {
		return false
	}
	lower := strings.ToLower(name)
	if strings.Contains(lower, "polarformer") {
		return true
	}

	modelDir := resolveModelDir(name)
	if modelDir == "" || modelDir == name {
		return false
	}
	entries, err := os.ReadDir(modelDir)
	if err != nil {
		return false
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fn := strings.ToLower(entry.Name())
		if strings.HasSuffix(fn, ".onnx") && strings.Contains(fn, "polarformer") {
			return true
		}
		if strings.HasSuffix(fn, ".yaml") || strings.HasSuffix(fn, ".yml") || strings.HasSuffix(fn, ".json") {
			data, err := os.ReadFile(filepath.Join(modelDir, entry.Name()))
			if err != nil {
				continue
			}
			var cfg map[string]interface{}
			if strings.HasSuffix(fn, ".json") {
				if err := json.Unmarshal(data, &cfg); err != nil {
					continue
				}
			} else {
				if err := yaml.Unmarshal(data, &cfg); err != nil {
					continue
				}
			}
			if model, ok := cfg["model"].(map[string]interface{}); ok {
				if v, ok := model["use_pope"].(bool); ok && v {
					return true
				}
			}
		}
	}

	return false
}

// deriveRealStepType returns the actual model family for a pipeline step,
// ignoring the preset's declared step type. This prevents a preset saved as
// "demucs" from being reported as Demucs when the model is really a RoFormer,
// MDX, SCNet, etc.
func deriveRealStepType(step cli.PipelineStep) string {
	model := resolveModelAlias(step.Model)
	switch step.Type {
	case "demucs", "vocal":
		if isDemucsModel(model) {
			return "demucs"
		}
		if isMdxModel(model) {
			return "mdx"
		}
		if isScnetModel(model) {
			return "scnet"
		}
		if isPolarformerModel(model) {
			return "polarformer"
		}
		if isOnnxModel(model) {
			return "mdxnet"
		}
		return "roformer"
	case "rubberband":
		return "rubberband"
	default:
		return step.Type
	}
}

// stepDisplayName returns a human-readable step name that includes the real
// model family and model name, e.g. "Voz (BS_Roformer_SW_6stem)".
func stepDisplayName(step cli.PipelineStep) string {
	realType := deriveRealStepType(step)
	model := step.Model
	if model == "" {
		switch realType {
		case "demucs":
			model = "htdemucs_ft"
		case "rubberband":
			return "Rubberband"
		default:
			model = "BS_Roformer_Viperx"
		}
	}
	switch realType {
	case "roformer", "vocal":
		return fmt.Sprintf("Voz (%s)", model)
	case "demucs":
		return fmt.Sprintf("Demucs (%s)", model)
	case "mdx":
		return fmt.Sprintf("MDX-C (%s)", model)
	case "mdxnet":
		return fmt.Sprintf("MDXNet (%s)", model)
	case "scnet":
		return fmt.Sprintf("SCNet (%s)", model)
	case "polarformer":
		return fmt.Sprintf("PolarFormer (%s)", model)
	case "rubberband":
		return "Rubberband"
	default:
		return fmt.Sprintf("%s (%s)", realType, model)
	}
}

// findChainedInput looks for a stem file from the previous step that should be
// used as input to the next step. It looks for stems routed with StemRoute action.
//
// The result is deterministic: instrumental/no_vocals stems and explicit
// step-routing targets are preferred over other routed stems, so multi-step
// pipelines such as "Separador Completo" always chain the correct file.
func findChainedInput(outputDir string, step cli.PipelineStep) string {
	// Collect routed stems so we can order them deterministically.
	type routedStem struct {
		stem   string
		target string
	}
	var routed []routedStem
	for stem, route := range step.Stems {
		if route.Action == cli.ActionRoute {
			routed = append(routed, routedStem{stem: stem, target: route.Target})
		}
	}

	// Sort: prefer stems whose name contains "instrumental" or "no_vocals",
	// then routes with an explicit step: target.
	sort.SliceStable(routed, func(i, j int) bool {
		iInst := isInterstemName(routed[i].stem)
		jInst := isInterstemName(routed[j].stem)
		if iInst != jInst {
			return iInst
		}
		iStep := strings.HasPrefix(routed[i].target, "step:")
		jStep := strings.HasPrefix(routed[j].target, "step:")
		if iStep != jStep {
			return iStep
		}
		return routed[i].stem < routed[j].stem
	})

	for _, r := range routed {
		pattern := filepath.Join(outputDir, "*"+r.stem+"*")
		matches, _ := filepath.Glob(pattern)
		if len(matches) > 0 {
			return pickInterstem(matches)
		}
	}

	// Fallback: find any .wav file that looks like an inter-step stem
	// e.g., instrumental.wav (the conventional name)
	patterns := []string{
		filepath.Join(outputDir, "*instrumental*"),
		filepath.Join(outputDir, "*no_vocals*"),
	}
	for _, pattern := range patterns {
		matches, _ := filepath.Glob(pattern)
		if len(matches) > 0 {
			return pickInterstem(matches)
		}
	}

	return ""
}

// isInterstemName reports whether a stem name corresponds to an instrumental
// inter-step stem used for chaining.
func isInterstemName(stem string) bool {
	l := strings.ToLower(stem)
	return strings.Contains(l, "instrumental") || strings.Contains(l, "no_vocals")
}

// pickInterstem chooses the best file from a set of glob matches for chaining,
// preferring names that contain "instrumental" or "no_vocals".
func pickInterstem(matches []string) string {
	if len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	for _, m := range matches {
		if isInterstemName(filepath.Base(m)) {
			return m
		}
	}
	return matches[0]
}


var (
	// progressLineRe matches progress-bar frames (e.g. tqdm, demucs) so that
	// consecutive repetitive frames can be collapsed into a single log line.
	progressLineRe = regexp.MustCompile(`\d+\s*%.*[|▌░█▓▒=\-#>]|[|▌░█▓▒=\-#>].*\d+\s*%`)
	// pipelineErrorRe matches lines that look like errors or failures.
	pipelineErrorRe = regexp.MustCompile(`(?i)\b(error|failed|fatal|traceback)\b|❌`)
)

// tailOutput returns the last maxLines of output, limited to roughly maxBytes.
// It is used to capture the trailing context when a pipeline step fails so the
// log shows what happened right before the exit instead of the very beginning.
func tailOutput(output string, maxLines, maxBytes int) string {
	if maxLines <= 0 {
		maxLines = 40
	}
	if maxBytes <= 0 {
		maxBytes = 8192
	}
	lines := strings.Split(output, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	trimmed := strings.TrimSpace(strings.Join(lines, "\n"))
	if len(trimmed) > maxBytes {
		trimmed = trimmed[len(trimmed)-maxBytes:]
		if idx := strings.Index(trimmed, "\n"); idx > 0 {
			trimmed = trimmed[idx+1:]
		}
	}
	return trimmed
}

// extractExitInfo returns the exit code and signal name from a process wait
// error. If the error does not represent a process exit it returns ok=false.
func extractExitInfo(err error) (exitCode int, signalName string, ok bool) {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return 0, "", false
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok {
		return exitErr.ExitCode(), "", true
	}
	if status.Signaled() {
		return 128 + int(status.Signal()), status.Signal().String(), true
	}
	return status.ExitStatus(), "", true
}

// writePipelineStatusFailed writes an honest failed status to
// output/pipeline_status.json when a step exits or is killed. This prevents
// the UI from showing a stale "running" state after a crash.
func writePipelineStatusFailed(statusPath, step string, exitCode int, signalName string) {
	type failedStatus struct {
		Status   string `json:"status"`
		Step     string `json:"step"`
		ExitCode int    `json:"exit_code"`
		Signal   string `json:"signal,omitempty"`
	}
	st := failedStatus{Status: "failed", Step: step, ExitCode: exitCode}
	if signalName != "" {
		st.Signal = signalName
	}
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = os.WriteFile(statusPath, data, 0644)
}

// formatJobConfig builds a single-line summary of the effective job
// configuration so queued jobs can be compared later from the log.
func formatJobConfig(req SeparateRequest) string {
	vocalModel := req.VocalModel
	stemModel := req.StemModel
	if stemModel == "" {
		stemModel = req.DemucsModel
	}
	if stemModel == "" && req.Demucs {
		stemModel = "htdemucs_ft"
	}

	vocalCfg := readModelConfigFromYaml(vocalModel)
	stemCfg := readModelConfigFromYaml(stemModel)

	return fmt.Sprintf(
		"preset=%s vocal_model=%s stem_model=%s dim_t=%d segment_size=%d overlap=%.4f num_overlap=%d batch=%d chunk=%d shifts=%d segment=%.0f jobs=%d device=%s",
		req.Preset,
		vocalModel,
		stemModel,
		vocalCfg.DimT,
		vocalCfg.SegmentSize,
		vocalCfg.Overlap,
		vocalCfg.NumOverlap,
		vocalCfg.BatchSize,
		vocalCfg.ChunkSize,
		stemCfg.Shifts,
		stemCfg.Segment,
		stemCfg.Jobs,
		"cuda",
	)
}

// logPipelineOutput logs the lines printed by pipeline.sh. Consecutive
// progress-bar frames are collapsed to the last frame to avoid flooding the
// Services log tab. Error-like lines are logged with level "warn".
func logPipelineOutput(output string) {
	baseNano := time.Now().UnixNano()
	lines := strings.Split(output, "\n")

	var pendingLine string
	flushPending := func() {
		if pendingLine == "" {
			return
		}
		level := "info"
		if pipelineErrorRe.MatchString(pendingLine) {
			level = "warn"
		}
		LogWithNano("pipeline", level, pendingLine, baseNano)
		baseNano--
		pendingLine = ""
	}

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if progressLineRe.MatchString(line) {
			// Keep only the last frame of a contiguous progress block.
			pendingLine = line
			continue
		}
		flushPending()

		level := "info"
		if pipelineErrorRe.MatchString(line) {
			level = "warn"
		}
		LogWithNano("pipeline", level, line, baseNano)
		baseNano--
	}
	flushPending()
}

// listStems reads the output directory for a song and returns the generated files.
func listStems(song string) []FileEntry {
	outputDir := filepath.Join(mustSub("output"), song)
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return nil
	}
	var files []FileEntry
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		files = append(files, FileEntry{
			Name: name,
			Path: "/api/files/" + song + "/" + name,
		})
	}
	return files
}

// hasConfiguredResultStems reports whether any step explicitly marks a stem as
// a final result. It lets collectQueueJobs distinguish "no results on disk"
// from "no results configured" when deciding whether to drop a done job.
func hasConfiguredResultStems(steps []cli.PipelineStep) bool {
	for _, step := range steps {
		for _, route := range step.Stems {
			if route.Action == cli.StemSave && route.Target == "result" {
				return true
			}
		}
	}
	return false
}

// listResultStems returns the stems that should be exposed as final results for
// a song. When steps are provided, only stems explicitly marked with
// action: save and target: result are included; routed/discarded intermediates
// (e.g. instrumental chained into another step) are omitted even if they still
// exist on disk.
func listResultStems(song string, steps []cli.PipelineStep) []FileEntry {
	outputDir := filepath.Join(mustSub("output"), song)
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return nil
	}

	finalNames := make(map[string]struct{})
	for _, step := range steps {
		for stem, route := range step.Stems {
			if route.Action == cli.StemSave && route.Target == "result" {
				finalNames[stem] = struct{}{}
			}
		}
	}

	var files []FileEntry
	// Only enforce the final-result filter when the steps actually declare
	// result stems. This keeps tests and legacy callers that pass bare steps
	// (no Stems metadata) behaving the same as before.
	hasFinalNames := len(steps) > 0 && len(finalNames) > 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".wav" && ext != ".mp3" && ext != ".flac" && ext != ".ogg" && ext != ".m4a" {
			continue
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if hasFinalNames {
			if _, ok := finalNames[base]; !ok {
				continue
			}
		}
		files = append(files, FileEntry{
			Name: name,
			Path: "/api/files/" + song + "/" + name,
		})
	}
	return files
}

// normalizeContainerInput converts a relative filename, a bare input name or a
// legacy absolute path into the absolute input path under the current data
// root. Absolute paths that point to legacy Onda data directories (e.g.
// "/input/song.wav", "/app/input/song.wav", "/app/data/input/song.wav") are
// normalized to the current data root so migrations do not break queued jobs.
// Other absolute paths are preserved so callers can still pass explicit
// host/container paths through unchanged.
func normalizeContainerInput(input string) string {
	if input == "" {
		return input
	}
	// Reuse the DAW path normalizer so queue/pipeline inputs benefit from the
	// same legacy-path compatibility as effects/trim/fade.
	normalized := normalizeLegacyDAWPath(input)
	if normalized != input {
		return filepath.Join(mustSub("input"), filepath.Base(normalized))
	}
	if filepath.IsAbs(input) {
		return input
	}
	return filepath.Join(mustSub("input"), filepath.Base(normalized))
}

// buildPipelineArgs constructs the argument list for pipeline.sh from a SeparateRequest.
// If a preset with Steps is referenced, those steps are returned separately for multi-step chaining.
// Returns: song name, pipeline args, list of steps for chaining (if any), any extra
// environment variables that must be set for the subprocess (e.g. ONDA_CHUNK_SIZE), and an error
// if a requested model cannot be resolved on disk.
func buildPipelineArgs(req *SeparateRequest) (song string, args []string, steps []cli.PipelineStep, env []string, err error) {
	req.Input = normalizeContainerInput(req.Input)
	song = strings.TrimSuffix(filepath.Base(req.Input), filepath.Ext(req.Input))
	containerOutput := filepath.Join(mustSub("output"), song)

	// Optional output override lets the caller create a new stem group (e.g.
	// "song (copia01)") without overwriting the original output directory.
	// We sanitize it to keep the output inside the project output dir.
	if req.Output != "" {
		safe := filepath.Clean(req.Output)
		if !filepath.IsAbs(safe) && !strings.Contains(safe, "..") {
			containerOutput = filepath.Join(mustSub("output"), safe)
		}
	}

	// --- Resolve preset steps if a named preset is provided ---
	if req.Preset != "" {
		preset, ok := getAllPresets()[req.Preset]
		if ok && len(preset.Steps) > 0 {
			steps = preset.Steps
		}
	}

	// If the request itself has explicit steps, use those (overrides preset lookup)
	if len(req.Steps) > 0 {
		steps = req.Steps
	}

	// --- Multi-step preset handling ---
	if len(steps) > 0 {
		// For multi-step presets, build args for the FIRST step only.
		// The worker will iterate through remaining steps.
		stepArgs, stepEnv, stepErr := buildStepPipelineArgs(steps[0], req.Input, containerOutput, "cuda")
		if stepErr != nil {
			return "", nil, nil, nil, stepErr
		}
		args = append(args, stepArgs...)
		env = append(env, stepEnv...)
		args = append(args, "--output", containerOutput)

		// If it's the only step, use the input directly
		// Otherwise, we'll chain
		if len(steps) == 1 {
			args = append(args, req.Input)
		} else {
			// For multi-step, pass input and add --no-clean
			args = append(args, "--no-clean")
			args = append(args, req.Input)
		}
		return song, args, steps, env, nil
	}

	// --- BACKWARD COMPAT: old format (no steps) ---
	if req.Pitch != 0 {
		args = append(args, "--pitch", fmt.Sprintf("%d", req.Pitch))
	}

	// Resolve model paths (pipeline.sh reads inference params from model's YAML)
	vocalModel := resolveModelAlias(req.VocalModel)
	if vocalModel != "" {
		modelDir, resolveErr := resolveModelDirRequired(vocalModel)
		if resolveErr != nil {
			return "", nil, nil, nil, resolveErr
		}
		args = append(args, "--vocal-model", modelDir)
		if isMdxModel(vocalModel) {
			args = append(args, "--vocal-type", "mdx")
		} else if isOnnxModel(vocalModel) {
			args = append(args, "--vocal-type", "mdxnet")
		} else if isScnetModel(vocalModel) {
			args = append(args, "--vocal-type", "scnet")
		}
		if envVar := vocalChunkSizeEnv(vocalModel); envVar != "" {
			env = append(env, envVar)
		}
		env = append(env, vocalModelEnvVars(readModelConfigFromYaml(vocalModel))...)
	}
	stemModel := resolveModelAlias(req.StemModel)
	if stemModel == "" {
		stemModel = resolveModelAlias(req.DemucsModel)
	}
	if stemModel == "" && req.Demucs {
		stemModel = "htdemucs_ft"
	}
	if stemModel != "" {
		args = append(args, "--stem-model", stemModel)
		if req.Demucs && len(req.DemucsKeep) > 0 {
			args = append(args, "--demucs-keep", strings.Join(req.DemucsKeep, ","))
		}
	}

	// Demucs-specific flags: single source of truth is the saved model config.
	if isDemucsModel(stemModel) {
		cfg := readModelConfigFromYaml(stemModel)
		if cfg.Shifts > 1 {
			args = append(args, "--shifts", fmt.Sprintf("%d", cfg.Shifts))
		}
		segment := roundDemucsSegment(cfg.Segment)
		if segment < 0 || segment > 7 {
			return "", nil, nil, nil, fmt.Errorf("invalid demucs segment %.0f for model %q: must be between 0 and 7", cfg.Segment, stemModel)
		}
		if segment > 0 {
			args = append(args, "--demucs-segment", fmt.Sprintf("%d", int(segment)))
		}
		if cfg.Jobs > 0 {
			args = append(args, "--jobs", fmt.Sprintf("%d", cfg.Jobs))
		}
		Log("backend", "info", fmt.Sprintf("Effective Demucs config for %s: shifts=%d segment=%d jobs=%d", stemModel, cfg.Shifts, int(segment), cfg.Jobs))
	}
	// Device is always cuda; pipeline.sh already defaults to cuda, so no --device flag is emitted.

	if vocalModel != "" {
		vocalCfg := readModelConfigFromYaml(vocalModel)
		Log("backend", "info", fmt.Sprintf("Effective vocal config for %s: dim_t=%d overlap=%.2f batch=%d chunk=%d", vocalModel, vocalCfg.SegmentSize, vocalCfg.Overlap, vocalCfg.BatchSize, vocalCfg.ChunkSize))
	}

	args = append(args, "--output", containerOutput)
	args = append(args, req.Input)
	return song, args, nil, env, nil
}

// vocalModelEnvVars returns environment variables that override the RoFormer/
// vocal model inference parameters read by pipeline.sh. Values come from the
// effective ModelConfigResponse so the VRAM test can use temporary overrides
// without persisting them, while normal jobs pass the saved config values.
func vocalModelEnvVars(cfg ModelConfigResponse) []string {
	var env []string
	if cfg.SegmentSize > 0 {
		env = append(env, fmt.Sprintf("VOCAL_DIM_T=%d", cfg.SegmentSize))
	}
	if cfg.BatchSize > 0 {
		env = append(env, fmt.Sprintf("VOCAL_BATCH_SIZE=%d", cfg.BatchSize))
	}
	if cfg.NumOverlap > 0 {
		env = append(env, fmt.Sprintf("VOCAL_NUM_OVERLAP=%d", cfg.NumOverlap))
	}
	// chunk_size=0 is valid (whole song) and must be honored, so always emit it.
	env = append(env, fmt.Sprintf("VOCAL_CHUNK_SIZE=%d", cfg.ChunkSize))
	return env
}

// vocalChunkSizeEnv returns an ONDA_CHUNK_SIZE env var when the model has a
// positive time-based chunk size configured. Empty string means "not set".
func vocalChunkSizeEnv(model string) string {
	if model == "" {
		return ""
	}
	cfg := readModelConfigFromYaml(model)
	if cfg.ChunkSize > 0 {
		return fmt.Sprintf("ONDA_CHUNK_SIZE=%d", cfg.ChunkSize)
	}
	return ""
}

// keptStemNames returns the stems of a step that are not explicitly discarded,
// in a stable order. This is used both for true Demucs models and for multi-stem
// RoFormer/MDX/SCNet models that the frontend has typed as "demucs".
func keptStemNames(stems map[string]cli.StemRoute) []string {
	if len(stems) == 0 {
		return nil
	}
	knownOrder := []string{"drums", "bass", "other", "vocals", "guitar", "piano", "instrumental"}
	var keep []string
	for _, stem := range knownOrder {
		if route, ok := stems[stem]; ok && route.Action != cli.StemDiscard {
			keep = append(keep, stem)
		}
	}
	// Preserve any extra stems declared by the model manifest that are not in
	// the canonical list (future-proofing), appended in deterministic order.
	var extra []string
	for stem, route := range stems {
		found := false
		for _, known := range knownOrder {
			if stem == known {
				found = true
				break
			}
		}
		if !found && route.Action != cli.StemDiscard {
			extra = append(extra, stem)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		keep = append(keep, extra...)
	}
	return keep
}

// buildStepPipelineArgs builds pipeline.sh arguments for a single PipelineStep.
// The returned env slice contains any extra environment variables that must be
// set for the step (e.g. ONDA_CHUNK_SIZE).
func buildStepPipelineArgs(step cli.PipelineStep, inputFile, outputDir, device string) (args []string, env []string, err error) {
	modelName := resolveModelAlias(step.Model)
	if modelName == "" {
		if step.Type == "demucs" {
			modelName = "htdemucs_ft"
		} else {
			modelName = "BS_Roformer_Viperx"
		}
	}
	cfg := readModelConfigFromYaml(modelName)
	return buildStepPipelineArgsFromConfig(step, inputFile, outputDir, device, cfg)
}

// buildStepPipelineArgsFromConfig is the core of buildStepPipelineArgs. It uses
// the supplied cfg instead of reading the saved model config, so callers such as
// the VRAM test can override flags without persisting them.
func buildStepPipelineArgsFromConfig(step cli.PipelineStep, inputFile, outputDir, device string, cfg ModelConfigResponse) (args []string, env []string, err error) {
	isVocal := false
	switch step.Type {
	case "vocal":
		isVocal = true
		modelName := resolveModelAlias(step.Model)
		if modelName == "" {
			modelName = "BS_Roformer_Viperx"
		}
		modelDir, resolveErr := resolveModelDirRequired(modelName)
		if resolveErr != nil {
			return nil, nil, resolveErr
		}
		args = append(args, "--vocal-model", modelDir)
		if isMdxModel(modelName) {
			args = append(args, "--vocal-type", "mdx")
		} else if isOnnxModel(modelName) {
			args = append(args, "--vocal-type", "mdxnet")
		} else if isScnetModel(modelName) {
			args = append(args, "--vocal-type", "scnet")
		}
		if cfg.ChunkSize > 0 {
			env = append(env, fmt.Sprintf("ONDA_CHUNK_SIZE=%d", cfg.ChunkSize))
		}
		// Keep setting based on stem routing
		if step.Stems != nil {
			_, hasVocals := step.Stems["vocals"]
			_, hasInst := step.Stems["instrumental"]
			if hasVocals && hasInst {
				args = append(args, "--vocal-keep", "both")
			} else if hasVocals {
				args = append(args, "--vocal-keep", "vocals")
			} else if hasInst {
				args = append(args, "--vocal-keep", "instrumental")
			}
		}
	case "demucs":
		stemModel := resolveModelAlias(step.Model)
		if stemModel == "" {
			stemModel = "htdemucs_ft"
		}
		// A step typed as "demucs" by the frontend really means "multi-stem model".
		// Only true Demucs-family models go through the Demucs CLI; everything else
		// (e.g. BS_Roformer_SW_6stem) is run as a vocal/RoFormer step and the real
		// stem list from the preset/manifest is passed through --vocal-keep.
		if isDemucsModel(stemModel) {
			args = append(args, "--stem-model", stemModel)
			// Stem keep based on routing (preserve a stable stem order)
			keep := keptStemNames(step.Stems)
			if len(keep) > 0 {
				args = append(args, "--demucs-keep", strings.Join(keep, ","))
			}
			// Apply supplied Demucs config.
			if cfg.Shifts > 1 {
				args = append(args, "--shifts", fmt.Sprintf("%d", cfg.Shifts))
			}
			segment := roundDemucsSegment(cfg.Segment)
			if segment < 0 || segment > 7 {
				return nil, nil, fmt.Errorf("invalid demucs segment %.0f for model %q: must be between 0 and 7", cfg.Segment, stemModel)
			}
			if segment > 0 {
				args = append(args, "--demucs-segment", fmt.Sprintf("%d", int(segment)))
			}
			if cfg.Jobs > 0 {
				args = append(args, "--jobs", fmt.Sprintf("%d", cfg.Jobs))
			}
			Log("backend", "info", fmt.Sprintf("Effective step Demucs config for %s: shifts=%d segment=%d jobs=%d", stemModel, cfg.Shifts, int(segment), cfg.Jobs))
		} else {
			isVocal = true
			modelDir, resolveErr := resolveModelDirRequired(stemModel)
			if resolveErr != nil {
				return nil, nil, resolveErr
			}
			args = append(args, "--vocal-model", modelDir)
			if isMdxModel(stemModel) {
				args = append(args, "--vocal-type", "mdx")
			} else if isOnnxModel(stemModel) {
				args = append(args, "--vocal-type", "mdxnet")
			} else if isScnetModel(stemModel) {
				args = append(args, "--vocal-type", "scnet")
			}
			if cfg.ChunkSize > 0 {
				env = append(env, fmt.Sprintf("ONDA_CHUNK_SIZE=%d", cfg.ChunkSize))
			}
			keep := keptStemNames(step.Stems)
			if len(keep) == 0 {
				args = append(args, "--vocal-keep", "all")
			} else {
				args = append(args, "--vocal-keep", strings.Join(keep, ","))
			}
			Log("backend", "info", fmt.Sprintf("Effective step multi-stem config for %s: dim_t=%d overlap=%.2f batch=%d chunk=%d", stemModel, cfg.SegmentSize, cfg.Overlap, cfg.BatchSize, cfg.ChunkSize))
		}
	}

	if isVocal {
		env = append(env, vocalModelEnvVars(cfg)...)
	}

	// Device override
	if device != "" && device != "cuda" {
		args = append(args, "--device", device)
	}

	if step.Type == "vocal" {
		if step.Model != "" {
			Log("backend", "info", fmt.Sprintf("Effective step vocal config for %s: dim_t=%d overlap=%.2f batch=%d chunk=%d", step.Model, cfg.SegmentSize, cfg.Overlap, cfg.BatchSize, cfg.ChunkSize))
		}
	}

	args = append(args, "--output", outputDir)
	return args, env, nil
}

// findRouteTargets returns a list of stem filenames that should be routed to a specific step.
// This is used by the worker to determine which files from step N are inputs to step N+1.
func findRouteTargets(outputDir string, step cli.PipelineStep) []string {
	var targets []string
	for stem, route := range step.Stems {
		if route.Action == cli.ActionRoute || route.Action == cli.StemSave {
			// Look for the stem file in the output directory
			pattern := filepath.Join(outputDir, "*"+stem+"*")
			matches, _ := filepath.Glob(pattern)
			for _, m := range matches {
				targets = append(targets, m)
			}
		}
	}
	return targets
}

// handleGPU returns GPU availability and info from the Docker container.
func (s *Server) handleGPU(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	available, info, _ := checkGPU()

	resp := GPUPresenceResponse{
		Available: available,
		Info:      info,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}

// handleModels returns the available presets as JSON.
func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(getAllPresets())
}

// SeparateRequest is the JSON body for POST /api/separate.
type SeparateRequest struct {
	Preset      string `json:"preset"`
	Input       string `json:"input"`
	Output      string `json:"output,omitempty"`
	VocalModel  string `json:"vocal_model,omitempty"`
	StemModel   string `json:"stem_model,omitempty"`
	DemucsModel string `json:"demucs_model,omitempty"` // alias for StemModel
	Pitch       int    `json:"pitch,omitempty"`

	Demucs     bool     `json:"demucs"`
	DemucsKeep []string `json:"demucs_keep,omitempty"`

	// New v2.8.0: explicit steps array for multi-step pipeline chaining
	Steps []cli.PipelineStep `json:"steps,omitempty"`

	// ForceVRAM skips the VRAM headroom check and lets the user launch the
	// pipeline even when the GPU appears to be low on memory.
	ForceVRAM bool `json:"force_vram,omitempty"`
	// ForceRAM skips the host RAM headroom check and lets the user launch the
	// pipeline even when the host appears to be low on memory.
	ForceRAM bool `json:"force_ram,omitempty"`
}

// ModelConfigResponse is what the config API returns (read from model YAML or defaults).
type ModelConfigResponse struct {
	SegmentSize int     `json:"segment_size"`
	Overlap     float64 `json:"overlap"`
	ChunkSize   int     `json:"chunk_size"`
	BatchSize   int     `json:"batch_size"`
	Device      string  `json:"device"`
	Shifts      int     `json:"shifts"`
	Segment     float64 `json:"segment"`
	Jobs        int     `json:"jobs"`
	DimT        int     `json:"dim_t"`
	NumOverlap  int     `json:"num_overlap"`
}

// handleSeparate validates and enqueues a separation job to the sequential queue.
func (s *Server) handleSeparate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	var req SeparateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("invalid JSON: %v", err),
		})
		return
	}

	// Validate preset (optional — if provided, must exist in user presets)
	if req.Preset != "" {
		_, ok := getAllPresets()[req.Preset]
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{
				"error": fmt.Sprintf("unknown preset %q", req.Preset),
			})
			return
		}
	}

	// Build pipeline arguments and extract song name
	// The third return value is the list of steps for multi-step chaining
	song, pipelineArgs, steps, pipelineEnv, buildErr := buildPipelineArgs(&req)
	if buildErr != nil {
		Log("backend", "warn", fmt.Sprintf("Job rejected: %v", buildErr))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{
			"error": buildErr.Error(),
		})
		return
	}

	// Compute total pipeline steps
	totalSteps := len(steps)
	if totalSteps == 0 {
		// Old format: count from flags
		if req.VocalModel != "" {
			totalSteps++
		}
		if req.Demucs {
			totalSteps++
		}
		if req.Pitch != 0 {
			totalSteps++
		}
		if totalSteps == 0 {
			totalSteps = 2 // default: vocal + demucs
		}
	}

	// Check if song is already in the queue. Allow re-queuing if the previous
	// job is in a terminal state (done or error) so retries don't get stuck.
	s.jobsMu.Lock()
	if existing, exists := s.jobs[song]; exists {
		if existing.Status != "done" && existing.Status != "error" {
			s.jobsMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{
				"error": "song already queued",
			})
			return
		}
	}

	// Detect the first job of a new queue and reset the VRAM scan state so
	// the next queue gets a fresh GPU reading.
	queueWasEmpty := true
	for _, state := range s.jobs {
		if state.Status == "waiting" || state.Status == "processing" {
			queueWasEmpty = false
			break
		}
	}
	s.jobsMu.Unlock()

	if queueWasEmpty {
		s.resetQueueVRAMScan()
	}

	s.jobsMu.Lock()
	// Re-check duplicate after the brief window above.
	if existing, exists := s.jobs[song]; exists {
		if existing.Status != "done" && existing.Status != "error" {
			s.jobsMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{
				"error": "song already queued",
			})
			return
		}
	}

	enqueued := JobRequest{Song: song, Args: pipelineArgs, Config: req, Steps: steps, Env: pipelineEnv}
	vramReq := jobVRAMRequirement(enqueued)
	s.jobs[song] = &JobState{Song: song, Status: "waiting", Index: s.nextIndex, TotalSteps: totalSteps, StartedAt: time.Now(), VRAMRequired: vramReq, Request: enqueued, Steps: steps}
	s.nextIndex++
	s.jobsMu.Unlock()

	// Enqueue the job (with steps if multi-step)
	s.jobQueue <- enqueued

	preset := req.Preset
	if preset == "" {
		preset = "(ninguno)"
	}
	Log("backend", "success", fmt.Sprintf("Job queued: %s | preset=%s (modelos y flags se resuelven al arrancar cada paso)", song, preset))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]string{
		"status": "queued",
		"song":   song,
	})
}

// hasModelCheckpoint reports whether dir contains at least one recognized
// model weight file.
func hasModelCheckpoint(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if modelExtensions[strings.ToLower(filepath.Ext(entry.Name()))] {
			return true
		}
	}
	return false
}

// searchModelOnDisk looks for a model directory or weight file matching name.
// It searches the known model category roots under the data-root. If name is
// already an existing path, it is returned directly (directory, or parent
// directory when it is a file). The returned bool indicates whether a usable
// model directory was found.
func searchModelOnDisk(name string) (string, []string, bool) {
	if name == "" {
		return "", nil, false
	}

	// If the caller passed a path that exists, use it as-is.
	if filepath.IsAbs(name) || strings.ContainsAny(name, `/\`) {
		if info, err := os.Stat(name); err == nil {
			if info.IsDir() {
				return name, []string{name}, true
			}
			return filepath.Dir(name), []string{filepath.Dir(name)}, true
		}
	}

	base := modelsBasePath()
	var tried []string
	for _, subdir := range modelSubdirs {
		root := filepath.Join(base, subdir)
		tried = append(tried, root)
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			entryName := entry.Name()
			if entry.IsDir() {
				if !strings.EqualFold(entryName, name) {
					continue
				}
				candidate := filepath.Join(root, entryName)
				if hasModelCheckpoint(candidate) {
					return candidate, tried, true
				}
				continue
			}
			ext := strings.ToLower(filepath.Ext(entryName))
			if !modelExtensions[ext] {
				continue
			}
			baseName := strings.TrimSuffix(entryName, ext)
			if strings.EqualFold(baseName, name) {
				return root, tried, true
			}
		}
	}
	return "", tried, false
}

// availableModelDirs returns a sorted, deduplicated list of subdirectory names
// found directly under the tried model roots.
func availableModelDirs(tried []string) []string {
	seen := make(map[string]bool)
	var avail []string
	for _, root := range tried {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if !seen[name] {
				seen[name] = true
				avail = append(avail, name)
			}
		}
	}
	sort.Strings(avail)
	return avail
}

// resolveModelAlias maps a legacy or display model name to the real
// installed_name used on disk. It searches the local model list by Name,
// DisplayName and InstalledName so old presets saved with a repo slug or a
// human-readable label still resolve after the model is installed under its
// canonical directory name.
func resolveModelAlias(name string) string {
	if name == "" {
		return name
	}
	lower := strings.ToLower(name)
	for _, m := range listModels().Models {
		if strings.ToLower(m.InstalledName) == lower {
			return m.InstalledName
		}
		if strings.ToLower(m.Name) == lower {
			return m.InstalledName
		}
		if strings.ToLower(m.DisplayName) == lower {
			return m.InstalledName
		}
	}
	return name
}

// resolveModelDir resolves a model name to a directory path usable by the
// pipeline. For Demucs PyTorch models (htdemucs_ft, htdemucs, etc.) the name is
// returned as-is (loaded by name, not path). For all other models (ViperX,
// Roformer, MDX, etc.), the model is searched on disk under the data-root
// models directory. If it cannot be found, an empty string is returned and a
// warning is logged with the tried roots and available model directories.
func resolveModelDir(name string) string {
	if name == "" {
		return ""
	}
	name = resolveModelAlias(name)
	if name == "htdemucs_ft" || (strings.HasPrefix(name, "htdemucs") && !strings.Contains(name, ".onnx")) {
		return name
	}

	dir, tried, found := searchModelOnDisk(name)
	if found {
		return dir
	}
	avail := availableModelDirs(tried)
	Log("backend", "warn", fmt.Sprintf("model %q not found on disk; searched: %s; available model dirs: %s",
		name, strings.Join(tried, ", "), strings.Join(avail, ", ")))
	return ""
}

// resolveModelDirRequired is like resolveModelDir but returns an error with
// context (tried roots and available models) when the model cannot be resolved.
// Callers building pipeline arguments use this so a missing model fails clearly
// and early instead of reaching pipeline.sh as an unresolved name.
func resolveModelDirRequired(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("model name is empty")
	}
	name = resolveModelAlias(name)
	if name == "htdemucs_ft" || (strings.HasPrefix(name, "htdemucs") && !strings.Contains(name, ".onnx")) {
		return name, nil
	}

	dir, tried, found := searchModelOnDisk(name)
	if found {
		return dir, nil
	}
	avail := availableModelDirs(tried)
	return "", fmt.Errorf("model %q not found on disk; searched: %s; available model dirs: %s",
		name, strings.Join(tried, ", "), strings.Join(avail, ", "))
}

// isMdxModel reports whether a model name/path refers to an MDX-C (MDX-Net)
// checkpoint.  It first checks the name for the MDX23C marker, then inspects
// the resolved model directory for checkpoint names or YAML topology fields
// that identify the TFC_TDF_net architecture used by MDX-C models.
func isMdxModel(name string) bool {
	if name == "" {
		return false
	}
	lower := strings.ToLower(name)
	if strings.Contains(lower, "mdx23c") {
		return true
	}

	modelDir := resolveModelDir(name)
	if modelDir == "" || modelDir == name {
		return false
	}
	entries, err := os.ReadDir(modelDir)
	if err != nil {
		return false
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fn := strings.ToLower(entry.Name())
		if strings.HasSuffix(fn, ".ckpt") && strings.Contains(fn, "mdx23c") {
			return true
		}
		if strings.HasSuffix(fn, ".yaml") || strings.HasSuffix(fn, ".yml") {
			data, err := os.ReadFile(filepath.Join(modelDir, entry.Name()))
			if err != nil {
				continue
			}
			var cfg map[string]interface{}
			if err := yaml.Unmarshal(data, &cfg); err != nil {
				continue
			}
			model, ok := cfg["model"].(map[string]interface{})
			if !ok {
				continue
			}
			if _, ok := model["num_scales"]; ok {
				return true
			}
			if _, ok := model["num_subbands"]; ok {
				return true
			}
			if _, ok := model["num_blocks_per_scale"]; ok {
				return true
			}
		}
	}

	return false
}

// isScnetModel reports whether a model name/path refers to an SCNet checkpoint.
// It first checks the name for the scnet marker, then inspects the resolved
// model directory for checkpoint names or YAML topology fields (band_SR,
// band_stride, band_kernel) that identify the SCNet architecture.
func isScnetModel(name string) bool {
	if name == "" {
		return false
	}
	lower := strings.ToLower(name)
	if strings.Contains(lower, "scnet") {
		return true
	}

	modelDir := resolveModelDir(name)
	if modelDir == "" || modelDir == name {
		return false
	}
	entries, err := os.ReadDir(modelDir)
	if err != nil {
		return false
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fn := strings.ToLower(entry.Name())
		if strings.HasSuffix(fn, ".ckpt") && strings.Contains(fn, "scnet") {
			return true
		}
		if strings.HasSuffix(fn, ".yaml") || strings.HasSuffix(fn, ".yml") {
			data, err := os.ReadFile(filepath.Join(modelDir, entry.Name()))
			if err != nil {
				continue
			}
			var cfg map[string]interface{}
			if err := yaml.Unmarshal(data, &cfg); err != nil {
				continue
			}
			model, ok := cfg["model"].(map[string]interface{})
			if !ok {
				continue
			}
			if _, ok := model["band_SR"]; ok {
				return true
			}
			if _, ok := model["band_stride"]; ok {
				return true
			}
			if _, ok := model["band_kernel"]; ok {
				return true
			}
		}
	}

	return false
}

// isOnnxModel reports whether a model name/path refers to an MDXNet ONNX model.
// It checks for an explicit .onnx file in the resolved model directory or for
// the "mdxnet" marker in the name.
func isOnnxModel(name string) bool {
	if name == "" {
		return false
	}
	lower := strings.ToLower(name)
	if strings.Contains(lower, "mdxnet") {
		return true
	}

	modelDir := resolveModelDir(name)
	if modelDir == "" || modelDir == name {
		return false
	}
	entries, err := os.ReadDir(modelDir)
	if err != nil {
		return false
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fn := strings.ToLower(entry.Name())
		if strings.HasSuffix(fn, ".onnx") {
			return true
		}
	}

	return false
}

// modelConfigsDir returns the directory where per-model YAML configs are stored
// for models that do not have an on-disk directory (e.g. built-in Demucs models).
func modelConfigsDir() string {
	return filepath.Join(mustConfigDir(), "model_configs")
}

// modelConfigYamlPath returns the fallback YAML path for a model name.
func modelConfigYamlPath(name string) string {
	return filepath.Join(modelConfigsDir(), name+".yaml")
}

// uvrModelConfigJSONPath returns the UVR-style JSON config path for a model name.
func uvrModelConfigJSONPath(name string) string {
	return filepath.Join(modelConfigsDir(), name+".json")
}

// resolveModelConfigYaml returns the user-saved YAML path for a model, falling
// back to the legacy <dataRoot>/config/model_configs directory if the primary
// file does not exist.
func resolveModelConfigYaml(name string) string {
	primary := modelConfigYamlPath(name)
	if info, err := os.Stat(primary); err == nil && !info.IsDir() {
		return primary
	}
	if legacy := fallbackConfigPath(primary); legacy != "" {
		if info, err := os.Stat(legacy); err == nil && !info.IsDir() {
			return legacy
		}
	}
	return primary
}

// resolveUVRModelConfigJSON returns the UVR-style JSON config path for a model,
// falling back to the legacy <dataRoot>/config/model_configs directory if the
// primary file does not exist.
func resolveUVRModelConfigJSON(name string) string {
	primary := uvrModelConfigJSONPath(name)
	if info, err := os.Stat(primary); err == nil && !info.IsDir() {
		return primary
	}
	if legacy := fallbackConfigPath(primary); legacy != "" {
		if info, err := os.Stat(legacy); err == nil && !info.IsDir() {
			return legacy
		}
	}
	return primary
}

// parseModelYaml parses inference and demucs parameters from a YAML file.
// SegmentSize is returned as dim_t directly (UI "Segment Size" == dim_t).
func parseModelYaml(yamlPath string) (ModelConfigResponse, bool) {
	data, err := os.ReadFile(yamlPath)
	if err != nil {
		return ModelConfigResponse{}, false
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		log.Printf("WARN: failed to parse YAML %s: %v", yamlPath, err)
		return ModelConfigResponse{}, false
	}

	if len(doc.Content) == 0 {
		return ModelConfigResponse{}, false
	}

	cfg := ModelConfigResponse{
		SegmentSize: 512, Overlap: 0.25, ChunkSize: 0, BatchSize: 1,
		Device: "cuda", Shifts: 1, Segment: 0, Jobs: 0,
	}

	infNode := findYamlChildNode(doc.Content[0], "inference")
	if infNode != nil && infNode.Kind == yaml.MappingNode {
		if n := findYamlChildNode(infNode, "dim_t"); n != nil {
			if v, err := strconv.Atoi(n.Value); err == nil {
				cfg.SegmentSize = v
				cfg.DimT = v
			}
		}
		if n := findYamlChildNode(infNode, "num_overlap"); n != nil {
			if v, err := strconv.Atoi(n.Value); err == nil {
				cfg.NumOverlap = v
			}
		}
		if n := findYamlChildNode(infNode, "batch_size"); n != nil {
			if v, err := strconv.Atoi(n.Value); err == nil {
				cfg.BatchSize = v
			}
		}
		if n := findYamlChildNode(infNode, "chunk_size"); n != nil {
			if v, err := strconv.Atoi(n.Value); err == nil {
				cfg.ChunkSize = v
			}
		}
	}

	if cfg.NumOverlap > 0 {
		cfg.Overlap = 1.0 / float64(cfg.NumOverlap)
	}

	if demNode := findYamlChildNode(doc.Content[0], "demucs"); demNode != nil && demNode.Kind == yaml.MappingNode {
		if n := findYamlChildNode(demNode, "shifts"); n != nil {
			if v, err := strconv.Atoi(n.Value); err == nil {
				cfg.Shifts = v
			}
		}
		if n := findYamlChildNode(demNode, "segment"); n != nil {
			if v, err := strconv.ParseFloat(n.Value, 64); err == nil {
				cfg.Segment = v
			}
		}
		if n := findYamlChildNode(demNode, "jobs"); n != nil {
			if v, err := strconv.Atoi(n.Value); err == nil {
				cfg.Jobs = v
			}
		}
	}

	return cfg, true
}

// readUVRModelConfigJSON reads a UVR-style JSON config. segment_size is treated
// as dim_t directly.
func readUVRModelConfigJSON(path string) (ModelConfigResponse, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ModelConfigResponse{}, false
	}
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return ModelConfigResponse{}, false
	}

	cfg := ModelConfigResponse{
		SegmentSize: 512, Overlap: 0.25, ChunkSize: 0, BatchSize: 1,
		Device: "cuda", Shifts: 1, Segment: 0, Jobs: 0,
	}

	if v, ok := raw["segment_size"].(float64); ok && v > 0 {
		cfg.SegmentSize = int(v)
	}
	if v, ok := raw["overlap"].(float64); ok && v > 0 && v < 1 {
		cfg.Overlap = v
	}
	if v, ok := raw["chunk_size"].(float64); ok && v >= 0 {
		cfg.ChunkSize = int(v)
	}
	if v, ok := raw["batch_size"].(float64); ok && v >= 0 {
		cfg.BatchSize = int(v)
	}
	if v, ok := raw["shifts"].(float64); ok && v >= 0 {
		cfg.Shifts = int(v)
	}
	if v, ok := raw["segment"].(float64); ok && v >= 0 {
		cfg.Segment = v
	}
	if v, ok := raw["jobs"].(float64); ok && v >= 0 {
		cfg.Jobs = int(v)
	}
	if v, ok := raw["device"].(string); ok && v != "" {
		cfg.Device = v
	}

	cfg.DimT = cfg.SegmentSize
	if cfg.Overlap > 0 && cfg.Overlap < 1 {
		cfg.NumOverlap = int(math.Round(1.0 / cfg.Overlap))
	}
	return cfg, true
}

// writeUVRModelConfigJSON writes a UVR-style JSON config for pipeline.sh overrides.
func writeUVRModelConfigJSON(name string, cfg ModelConfigResponse) error {
	path := uvrModelConfigJSONPath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("failed to create model config directory: %w", err)
	}

	numOverlap := 4
	if cfg.Overlap > 0 && cfg.Overlap < 1 {
		numOverlap = int(math.Round(1.0 / cfg.Overlap))
	}
	if numOverlap < 1 {
		numOverlap = 1
	}

	payload := map[string]interface{}{
		"segment_size": cfg.SegmentSize,
		"overlap":      cfg.Overlap,
		"chunk_size":   cfg.ChunkSize,
		"batch_size":   cfg.BatchSize,
		"device":       cfg.Device,
		"dim_t":        cfg.SegmentSize,
		"num_overlap":  numOverlap,
	}
	if cfg.Shifts > 0 {
		payload["shifts"] = cfg.Shifts
	}
	if cfg.Segment > 0 {
		payload["segment"] = cfg.Segment
	}
	if cfg.Jobs > 0 {
		payload["jobs"] = cfg.Jobs
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write JSON: %w", err)
	}
	return nil
}

// findModelYaml returns the path to the model's YAML config file, or empty string.
// User-saved configs under config/model_configs take precedence over any YAML
// shipped with the model directory, so UI changes are always effective.
func findModelYaml(modelName string) string {
	// 1. User override (saved via UI/API), with legacy fallback.
	cfgPath := resolveModelConfigYaml(modelName)
	if info, err := os.Stat(cfgPath); err == nil && !info.IsDir() {
		return cfgPath
	}

	// 2. Model-shipped YAML.
	modelDir := resolveModelDir(modelName)
	if modelDir != "" {
		if info, err := os.Stat(modelDir); err == nil && info.IsDir() {
			for _, ext := range []string{"*.yaml", "*.yml"} {
				matches, err := filepath.Glob(filepath.Join(modelDir, ext))
				if err == nil && len(matches) > 0 {
					return matches[0]
				}
			}
		}
	}
	return ""
}

// findYamlChildNode finds a child node by key in a mapping node.
func findYamlChildNode(parent *yaml.Node, key string) *yaml.Node {
	if parent.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(parent.Content)-1; i += 2 {
		if parent.Content[i].Value == key {
			return parent.Content[i+1]
		}
	}
	return nil
}

// manifestIntFlag parses an integer flag from a model.manifest.json flags entry.
func manifestIntFlag(flags map[string]struct{ Default json.RawMessage `json:"default"` }, key string) (int, bool) {
	f, ok := flags[key]
	if !ok {
		return 0, false
	}
	var n json.Number
	if err := json.Unmarshal(f.Default, &n); err == nil {
		if v, err := n.Int64(); err == nil {
			return int(v), true
		}
	}
	var v int
	if err := json.Unmarshal(f.Default, &v); err == nil {
		return v, true
	}
	return 0, false
}

// manifestFloatFlag parses a float flag from a model.manifest.json flags entry.
func manifestFloatFlag(flags map[string]struct{ Default json.RawMessage `json:"default"` }, key string) (float64, bool) {
	f, ok := flags[key]
	if !ok {
		return 0, false
	}
	var n json.Number
	if err := json.Unmarshal(f.Default, &n); err == nil {
		if v, err := n.Float64(); err == nil {
			return v, true
		}
	}
	var v float64
	if err := json.Unmarshal(f.Default, &v); err == nil {
		return v, true
	}
	return 0, false
}

// manifestStringFlag parses a string flag from a model.manifest.json flags entry.
func manifestStringFlag(flags map[string]struct{ Default json.RawMessage `json:"default"` }, key string) (string, bool) {
	f, ok := flags[key]
	if !ok {
		return "", false
	}
	var v string
	if err := json.Unmarshal(f.Default, &v); err == nil {
		return v, true
	}
	return "", false
}

// readModelConfigFromManifest loads inference defaults from a generated
// model.manifest.json when it exists. It is the preferred machine-readable
// source because it already speaks the app's flag vocabulary.
func readModelConfigFromManifest(name string) (ModelConfigResponse, bool) {
	modelDir := resolveModelDir(name)
	if modelDir == "" {
		return ModelConfigResponse{}, false
	}
	// Built-in models (e.g. htdemucs_ft) are returned as the model name, not a path.
	if !filepath.IsAbs(modelDir) {
		return ModelConfigResponse{}, false
	}

	manifestPath := filepath.Join(modelDir, "model.manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return ModelConfigResponse{}, false
	}

	var doc struct {
		Flags map[string]struct {
			Default json.RawMessage `json:"default"`
		} `json:"flags"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		log.Printf("WARN: failed to parse manifest %s: %v", manifestPath, err)
		return ModelConfigResponse{}, false
	}
	if len(doc.Flags) == 0 {
		return ModelConfigResponse{}, false
	}

	cfg := ModelConfigResponse{
		SegmentSize: 512, Overlap: 0.25, ChunkSize: 0, BatchSize: 1,
		Device: "cuda", Shifts: 1, Segment: 0, Jobs: 0,
		DimT: 512, NumOverlap: 4,
	}

	if v, ok := manifestIntFlag(doc.Flags, "segment_size"); ok && v > 0 {
		cfg.SegmentSize = v
		cfg.DimT = v
	}
	if v, ok := manifestIntFlag(doc.Flags, "num_overlap"); ok && v > 0 {
		cfg.NumOverlap = v
	}
	if v, ok := manifestFloatFlag(doc.Flags, "overlap"); ok && v > 0 && v < 1 {
		cfg.Overlap = v
	}
	if v, ok := manifestIntFlag(doc.Flags, "batch_size"); ok && v > 0 {
		cfg.BatchSize = v
	}
	if v, ok := manifestIntFlag(doc.Flags, "chunk_size"); ok && v >= 0 {
		cfg.ChunkSize = v
	}
	if v, ok := manifestStringFlag(doc.Flags, "device"); ok && v != "" {
		cfg.Device = v
	}
	if v, ok := manifestIntFlag(doc.Flags, "shifts"); ok && v >= 0 {
		cfg.Shifts = v
	}
	if v, ok := manifestFloatFlag(doc.Flags, "segment"); ok && v >= 0 {
		cfg.Segment = clampDemucsSegment(v)
	}
	if v, ok := manifestIntFlag(doc.Flags, "jobs"); ok && v >= 0 {
		cfg.Jobs = v
	}

	// Keep overlap and num_overlap consistent.
	if cfg.Overlap <= 0 || cfg.Overlap >= 1 {
		if cfg.NumOverlap > 0 {
			cfg.Overlap = 1.0 / float64(cfg.NumOverlap)
		} else {
			cfg.Overlap = 0.25
			cfg.NumOverlap = 4
		}
	}
	if cfg.NumOverlap < 1 && cfg.Overlap > 0 && cfg.Overlap < 1 {
		cfg.NumOverlap = int(math.Round(1.0 / cfg.Overlap))
	}

	log.Printf("INFO: model config for %s loaded from manifest: segment_size=%d overlap=%.2f batch=%d chunk=%d shifts=%d segment=%.0f jobs=%d",
		name, cfg.SegmentSize, cfg.Overlap, cfg.BatchSize, cfg.ChunkSize, cfg.Shifts, cfg.Segment, cfg.Jobs)
	return cfg, true
}

// readModelConfigFromYaml reads inference parameters for a model.
// Priority:
//  1. User-saved YAML (config/model_configs/<name>.yaml)
//  2. model.manifest.json generated by the manifest builder
//  3. UVR JSON shipped in config/model_configs/<name>.json
//  4. Model-shipped YAML, but with training-only values (e.g. dim_t > 2048) replaced
//     by safe inference defaults.
func readModelConfigFromYaml(name string) ModelConfigResponse {
	defaults := ModelConfigResponse{
		SegmentSize: 512, Overlap: 0.25, ChunkSize: 0, BatchSize: 1,
		Device: "cuda", Shifts: 1, Segment: 0, Jobs: 0,
		DimT: 512, NumOverlap: 4,
	}

	// 1. User override YAML (with legacy fallback).
	userYaml := resolveModelConfigYaml(name)
	if info, err := os.Stat(userYaml); err == nil && !info.IsDir() {
		if cfg, ok := parseModelYaml(userYaml); ok {
			log.Printf("INFO: model config for %s loaded from user YAML: dim_t=%d overlap=%.2f batch=%d chunk=%d shifts=%d segment=%.0f jobs=%d",
				name, cfg.SegmentSize, cfg.Overlap, cfg.BatchSize, cfg.ChunkSize, cfg.Shifts, cfg.Segment, cfg.Jobs)
			return cfg
		}
	}

	// 2. Generated manifest (single vocabulary with the app).
	if cfg, ok := readModelConfigFromManifest(name); ok {
		return cfg
	}

	// 3. UVR JSON fallback (shipped inference defaults, with legacy fallback).
	uvrJSON := resolveUVRModelConfigJSON(name)
	if info, err := os.Stat(uvrJSON); err == nil && !info.IsDir() {
		if cfg, ok := readUVRModelConfigJSON(uvrJSON); ok {
			log.Printf("INFO: model config for %s loaded from UVR JSON: dim_t=%d overlap=%.2f batch=%d chunk=%d shifts=%d segment=%.0f jobs=%d",
				name, cfg.SegmentSize, cfg.Overlap, cfg.BatchSize, cfg.ChunkSize, cfg.Shifts, cfg.Segment, cfg.Jobs)
			return cfg
		}
	}

	// 4. Model-shipped YAML.
	yamlPath := findModelYaml(name)
	if yamlPath == "" {
		return defaults
	}
	cfg, ok := parseModelYaml(yamlPath)
	if !ok {
		return defaults
	}

	// Sanitize: training YAMLs often contain huge dim_t values that are not valid
	// for inference (e.g. 3105). Clamp to a safe range.
	if cfg.SegmentSize > 2048 || cfg.SegmentSize < 64 {
		log.Printf("WARN: model %s shipped YAML has dim_t=%d; using inference default %d", name, cfg.SegmentSize, defaults.SegmentSize)
		cfg.SegmentSize = defaults.SegmentSize
		cfg.DimT = defaults.SegmentSize
	}
	if cfg.NumOverlap < 1 {
		cfg.NumOverlap = 4
	}
	if cfg.Overlap <= 0 || cfg.Overlap >= 1 {
		cfg.Overlap = 1.0 / float64(cfg.NumOverlap)
	}
	if cfg.BatchSize < 1 {
		cfg.BatchSize = 1
	}
	if cfg.Shifts < 1 {
		cfg.Shifts = 1
	}
	cfg.Segment = clampDemucsSegment(cfg.Segment)

	log.Printf("INFO: model config for %s loaded from shipped YAML (sanitized): dim_t=%d overlap=%.2f batch=%d chunk=%d shifts=%d segment=%.0f jobs=%d",
		name, cfg.SegmentSize, cfg.Overlap, cfg.BatchSize, cfg.ChunkSize, cfg.Shifts, cfg.Segment, cfg.Jobs)
	return cfg
}

// writeModelConfigToYaml writes inference parameters to the user-saved model YAML
// at config/model_configs/<name>.yaml. It never modifies model-shipped YAMLs.
func writeModelConfigToYaml(name string, cfg ModelConfigResponse) error {
	// Round the segment to a whole second but do not silently clamp it; invalid
	// values are rejected with a clear error.
	cfg.Segment = roundDemucsSegment(cfg.Segment)
	if err := validateModelConfig(name, cfg); err != nil {
		return err
	}

	// UI "Segment Size" is dim_t directly; num_overlap is derived from overlap.
	numOverlap := cfg.NumOverlap
	if numOverlap <= 0 {
		numOverlap = 4
		if cfg.Overlap > 0 && cfg.Overlap < 1 {
			numOverlap = int(math.Round(1.0 / cfg.Overlap))
		}
	}
	if numOverlap < 1 {
		numOverlap = 1
	}
	batchSize := cfg.BatchSize
	if batchSize < 0 {
		batchSize = 0
	}
	chunkSize := cfg.ChunkSize
	if chunkSize < 0 {
		chunkSize = 0
	}

	yamlPath := modelConfigYamlPath(name)
	if err := os.MkdirAll(filepath.Dir(yamlPath), 0o755); err != nil {
		return fmt.Errorf("failed to create model config directory: %w", err)
	}

	var doc yaml.Node
	sourceYaml := resolveModelConfigYaml(name)
	if _, err := os.Stat(sourceYaml); err == nil {
		data, err := os.ReadFile(sourceYaml)
		if err != nil {
			return fmt.Errorf("failed to read existing YAML: %w", err)
		}
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("failed to parse existing YAML: %w", err)
		}
	} else {
		raw := fmt.Sprintf("inference:\n  dim_t: %d\n  num_overlap: %d\n  batch_size: %d\n  chunk_size: %d\ndemucs:\n  shifts: %d\n  segment: %s\n  jobs: %d\n",
			cfg.SegmentSize, numOverlap, batchSize, chunkSize, cfg.Shifts, strconv.FormatFloat(cfg.Segment, 'f', -1, 64), cfg.Jobs)
		if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
			return fmt.Errorf("failed to seed YAML: %w", err)
		}
	}

	if len(doc.Content) == 0 {
		root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		doc.Content = append(doc.Content, root)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("YAML root is not a mapping")
	}

	// Update inference section
	infNode := findYamlChildNode(root, "inference")
	if infNode == nil || infNode.Kind != yaml.MappingNode {
		infNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "inference"},
			infNode,
		)
	}
	setYamlChildInt(infNode, "dim_t", cfg.SegmentSize)
	setYamlChildInt(infNode, "num_overlap", numOverlap)
	setYamlChildInt(infNode, "batch_size", batchSize)
	setYamlChildInt(infNode, "chunk_size", chunkSize)

	// Update Demucs-specific section
	demNode := findYamlChildNode(root, "demucs")
	if demNode == nil || demNode.Kind != yaml.MappingNode {
		demNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "demucs"},
			demNode,
		)
	}
	setYamlChildInt(demNode, "shifts", cfg.Shifts)
	setYamlChildFloat(demNode, "segment", cfg.Segment)
	setYamlChildInt(demNode, "jobs", cfg.Jobs)

	out, err := yaml.Marshal(&doc)
	if err != nil {
		return fmt.Errorf("failed to marshal YAML: %w", err)
	}

	if err := os.WriteFile(yamlPath, out, 0644); err != nil {
		return fmt.Errorf("failed to write YAML: %w", err)
	}
	return nil
}

// setYamlChildInt sets or adds an integer scalar child in a mapping node.
func setYamlChildInt(node *yaml.Node, key string, value int) {
	for i := 0; i < len(node.Content)-1; i += 2 {
		if node.Content[i].Value == key {
			node.Content[i+1].Value = strconv.Itoa(value)
			node.Content[i+1].Tag = "!!int"
			node.Content[i+1].Style = 0
			return
		}
	}
	// Not found, append
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: key, Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: strconv.Itoa(value), Tag: "!!int"},
	)
}

// setYamlChildFloat sets or adds a scalar child in a mapping node. Whole-number
// values are written as integers so the YAML type matches what callers such as
// the demucs CLI expect.
func setYamlChildFloat(node *yaml.Node, key string, value float64) {
	formatted := strconv.FormatFloat(value, 'f', -1, 64)
	tag := "!!float"
	if value == math.Trunc(value) {
		tag = "!!int"
	}
	for i := 0; i < len(node.Content)-1; i += 2 {
		if node.Content[i].Value == key {
			node.Content[i+1].Value = formatted
			node.Content[i+1].Tag = tag
			node.Content[i+1].Style = 0
			return
		}
	}
	// Not found, append
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: key, Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: formatted, Tag: tag},
	)
}

// setYamlChild sets or adds a scalar child in a mapping node.
func setYamlChild(node *yaml.Node, key, value string) {
	for i := 0; i < len(node.Content)-1; i += 2 {
		if node.Content[i].Value == key {
			node.Content[i+1].Value = value
			node.Content[i+1].Tag = "!!str"
			return
		}
	}
	// Not found, append
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: key, Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: value, Tag: "!!str", Style: yaml.DoubleQuotedStyle},
	)
}

// contains reports whether slice s contains the string v.
func contains(s []string, v string) bool {
	for _, e := range s {
		if e == v {
			return true
		}
	}
	return false
}

// roundDemucsSegment rounds a Demucs segment value to the nearest whole
// second. Zero and negative values mean "auto" and are returned as 0.
func roundDemucsSegment(v float64) float64 {
	if v <= 0 {
		return 0
	}
	return math.Round(v)
}

// clampDemucsSegment clamps a Demucs segment value to the valid integer range
// accepted by the demucs CLI. It is used only when reading model-shipped YAMLs
// that may contain training-only values; user-saved configs are validated, not
// silently clamped.
// Zero means "auto" and is returned as-is; values are rounded to the nearest
// integer and limited to [1, 7].
func clampDemucsSegment(v float64) float64 {
	if v <= 0 {
		return 0
	}
	rounded := math.Round(v)
	if rounded < 1 {
		return 1
	}
	if rounded > 7 {
		return 7
	}
	return rounded
}

// handleModelsConfig saves or retrieves per-model inference flags.
// GET  /api/models/{name}/config  — returns effective values + defaults + ranges.
// POST /api/models/{name}/config  — validates and writes user overrides.
func (s *Server) handleModelsConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	name := r.PathValue("name")
	if name == "" {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "missing model name"})
		return
	}

	if r.Method == http.MethodGet {
		resp, err := getModelFlagsResponse(name)
		if err != nil {
			log.Printf("ERROR: failed to read model flags for %s: %v", name, err)
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(resp)
		return
	}

	if r.Method == http.MethodPost {
		updates, err := decodeFlagUpdates(r)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}

		if err := saveModelFlags(name, updates); err != nil {
			log.Printf("ERROR: failed to save model flags for %s: %v", name, err)
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{
			"ok":     "true",
			"detail": fmt.Sprintf("config saved for model %s", name),
		})
		return
	}

	w.WriteHeader(http.StatusMethodNotAllowed)
	json.NewEncoder(w).Encode(map[string]string{"error": "method not allowed"})
}

// decodeFlagUpdates accepts either {"flags": {"segment_size": 256}} or
// {"flags": [{"name": "segment_size", "value": 256}]}.
func decodeFlagUpdates(r *http.Request) ([]ModelFlagValue, error) {
	var body struct {
		Flags json.RawMessage `json:"flags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("invalid JSON")
	}

	// Try object form first.
	var obj map[string]interface{}
	if err := json.Unmarshal(body.Flags, &obj); err == nil {
		var updates []ModelFlagValue
		for k, v := range obj {
			updates = append(updates, ModelFlagValue{Name: k, Value: v})
		}
		return updates, nil
	}

	// Fall back to array form.
	var arr []ModelFlagValue
	if err := json.Unmarshal(body.Flags, &arr); err != nil {
		return nil, fmt.Errorf("flags must be an object or an array")
	}
	return arr, nil
}

// allowedFilenameChars matches characters that are safe to keep in a song
// filename. This includes Unicode letters and digits, spaces, and common
// punctuation used in song titles (parentheses, commas, apostrophes,
// ampersand, exclamation marks, etc.). Anything not matched is replaced with
// an underscore during sanitization.
var allowedFilenameChars = regexp.MustCompile(`[^\p{L}\p{N}\s\-_.(),'’&!?+=\[\]{}#@%~]`)

// whitespaceCollapse collapses consecutive whitespace characters into a single space.
var whitespaceCollapse = regexp.MustCompile(`\s+`)

// audioExtensions is the set of audio extensions considered valid for uploads.
// It is built from audio.SupportedExtensions for a single source of truth.
var audioExtensions = func() map[string]bool {
	m := make(map[string]bool)
	for _, ext := range audio.SupportedExtensions() {
		m[strings.ToLower(ext)] = true
	}
	return m
}()

// sanitizeFilenameStem replaces unsafe characters with underscores and
// collapses consecutive spaces. It preserves letters (including accented
// ones), digits and common song-name punctuation.
func sanitizeFilenameStem(stem string) string {
	sanitized := allowedFilenameChars.ReplaceAllString(stem, "_")
	sanitized = whitespaceCollapse.ReplaceAllString(sanitized, " ")
	return strings.TrimSpace(sanitized)
}

// sanitizeUploadFilename validates and sanitizes a raw upload filename. It
// rejects empty names, path separators, traversal sequences, unsupported
// extensions and consecutive audio extensions. Any other problematic
// characters are replaced with underscores, while letters (including
// accented ones), digits and common song-name punctuation are preserved. The
// original extension case is preserved.
func sanitizeUploadFilename(name string) (string, error) {
	if name == "" {
		return "", errors.New("empty filename")
	}

	// filepath.Base removes any directory prefix, but we still reject names
	// that explicitly contain separators or traversal markers.
	base := filepath.Base(name)
	if base != name || strings.Contains(name, "\\") || strings.Contains(name, "/") {
		return "", errors.New("path separators not allowed")
	}
	if strings.Contains(name, "..") {
		return "", errors.New("path traversal not allowed")
	}

	origExt := filepath.Ext(name)
	ext := strings.ToLower(origExt)
	if ext == "" {
		return "", errors.New("missing file extension")
	}
	if !audioExtensions[ext] {
		return "", errors.New("unsupported audio extension")
	}

	// Reject double audio extensions such as song.mp3.flac.
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if prevExt := strings.ToLower(filepath.Ext(stem)); prevExt != "" && audioExtensions[prevExt] {
		return "", errors.New("consecutive audio extensions not allowed")
	}

	cleanStem := sanitizeFilenameStem(stem)
	if cleanStem == "" {
		cleanStem = "audio"
	}

	return cleanStem + origExt, nil
}

// extractRawUploadFilename returns the raw filename parameter from the first
// multipart file part in r without Go's path normalization. It restores r.Body
// so that r.FormFile can still be called afterwards.
func extractRawUploadFilename(r *http.Request) (string, error) {
	contentType := r.Header.Get("Content-Type")
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "", err
	}
	boundary, ok := params["boundary"]
	if !ok {
		return "", errors.New("missing multipart boundary")
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		return "", err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if part.FormName() != "file" {
			continue
		}
		disp := part.Header.Get("Content-Disposition")
		_, dispParams, err := mime.ParseMediaType(disp)
		if err != nil {
			return "", err
		}
		if raw := dispParams["filename"]; raw != "" {
			return raw, nil
		}
	}
	return "", errors.New("no file part found")
}

// handleUpload accepts a multipart file upload and saves it to disk.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	// Validate the raw filename before Go's multipart parser normalizes away
	// path traversal markers such as "../".
	rawName, err := extractRawUploadFilename(r)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "no file provided"})
		Log("backend", "error", "Upload failed: "+err.Error())
		return
	}
	safeName, err := sanitizeUploadFilename(rawName)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		Log("backend", "error", "Upload rejected: "+err.Error())
		return
	}

	// Determine input directory from the data-root helper.
	inputDir := mustSub("input")
	if _, err := os.Stat(inputDir); os.IsNotExist(err) {
		os.MkdirAll(inputDir, 0o755)
	}
	// Fix permissions so container user (1000:1000) can write
	os.Chmod(inputDir, 0777)

	// Check disk space before parsing the form (500MB max)
	var diskStat syscall.Statfs_t
	if err := syscall.Statfs(inputDir, &diskStat); err == nil {
		freeBytes := diskStat.Bavail * uint64(diskStat.Bsize)
		if freeBytes < 500<<20 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInsufficientStorage)
			json.NewEncoder(w).Encode(map[string]string{"error": "disk space too low for upload"})
			return
		}
	}

	// Limit to 500MB
	r.ParseMultipartForm(500 << 20)
	file, _, err := r.FormFile("file")
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "no file provided"})
		Log("backend", "error", "Upload failed: "+err.Error())
		return
	}
	defer file.Close()

	destPath := filepath.Join(inputDir, safeName)
	dst, err := os.Create(destPath)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "failed to save file"})
		Log("backend", "error", "Upload failed: "+err.Error())
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "failed to write file"})
		Log("backend", "error", "Upload failed: "+err.Error())
		return
	}

	Log("backend", "success", "Uploaded: "+safeName)

	containerPath := filepath.Join(inputDir, safeName)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"path": containerPath})
}

// handleUploadPitch accepts a multipart file upload and saves it to input_rubberband/.
func (s *Server) handleUploadPitch(w http.ResponseWriter, r *http.Request) {
	// Validate the raw filename before Go's multipart parser normalizes away
	// path traversal markers such as "../".
	rawName, err := extractRawUploadFilename(r)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "no file provided"})
		Log("backend", "error", "Pitch upload failed: "+err.Error())
		return
	}
	safeName, err := sanitizeUploadFilename(rawName)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		Log("backend", "error", "Pitch upload rejected: "+err.Error())
		return
	}

	inputDir := mustSub("input_rubberband")
	if _, err := os.Stat(inputDir); os.IsNotExist(err) {
		os.MkdirAll(inputDir, 0o755)
	}
	// Fix permissions so container user (1000:1000) can write
	os.Chmod(inputDir, 0777)

	var diskStat syscall.Statfs_t
	if err := syscall.Statfs(inputDir, &diskStat); err == nil {
		freeBytes := diskStat.Bavail * uint64(diskStat.Bsize)
		if freeBytes < 500<<20 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInsufficientStorage)
			json.NewEncoder(w).Encode(map[string]string{"error": "disk space too low for upload"})
			return
		}
	}

	r.ParseMultipartForm(500 << 20)
	file, _, err := r.FormFile("file")
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "no file provided"})
		Log("backend", "error", "Pitch upload failed: "+err.Error())
		return
	}
	defer file.Close()

	destPath := filepath.Join(inputDir, safeName)
	dst, err := os.Create(destPath)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "failed to save file"})
		Log("backend", "error", "Pitch upload failed: "+err.Error())
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "failed to write file"})
		Log("backend", "error", "Pitch upload failed: "+err.Error())
		return
	}

	Log("backend", "success", "Pitch upload: "+safeName)

	containerPath := filepath.Join(inputDir, safeName)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"path": containerPath})
}

// handleModelsCatalog returns the UVR model catalog (uvr_models.json) with
// per-model downloaded flags by comparing against the filesystem.
// GET /api/models/catalog
func (s *Server) handleModelsCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	catalog, err := loadUVRCatalog()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{
			"error": "failed to read uvr_models.json catalog file",
		})
		return
	}

	// Build a set of downloaded model filenames from the filesystem
	downloadedFiles := make(map[string]bool)
	for _, m := range listModels().Models {
		// Match without extension (m.Name is stripped of extension)
		downloadedFiles[m.Name] = true
		// Also try common extensions to match against Filename in catalog
		for _, ext := range []string{".pth", ".onnx", ".ckpt", ".th", ".safetensors", ".yaml"} {
			downloadedFiles[m.Name+ext] = true
		}
	}

	// Tag each catalog entry as downloaded if its filename exists on disk
	for i := range catalog {
		catalog[i].Source = "uvr"
		if downloadedFiles[catalog[i].Filename] ||
			downloadedFiles[catalog[i].Name] {
			catalog[i].Downloaded = true
		}
	}

	// Filter out entries with size_mb == 0 (yaml configs, dependencies).
	// They are still needed in uvr_models.json for dependency resolution
	// during downloads, but should not appear in the catalog UI.
	filtered := make([]UVRModelEntry, 0, len(catalog))
	for _, entry := range catalog {
		if entry.SizeMB > 0 {
			filtered = append(filtered, entry)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(filtered)
}

// handlePitchFileServe serves generated pitch-shifted files from the output directory.
// GET /api/pitch/files/{song}/{pitch}/{file}
func (s *Server) handlePitchFileServe(w http.ResponseWriter, r *http.Request) {
	song := r.PathValue("song")
	pitchStr := r.PathValue("pitch")
	file := r.PathValue("file")

	// Path traversal guard
	song = filepath.Clean(song)
	pitchStr = filepath.Clean(pitchStr)
	file = filepath.Clean(file)
	if strings.Contains(file, "..") || strings.Contains(song, "..") || strings.Contains(pitchStr, "..") {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	outputBase := mustSub("output")

	// Build path: /output/{song}/{song}_pitch{pitch}/{file}
	filePath := filepath.Join(outputBase, song, song+"_pitch"+pitchStr, file)

	// Verify the file is inside the output directory
	absPath, err := filepath.Abs(filePath)
	if err != nil || !strings.HasPrefix(absPath, filepath.Clean(outputBase)+string(filepath.Separator)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	http.ServeFile(w, r, absPath)
}

// handleFileServe serves generated output files from the project output directory.
func (s *Server) handleFileServe(w http.ResponseWriter, r *http.Request) {
	song := r.PathValue("song")
	file := r.PathValue("file")

	// Prevent directory traversal
	song = filepath.Clean(song)
	file = filepath.Clean(file)

	outputPrefix := mustSub("output")
	filePath := filepath.Join(outputPrefix, song, file)

	// Verify the file is inside the output directory
	absPath, err := filepath.Abs(filePath)
	if err != nil || !strings.HasPrefix(absPath, outputPrefix+string(filepath.Separator)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	http.ServeFile(w, r, absPath)
}

// handleBackendStart is no longer supported in unified container mode.
func (s *Server) handleBackendStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error":  "no longer supported in unified container",
		"detail": "Backend is already running (unified container)",
	})
}

// handleBackendStop is no longer supported in unified container mode.
func (s *Server) handleBackendStop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error":  "no longer supported in unified container",
		"detail": "Stop not applicable in unified container",
	})
}

// handleBackendRestart is no longer supported in unified container mode.
func (s *Server) handleBackendRestart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error":  "no longer supported in unified container",
		"detail": "Restart not applicable in unified container",
	})
}

// handleDeleteSong deletes the entire output directory for a song.
func (s *Server) handleDeleteSong(w http.ResponseWriter, r *http.Request) {
	song := r.PathValue("song")
	song = filepath.Clean(song)

	outputPrefix := mustSub("output")
	dirPath := filepath.Join(outputPrefix, song)

	// Verify inside output/
	absPath, err := filepath.Abs(dirPath)
	if err != nil || !strings.HasPrefix(absPath, outputPrefix+string(filepath.Separator)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	if _, err := os.Stat(absPath); os.IsNotExist(err) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"error": "song not found"})
		return
	}

	files, bytesFreed := dirUsage(absPath)

	if err := os.RemoveAll(absPath); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	logDeletion(r, "output-song", "output/"+song, files, bytesFreed)

	// Remove job from queue tracking if present
	s.jobsMu.Lock()
	delete(s.jobs, song)
	s.jobsMu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{"deleted": true, "song": song})
}

// handleDeleteFile deletes a single file within the output directory.
func (s *Server) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	file := r.URL.Query().Get("file")
	if file == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "missing file parameter"})
		return
	}

	file = filepath.Clean(file)

	// B6: Prevent deleting files inside pitch subdirectories via this endpoint
	if strings.Contains(filepath.Dir(file), "_pitch") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "cannot delete files in pitch subdirectories"})
		return
	}

	outputPrefix := mustSub("output")
	filePath := filepath.Join(outputPrefix, file)

	// Verify inside output/
	absPath, err := filepath.Abs(filePath)
	if err != nil || !strings.HasPrefix(absPath, outputPrefix+string(filepath.Separator)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	info, err := os.Stat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]string{"error": "file not found"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	fileBytes := info.Size()

	if err := os.Remove(absPath); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	logDeletion(r, "stem", "output/"+file, 1, fileBytes)

	// Update the in-memory job for this song so the deleted stem is removed
	// from job.Files. If no files remain, drop the job from tracking so the
	// queue state stays consistent with disk.
	song := filepath.Dir(file)
	if song != "" && song != "." {
		s.jobsMu.Lock()
		if job, ok := s.jobs[song]; ok {
			base := filepath.Base(file)
			filtered := make([]FileEntry, 0, len(job.Files))
			for _, f := range job.Files {
				if f.Name != base {
					filtered = append(filtered, f)
				}
			}
			job.Files = filtered
			if len(job.Files) == 0 {
				delete(s.jobs, song)
			}
		}
		s.jobsMu.Unlock()
	}

	// Don't clear the status file for single-stem deletion; the pipeline is still valid.
	// Only handleDeleteSong (the whole directory delete) clears the status.

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{"deleted": true, "file": file})
}

// handleDeleteInput deletes a file from the input directory.
// DELETE /api/inputs/{name}
func (s *Server) handleDeleteInput(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	name = filepath.Clean(name)

	inputPrefix := mustSub("input")
	filePath := filepath.Join(inputPrefix, name)

	// Verify inside input/
	absPath, err := filepath.Abs(filePath)
	if err != nil || !strings.HasPrefix(absPath, inputPrefix) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	info, err := os.Stat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]string{"error": "input file not found"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	fileBytes := info.Size()

	if err := os.Remove(absPath); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	logDeletion(r, "input-upload", "input/"+name, 1, fileBytes)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{"deleted": true, "file": name})
}

// handleDeletePitchUpload deletes a file from input_rubberband/.
// DELETE /api/uploads/pitch/{name}
func (s *Server) handleDeletePitchUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	name = filepath.Clean(name)

	inputPrefix := mustSub("input_rubberband")
	filePath := filepath.Join(inputPrefix, name)

	// Verify inside input_rubberband/
	absPath, err := filepath.Abs(filePath)
	if err != nil || !strings.HasPrefix(absPath, inputPrefix) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	info, err := os.Stat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]string{"error": "pitch upload not found"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	fileBytes := info.Size()

	if err := os.Remove(absPath); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}

	logDeletion(r, "pitch-upload", "input_rubberband/"+name, 1, fileBytes)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{"deleted": true, "file": name})
}

// findProjectRoot walks up from the current directory until it finds a VERSION file,
// then returns that directory. If ONDA_ROOT is set, it uses that directly.
// Returns "." if not found.
func findProjectRoot() string {
	if root := os.Getenv("ONDA_ROOT"); root != "" {
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			return root
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "VERSION")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "."
}
