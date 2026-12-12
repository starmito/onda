package api

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ModelFlagValue is a single flag as returned by the config API.
// It contains the effective value plus the declaration (default, range,
// editable, description and quality/VRAM/speed metadata) so the frontend can
// render controls without hardcoded tables.
type ModelFlagValue struct {
	Name        string      `json:"name"`
	Value       interface{} `json:"value"`
	Default     interface{} `json:"default"`
	Min         interface{} `json:"min,omitempty"`
	Max         interface{} `json:"max,omitempty"`
	Step        interface{} `json:"step,omitempty"`
	Editable    bool        `json:"editable"`
	Type        string      `json:"type,omitempty"`
	Choices     []string    `json:"choices,omitempty"`
	Description string      `json:"description,omitempty"`
	Affects     []string    `json:"affects,omitempty"`
	BetterSide  string      `json:"better_side,omitempty"`
	Impact      *flagImpact `json:"impact,omitempty"`
}

// flagImpact describes how raising a flag's value affects quality and VRAM.
// Quality and VRAM are signed scores in the -3..3 range; the sign reflects the
// effect of increasing the value. Measured is true only when a real benchmark
// backs the score (everything else is an estimate).
type flagImpact struct {
	Quality  int  `json:"quality"`
	VRAM     int  `json:"vram"`
	Measured bool `json:"measured"`
}

// ModelFlagsResponse is returned by GET /api/models/{name}/config.
type ModelFlagsResponse struct {
	Model    string           `json:"model"`
	Flags    []ModelFlagValue `json:"flags"`
	Stems    []string         `json:"stems,omitempty"`
	NumStems int              `json:"num_stems,omitempty"`
	Target   *string          `json:"target,omitempty"`
}

// modelFlagDef is the internal representation of a flag declaration.
type modelFlagDef struct {
	Default     interface{} `json:"default"`
	Min         interface{} `json:"min,omitempty"`
	Max         interface{} `json:"max,omitempty"`
	Step        interface{} `json:"step,omitempty"`
	Editable    bool        `json:"editable"`
	Type        string      `json:"type,omitempty"`
	Choices     []string    `json:"choices,omitempty"`
	Description string      `json:"description,omitempty"`
	Affects     []string    `json:"affects,omitempty"`
	BetterSide  string      `json:"better_side,omitempty"`
	Impact      *flagImpact `json:"impact,omitempty"`
}

