package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// GPUInfoResponse is the response for GET /api/gpu/info.
type GPUInfoResponse struct {
	Name              string `json:"name,omitempty"`
	VRAMTotalMB       int    `json:"vram_total_mb"`
	VRAMUsedMB        int    `json:"vram_used_mb"`
	VRAMFreeMB        int    `json:"vram_free_mb"`
	UtilizationGPUPct int    `json:"utilization_gpu_pct,omitempty"`
	TemperatureC      int    `json:"temperature_c,omitempty"`
	Runtime           string `json:"runtime,omitempty"`
	OK                bool   `json:"ok"`
	UsableByTorch     bool   `json:"usable_by_torch"`
	TorchInfo         string `json:"torch_info,omitempty"`
	Error             string `json:"error,omitempty"`
}

// VRAMModelEntry represents one model in the VRAM calculator response.
type VRAMModelEntry struct {
	Name            string `json:"name"`
	Type            string `json:"type"`
	VRAMMB          int    `json:"vram_mb"`
	Source          string `json:"source,omitempty"`
	MeasuredMB      int    `json:"measured_mb,omitempty"`
	MeasuredN       int    `json:"measured_n,omitempty"`
	MeasuredTS      string `json:"measured_ts,omitempty"`
	MeasuredFlags   string `json:"measured_flags,omitempty"`
	HistoricalMaxMB int    `json:"historical_max_mb,omitempty"`
	EstimatedMB     int    `json:"estimated_mb,omitempty"`
	FallbackReason  string `json:"fallback_reason,omitempty"`
}

// VRAMCalculatorResponse is the response for GET /api/gpu/vram-calculator.
type VRAMCalculatorResponse struct {
	Models          []VRAMModelEntry `json:"models"`
	TotalVRAMMB     int              `json:"total_vram_mb"`
	AvailableVRAMMB int              `json:"available_vram_mb"`
	BaselineMB      int              `json:"baseline_mb"`
	FreeAfterMB     int              `json:"free_after_mb"`
	Fits            bool             `json:"fits"`
	Reliable        bool             `json:"reliable"`
	Warning         string           `json:"warning,omitempty"`
}

// defaultVRAMMB is used when a model is not catalogued by estimateVRAMMB.
const defaultVRAMMB = 2000

// vramMarginFactor returns the multiplicative safety margin applied on top of
// the model estimate. The percentage is configured from Ajustes → Sistema
// (default 10 %) and can be overridden with ONDA_VRAM_MARGIN for tests.
func vramMarginFactor() float64 {
	return 1.0 + float64(currentVramMarginPct())/100.0
}

// vramCudaContextMB is the fixed CUDA context footprint that is always
// resident on the GPU even before the model is loaded. The calculator keeps
// the stored measurement as the model footprint (delta over baseline) but
// counts this baseline when deciding whether the model actually fits.
const vramCudaContextMB = 400

// VRAMConfig holds the inference parameters that influence VRAM usage. It is
// used both for analytical estimates and for matching measured peaks.
type VRAMConfig struct {
	SegmentSize   int
	ChunkSize     int
	BatchSize     int
	DemucsSegment int
	NumOverlap    int
	Shifts        int
	Jobs          int
	Duration      int // audio duration in seconds (0 = unknown)
}

// measuredParamUnused marks a measuredVRAMPeak field whose value was not
// captured during the measurement. A field with this value is ignored when
// matching, so the measurement is only used when the caller settings for the
// captured parameters match exactly.
const measuredParamUnused = -1

// measuredVRAMPeak stores an observed real peak for a model/step combination
// under specific inference settings. When a match exists it overrides the
// analytical estimator so the guard can reflect reality. Fields set to
// measuredParamUnused were not captured and act as wildcards; this prevents a
// stale measurement from hiding the effect of a flag the user just changed.
type measuredVRAMPeak struct {
	ModelName     string
	StepType      string
	PeakMB        int
	SegmentSize   int // dim_t for Roformer/MDX; measuredParamUnused if not captured
	ChunkSize     int // 0 = whole-song / not relevant
	BatchSize     int // 0 = not relevant
	DemucsSegment int // seconds for Demucs; measuredParamUnused if not captured
	Shifts        int // Demucs shifts; 0 = not captured
	Jobs          int // Demucs parallel jobs; 0 = not captured
	Duration      int // seconds, 0 = not relevant
}

// measuredVRAMPeaks is the live table of observed VRAM peaks. Values are
// conservative maxima measured on real jobs; when a match exists they override
// the analytical estimator so the guard reflects reality instead of an
// optimistic formula.
var measuredVRAMPeaks = []measuredVRAMPeak{
	// Measured 2026-09-19: htdemucs_ft with --shifts 20 --segment 7 -j 8
	// stays around 1.5 GiB after the vocal model is released.
	{ModelName: "htdemucs_ft", StepType: "demucs", PeakMB: 1500, DemucsSegment: 7},
	// Measured 2026-09-21: SCNet_MUSDB18 with chunk_size=0 (whole song),
	// 296 s stereo 44.1 kHz, batch_size=1.
	{ModelName: "SCNet_MUSDB18", StepType: "scnet", PeakMB: 6372, SegmentSize: measuredParamUnused, ChunkSize: 0, BatchSize: 1, Duration: 296},
}

