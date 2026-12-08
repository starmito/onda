package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// vramMeasuredFileName is the name of the persistent measured-VRAM store. It
// lives in the configuration directory so it survives container restarts.
const vramMeasuredFileName = "vram_measured.json"

// vramSampleInterval is the interval between GPU memory samples while a
// pipeline step is running.
const vramSampleInterval = 500 * time.Millisecond

// vramBaselineSamples is the number of initial samples used to establish the
// baseline VRAM level before the model is fully loaded.
const vramBaselineSamples = 3

// vramDurationBucketSec is kept only for backward compatibility with legacy
// store keys. Duration is no longer part of the lookup key because chunked
// inference does not grow VRAM with song length.
const vramDurationBucketSec = 30

// vramMinimumMeasurableFootprintMB is the smallest VRAM footprint we consider
// a real measurement. Anything below this is treated as a failed or empty job
// and is discarded so it cannot poison the store.
const vramMinimumMeasurableFootprintMB = 100

// vramMinimumReliableSamples is the minimum number of GPU readings required
// for a measurement to be trustworthy. A job that exits before this many
// samples is assumed to have failed before executing.
const vramMinimumReliableSamples = 2

// vramFlagNames enumerate the inference parameters that may be captured in a
// measured VRAM record. Uncaptured values act as wildcards during lookup.
const (
	vramFlagSegmentSize   = "segment_size"
	vramFlagChunkSize     = "chunk_size"
	vramFlagBatchSize     = "batch_size"
	vramFlagDemucsSegment = "demucs_segment"
	vramFlagNumOverlap    = "num_overlap"
	vramFlagShifts        = "shifts"
	vramFlagJobs          = "jobs"
)

// VRAMFlags stores the values of the inference parameters that were in effect
// when a measurement was taken. A field set to measuredParamUnused means the
// parameter was not captured and acts as a wildcard.
type VRAMFlags struct {
	SegmentSize   int `json:"segment_size,omitempty"`
	ChunkSize     int `json:"chunk_size,omitempty"`
	BatchSize     int `json:"batch_size,omitempty"`
	DemucsSegment int `json:"demucs_segment,omitempty"`
	NumOverlap    int `json:"num_overlap,omitempty"`
	Shifts        int `json:"shifts,omitempty"`
	Jobs          int `json:"jobs,omitempty"`
}

// MeasuredVRAMRecord stores one measured VRAM footprint in the persistent
// store. Both the historical maximum and the last observed peak are kept so
// the calculator can report the conservative maximum while still tracking
// recent values. Starting with v3.5.11 successful attempts are tracked
// separately so a failed job that peaks high cannot poison the representative
// value shown to the user.
type MeasuredVRAMRecord struct {
	PeakMBMax         int             `json:"peak_mb_max"`
	PeakMBLast        int             `json:"peak_mb_last"`
	PeakMBLastSuccess int             `json:"peak_mb_last_success,omitempty"`
	N                 int             `json:"n"`
	SuccessCount      int             `json:"success_count,omitempty"`
	LastTS            time.Time       `json:"last_ts"`
	LastSuccessTS     time.Time       `json:"last_success_ts,omitempty"`
	Duration          int             `json:"duration,omitempty"` // informational metadata only
	Flags             VRAMFlags       `json:"flags,omitempty"`
	Captured          map[string]bool `json:"captured,omitempty"` // empty = wildcard
}

// vramMeasuredStore persists measured VRAM peaks keyed by model, step type,
// device, effective flags and duration bucket.
type vramMeasuredStore struct {
	mu   sync.RWMutex
	path string
	data map[string]MeasuredVRAMRecord
}

// newVRAMMeasuredStore creates a store backed by path.
func newVRAMMeasuredStore(path string) *vramMeasuredStore {
	return &vramMeasuredStore{path: path, data: make(map[string]MeasuredVRAMRecord)}
}

// vramMeasuredStoreInstance is the singleton store. It is initialized lazily
// because configDir() depends on environment and tests may need to override it
// by resetting this variable.
var vramMeasuredStoreInstance *vramMeasuredStore
var vramMeasuredStoreOnce sync.Once