// knownFlags holds the generic ranges, defaults and user-facing metadata for
// every supported flag.  These are used both as fallback and as range metadata
// when the manifest does not declare its own bounds.
var knownFlags = map[string]modelFlagDef{
	"segment_size": {
		Default:     512,
		Min:         128,
		Max:         2048,
		Step:        1,
		Editable:    true,
		Type:        "int",
		Description: "Ventana de audio que el modelo analiza de una vez. Al subirla, ve más contexto y separa mejor fuentes parecidas (menos cortes y menos «bombeo»), hasta el tamaño con el que se entrenó; por encima de ese óptimo no suele mejorar. En VRAM es el flag más caro: la atención compara todos los instantes de la ventana entre sí, así que la memoria de las activaciones crece de forma aproximadamente cuadrática —doblar el tamaño puede cuadruplicar esa parte—; el total sube menos porque el modelo y el audio ocupan una parte fija.",
		Affects:     []string{"quality", "vram"},
		BetterSide:  "quality",
		Impact:      &flagImpact{Quality: 2, VRAM: 3, Measured: false},
	},
	"num_overlap": {
		Default:     4,
		Min:         1,
		Max:         8,
		Step:        1,
		Editable:    true,
		Type:        "int",
		Description: "Cuántas ventanas se solapan entre segmentos consecutivos. Al subirlo, las transiciones entre segmentos son más suaves (menos costuras audibles), a cambio de procesar cada instante varias veces: el tiempo crece de forma casi proporcional. En VRAM el efecto es moderado: se acumulan más ventanas solapadas y hay más segmentos en vuelo, pero no se multiplica como el tamaño de la ventana.",
		Affects:     []string{"quality", "vram"},
		BetterSide:  "quality",
		Impact:      &flagImpact{Quality: 1, VRAM: 1, Measured: false},
	},
	"chunk_size": {
		Default:     0,
		Min:         0,
		Max:         600,
		Step:        1,
		Editable:    true,
		Type:        "int",
		Description: "Trocea la canción en bloques de N segundos; 0 = canción entera. Al subirlo (más troceado) no ganas calidad: añades costuras entre trozos y puedes recortar el contexto. En VRAM es el único que va al revés: trozos pequeños evitan acumular toda la salida en la GPU, pero al final el resultado completo se copia al dispositivo, así que la memoria sigue creciendo con la duración del tema. Para máxima calidad y máxima VRAM, 0; para acotar memoria, trozos pequeños.",
		Affects:     []string{"quality", "vram"},
		BetterSide:  "quality",
		Impact:      &flagImpact{Quality: -1, VRAM: -2, Measured: false},
	},
	"batch_size": {
		Default:     1,
		Min:         1,
		Max:         8,
		Step:        1,
		Editable:    true,
		Type:        "int",
		Description: "Segmentos procesados simultáneamente. Al subirlo no cambia la calidad: acelera hasta que la GPU se satura. En VRAM se paga directamente: cada segmento en vuelo ocupa su parte y el crecimiento es aproximadamente lineal con el número de segmentos. Medido en 6-stem, pasar de 1 a 2 añade ~1,1 GB con un clip de 45 s y ~2,5 GB con 6 min; de 2 a 8 no hay medición, pero el coste sigue subiendo con cada segmento.",
		Affects:     []string{"vram", "speed"},
		BetterSide:  "vram",
		Impact:      &flagImpact{Quality: 0, VRAM: 3, Measured: true},
	},
	"device": {
		Default:     "cuda",
		Editable:    true,
		Type:        "choice",
		Choices:     []string{"cuda", "cpu"},
		Description: "Dispositivo de cálculo. CUDA usa la GPU: rápido, limitado por su VRAM. CPU usa la RAM del sistema y es mucho más lento; úsalo solo como reserva si no hay GPU o el modelo no cabe.",
	},
	"shifts": {
		Default:     1,
		Min:         1,
		Max:         10,
		Step:        1,
		Editable:    true,
		Type:        "int",
		Description: "Predicciones con pequeños desplazamientos temporales que se promedian. Al subirlo reduces artefactos y metales, con mejora decreciente. En VRAM no cambia: las pasadas son secuenciales, no simultáneas; lo que sube es el tiempo, casi proporcional al número de shifts.",
		Affects:     []string{"quality", "speed"},
		BetterSide:  "quality",
		Impact:      &flagImpact{Quality: 2, VRAM: 0, Measured: false},
	},
	"segment": {
		Default:     0,
		Min:         0,
		Max:         7,
		Step:        1,
		Editable:    true,
		Type:        "int",
		Description: "Duración del segmento que procesa Demucs; 0 lo elige el modelo. Al subirlo, más contexto y mejor calidad hasta el óptimo del modelo. En VRAM es el que manda en Demucs: la memoria de las activaciones crece con la longitud del segmento, así que es el primer valor que hay que bajar si no cabe.",
		Affects:     []string{"quality"},
		BetterSide:  "quality",
		Impact:      &flagImpact{Quality: 2, VRAM: 3, Measured: false},
	},
	"jobs": {
		Default:     1,
		Min:         1,
		Max:         8,
		Step:        1,
		Editable:    true,
		Type:        "int",
		Description: "Trabajos en paralelo. Al subirlo acelera y no cambia la calidad. En VRAM se multiplica: cada trabajo carga su copia del modelo y sus activaciones, así que N trabajos en la misma GPU pueden pedir cerca de N veces la VRAM de uno. En GPU única déjalo en 1; solo tiene sentido en CPU o con varias GPU.",
		Affects:     []string{"speed"},
		BetterSide:  "speed",
		Impact:      &flagImpact{Quality: 0, VRAM: 3, Measured: false},
	},
}