// findMeasuredVRAMPeak returns the measured peak in MiB for a model/step
// combination when a matching measurement exists in the unified store. It
// returns 0 otherwise so the analytical estimator can run (and warn). The
// representative value (last success, then last, then max) is used so failed
// jobs cannot inflate the returned peak.
func findMeasuredVRAMPeak(modelName, stepType, device string, cfg VRAMConfig) int {
	rec, ok, _ := findMeasuredVRAMPeakInStore(modelName, device, cfg)
	if ok && rec.N > 0 {
		if v := measuredVRAMValue(rec); v > 0 {
			return v
		}
	}
	return 0
}

// seedMeasuredVRAMPeaks loads the built-in measured table into the persistent
// store so there is a single lookup path. Existing records for the same
// model/step/device are preserved (the store keeps both the wildcard and the
// seeded records).
func seedMeasuredVRAMPeaks(store *vramMeasuredStore) {
	for _, m := range measuredVRAMPeaks {
		rec := MeasuredVRAMRecord{
			PeakMBMax:  m.PeakMB,
			PeakMBLast: m.PeakMB,
			N:          1,
			LastTS:     time.Now().UTC(),
			Duration:   m.Duration,
			Flags: VRAMFlags{
				SegmentSize:   m.SegmentSize,
				ChunkSize:     m.ChunkSize,
				BatchSize:     m.BatchSize,
				DemucsSegment: m.DemucsSegment,
			},
			Captured: measuredPeakCapturedFlags(m),
		}
		// Normalize measuredParamUnused to a concrete UI value so the seeded
		// key is valid and matches real calculator queries.
		seg := m.SegmentSize
		if seg == measuredParamUnused {
			seg = 0
		}
		demSeg := m.DemucsSegment
		if demSeg == measuredParamUnused {
			demSeg = 0
		}
		rec.Flags.SegmentSize = seg
		rec.Flags.NumOverlap = 0
		rec.Flags.DemucsSegment = demSeg
		rec.Flags.Shifts = m.Shifts
		rec.Flags.Jobs = m.Jobs
		key := vramMeasuredKey(m.ModelName, m.StepType, "cuda", VRAMConfig{
			SegmentSize:   seg,
			ChunkSize:     m.ChunkSize,
			BatchSize:     m.BatchSize,
			DemucsSegment: demSeg,
			NumOverlap:    0,
			Shifts:        m.Shifts,
			Jobs:          m.Jobs,
		}, rec.Captured)
		store.recordMeasured(key, rec)
	}
}

// measuredPeakCapturedFlags derives which flags were captured for a built-in
// measured peak. It must match vramFlagsCaptured for the same step type so
// seeded measurements use the same key shape as real calculator queries.
func measuredPeakCapturedFlags(m measuredVRAMPeak) map[string]bool {
	captured := make(map[string]bool)
	stepType := strings.ToLower(m.StepType)
	switch stepType {
	case "vocal", "roformer":
		if m.SegmentSize != measuredParamUnused {
			captured[vramFlagSegmentSize] = true
		}
		captured[vramFlagNumOverlap] = true
		captured[vramFlagChunkSize] = true
		captured[vramFlagBatchSize] = true
	case "mdx", "mdxnet":
		if m.SegmentSize != measuredParamUnused {
			captured[vramFlagSegmentSize] = true
		}
		captured[vramFlagNumOverlap] = true
		captured[vramFlagBatchSize] = true
	case "scnet":
		captured[vramFlagSegmentSize] = true
		captured[vramFlagNumOverlap] = true
		captured[vramFlagChunkSize] = true
		captured[vramFlagBatchSize] = true
	case "demucs":
		if m.DemucsSegment != measuredParamUnused {
			captured[vramFlagDemucsSegment] = true
		}
		captured[vramFlagShifts] = true
		captured[vramFlagJobs] = true
	}
	return captured
}

// resolveModelName returns the most useful model name available. If modelName
// is empty or "unknown" it falls back to fallbackModel; if neither is usable it
// returns modelName (which may be "unknown") so the message stays honest.
func resolveModelName(modelName, fallbackModel string) string {
	if modelName != "" && !strings.EqualFold(modelName, "unknown") {
		return modelName
	}
	if fallbackModel != "" && !strings.EqualFold(fallbackModel, "unknown") {
		return fallbackModel
	}
	if modelName != "" {
		return modelName
	}
	return "unknown"
}