// getVRAMMeasuredStore returns the singleton store, creating it on first call.
// Tests may pre-assign vramMeasuredStoreInstance; in that case the lazy
// initialization is skipped so the test path is preserved.
func getVRAMMeasuredStore() *vramMeasuredStore {
	vramMeasuredStoreOnce.Do(func() {
		if vramMeasuredStoreInstance == nil {
			vramMeasuredStoreInstance = newVRAMMeasuredStore(filepath.Join(mustConfigDir(), vramMeasuredFileName))
			_ = vramMeasuredStoreInstance.load()
			seedMeasuredVRAMPeaks(vramMeasuredStoreInstance)
		}
	})
	return vramMeasuredStoreInstance
}

// resetVRAMMeasuredStoreForTests clears the singleton so the next call to
// getVRAMMeasuredStore() creates a fresh store. Tests must call this before
// overriding vramMeasuredStoreInstance directly.
func resetVRAMMeasuredStoreForTests() {
	vramMeasuredStoreOnce = sync.Once{}
	vramMeasuredStoreInstance = nil
}

func (s *vramMeasuredStore) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	// The store file has always been a JSON object; legacy keys carried a flag
	// hash and a duration bucket. Read it as the current type (the new fields
	// are optional) and migrate legacy keys to the wildcard format.
	var loaded map[string]MeasuredVRAMRecord
	if err := json.Unmarshal(data, &loaded); err != nil {
		return err
	}
	s.data = make(map[string]MeasuredVRAMRecord)
	for oldKey, rec := range loaded {
		// Discard corrupt or empty measurements so they cannot poison lookups.
		if rec.PeakMBMax <= 0 || rec.PeakMBMax < vramMinimumMeasurableFootprintMB {
			continue
		}
		wasLegacy := false
		newKey := migrateVRAMMeasuredKey(oldKey)
		if newKey != oldKey {
			wasLegacy = true
		}
		// Assign a GPU UUID to keys that do not have one. Measurements taken
		// before the current GPU was installed are marked "unknown" so they
		// cannot be confused with measurements taken on the current card.
		if isOldFormatVRAMKey(newKey) {
			newKey = insertGPUUUIDIntoKey(newKey, migrateGPUUUIDForTimestamp(rec.LastTS))
		}
		// Discard keys that contain internal resolved values or flags that do
		// not belong to the model family (e.g. demucs_segment on a RoFormer
		// model, chunk_size in samples, or negative segment_size).
		if !vramMeasuredKeyIsValid(newKey) {
			Log("pipeline", "warn", fmt.Sprintf("Discarding corrupt measured VRAM key on load: %s", newKey))
			continue
		}
		// Old records folded all flags into the hash, so we cannot know which
		// flags were captured. Treat them as wildcards so they still match
		// future lookups for the same model/step/device. New-format keys keep
		// their captured flags so exact-match lookup works.
		if wasLegacy {
			rec.Captured = nil
			rec.Flags = VRAMFlags{}
		}
		s.data[newKey] = rec
	}
	return nil
}

// isOldFormatVRAMKey reports whether a key uses the pre-GPU-UUID format:
// model|step|device or model|step|device|flag=value... Legacy hash/duration
// keys (model|step|device|hash|duration) are also considered old-format.
func isOldFormatVRAMKey(key string) bool {
	parts := strings.Split(key, "|")
	if len(parts) < 3 {
		return false
	}
	if len(parts) == 5 && !strings.Contains(parts[3], "=") && !strings.Contains(parts[4], "=") {
		return true
	}
	if len(parts) == 3 {
		return true
	}
	if len(parts) >= 4 && strings.Contains(parts[3], "=") {
		return true
	}
	return false
}

func (s *vramMeasuredStore) save() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o644)
}

// get returns the record for key, if any.
func (s *vramMeasuredStore) get(key string) (MeasuredVRAMRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.data[key]
	return r, ok
}

// findByPrefix returns all records whose key is exactly prefix or starts with
// prefix followed by "|" (i.e. records for the same model/step/device with
// additional captured flags).
func (s *vramMeasuredStore) findByPrefix(prefix string) []MeasuredVRAMRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var res []MeasuredVRAMRecord
	for k, v := range s.data {
		if k == prefix || strings.HasPrefix(k, prefix+"|") {
			res = append(res, v)
		}
	}
	return res
}

// hasKey reports whether the store has any record under the exact key.
func (s *vramMeasuredStore) hasKey(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.data[key]
	return ok
}