// flagsByType maps a canonical model type to the flag names it exposes.
// This is only used as a fallback when the model manifest does not declare
// flags. Models with a manifest are the single source of truth for their own
// flag set.
var flagsByType = map[string][]string{
	"bs_roformer":       {"segment_size", "num_overlap", "chunk_size", "batch_size", "device"},
	"mel_band_roformer": {"segment_size", "num_overlap", "chunk_size", "batch_size", "device"},
	"mdx23c":            {"segment_size", "num_overlap", "batch_size", "device"},
	"mdx_net":           {"segment_size", "num_overlap", "batch_size", "device"},
	"scnet":             {"segment_size", "num_overlap", "chunk_size", "batch_size", "device"},
	"demucs":            {"shifts", "segment", "jobs", "device"},
	"htdemucs":          {"shifts", "segment", "jobs", "device"},
}

// loadModelManifestFlags returns flag declarations from the model manifest, if present.
func loadModelManifestFlags(name string) (map[string]modelFlagDef, bool) {
	modelDir, _, found := searchModelOnDisk(name)
	if !found {
		if strings.EqualFold(name, "htdemucs_ft") {
			return builtInHtdemucsFtManifestFlags(), true
		}
		return nil, false
	}
	manifest, ok := loadModelManifest(modelDir)
	if !ok || len(manifest.Flags) == 0 {
		if strings.EqualFold(name, "htdemucs_ft") {
			return builtInHtdemucsFtManifestFlags(), true
		}
		return nil, false
	}
	return mergeKnownFlagMetadata(manifest.Flags), true
}

// mergeKnownFlagMetadata overlays the canonical user-facing metadata
// (description and impact) from knownFlags on top of a manifest's flags.
// Manifests are generated once, when a model is installed, so their stored
// descriptions and impacts can lag behind knownFlags; the manifest stays the
// source of truth for the flag set, defaults and ranges, while the canonical
// help text and impact scores come from knownFlags.
func mergeKnownFlagMetadata(flags map[string]modelFlagDef) map[string]modelFlagDef {
	out := make(map[string]modelFlagDef, len(flags))
	for name, def := range flags {
		def = copyFlagDef(def)
		if known, ok := knownFlags[name]; ok {
			def.Description = known.Description
			if known.Impact != nil {
				copied := *known.Impact
				def.Impact = &copied
			} else {
				def.Impact = nil
			}
		}
		out[name] = def
	}
	return out
}

// builtInHtdemucsFtManifestFlags returns the canonical flag set for the
// built-in htdemucs_ft Demucs model.  It is used both in tests (where the model
// is not installed on disk) and as a safe fallback in production.
func builtInHtdemucsFtManifestFlags() map[string]modelFlagDef {
	flags := make(map[string]modelFlagDef, len(knownFlags))
	for _, name := range flagsByType["demucs"] {
		flags[name] = copyFlagDef(knownFlags[name])
	}
	// Defaults inferred from the shipped htdemucs_ft.yaml. The shifts upper
	// bound is raised to 20 because the saved (and used) configuration for
	// htdemucs_ft uses --shifts 20.
	flags["shifts"] = raisedMaxFlagDef(flags["shifts"], 20)
	setFlagDefault(flags, "shifts", 10)
	setFlagDefault(flags, "segment", 7)
	setFlagDefault(flags, "jobs", 8)
	return flags
}