// checkVramHeadroom returns whether freeMB can accommodate the peak VRAM
// expected for modelName/stepType. It prefers a measured peak when one exists;
// otherwise it falls back to the analytical estimator.
//
// The safety margin is applied only when it physically fits on the card
// (base * margin <= totalMB). When it does not fit, the requirement is reduced
// to base and a warning is returned so the caller can log that the job is
// proceeding without a safety margin.
//
// It returns: ok, requiredMB, blockReason, warning. Only one of blockReason and
// warning is non-empty: a block reason when ok is false, or a warning when ok
// is true but the margin could not be applied.
func checkVramHeadroom(freeMB, totalMB int, modelName, stepType, device string, cfg VRAMConfig, fallbackModel string) (bool, int, string, string) {
	effectiveModel := resolveModelName(modelName, fallbackModel)

	var base int
	if peak := findMeasuredVRAMPeak(effectiveModel, stepType, device, cfg); peak > 0 {
		base = peak
	} else {
		base = estimateVRAMMB(effectiveModel, cfg.SegmentSize, cfg.ChunkSize, cfg.BatchSize, cfg.DemucsSegment, cfg.Duration)
	}

	margin := vramMarginFactor()
	withMargin := int(math.Round(float64(base) * margin))
	required := withMargin
	marginApplied := true
	if totalMB > 0 && withMargin > totalMB {
		required = base
		marginApplied = false
	}

	if freeMB >= required {
		if !marginApplied {
			warning := fmt.Sprintf("VRAM tight: model %q (step %q) needs ~%d MiB and the card has %d MiB total - proceeding without safety margin",
				effectiveModel, stepType, base, totalMB)
			return true, required, "", warning
		}
		return true, required, "", ""
	}

	var reason string
	if marginApplied {
		reason = fmt.Sprintf("insufficient VRAM: model %q (step %q) needs ~%d MiB (with %.0f%% margin), only %d MiB free",
			effectiveModel, stepType, required, (margin-1.0)*100, freeMB)
	} else {
		reason = fmt.Sprintf("insufficient VRAM: model %q (step %q) needs ~%d MiB, only %d MiB free",
			effectiveModel, stepType, required, freeMB)
	}
	return false, required, reason, ""
}

// nvidiaSmiFirstLine returns the first non-empty line of nvidia-smi output.
// Some versions emit trailing lines such as "[Not Supported]" or an empty line.
func nvidiaSmiFirstLine(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// parseNvidiaSmiOutput parses the CSV output of nvidia-smi. It accepts both the
// named format (name,memory.total,memory.used,memory.free,...) and the legacy
// numeric-only format (memory.total,memory.used,memory.free,...). The name is
// only present when at least six fields are emitted, which keeps the legacy
// five-field output unambiguous. It tolerates surrounding whitespace and the
// " MiB" / " MB" unit suffixes.
func parseNvidiaSmiOutput(out string) (string, int, int, int, error) {
	line := nvidiaSmiFirstLine(out)
	if line == "" {
		return "", 0, 0, 0, fmt.Errorf("empty nvidia-smi output")
	}

	parts := strings.Split(line, ",")
	offset := 0
	name := ""
	if len(parts) >= 6 {
		name = strings.TrimSpace(parts[0])
		offset = 1
	}
	if len(parts) < offset+3 {
		return "", 0, 0, 0, fmt.Errorf("unexpected nvidia-smi format: %q", line)
	}

	parse := func(s string) (int, error) {
		s = strings.TrimSpace(s)
		// Strip the " MiB" / " MB" unit suffix if present.
		if idx := strings.Index(s, " "); idx >= 0 {
			s = s[:idx]
		}
		return strconv.Atoi(s)
	}

	total, err := parse(parts[offset])
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("failed to parse total memory: %w", err)
	}
	used, err := parse(parts[offset+1])
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("failed to parse used memory: %w", err)
	}
	free, err := parse(parts[offset+2])
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("failed to parse free memory: %w", err)
	}

	return name, total, used, free, nil
}

// parseNvidiaSmiMemory is the memory-only view of parseNvidiaSmiOutput, kept
// for callers that do not care about the device name.
func parseNvidiaSmiMemory(out string) (int, int, int, error) {
	_, total, used, free, err := parseNvidiaSmiOutput(out)
	return total, used, free, err
}

// getGPUInfoNvidiaSmi queries GPU details via nvidia-smi. It returns real VRAM
// and utilization/temperature when available. This is the primary source of
// truth because the onda container has torch without CUDA.
func getGPUInfoNvidiaSmi() GPUInfoResponse {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "nvidia-smi",
		"--query-gpu=name,memory.total,memory.used,memory.free,utilization.gpu,temperature.gpu",
		"--format=csv,noheader,nounits")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return GPUInfoResponse{
			OK:      false,
			Error:   fmt.Sprintf("nvidia-smi failed: %v: %s", err, strings.TrimSpace(stderr.String())),
			Runtime: "nvidia-smi",
		}
	}

	name, total, used, free, err := parseNvidiaSmiOutput(string(out))
	if err != nil {
		return GPUInfoResponse{
			OK:      false,
			Error:   fmt.Sprintf("failed to parse nvidia-smi output: %v", err),
			Runtime: "nvidia-smi",
		}
	}
	// Never report the tool name as the device model.
	if name == "" {
		name = "GPU"
	}

	// The remaining fields are optional and may be "[Not Supported]".
	utilization := 0
	temperature := 0
	parts := strings.Split(nvidiaSmiFirstLine(string(out)), ",")
	offset := 0
	if len(parts) >= 6 {
		offset = 1
	}
	if len(parts) >= offset+4 {
		if v, pErr := strconv.Atoi(strings.TrimSpace(parts[offset+3])); pErr == nil {
			utilization = v
		}
	}
	if len(parts) >= offset+5 {
		if v, pErr := strconv.Atoi(strings.TrimSpace(parts[offset+4])); pErr == nil {
			temperature = v
		}
	}

	return GPUInfoResponse{
		Name:              name,
		Runtime:           "nvidia-smi",
		OK:                true,
		VRAMTotalMB:       total,
		VRAMUsedMB:        used,
		VRAMFreeMB:        free,
		UtilizationGPUPct: utilization,
		TemperatureC:      temperature,
	}
}

