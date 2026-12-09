package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)


// fakeAudioWav creates a silent mono WAV of the given duration using ffmpeg.
// It skips the test if ffmpeg/ffprobe are not available.
func fakeAudioWav(t *testing.T, path string, seconds int) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not available")
	}
	cmd := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono", "-t", fmt.Sprintf("%d", seconds), "-acodec", "pcm_s16le", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to create fake audio: %v: %s", err, string(out))
	}
}

func TestJobStateJSON_ExposesBlockedRetries(t *testing.T) {
	withRetries, err := json.Marshal(JobState{Song: "s", Status: "blocked_no_gpu", BlockedRetries: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(withRetries), `"blocked_retries":2`) {
		t.Fatalf("expected blocked_retries in JSON, got %s", withRetries)
	}

	withoutRetries, err := json.Marshal(JobState{Song: "s", Status: "waiting"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(withoutRetries), "blocked_retries") {
		t.Fatalf("expected blocked_retries omitted when zero, got %s", withoutRetries)
	}
}

func TestWorker_SingleVRAMScanForQueue(t *testing.T) {
	root := setupQueueTestRoot(t)

	shortPath1 := filepath.Join(root, "input", "song1.wav")
	shortPath2 := filepath.Join(root, "input", "song2.wav")
	shortPath3 := filepath.Join(root, "input", "song3.wav")
	longPath := filepath.Join(root, "input", "song4.wav")
	fakeAudioWav(t, shortPath1, 10)
	fakeAudioWav(t, shortPath2, 10)
	fakeAudioWav(t, shortPath3, 10)
	fakeAudioWav(t, longPath, 600)

	// Disable VRAM sampling so we count only queue-level scans.
	origSampler := swapRecordMeasuredVRAMPeak(func(context.Context, string, string, VRAMConfig, <-chan bool) {})
	defer swapRecordMeasuredVRAMPeak(origSampler)

	var calls atomic.Int32
	origGPU := gpuInfoProvider
	defer func() { gpuInfoProvider = origGPU }()
	gpuInfoProvider = func() GPUInfoResponse {
		n := calls.Add(1)
		if n == 1 {
			return GPUInfoResponse{OK: true, VRAMFreeMB: 50000, VRAMTotalMB: 50000}
		}
		return GPUInfoResponse{OK: true, VRAMFreeMB: 1000, VRAMTotalMB: 50000}
	}

	fakePipeline := filepath.Join(root, "pipeline.sh")
	if err := os.WriteFile(fakePipeline, []byte(fakePipelineScript("vocals.wav")), 0o755); err != nil {
		t.Fatalf("failed to write fake pipeline: %v", err)
	}

	s := &Server{
		mux:      http.NewServeMux(),
		jobQueue: make(chan JobRequest, 10),
		jobs:     make(map[string]*JobState),
	}

	queueJob := func(song, input, modelFlag, modelName string) {
		t.Helper()
		var cfg SeparateRequest
		switch modelFlag {
		case "demucs":
			cfg = SeparateRequest{Input: input, DemucsModel: modelName}
		default:
			cfg = SeparateRequest{Input: input, VocalModel: modelName}
		}
		job := JobRequest{
			Song: song,
			Args: []string{
				fakePipeline,
				"--" + modelFlag + "-model", modelName,
				input,
				"--output", filepath.Join(root, "output", song),
			},
			Config: cfg,
		}
		req := jobVRAMRequirement(job)
		s.jobsMu.Lock()
		s.jobs[song] = &JobState{
			Song:         song,
			Status:       "waiting",
			Request:      job,
			VRAMRequired: req,
		}
		s.jobsMu.Unlock()
		s.jobQueue <- job
	}

	// First three jobs use a small Demucs model so they all fit under one scan.
	queueJob("song1", shortPath1, "demucs", "htdemucs_ft")
	queueJob("song2", shortPath2, "demucs", "htdemucs_ft")
	queueJob("song3", shortPath3, "demucs", "htdemucs_ft")

	go s.worker()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		s.jobsMu.RLock()
		done := true
		for _, song := range []string{"song1", "song2", "song3"} {
			st := s.jobs[song].Status
			if st != "done" && st != "error" && st != "blocked_no_gpu" {
				done = false
				break
			}
		}
		s.jobsMu.RUnlock()
		if done {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("timeout waiting for first three jobs")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 GPU scan for the whole queue, got %d", got)
	}

	// The fourth job uses a more demanding model, so its VRAM requirement
	// exceeds the previously validated maximum and must trigger exactly one
	// more scan.
	queueJob("song4", shortPath1, "vocal", "BS_Roformer_Viperx")

	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	for {
		s.jobsMu.RLock()
		st := s.jobs["song4"].Status
		s.jobsMu.RUnlock()
		if st == "done" || st == "error" || st == "blocked_no_gpu" {
			break
		}
		select {
		case <-ctx2.Done():
			t.Fatal("timeout waiting for fourth job")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}

	if got := calls.Load(); got != 2 {
		t.Fatalf("expected 2 GPU scans total, got %d", got)
	}
}

func TestRunSinglePipeline_OOMRetryOnce(t *testing.T) {
	root := setupQueueTestRoot(t)
	mockResourceProviders(t)

	// Counter file lets the fake pipeline fail once with an OOM message and
	// succeed on the second attempt.
	counterPath := filepath.Join(root, "oom-counter.txt")
	if err := os.WriteFile(counterPath, []byte("0"), 0o644); err != nil {
		t.Fatalf("failed to write counter: %v", err)
	}

	script := `#!/bin/bash
set -euo pipefail
output=""
while [[ $# -gt 0 ]]; do
	case "$1" in
		--output)
			shift
			output="${1:-}"
			;;
	esac
	shift
done
if [[ -z "$output" ]]; then
	echo "fake pipeline: missing required --output" >&2
	exit 1
fi
case "$output" in
	/*) ;;
	*)
		echo "fake pipeline: --output must be an absolute path, got: $output" >&2
		exit 1
		;;
esac
mkdir -p "$output"
counter_file="` + counterPath + `"
count=$(cat "$counter_file" 2>/dev/null || echo 0)
if [[ "$count" == "0" ]]; then
	echo "1" > "$counter_file"
	echo "CUDA out of memory" >&2
	exit 1
fi
echo "2" > "$counter_file"
echo "stem" > "$output/vocals.wav"
`
	fakePipeline := filepath.Join(root, "pipeline-oom.sh")
	if err := os.WriteFile(fakePipeline, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to write fake pipeline: %v", err)
	}

	s := &Server{jobs: make(map[string]*JobState)}
	state := &JobState{Song: "song", Status: "waiting"}
	s.jobs["song"] = state
	job := JobRequest{
		Song: "song",
		Args: []string{fakePipeline, "--vocal-model", "/app/data/models/VR_Models/BS_Roformer_Viperx", filepath.Join(root, "input", "song.wav"), "--output", filepath.Join(root, "output", "song")},
	}

	s.runSinglePipeline(job, state)

	if state.Status != "done" {
		t.Errorf("expected done after OOM retry, got %q: %s", state.Status, state.Error)
	}
	count, err := os.ReadFile(counterPath)
	if err != nil {
		t.Fatalf("failed to read counter: %v", err)
	}
	if strings.TrimSpace(string(count)) != "2" {
		t.Errorf("expected counter=2 after one retry, got %q", string(count))
	}
}

func TestExpireBlockedJobs_RetriesBlockedJob(t *testing.T) {
	setupQueueTestRoot(t)
	s := newQueueTestServer(t)

	jobReq := JobRequest{Song: "blocked_song", Args: []string{"arg"}, Config: SeparateRequest{Input: "/app/input/blocked_song.wav"}}
	s.jobs["blocked_song"] = &JobState{
		Song:      "blocked_song",
		Status:    "blocked_no_gpu",
		StartedAt: time.Now().Add(-(blockedAutoFailSeconds + 5) * time.Second),
		Request:   jobReq,
	}

	s.queueVramMu.Lock()
	s.queueVramChecked = true
	s.queueVramMaxRequired = 1234
	s.queueVramMu.Unlock()

	s.expireBlockedJobs()

	s.jobsMu.RLock()
	state := s.jobs["blocked_song"]
	if state.Status != "waiting" {
		t.Errorf("expected status waiting, got %q", state.Status)
	}
	if state.BlockedRetries != 1 {
		t.Errorf("expected BlockedRetries=1, got %d", state.BlockedRetries)
	}
	if time.Since(state.StartedAt) > 5*time.Second {
		t.Errorf("expected StartedAt to be recent, got %v", state.StartedAt)
	}
	s.jobsMu.RUnlock()

	select {
	case got := <-s.jobQueue:
		if got.Song != "blocked_song" {
			t.Errorf("expected queued request for blocked_song, got %q", got.Song)
		}
	default:
		t.Error("expected request to be requeued")
	}

	s.queueVramMu.Lock()
	checked := s.queueVramChecked
	maxReq := s.queueVramMaxRequired
	s.queueVramMu.Unlock()
	if checked {
		t.Error("expected queueVramChecked to be reset")
	}
	if maxReq != 0 {
		t.Errorf("expected queueVramMaxRequired=0, got %d", maxReq)
	}
}

func TestExpireBlockedJobs_SkipsWhenProcessing(t *testing.T) {
	setupQueueTestRoot(t)
	s := newQueueTestServer(t)

	s.jobs["running_song"] = &JobState{
		Song:      "running_song",
		Status:    "processing",
		StartedAt: time.Now(),
	}
	s.jobs["blocked_song"] = &JobState{
		Song:      "blocked_song",
		Status:    "blocked_no_gpu",
		StartedAt: time.Now().Add(-(blockedAutoFailSeconds + 5) * time.Second),
		Request:   JobRequest{Song: "blocked_song"},
	}

	s.expireBlockedJobs()

	s.jobsMu.RLock()
	state := s.jobs["blocked_song"]
	if state.Status != "blocked_no_gpu" {
		t.Errorf("expected status blocked_no_gpu when another job is processing, got %q", state.Status)
	}
	if state.BlockedRetries != 0 {
		t.Errorf("expected BlockedRetries=0, got %d", state.BlockedRetries)
	}
	s.jobsMu.RUnlock()

	select {
	case <-s.jobQueue:
		t.Error("did not expect a request to be requeued while another job is processing")
	default:
	}
}

func TestExpireBlockedJobs_FailsAfterMaxRetries(t *testing.T) {
	setupQueueTestRoot(t)
	s := newQueueTestServer(t)

	s.jobs["blocked_song"] = &JobState{
		Song:           "blocked_song",
		Status:         "blocked_no_gpu",
		BlockedReason:  "insufficient_vram",
		BlockedRetries: maxBlockedRetries,
		StartedAt:      time.Now().Add(-(blockedAutoFailSeconds + 5) * time.Second),
		Request:        JobRequest{Song: "blocked_song"},
	}

	s.expireBlockedJobs()

	s.jobsMu.RLock()
	state := s.jobs["blocked_song"]
	if state.Status != "error" {
		t.Errorf("expected status error after max retries, got %q", state.Status)
	}
	if state.Error == "" {
		t.Error("expected an error message after max retries")
	}
	s.jobsMu.RUnlock()

	select {
	case <-s.jobQueue:
		t.Error("did not expect a request to be requeued after max retries")
	default:
	}
}

func TestHandleQueueClear_ResetsVRAMScan(t *testing.T) {
	setupQueueTestRoot(t)
	s := newQueueTestServer(t)

	s.jobsMu.Lock()
	s.jobs["song"] = &JobState{Song: "song", Status: "waiting"}
	s.jobsMu.Unlock()

	s.queueVramMu.Lock()
	s.queueVramChecked = true
	s.queueVramMaxRequired = 1234
	s.queueVramMu.Unlock()

	req := httptest.NewRequest(http.MethodDelete, "/api/queue", nil)
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	s.queueVramMu.Lock()
	checked := s.queueVramChecked
	maxReq := s.queueVramMaxRequired
	s.queueVramMu.Unlock()

	if checked {
		t.Error("expected queueVramChecked to be reset")
	}
	if maxReq != 0 {
		t.Errorf("expected queueVramMaxRequired=0, got %d", maxReq)
	}
}

func TestWorker_ResetsVRAMScanForNewQueue(t *testing.T) {
	root := setupQueueTestRoot(t)

	// Create a dummy input file; handleSeparate only needs it to exist for
	// path normalization, the fake pipeline does not read it.
	inputPath := filepath.Join(root, "input", "song1.wav")
	fakeAudioWav(t, inputPath, 1)

	fakePipeline := filepath.Join(root, "pipeline.sh")
	if err := os.WriteFile(fakePipeline, []byte(fakePipelineScript("vocals.wav")), 0o755); err != nil {
		t.Fatalf("failed to write fake pipeline: %v", err)
	}
	t.Setenv("ONDA_PIPELINE_SCRIPT", fakePipeline)

	// Disable VRAM sampling so we count only queue-level scans.
	origSampler := swapRecordMeasuredVRAMPeak(func(context.Context, string, string, VRAMConfig, <-chan bool) {})
	defer swapRecordMeasuredVRAMPeak(origSampler)

	var calls atomic.Int32
	origGPU := gpuInfoProvider
	defer func() { gpuInfoProvider = origGPU }()
	gpuInfoProvider = func() GPUInfoResponse {
		calls.Add(1)
		return GPUInfoResponse{OK: true, VRAMFreeMB: 50000, VRAMTotalMB: 50000}
	}

	origRAM := hostMemoryProvider
	defer func() { hostMemoryProvider = origRAM }()
	hostMemoryProvider = func() (int, int, bool) {
		return 32000, 32000, true
	}

	s := newQueueTestServer(t)
	go s.worker()

	body := `{"input":"/app/input/song1.wav","vocal_model":"BS_Roformer_Viperx"}`
	req := httptest.NewRequest(http.MethodPost, "/api/separate", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for first queue, got %d: %s", rr.Code, rr.Body.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		s.jobsMu.RLock()
		st := s.jobs["song1"].Status
		s.jobsMu.RUnlock()
		if st == "done" || st == "error" || st == "blocked_no_gpu" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("timeout waiting for first job")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 GPU scan for first queue, got %d", got)
	}

	// Clear the queue manually; this must reset the VRAM scan state.
	reqClear := httptest.NewRequest(http.MethodDelete, "/api/queue", nil)
	rrClear := httptest.NewRecorder()
	s.mux.ServeHTTP(rrClear, reqClear)
	if rrClear.Code != http.StatusOK {
		t.Fatalf("expected 200 on clear, got %d: %s", rrClear.Code, rrClear.Body.String())
	}

	// Second queue after clear must trigger a fresh GPU scan.
	req2 := httptest.NewRequest(http.MethodPost, "/api/separate", strings.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	rr2 := httptest.NewRecorder()
	s.mux.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for second queue, got %d: %s", rr2.Code, rr2.Body.String())
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	for {
		s.jobsMu.RLock()
		st := s.jobs["song1"].Status
		s.jobsMu.RUnlock()
		if st == "done" || st == "error" || st == "blocked_no_gpu" {
			break
		}
		select {
		case <-ctx2.Done():
			t.Fatal("timeout waiting for second job")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}

	if got := calls.Load(); got != 2 {
		t.Fatalf("expected 2 GPU scans total (one per queue), got %d", got)
	}
}

func TestExpireBlockedJobs_ConcurrentWithValidate(t *testing.T) {
	setupQueueTestRoot(t)
	s := newQueueTestServer(t)

	// Force a GPU read failure so validateJobVRAM tries to mark a job as
	// blocked while expireBlockedJobs resets the queue-wide VRAM scan.
	origGPU := gpuInfoProvider
	defer func() { gpuInfoProvider = origGPU }()
	gpuInfoProvider = func() GPUInfoResponse {
		return GPUInfoResponse{OK: false, Error: "driver unavailable"}
	}

	blockedReq := JobRequest{Song: "blocked_song", Args: []string{"arg"}, Config: SeparateRequest{Input: "/app/input/blocked_song.wav"}}
	s.jobs["blocked_song"] = &JobState{
		Song:      "blocked_song",
		Status:    "blocked_no_gpu",
		StartedAt: time.Now().Add(-(blockedAutoFailSeconds + 5) * time.Second),
		Request:   blockedReq,
	}

	validateReq := JobRequest{Song: "validate_song", Args: []string{"arg"}, Config: SeparateRequest{Input: "/app/input/validate_song.wav"}}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for ctx.Err() == nil {
			s.validateJobVRAM(validateReq)
		}
	}()
	go func() {
		defer wg.Done()
		for ctx.Err() == nil {
			s.expireBlockedJobs()
		}
	}()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock detected: concurrent validateJobVRAM and expireBlockedJobs did not finish")
	}
}