// fallbackFlagsForModel returns generic flag declarations inferred from the
// model type/name and its shipped YAML (if any).
func fallbackFlagsForModel(name string) map[string]modelFlagDef {
	modelType := inferModelTypeFromName(name)
	flagNames, ok := flagsByType[modelType]
	if !ok {
		flagNames = []string{"segment_size", "overlap", "chunk_size", "batch_size", "shifts", "segment", "jobs", "device"}
	}

	flags := make(map[string]modelFlagDef, len(flagNames))
	for _, fn := range flagNames {
		if def, ok := knownFlags[fn]; ok {
			flags[fn] = copyFlagDef(def)
		}
	}

	if yamlPath := findModelYaml(name); yamlPath != "" {
		applyYamlDefaultsToFlags(yamlPath, flags)
	}

	return flags
}

// inferModelTypeFromName guesses a canonical model type from the model name.
func inferModelTypeFromName(name string) string {
	if mt, ok := detectModelTypeByName("", name); ok {
		return mt
	}
	return classifyModelType(name)
}

// applyYamlDefaultsToFlags adjusts generic defaults using values found in the
// model's shipped YAML.
func applyYamlDefaultsToFlags(yamlPath string, flags map[string]modelFlagDef) {
	cfg, ok := parseModelYaml(yamlPath)
	if !ok {
		return
	}
	if cfg.SegmentSize > 0 {
		setFlagDefault(flags, "segment_size", cfg.SegmentSize)
	}
	if cfg.NumOverlap > 0 {
		setFlagDefault(flags, "num_overlap", cfg.NumOverlap)
	}
	if cfg.BatchSize > 0 {
		setFlagDefault(flags, "batch_size", cfg.BatchSize)
	}
	if cfg.ChunkSize > 0 {
		setFlagDefault(flags, "chunk_size", cfg.ChunkSize)
	}
	if cfg.Shifts > 0 {
		setFlagDefault(flags, "shifts", cfg.Shifts)
	}
	if cfg.Segment > 0 {
		setFlagDefault(flags, "segment", cfg.Segment)
	}
	if cfg.Jobs > 0 {
		setFlagDefault(flags, "jobs", cfg.Jobs)
	}
	if cfg.Device != "" {
		setFlagDefault(flags, "device", cfg.Device)
	}
}

func setFlagDefault(flags map[string]modelFlagDef, name string, value interface{}) {
	def := flags[name]
	def.Default = value
	flags[name] = def
}

func copyFlagDef(def modelFlagDef) modelFlagDef {
	if def.Choices != nil {
		copied := make([]string, len(def.Choices))
		copy(copied, def.Choices)
		def.Choices = copied
	}
	if def.Affects != nil {
		copied := make([]string, len(def.Affects))
		copy(copied, def.Affects)
		def.Affects = copied
	}
	if def.Impact != nil {
		copied := *def.Impact
		def.Impact = &copied
	}
	return def
}

// raisedMaxFlagDef returns a copy of the flag definition with its Max raised
// to at least newMax. It is used when a model manifest (or built-in fallback)
// declares a range wider than the generic knownFlags range.
func raisedMaxFlagDef(def modelFlagDef, newMax int) modelFlagDef {
	def = copyFlagDef(def)
	if def.Max == nil || toFloat64(def.Max) < float64(newMax) {
		def.Max = newMax
	}
	return def
}

// reconcileFlagRanges ensures the declared range of every flag can represent
// its effective value. It is the single place where the declared range is
// widened (never narrowed) to match real configuration: after applying the
// user-saved value (or the declared default when there is none), if the value
// falls outside [Min, Max] the bounds are expanded to include it.
//
// When a bound has to be expanded, the declared Default is also moved to the
// effective value. This keeps the default inside the displayed range and
// guarantees that the default the UI shows never contradicts the value the
// model will actually use: if the saved configuration has overridden the
// factory default, the reported default reflects that real value instead of
// an unreachable factory default.
func reconcileFlagRanges(defs map[string]modelFlagDef, values map[string]interface{}) map[string]modelFlagDef {
	out := make(map[string]modelFlagDef, len(defs))
	for name, def := range defs {
		effective := def.Default
		if v, ok := values[name]; ok {
			effective = v
		}
		out[name] = expandFlagRangeToValue(def, effective)
	}
	return out
}