// estimateVRAMMB returns the analytical VRAM peak in MB for a model name.
// It does NOT use measured peaks; callers that want measured overrides should
// call findMeasuredVRAMPeak first. duration is the audio length in seconds
// (0 = unknown) and matters for whole-song models like SCNet when chunk_size is 0.
func estimateVRAMMB(modelName string, segmentSize, chunkSize, batchSize, demucsSegment, duration int) int {
	lower := strings.ToLower(modelName)

	// MDX / MDXNet / ONNX: empirical peak depends on dim_t (derived from
	// segment_size) and scales with batch size. Checked before Vocal/Roformer
	// because names like "MDXNet_Vocals" contain the "vocal" substring but are
	// still MDX-family models.
	if strings.Contains(lower, "mdx") || strings.Contains(lower, "onnx") {
		return mdxEstimateVRAMMB(segmentSize, batchSize)
	}

	// SCNet: empirical peak scales with chunk_size and batch size when chunked.
	// With chunk_size=0 the whole song is processed at once, so the peak scales
	// with audio duration.
	if strings.Contains(lower, "scnet") {
		return scnetEstimateVRAMMB(chunkSize, batchSize, duration)
	}

	// Roformer / ViperX / Vocal: measured peak with real long audio:
	// pico ≈ 1100 + (106 + 6.72*segment_size) * effective_batch.
	// batch_size is multiplicative because chunks are processed in parallel,
	// but only when the audio is long enough to feed that many batches. When
	// the duration (or an explicit chunk_size) is short we cap the batch count
	// so short songs are not rejected with an impossible peak.
	if isVocalOrRoformer(lower) {
		return roformerEstimateVRAMMB(segmentSize, chunkSize, batchSize, duration)
	}

	// Demucs / htdemucs: measured peak depends on the Demucs segment setting.
	// Interpolate between the two observed points so the calculator reacts to
	// every slider position instead of only at the >=7 threshold.
	if isDemucsModel(lower) {
		return demucsEstimateVRAMMB(demucsSegment)
	}

	return defaultVRAMMB
}

// demucsSegmentPoints are measured Demucs segment values (seconds), ordered.
var demucsSegmentPoints = []int{0, 7}

// demucsVRAMPoints are the measured VRAM peaks (MiB) for demucsSegmentPoints.
// The seg=7 value comes from the real htdemucs_ft measurement (1500 MiB).
var demucsVRAMPoints = []int{1572, 1500}

// demucsEstimateVRAMMB returns the empirical Demucs-family VRAM peak in MB.
// Values outside the measured range are clamped to the nearest measurement.
func demucsEstimateVRAMMB(demucsSegment int) int {
	return interpolatePeak(demucsSegment, demucsSegmentPoints, demucsVRAMPoints)
}

// roformerEstimateVRAMMB returns an analytical VRAM peak for RoFormer/Vocal
// models. The base formula is calibrated for a full batch; when the audio
// duration (or an explicit chunk_size in samples) is known, the number of
// batches that can actually be in flight is capped so short clips do not
// inherit the peak of a long song.
func roformerEstimateVRAMMB(segmentSize, chunkSize, batchSize, duration int) int {
	b := batchSize
	if b < 1 {
		b = 1
	}
	// Recalibrated 2026-09-22: the old linear coefficient (6.72 * segment_size)
	// produced impossible peaks (e.g. ~22 GiB for BS_Roformer_Viperx with its
	// default dim_t=3105). Real RoFormer peaks are dominated by model weights
	// and activations that grow much more gently with dim_t. The formula below
	// stays conservative but grounded: fixed overhead + a moderate per-batch
	// term scaled by segment_size.
	baseFixed := 1500.0
	basePerBatch := 500.0 + 1.5*float64(segmentSize)

	// If we have duration or chunk_size information, limit the effective batch.
	effectiveDurationSec := 0
	if duration > 0 {
		effectiveDurationSec = duration
	}
	if chunkSize > 0 {
		// chunk_size is passed in seconds for RoFormer models and in samples for
		// SCNet. Values <= 1000 are clearly seconds; treat larger values as samples.
		chunkSec := chunkSize
		if chunkSize > 1000 {
			chunkSec = chunkSize / 44100
		}
		if chunkSec < 1 {
			chunkSec = 1
		}
		if effectiveDurationSec == 0 || chunkSec < effectiveDurationSec {
			effectiveDurationSec = chunkSec
		}
	}

	if effectiveDurationSec > 0 && segmentSize > 0 {
		// Approximate time covered by one model step. Typical values:
		// hop_length = 512, overlap = 4, sample_rate = 44100.
		segmentDurationSec := float64(segmentSize) * 512.0 / (4.0 * 44100.0)
		if segmentDurationSec <= 0 {
			segmentDurationSec = 1.0
		}
		maxBatches := int(math.Ceil(float64(effectiveDurationSec) / segmentDurationSec))
		if maxBatches < 1 {
			maxBatches = 1
		}
		if maxBatches < b {
			b = maxBatches
		}
	}

	return int(math.Round(baseFixed + basePerBatch*float64(b)))
}