// record adds a new wildcard peak measurement for key. It is a convenience
// wrapper for callers that do not track per-flag metadata (mainly tests).
func (s *vramMeasuredStore) record(key string, peakMB, nSamples int) {
	s.recordMeasured(key, MeasuredVRAMRecord{
		PeakMBMax:  peakMB,
		PeakMBLast: peakMB,
		N:          nSamples,
		LastTS:     time.Now().UTC(),
	})
}

// recordMeasured adds or updates a peak measurement for key, preserving the
// captured flags when the record already exists. It never replaces a valid
// measurement with a zero or near-zero footprint. For backwards compatibility
// it treats the incoming measurement as a successful attempt.
func (s *vramMeasuredStore) recordMeasured(key string, rec MeasuredVRAMRecord) {
	s.recordMeasuredAttempt(key, rec, true)
}

// recordMeasuredAttempt adds or updates a peak measurement for key. The
// success flag tells the store whether the job that produced the peak finished
// without errors; only successful attempts update PeakMBLastSuccess and
// SuccessCount. A failed job that peaked high therefore cannot overwrite the
// representative value shown to the user.
func (s *vramMeasuredStore) recordMeasuredAttempt(key string, rec MeasuredVRAMRecord, success bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.data[key]
	// Reject measurements that are below the measurable threshold. This guards
	// against failed jobs that record a footprint of 0 MB and poison the store.
	if rec.PeakMBMax > 0 && rec.PeakMBMax < vramMinimumMeasurableFootprintMB {
		if r.PeakMBMax >= vramMinimumMeasurableFootprintMB {
			Log("pipeline", "warn", fmt.Sprintf("VRAM measurement discarded for %s: would overwrite valid %d MB with %d MB", key, r.PeakMBMax, rec.PeakMBMax))
			return
		}
		// If there is no previous valid measurement, still discard the invalid
		// value rather than creating a zero-footprint entry.
		Log("pipeline", "warn", fmt.Sprintf("VRAM measurement discarded for %s: footprint %d MB below threshold %d MB", key, rec.PeakMBMax, vramMinimumMeasurableFootprintMB))
		return
	}
	if rec.PeakMBMax > r.PeakMBMax {
		r.PeakMBMax = rec.PeakMBMax
	}
	if rec.PeakMBLast > 0 {
		r.PeakMBLast = rec.PeakMBLast
	} else if r.PeakMBLast == 0 {
		r.PeakMBLast = rec.PeakMBMax
	}
	r.N += rec.N
	if !rec.LastTS.IsZero() {
		r.LastTS = rec.LastTS
	}
	if success {
		r.SuccessCount++
		r.PeakMBLastSuccess = rec.PeakMBMax
		if !rec.LastTS.IsZero() {
			r.LastSuccessTS = rec.LastTS
		}
	}
	if r.Captured == nil {
		r.Captured = rec.Captured
		r.Flags = rec.Flags
		r.Duration = rec.Duration
	}
	s.data[key] = r
}

// vramMeasuredKey builds a stable lookup key for a model/step/device/gpu_uuid
// combination. Captured flags are appended deterministically so multiple
// measurements for the same model can coexist at different specificity levels.
// When captured is empty the key is a wildcard (model|step|device|gpu_uuid only).
func vramMeasuredKey(modelName, stepType, device string, cfg VRAMConfig, captured map[string]bool) string {
	return vramMeasuredKeyWithGPU(modelName, stepType, device, getGPUUUID(), cfg, captured)
}