// expandFlagRangeToValue widens Min/Max so that value is representable and,
// when the range had to be widened, updates Default to value so the default
// stays inside the displayed range.
func expandFlagRangeToValue(def modelFlagDef, value interface{}) modelFlagDef {
	def = copyFlagDef(def)
	v := toFloat64(value)
	changed := false
	if def.Min != nil {
		min := toFloat64(def.Min)
		if v < min {
			def.Min = coerceToNumericKind(value, def.Min)
			changed = true
		}
	}
	if def.Max != nil {
		max := toFloat64(def.Max)
		if v > max {
			def.Max = coerceToNumericKind(value, def.Max)
			changed = true
		}
	}
	if changed {
		def.Default = value
	}
	return def
}

// coerceToNumericKind returns value as the same concrete numeric type as
// target so JSON serialization stays consistent (int values stay ints).
func coerceToNumericKind(value interface{}, target interface{}) interface{} {
	if target == nil {
		return value
	}
	switch target.(type) {
	case float64, float32:
		return toFloat64(value)
	case json.Number:
		return json.Number(strconv.FormatFloat(toFloat64(value), 'f', -1, 64))
	}
	return toInt(value)
}

// readUserFlagValues reads user-saved flag values from config/model_configs/<name>.yaml.
func readUserFlagValues(name string) map[string]interface{} {
	values := make(map[string]interface{})
	path := resolveModelConfigYaml(name)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return values
	}
	cfg, ok := parseModelYaml(path)
	if !ok {
		return values
	}
	return modelConfigToFlagValues(cfg)
}

// modelConfigToFlagValues converts a ModelConfigResponse into a flag value map.
func modelConfigToFlagValues(cfg ModelConfigResponse) map[string]interface{} {
	numOverlap := cfg.NumOverlap
	if numOverlap <= 0 && cfg.Overlap > 0 && cfg.Overlap < 1 {
		numOverlap = int(math.Round(1.0 / cfg.Overlap))
	}
	return map[string]interface{}{
		"segment_size": cfg.SegmentSize,
		"num_overlap":  numOverlap,
		"chunk_size":   cfg.ChunkSize,
		"batch_size":   cfg.BatchSize,
		"device":       cfg.Device,
		"shifts":       cfg.Shifts,
		"segment":      cfg.Segment,
		"jobs":         cfg.Jobs,
	}
}

// flagValuesToModelConfig converts a flag value map into a ModelConfigResponse.
func flagValuesToModelConfig(values map[string]interface{}) ModelConfigResponse {
	cfg := ModelConfigResponse{
		SegmentSize: 512,
		Overlap:     0.25,
		ChunkSize:   0,
		BatchSize:   1,
		Device:      "cuda",
		Shifts:      1,
		Segment:     0,
		Jobs:        0,
	}
	if v, ok := values["segment_size"]; ok {
		cfg.SegmentSize = toInt(v)
	}
	if v, ok := values["num_overlap"]; ok {
		cfg.NumOverlap = toInt(v)
		if cfg.NumOverlap > 0 {
			cfg.Overlap = 1.0 / float64(cfg.NumOverlap)
		}
	} else if v, ok := values["overlap"]; ok {
		cfg.Overlap = toFloat64(v)
		if cfg.Overlap > 0 && cfg.Overlap < 1 {
			cfg.NumOverlap = int(math.Round(1.0 / cfg.Overlap))
		}
	}
	if v, ok := values["chunk_size"]; ok {
		cfg.ChunkSize = toInt(v)
	}
	if v, ok := values["batch_size"]; ok {
		cfg.BatchSize = toInt(v)
	}
	if v, ok := values["device"]; ok {
		cfg.Device = toString(v)
	}
	if v, ok := values["shifts"]; ok {
		cfg.Shifts = toInt(v)
	}
	if v, ok := values["segment"]; ok {
		cfg.Segment = toFloat64(v)
	}
	if v, ok := values["jobs"]; ok {
		cfg.Jobs = toInt(v)
	}
	cfg.Segment = roundDemucsSegment(cfg.Segment)
	return cfg
}