// ramMarginFactor returns the multiplicative safety margin applied on top of
// the RAM estimate. The percentage is configured from Ajustes → Sistema
// (default 15 %).
func ramMarginFactor() float64 {
	return 1.0 + float64(currentRamMarginPct())/100.0
}

// measuredRAMPeak stores an observed real RAM peak for a model/step combination.
type measuredRAMPeak struct {
	ModelName string
	StepType  string
	PeakMB    int
}

// measuredRAMPeaks is the live table of observed host RAM peaks. When a match
// exists it is used directly; otherwise estimateRAMMB provides a conservative
// fallback.
var measuredRAMPeaks = []measuredRAMPeak{
	// Measured 2026-09-19 on a real job: BS_Roformer_Viperx (preset
	// "Eliminador de Voz", 1 step, chunk 35 s) on a 60 s stereo 44.1 kHz
	// synthetic clip. The inference python process peaked at 2,094,200 KB
	// RSS ≈ 2,045 MiB, sampled at 1 Hz from the host during the whole
	// pipeline. Because processing is chunked, the RAM usage does not grow
	// with input duration.
	{ModelName: "BS_Roformer_Viperx", StepType: "vocal", PeakMB: 2045},
	// Conservative observed host RAM usage for long audio jobs.
	{ModelName: "htdemucs_ft", StepType: "demucs", PeakMB: 4096},
}

// findMeasuredRAMPeak returns the measured RAM peak in MiB for a model/step
// combination, or 0 when no measurement is available.
func findMeasuredRAMPeak(modelName, stepType string) int {
	lowerModel := strings.ToLower(modelName)
	lowerStep := strings.ToLower(stepType)
	for _, m := range measuredRAMPeaks {
		if strings.ToLower(m.ModelName) == lowerModel && strings.ToLower(m.StepType) == lowerStep {
			return m.PeakMB
		}
	}
	return 0
}

// estimateRAMMB returns a conservative host RAM estimate in MB for a model
// name and step type. It is used as a fallback when no measured peak exists.
func estimateRAMMB(modelName, stepType string) int {
	lower := strings.ToLower(modelName)
	if isDemucsModel(lower) || stepType == "demucs" {
		return 4096
	}
	if isVocalOrRoformer(lower) {
		// Conservative fallback for the Vocal/Roformer family when no
		// measured peak exists. The only measured case so far is
		// BS_Roformer_Viperx at 2,045 MiB (60 s, chunk 35 s). We keep a
		// ~50 % headroom above that measured peak (3,072 MiB) so the guard
		// stays conservative for unknown models in the same family without
		// reintroducing the previous 6,144 MiB heuristic that produced false
		// warnings with ~4.7 GB of free RAM.
		return 3072
	}
	if strings.Contains(lower, "mdx") || strings.Contains(lower, "onnx") {
		return 6144
	}
	if strings.Contains(lower, "scnet") {
		return 4096
	}
	return 4096
}

// ramRequiredMB returns the host RAM required for a model/step, preferring a
// measured peak and applying the RAM safety margin.
func ramRequiredMB(modelName, stepType string) int {
	var base int
	if peak := findMeasuredRAMPeak(modelName, stepType); peak > 0 {
		base = peak
	} else {
		base = estimateRAMMB(modelName, stepType)
	}
	return int(math.Round(float64(base) * ramMarginFactor()))
}

// checkRamHeadroom returns whether availableMB can accommodate the host RAM
// expected for modelName/stepType. It returns the required memory and a
// human-readable warning when there is not enough headroom. The RAM guard is
// advisory only: callers log the warning but still proceed with the job.
func checkRamHeadroom(availableMB int, modelName, stepType string) (bool, int, string) {
	needed := ramRequiredMB(modelName, stepType)
	if availableMB >= needed {
		return true, needed, ""
	}
	reason := fmt.Sprintf("RAM low: model %q (step %q) estimated ~%d MiB, only %d MiB available - proceeding anyway",
		modelName, stepType, needed, availableMB)
	return false, needed, reason
}

// getHostMemoryInfo reads /proc/meminfo and returns total and available RAM
// in MiB. It returns ok=false when /proc/meminfo cannot be parsed.
func getHostMemoryInfo() (totalMB int, availableMB int, ok bool) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		valKB, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalMB = valKB / 1024
		case "MemAvailable:":
			availableMB = valKB / 1024
		}
	}
	if availableMB == 0 && totalMB > 0 {
		// /proc/meminfo very old kernels may lack MemAvailable. Use a
		// conservative fallback so the guard does not silently pass.
		availableMB = totalMB / 4
	}
	return totalMB, availableMB, totalMB > 0
}

// hostMemoryProvider is the function used by the pipeline workers to query
// host RAM. It is a variable so tests can substitute a mock implementation.
var hostMemoryProvider = getHostMemoryInfo

// gpuInfoProvider is the function used by the API and the pipeline workers to
// query GPU memory. It is a variable so tests can substitute a mock
// implementation.
var gpuInfoProvider = getGPUInfo

// gpuUUIDProvider is the function used to obtain the GPU UUID. Tests can
// substitute a mock implementation so keys stay deterministic regardless of
// the host GPU.
var gpuUUIDProvider func() string