// vramMeasuredKeyWithGPU is the testable version of vramMeasuredKey that lets
// callers pin the GPU UUID instead of querying the host.
func vramMeasuredKeyWithGPU(modelName, stepType, device, gpuUUID string, cfg VRAMConfig, captured map[string]bool) string {
	base := fmt.Sprintf("%s|%s|%s|%s",
		strings.ToLower(modelName),
		strings.ToLower(stepType),
		strings.ToLower(device),
		strings.ToLower(gpuUUID),
	)
	if len(captured) == 0 {
		return base
	}
	names := make([]string, 0, len(captured))
	for name := range captured {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(base)
	for _, name := range names {
		b.WriteString("|")
		b.WriteString(name)
		b.WriteString("=")
		b.WriteString(strconv.Itoa(vramFlagValue(cfg, name)))
	}
	return b.String()
}

// vramMeasuredKeyIsValid reports whether a key only contains flags and values
// that can be produced by the UI. It rejects internal resolved values (e.g.
// chunk_size in samples, segment_size=-1, demucs_segment on non-Demucs models)
// so corrupt legacy keys cannot poison lookups. Valid keys have the form
// model|step|device|gpu_uuid|[flag=value...].
func vramMeasuredKeyIsValid(key string) bool {
	parts := strings.Split(key, "|")
	if len(parts) < 4 {
		return false
	}
	stepType := strings.ToLower(parts[1])
	for i := 4; i < len(parts); i++ {
		kv := strings.SplitN(parts[i], "=", 2)
		if len(kv) != 2 {
			return false
		}
		name := kv[0]
		val, err := strconv.Atoi(kv[1])
		if err != nil {
			return false
		}
		switch name {
		case vramFlagSegmentSize:
			if val < 0 {
				return false
			}
		case vramFlagChunkSize:
			// chunk_size is always in seconds in the UI, range [0, 600].
			if val < 0 || val > 600 {
				return false
			}
		case vramFlagBatchSize, vramFlagNumOverlap, vramFlagShifts, vramFlagJobs:
			if val < 0 {
				return false
			}
		case vramFlagDemucsSegment:
			if stepType != "demucs" {
				return false
			}
			if val < 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// vramFlagValue returns the value of a named flag from a VRAMConfig.
func vramFlagValue(cfg VRAMConfig, name string) int {
	switch name {
	case vramFlagSegmentSize:
		return cfg.SegmentSize
	case vramFlagChunkSize:
		return cfg.ChunkSize
	case vramFlagBatchSize:
		return cfg.BatchSize
	case vramFlagDemucsSegment:
		return cfg.DemucsSegment
	case vramFlagNumOverlap:
		return cfg.NumOverlap
	case vramFlagShifts:
		return cfg.Shifts
	case vramFlagJobs:
		return cfg.Jobs
	}
	return 0
}

// vramFlagValueFromFlags returns the value of a named flag from a VRAMFlags.
func vramFlagValueFromFlags(flags VRAMFlags, name string) int {
	switch name {
	case vramFlagSegmentSize:
		return flags.SegmentSize
	case vramFlagChunkSize:
		return flags.ChunkSize
	case vramFlagBatchSize:
		return flags.BatchSize
	case vramFlagDemucsSegment:
		return flags.DemucsSegment
	case vramFlagNumOverlap:
		return flags.NumOverlap
	case vramFlagShifts:
		return flags.Shifts
	case vramFlagJobs:
		return flags.Jobs
	}
	return 0
}

// vramFlagsFromConfig converts a VRAMConfig to VRAMFlags.
func vramFlagsFromConfig(cfg VRAMConfig) VRAMFlags {
	return VRAMFlags{
		SegmentSize:   cfg.SegmentSize,
		ChunkSize:     cfg.ChunkSize,
		BatchSize:     cfg.BatchSize,
		DemucsSegment: cfg.DemucsSegment,
		NumOverlap:    cfg.NumOverlap,
		Shifts:        cfg.Shifts,
		Jobs:          cfg.Jobs,
	}
}

// vramFlagsCaptured decides which flags are relevant enough to be captured for
// a given step type. The captured set matches exactly the sliders shown in the
// UI for that family, so a measurement is stored and looked up with the same
// names and values the user sees.
func vramFlagsCaptured(cfg VRAMConfig, stepType string) map[string]bool {
	captured := make(map[string]bool)
	lowerStep := strings.ToLower(stepType)
	switch lowerStep {
	case "vocal", "roformer":
		captured[vramFlagSegmentSize] = true
		captured[vramFlagNumOverlap] = true
		captured[vramFlagChunkSize] = true
		captured[vramFlagBatchSize] = true
	case "demucs":
		captured[vramFlagDemucsSegment] = true
		captured[vramFlagShifts] = true
		captured[vramFlagJobs] = true
	case "scnet":
		captured[vramFlagSegmentSize] = true
		captured[vramFlagNumOverlap] = true
		captured[vramFlagChunkSize] = true
		captured[vramFlagBatchSize] = true
	case "mdx", "mdxnet":
		captured[vramFlagSegmentSize] = true
		captured[vramFlagNumOverlap] = true
		captured[vramFlagBatchSize] = true
	}
	return captured
}

// migrateVRAMMeasuredKey converts a legacy key (model|step|device|hash|duration)
// to the old-format wildcard key (model|step|device). Keys that already conform
// to the new format (model|step|device|gpu_uuid|[flags]) are returned unchanged.
func migrateVRAMMeasuredKey(oldKey string) string {
	parts := strings.Split(oldKey, "|")
	if len(parts) < 3 {
		return oldKey
	}
	// Legacy keys have exactly 5 segments and the last two are a hash and a
	// duration bucket (no '=').
	if len(parts) == 5 && !strings.Contains(parts[3], "=") && !strings.Contains(parts[4], "=") {
		return fmt.Sprintf("%s|%s|%s", strings.ToLower(parts[0]), strings.ToLower(parts[1]), strings.ToLower(parts[2]))
	}
	return oldKey
}

// gpuUUIDInstallDate is the date after which the current production GPU was
// installed. Measurements taken on or after this date without an explicit GPU
// UUID are assumed to belong to the current GPU; older ones are marked
// "unknown".
var gpuUUIDInstallDate = time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)

// migrateGPUUUIDForTimestamp decides which GPU UUID to assign to a measurement
// that was stored without one.
func migrateGPUUUIDForTimestamp(ts time.Time) string {
	if ts.IsZero() || ts.Before(gpuUUIDInstallDate) {
		return "unknown"
	}
	return getGPUUUID()
}

// insertGPUUUIDIntoKey inserts gpuUUID into an old-format key right after the
// device segment. Keys that already include a GPU UUID are returned unchanged.
// The UUID is lower-cased so it matches the normalization used by
// vramMeasuredKey regardless of how nvidia-smi reports it.
func insertGPUUUIDIntoKey(key, gpuUUID string) string {
	parts := strings.Split(key, "|")
	if len(parts) < 3 {
		return key
	}
	if len(parts) >= 4 && !strings.Contains(parts[3], "=") {
		return key
	}
	newParts := make([]string, 0, len(parts)+1)
	newParts = append(newParts, parts[0], parts[1], parts[2], strings.ToLower(gpuUUID))
	newParts = append(newParts, parts[3:]...)
	return strings.Join(newParts, "|")
}

// vramStepTypeForModel returns the canonical step type used for VRAM
// measurements and lookups. It matches classifyModelType so the calculator and
// the sampler agree on the same key.
func vramStepTypeForModel(modelName string) string {
	return classifyModelType(modelName)
}

// vramFlagsMatch reports whether a stored record matches the requested flags.
// Only the flags captured by the request are compared; any other flag acts as
// a wildcard. This lets a measurement taken with a wider captured set still
// match a query that only cares about a subset of flags.
func vramFlagsMatch(rec MeasuredVRAMRecord, req VRAMFlags, reqCaptured map[string]bool) bool {
	if len(reqCaptured) == 0 {
		return true
	}
	for name := range reqCaptured {
		// If the record did not capture this flag, it is a wildcard from the
		// record's side and still compatible with the request.
		if !rec.Captured[name] {
			continue
		}
		stored := vramFlagValueFromFlags(rec.Flags, name)
		requested := vramFlagValueFromFlags(req, name)
		if stored != requested {
			return false
		}
	}
	return true
}

// vramMeasuredMatchLevel describes how a measurement was found in the store.
type vramMeasuredMatchLevel string

const (
	// vramMeasuredMatchFlags means the measurement matched the queried flags.
	vramMeasuredMatchFlags vramMeasuredMatchLevel = "flags"
	// vramMeasuredMatchModel means only the model|step|device wildcard was found.
	vramMeasuredMatchModel vramMeasuredMatchLevel = "model"
)

// measuredVRAMValue returns the representative peak to show for a record.
// When the record tracks successful attempts, the last successful peak is used
// so a single failed job that consumed a lot of VRAM cannot poison the value.
// For legacy records without success metadata the historical maximum is used
// because there is no way to know which attempt succeeded.
func measuredVRAMValue(rec MeasuredVRAMRecord) int {
	if rec.SuccessCount > 0 && rec.PeakMBLastSuccess >= vramMinimumMeasurableFootprintMB {
		return rec.PeakMBLastSuccess
	}
	if rec.PeakMBMax >= vramMinimumMeasurableFootprintMB {
		return rec.PeakMBMax
	}
	if rec.PeakMBLast >= vramMinimumMeasurableFootprintMB {
		return rec.PeakMBLast
	}
	return 0
}

// capturesAll reports whether captured contains every flag in required.
func capturesAll(captured, required map[string]bool) bool {
	for name := range required {
		if !captured[name] {
			return false
		}
	}
	return true
}

// sortVRAMMeasuredMatches orders matches by specificity (most captured flags),
// then by conservative peak (highest), then by recency.
func sortVRAMMeasuredMatches(matches []MeasuredVRAMRecord) {
	sort.SliceStable(matches, func(i, j int) bool {
		si, sj := len(matches[i].Captured), len(matches[j].Captured)
		if si != sj {
			return si > sj
		}
		if matches[i].PeakMBMax != matches[j].PeakMBMax {
			return matches[i].PeakMBMax > matches[j].PeakMBMax
		}
		return matches[i].LastTS.After(matches[j].LastTS)
	})
}

// formatVRAMMeasuredFlags returns a human-readable description of the flags
// captured by a measurement. An empty captured set yields an empty string.
func formatVRAMMeasuredFlags(rec MeasuredVRAMRecord) string {
	if len(rec.Captured) == 0 {
		return ""
	}
	names := make([]string, 0, len(rec.Captured))
	for name := range rec.Captured {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, fmt.Sprintf("%s=%d", name, vramFlagValueFromFlags(rec.Flags, name)))
	}
	return strings.Join(parts, ", ")
}

// findMeasuredVRAMPeakInStore returns the representative measured peak and its
// record for the requested configuration. It only accepts an exact match:
// same model, same step, same device, same GPU UUID and same captured flags.
// The model-level wildcard is intentionally ignored for fits/vram_mb; it is
// exposed separately as historical_max_mb so the UI can still show the
// conservative maximum.
func findMeasuredVRAMPeakInStore(modelName, device string, cfg VRAMConfig) (MeasuredVRAMRecord, bool, vramMeasuredMatchLevel) {
	stepType := vramStepTypeForModel(modelName)
	captured := vramFlagsCaptured(cfg, stepType)
	key := vramMeasuredKey(modelName, stepType, device, cfg, captured)
	rec, ok := getVRAMMeasuredStore().get(key)
	if !ok || rec.N <= 0 {
		return MeasuredVRAMRecord{}, false, ""
	}
	return rec, true, vramMeasuredMatchFlags
}

// findHistoricalMaxVRAMInStore returns the model-level wildcard measurement for
// the current GPU, if any. It is used by the calculator to show the historical
// maximum without letting it influence fits.
func findHistoricalMaxVRAMInStore(modelName, device string) (MeasuredVRAMRecord, bool) {
	stepType := vramStepTypeForModel(modelName)
	key := vramMeasuredKey(modelName, stepType, device, VRAMConfig{}, nil)
	rec, ok := getVRAMMeasuredStore().get(key)
	if !ok || rec.N <= 0 {
		return MeasuredVRAMRecord{}, false
	}
	return rec, true
}


// vramSampler samples GPU memory while a pipeline step runs.
type vramSampler struct {
	interval        time.Duration
	baselineSamples int
	provider        func() GPUInfoResponse
}

// newVRAMSampler creates a sampler that uses the shared GPU info provider.
// It uses gpuInfoProvider (rather than getGPUInfo directly) so tests can
// substitute a mock implementation.
func newVRAMSampler() *vramSampler {
	return &vramSampler{
		interval:        vramSampleInterval,
		baselineSamples: vramBaselineSamples,
		provider:        gpuInfoProvider,
	}
}

// sampleResult holds the outcome of a sampling session.
type sampleResult struct {
	PeakMB    int
	BaselineMB int
	N         int
	OK        bool
}

// sample reads GPU memory periodically until ctx is cancelled. It returns the
// peak observed VRAM, the baseline (minimum of the first baselineSamples) and
// the number of successful samples.
func (s *vramSampler) sample(ctx context.Context) sampleResult {
	var samples []int
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	readOnce := func() {
		info := s.provider()
		if info.OK {
			samples = append(samples, info.VRAMUsedMB)
		}
	}

	readOnce()
	for {
		select {
		case <-ctx.Done():
			if len(samples) == 0 {
				return sampleResult{OK: false}
			}
			end := s.baselineSamples
			if end > len(samples) {
				end = len(samples)
			}
			baseline := samples[0]
			for i := 1; i < end; i++ {
				if samples[i] < baseline {
					baseline = samples[i]
				}
			}
			peak := samples[0]
			for _, v := range samples {
				if v > peak {
					peak = v
				}
			}
			if peak < baseline {
				peak = baseline
			}
			return sampleResult{PeakMB: peak, BaselineMB: baseline, N: len(samples), OK: true}
		case <-ticker.C:
			readOnce()
		}
	}
}

// recordMeasuredVRAMPeak samples VRAM during the lifetime of ctx. When the
// sampler finishes, it waits for the caller to report whether the pipeline
// step succeeded via successCh. Only successful steps update the
// representative "last success" value, so a failed job that peaked high cannot
// poison the model's default measurement. It is intended to be called in a
// goroutine that starts right after the pipeline process starts and is
// cancelled once the step finishes.
//
// The hook is stored in an atomic pointer so tests can disable sampling and
// count only queue-level GPU scans without triggering the race detector.
type recordMeasuredVRAMPeakFn func(ctx context.Context, modelName, device string, cfg VRAMConfig, successCh <-chan bool)

var recordMeasuredVRAMPeakHook atomic.Pointer[recordMeasuredVRAMPeakFn]
var recordMeasuredVRAMPeakDefault recordMeasuredVRAMPeakFn = recordMeasuredVRAMPeakImpl

func init() {
	recordMeasuredVRAMPeakHook.Store(&recordMeasuredVRAMPeakDefault)
}

func recordMeasuredVRAMPeak(ctx context.Context, modelName, device string, cfg VRAMConfig, successCh <-chan bool) {
	fn := recordMeasuredVRAMPeakHook.Load()
	if fn != nil {
		(*fn)(ctx, modelName, device, cfg, successCh)
	}
}

func recordMeasuredVRAMPeakImpl(ctx context.Context, modelName, device string, cfg VRAMConfig, successCh <-chan bool) {
	sampler := newVRAMSampler()
	res := sampler.sample(ctx)
	if !res.OK || res.N < vramMinimumReliableSamples {
		reason := "insufficient samples"
		if !res.OK {
			reason = "GPU readings unavailable"
		}
		Log("pipeline", "warn", fmt.Sprintf("VRAM measurement discarded for %s: %s (n=%d)", modelName, reason, res.N))
		return
	}
	footprint := res.PeakMB - res.BaselineMB
	if footprint < 0 {
		footprint = 0
	}
	if footprint < vramMinimumMeasurableFootprintMB {
		Log("pipeline", "warn", fmt.Sprintf("VRAM measurement discarded for %s: footprint %d MB below threshold %d MB",
			modelName, footprint, vramMinimumMeasurableFootprintMB))
		return
	}

	success := false
	if successCh != nil {
		select {
		case success = <-successCh:
		case <-time.After(5 * time.Second):
			Log("pipeline", "warn", fmt.Sprintf("VRAM measurement for %s: timeout waiting for success signal, treating as failed", modelName))
		}
	}

	stepType := vramStepTypeForModel(modelName)
	captured := vramFlagsCaptured(cfg, stepType)
	key := vramMeasuredKey(modelName, stepType, device, cfg, captured)
	rec := MeasuredVRAMRecord{
		PeakMBMax:  footprint,
		PeakMBLast: footprint,
		N:          res.N,
		LastTS:     time.Now().UTC(),
		Duration:   cfg.Duration,
		Flags:      vramFlagsFromConfig(cfg),
		Captured:   captured,
	}
	store := getVRAMMeasuredStore()
	status := "failed"
	if success {
		store.recordMeasuredAttempt(key, rec, true)
		if err := store.save(); err != nil {
			Log("pipeline", "warn", fmt.Sprintf("Failed to save measured VRAM for %s: %v", modelName, err))
		}
		status = "success"
	} else {
		Log("pipeline", "warn", fmt.Sprintf("VRAM measurement discarded for %s: pipeline step failed (footprint=%d MB n=%d)",
			modelName, footprint, res.N))
	}
	Log("pipeline", "info", fmt.Sprintf("VRAM measured: model=%s step=%s device=%s baseline=%d MB peak=%d MB footprint=%d MB n=%d status=%s",
		modelName, stepType, device, res.BaselineMB, res.PeakMB, footprint, res.N, status))
}