// modelStemsFromManifest returns the stem list declared by the model manifest,
// falling back to sensible defaults for built-in or inferred models.
func modelStemsFromManifest(name string) modelManifestStems {
	if modelDir, _, found := searchModelOnDisk(name); found {
		if m, ok := loadModelManifest(modelDir); ok {
			return m.Stems
		}
	}
	if strings.EqualFold(name, "htdemucs_ft") {
		if m, ok := htdemucsFtManifest(); ok {
			return m.Stems
		}
	}
	mt := inferModelTypeFromName(name)
	return inferManifestStems(mt, name)
}

// getModelFlagsResponse builds the effective flag list for a model.
func getModelFlagsResponse(name string) (*ModelFlagsResponse, error) {
	defs, ok := loadModelManifestFlags(name)
	if !ok {
		defs = fallbackFlagsForModel(name)
	}
	user := readUserFlagValues(name)
	defs = reconcileFlagRanges(defs, user)

	ordered := make([]string, 0, len(defs))
	for k := range defs {
		ordered = append(ordered, k)
	}
	sort.Strings(ordered)

	flags := make([]ModelFlagValue, 0, len(ordered))
	for _, k := range ordered {
		def := defs[k]
		val := def.Default
		if v, ok := user[k]; ok {
			val = v
		}
		flags = append(flags, ModelFlagValue{
			Name:        k,
			Value:       val,
			Default:     def.Default,
			Min:         def.Min,
			Max:         def.Max,
			Step:        def.Step,
			Editable:    def.Editable,
			Type:        def.Type,
			Choices:     def.Choices,
			Description: def.Description,
			Affects:     def.Affects,
			BetterSide:  def.BetterSide,
			Impact:      def.Impact,
		})
	}

	stems := modelStemsFromManifest(name)
	return &ModelFlagsResponse{
		Model:    name,
		Flags:    flags,
		Stems:    stems.Stems,
		NumStems: stems.NumStems,
		Target:   stems.Target,
	}, nil
}

// saveModelFlags validates and persists user changes to a model's flags.
func saveModelFlags(name string, updates []ModelFlagValue) error {
	defs, ok := loadModelManifestFlags(name)
	if !ok {
		defs = fallbackFlagsForModel(name)
	}

	values := make(map[string]interface{})
	for k, v := range readUserFlagValues(name) {
		values[k] = v
	}
	for k, def := range defs {
		if _, ok := values[k]; !ok {
			values[k] = def.Default
		}
	}

	for _, u := range updates {
		if _, ok := defs[u.Name]; !ok {
			return fmt.Errorf("unknown flag %q for model %q", u.Name, name)
		}
		values[u.Name] = u.Value
	}

	// Widen the declared ranges so the configuration about to be saved is
	// always representable. Per-flag validation below still runs against the
	// (now expanded) declarations, and validateModelConfig keeps the final
	// Demucs-specific guardrails (e.g. segment 0..7).
	defs = reconcileFlagRanges(defs, values)

	for _, u := range updates {
		if err := validateFlagValue(u.Name, name, defs[u.Name], u.Value); err != nil {
			return err
		}
	}

	cfg := flagValuesToModelConfig(values)
	if err := validateModelConfig(name, cfg); err != nil {
		return err
	}
	if err := writeModelConfigToYaml(name, cfg); err != nil {
		return fmt.Errorf("failed to save model config YAML: %w", err)
	}
	if err := writeUVRModelConfigJSON(name, cfg); err != nil {
		log.Printf("ERROR: failed to sync UVR JSON for %s: %v", name, err)
	}
	return nil
}