// getGPUUUID returns the UUID of the first available GPU via nvidia-smi, or
// "unknown" when no GPU is present or the query fails.
func getGPUUUID() string {
	if gpuUUIDProvider != nil {
		return gpuUUIDProvider()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=uuid,name", "--format=csv,noheader")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ",", 2)
		if len(parts) == 0 {
			continue
		}
		uuid := strings.TrimSpace(parts[0])
		if uuid != "" {
			return uuid
		}
	}
	return "unknown"
}

// getGPUInfo queries GPU details. It prefers nvidia-smi because the onda
// container has torch without CUDA. If nvidia-smi is unavailable it returns an
// explicit failure with no fabricated VRAM numbers.
func getGPUInfo() GPUInfoResponse {
	info := getGPUInfoNvidiaSmi()
	if info.OK {
		return info
	}
	return GPUInfoResponse{
		OK:      false,
		Error:   info.Error,
		Runtime: "unknown",
	}
}

// handleGPUInfo serves GET /api/gpu/info with GPU details from PyTorch.
func (s *Server) handleGPUInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	info := getGPUInfo()

	// Expose whether torch actually sees CUDA, because nvidia-smi may report a
	// card while the installed torch runtime cannot use it.
	info.UsableByTorch, info.TorchInfo, _ = checkGPU()

	w.Header().Set("Content-Type", "application/json")
	if !info.OK && !info.UsableByTorch {
		w.WriteHeader(http.StatusServiceUnavailable)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	json.NewEncoder(w).Encode(info)
}

// mdxDimTPoints are today's measured MDX23C dim_t values ordered increasingly.
// segment_size is now dim_t directly (UI "Segment Size" == dim_t).
var mdxDimTPoints = []int{417, 801, 1569, 2337}

// mdxVRAMPoints are the measured VRAM peaks (MiB, batch 1) for mdxDimTPoints.
var mdxVRAMPoints = []int{2080, 2478, 6748, 9872}

// mdxEstimateVRAMMB returns the empirical MDX-family VRAM peak in MB.
// segment_size is dim_t directly; it interpolates the base peak from the
// measured table and multiplies by batch size.
func mdxEstimateVRAMMB(segmentSize, batchSize int) int {
	b := batchSize
	if b < 1 {
		b = 1
	}
	base := interpolatePeak(segmentSize, mdxDimTPoints, mdxVRAMPoints)
	return base * b
}

// scnetChunkPoints are today's measured SCNet chunk_size values (samples)
// for 100-second audio, ordered increasingly.
var scnetChunkPoints = []int{242550, 485100, 970200}

// scnetVRAMPoints are the measured VRAM peaks (MiB, batch 1) for scnetChunkPoints.
var scnetVRAMPoints = []int{600, 948, 1762}

// scnetWholeSongReference is the measured peak for a whole-song SCNet run.
const scnetWholeSongReferenceMB = 6372
const scnetWholeSongReferenceDuration = 296 // seconds

// scnetEstimateVRAMMB returns the empirical SCNet VRAM peak in MB.
// It uses a base linear in chunk_size (interpolated from batch-1 measurements)
// and multiplies by batch size. Overlap is ignored.
// When chunk_size is 0 the whole song is processed at once, so the peak scales
// with audio duration.
func scnetEstimateVRAMMB(chunkSize, batchSize, duration int) int {
	b := batchSize
	if b < 1 {
		b = 1
	}
	if chunkSize <= 0 {
		if duration <= 0 {
			duration = scnetWholeSongReferenceDuration
		}
		base := float64(scnetWholeSongReferenceMB) * float64(duration) / float64(scnetWholeSongReferenceDuration)
		return int(math.Round(base)) * b
	}
	base := interpolatePeak(chunkSize, scnetChunkPoints, scnetVRAMPoints)
	return base * b
}

// interpolatePeak returns the interpolated peak from sorted x/y measurement
// tables. Values below the first point clamp to the first point, values above
// the last point clamp to the last point, and values in between use linear
// interpolation.
func interpolatePeak(x int, xs, ys []int) int {
	if len(xs) == 0 || len(xs) != len(ys) {
		return defaultVRAMMB
	}
	if x <= xs[0] {
		return ys[0]
	}
	for i := 1; i < len(xs); i++ {
		if x <= xs[i] {
			t := float64(x-xs[i-1]) / float64(xs[i]-xs[i-1])
			return int(math.Round(float64(ys[i-1]) + t*float64(ys[i]-ys[i-1])))
		}
	}
	return ys[len(ys)-1]
}

// isVocalOrRoformer returns true for Vocal and Roformer models whose VRAM
// scales with segment_size and batch_size according to the empirical formula.
// Uses substring matching to recognize full model names like "BS_Roformer_Viperx".
func isVocalOrRoformer(modelName string) bool {
	lower := strings.ToLower(modelName)
	patterns := []string{"vocal", "melband", "polarformer", "roformer"}
	for _, p := range patterns {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

// isViperXOrRoformer is an alias for backward compatibility.
func isViperXOrRoformer(modelName string) bool {
	return isVocalOrRoformer(modelName)
}

// isDemucsModel returns true for Demucs-family models whose VRAM depends
// on the demucs_segment parameter.
func isDemucsModel(modelName string) bool {
	lower := strings.ToLower(modelName)
	return strings.Contains(lower, "htdemucs") || strings.Contains(lower, "demucs")
}

// classifyModelType returns a canonical model type for VRAM reporting.
// It overrides any caller-provided type so the response always reflects the
// model family (vocal/roformer, demucs, mdx, mdxnet, scnet).
func classifyModelType(modelName string) string {
	lower := strings.ToLower(modelName)
	if isDemucsModel(lower) {
		return "demucs"
	}
	if strings.Contains(lower, "mdxnet") || strings.Contains(lower, "onnx") {
		return "mdxnet"
	}
	if strings.Contains(lower, "mdx") {
		return "mdx"
	}
	if strings.Contains(lower, "scnet") {
		return "scnet"
	}
	if isVocalOrRoformer(lower) {
		return "vocal"
	}
	return "unknown"
}

// vramEstimateReliable reports whether an analytical estimate is trustworthy
// for the given model family and configuration, and returns a human-readable
// warning when it is not.
func vramEstimateReliable(modelType string, cfg VRAMConfig) (bool, string) {
	switch modelType {
	case "scnet":
		if cfg.ChunkSize <= 0 {
			if cfg.Duration <= 0 {
				return false, "SCNet con chunk_size=0 procesa la canción entera: la estimación asume ~300 s."
			}
			if cfg.Duration > scnetWholeSongReferenceDuration {
				return false, fmt.Sprintf("SCNet con chunk_size=0: el pico real crece con la duración; la medición de referencia es de %d s.", scnetWholeSongReferenceDuration)
			}
		} else if cfg.Duration > 120 {
			return false, "La fórmula de SCNet se midió con clips de ~100 s; para audio muy largo el pico puede subir."
		}
	case "vocal":
		if cfg.ChunkSize > 0 {
			return false, "La estimación no tiene en cuenta chunk_size, que puede cambiar mucho el pico real de VRAM."
		}
		if cfg.Duration > 0 {
			return false, "La estimación tiene en cuenta la duración del audio; para canciones largas el pico real puede ser mayor."
		}
	case "mdx", "mdxnet":
		if cfg.SegmentSize == 0 {
			return false, "Falta segment_size: se usa una estimación genérica que puede no coincidir con este modelo."
		}
	case "demucs":
		if cfg.DemucsSegment < demucsSegmentPoints[0] || cfg.DemucsSegment > demucsSegmentPoints[len(demucsSegmentPoints)-1] {
			return false, "El segmento de Demucs está fuera del rango medido; el valor se ajusta al límite más cercano."
		}
	}
	return true, ""
}

// handleVRAMCalculator serves GET /api/gpu/vram-calculator with VRAM estimates
// for the requested models and available GPU memory.
func (s *Server) handleVRAMCalculator(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{
			"error": fmt.Sprintf("method %s not allowed", r.Method),
		})
		return
	}

	// Parse segment_size query parameter (affects VRAM for Roformer/ViperX/Vocal and MDX models).
	segmentSize := 0
	segmentSizeParam := r.URL.Query().Get("segment_size")
	if segmentSizeParam != "" {
		if ss, err := strconv.Atoi(segmentSizeParam); err == nil && ss > 0 {
			segmentSize = ss
		}
	}

	// Parse chunk_size query parameter (affects VRAM for SCNet and Roformer models).
	// chunk_size=0 is a valid UI value (whole song) and must be matched exactly.
	chunkSize := 0
	chunkSizeParam := r.URL.Query().Get("chunk_size")
	if chunkSizeParam != "" {
		if cs, err := strconv.Atoi(chunkSizeParam); err == nil && cs >= 0 {
			chunkSize = cs
		}
	}

	// Parse batch_size query parameter (affects VRAM for batched models).
	batchSize := 0
	batchSizeParam := r.URL.Query().Get("batch_size")
	if batchSizeParam != "" {
		if bs, err := strconv.Atoi(batchSizeParam); err == nil && bs > 0 {
			batchSize = bs
		}
	}

	// Parse num_overlap query parameter. The frontend sends overlap as a
	// fraction (1/num_overlap), but num_overlap is the value that affects VRAM.
	numOverlap := 0
	if no := r.URL.Query().Get("num_overlap"); no != "" {
		if v, err := strconv.Atoi(no); err == nil && v > 0 {
			numOverlap = v
		}
	}
	if numOverlap == 0 {
		if ov := r.URL.Query().Get("overlap"); ov != "" {
			if f, err := strconv.ParseFloat(ov, 64); err == nil && f > 0 && f < 1 {
				numOverlap = int(math.Round(1.0 / f))
			}
		}
	}

	// Parse demucs_segment query parameter (affects VRAM for Demucs models).
	// The manifest flag is named "segment"; the frontend sends it as
	// demucs_segment, but accept "segment" too for direct API callers.
	demucsSegment := 0
	demucsSegmentParam := r.URL.Query().Get("demucs_segment")
	if demucsSegmentParam == "" {
		demucsSegmentParam = r.URL.Query().Get("segment")
	}
	if demucsSegmentParam != "" {
		if ds, err := strconv.Atoi(demucsSegmentParam); err == nil && ds >= 0 {
			demucsSegment = ds
		}
	}

	// Parse duration query parameter in seconds (affects whole-song models like SCNet).
	duration := 0
	if d := r.URL.Query().Get("duration"); d != "" {
		if v, err := strconv.Atoi(d); err == nil && v > 0 {
			duration = v
		}
	}

	// Parse shifts query parameter (affects Demucs VRAM estimates and matching).
	shifts := 0
	if s := r.URL.Query().Get("shifts"); s != "" {
		if v, err := strconv.Atoi(s); err == nil && v > 0 {
			shifts = v
		}
	}

	// Parse jobs query parameter (Demucs parallel jobs; it is part of the
	// measured key even though it does not change the analytical estimate).
	jobs := 0
	if j := r.URL.Query().Get("jobs"); j != "" {
		if v, err := strconv.Atoi(j); err == nil && v > 0 {
			jobs = v
		}
	}

	// Parse device query parameter (measurements are keyed by device).
	device := r.URL.Query().Get("device")
	if device == "" {
		device = "cuda"
	}

	// Parse models query parameter: models=vocal=melband_kj,stems=htdemucs_ft
	modelsParam := r.URL.Query().Get("models")
	if modelsParam == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{
			"error": "missing required query parameter: models",
		})
		return
	}

	cfg := VRAMConfig{
		SegmentSize:   segmentSize,
		ChunkSize:     chunkSize,
		BatchSize:     batchSize,
		DemucsSegment: demucsSegment,
		NumOverlap:    numOverlap,
		Shifts:        shifts,
		Jobs:          jobs,
		Duration:      duration,
	}

	var models []VRAMModelEntry
	totalVRAM := 0
	allReliable := true
	var warnings []string

	// Split by comma: "vocal=melband_kj,stems=htdemucs_ft"
	pairs := strings.Split(modelsParam, ",")
	for _, pair := range pairs {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		// Split by first "=". If no "=", treat the entire string as a model name.
		eqIdx := strings.Index(pair, "=")
		var modelName string
		if eqIdx < 0 {
			modelName = pair
		} else {
			modelName = strings.TrimSpace(pair[eqIdx+1:])
		}
		modelName = strings.TrimSpace(modelName)
		modelType := classifyModelType(modelName)

		// Prefer a real measurement only when it matches exactly (same model,
		// step, device, GPU UUID and captured flags). Otherwise fall back to
		// the analytical estimator so the UI still shows a number that reacts
		// to slider changes. The model-level wildcard is kept as historical_max_mb
		// for information but never influences fits.
		estimatedMB := estimateVRAMMB(modelName, segmentSize, chunkSize, batchSize, demucsSegment, duration)
		measuredRec, hasMeasured, _ := findMeasuredVRAMPeakInStore(modelName, device, cfg)
		historicalRec, hasHistorical := findHistoricalMaxVRAMInStore(modelName, device)

		var vramMB int
		var source string
		var fallbackReason string
		var measuredFlags string
		var historicalMaxMB int
		if hasMeasured && measuredRec.N > 0 {
			vramMB = measuredVRAMValue(measuredRec)
			source = "measured"
			measuredFlags = formatVRAMMeasuredFlags(measuredRec)
		} else {
			vramMB = estimatedMB
			source = "estimated"
			if hasHistorical {
				fallbackReason = "no hay medición exacta para estas flags en esta GPU"
			} else {
				fallbackReason = "no hay medición para este modelo y dispositivo"
			}
		}
		if hasHistorical {
			historicalMaxMB = measuredVRAMValue(historicalRec)
		}

		if ok, w := vramEstimateReliable(modelType, cfg); !ok {
			allReliable = false
			if w != "" {
				warnings = append(warnings, modelName+": "+w)
			}
		}

		entry := VRAMModelEntry{
			Name:            modelName,
			Type:            modelType,
			VRAMMB:          vramMB,
			Source:          source,
			EstimatedMB:     estimatedMB,
			FallbackReason:  fallbackReason,
			MeasuredFlags:   measuredFlags,
			HistoricalMaxMB: historicalMaxMB,
		}
		if hasMeasured && measuredRec.N > 0 {
			entry.MeasuredMB = measuredVRAMValue(measuredRec)
			entry.MeasuredN = measuredRec.N
			if !measuredRec.LastTS.IsZero() {
				entry.MeasuredTS = measuredRec.LastTS.UTC().Format(time.RFC3339)
			}
		}
		models = append(models, entry)
		totalVRAM += vramMB
	}

	// Get available VRAM from GPU info (internal call, not HTTP).
	// If the GPU cannot be read we fail closed: the calculator reports zero
	// available memory and the job must not be launched.
	gpuInfo := gpuInfoProvider()
	availableVRAM := 0
	fits := false
	baselineMB := vramCudaContextMB
	if gpuInfo.OK {
		availableVRAM = gpuInfo.VRAMFreeMB
		fits = availableVRAM >= totalVRAM+baselineMB
	} else {
		warnings = append(warnings, "No se puede leer la VRAM del dispositivo; revisa el driver / nvidia-smi")
		allReliable = false
		baselineMB = 0
	}

	resp := VRAMCalculatorResponse{
		Models:          models,
		TotalVRAMMB:     totalVRAM,
		AvailableVRAMMB: availableVRAM,
		BaselineMB:      baselineMB,
		FreeAfterMB:     availableVRAM - totalVRAM - baselineMB,
		Fits:            fits,
		Reliable:        allReliable,
	}
	if (!allReliable || !fits) && len(warnings) > 0 {
		resp.Warning = strings.Join(warnings, " ")
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}