// validateModelConfig checks the effective model configuration for values that
// would break the pipeline, returning a clear error instead of silently
// clamping them. Only Demucs-specific bounds are enforced here; RoFormer/MDX
// flags are validated by validateFlagValue against their own declarations.
func validateModelConfig(modelName string, cfg ModelConfigResponse) error {
	segment := roundDemucsSegment(cfg.Segment)
	if cfg.Segment > 0 && (segment < 1 || segment > 7) {
		return fmt.Errorf("flag %q for model %q must be between %v and %v", "segment", modelName, 0, 7)
	}
	return nil
}

// validateFlagValue checks a single flag value against its declaration.
func validateFlagValue(flagName, modelName string, def modelFlagDef, value interface{}) error {
	if def.Type == "choice" {
		s := toString(value)
		for _, c := range def.Choices {
			if s == c {
				return nil
			}
		}
		return fmt.Errorf("flag %q for model %q must be one of %v", flagName, modelName, def.Choices)
	}

	v := toFloat64(value)
	if def.Min != nil {
		min := toFloat64(def.Min)
		if v < min {
			return fmt.Errorf("flag %q for model %q must be between %v and %v", flagName, modelName, def.Min, def.Max)
		}
	}
	if def.Max != nil {
		max := toFloat64(def.Max)
		if v > max {
			return fmt.Errorf("flag %q for model %q must be between %v and %v", flagName, modelName, def.Min, def.Max)
		}
	}
	return nil
}

// migrateLegacyModelConfigs converts legacy UVR JSON files at <dataRoot>/model_configs
// into the new YAML format under config/model_configs. It is idempotent: once the
// YAML exists the JSON is left untouched, so the operation is reversible by deleting
// the generated YAML.
func migrateLegacyModelConfigs() {
	dir := legacyModelConfigsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		yamlPath := modelConfigYamlPath(name)
		if _, err := os.Stat(yamlPath); err == nil {
			continue
		}
		jsonPath := filepath.Join(dir, entry.Name())
		cfg, ok := readUVRModelConfigJSON(jsonPath)
		if !ok {
			log.Printf("[model-config] legacy JSON %s could not be parsed, skipping migration", jsonPath)
			continue
		}
		if err := writeModelConfigToYaml(name, cfg); err != nil {
			log.Printf("[model-config] failed to migrate %s: %v", jsonPath, err)
			continue
		}
		log.Printf("[model-config] migrated legacy config %s -> %s", jsonPath, yamlPath)
	}
}

// legacyModelConfigsDir returns the legacy UVR JSON directory at <dataRoot>/model_configs.
func legacyModelConfigsDir() string {
	return filepath.Join(dataRoot(), "model_configs")
}

// toFloat64 coerces a numeric JSON/YAML value to float64.
func toFloat64(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case int32:
		return float64(n)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f
	case json.Number:
		f, _ := n.Float64()
		return f
	case yaml.Node:
		f, _ := strconv.ParseFloat(n.Value, 64)
		return f
	}
	return 0
}

// toInt coerces a numeric JSON/YAML value to int.
func toInt(v interface{}) int {
	switch n := v.(type) {
	case float64:
		return int(math.Round(n))
	case float32:
		return int(math.Round(float64(n)))
	case int:
		return n
	case int64:
		return int(n)
	case int32:
		return int(n)
	case string:
		i, _ := strconv.Atoi(strings.TrimSpace(n))
		return i
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	case yaml.Node:
		i, _ := strconv.Atoi(n.Value)
		return i
	}
	return 0
}

// toString coerces a value to string.
func toString(v interface{}) string {
	switch s := v.(type) {
	case string:
		return s
	case fmt.Stringer:
		return s.String()
	default:
		return fmt.Sprintf("%v", s)
	}
}
