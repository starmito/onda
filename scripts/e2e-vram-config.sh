#!/bin/bash
# scripts/e2e-vram-config.sh
#
# End-to-end check of the VRAM calculator using the real model configuration.
# It reads the configured flags from /api/models/<model>/config and queries
# /api/gpu/vram-calculator with those exact flags plus a real audio duration.
#
# Environment:
#   BASE_URL  default http://127.0.0.1:3001
#   MODEL     default BS_Roformer_Viperx
#   ONDA_DATA_DIR  default /app/data
#
# Exit codes:
#   0  success
#   1  validation failed or API error

set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:3001}"
MODEL="${MODEL:-BS_Roformer_Viperx}"
ONDA_DATA_DIR="${ONDA_DATA_DIR:-/app/data}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TMP_JSON="$SCRIPT_DIR/.e2e-vram-config-response.json"

cleanup() {
    rm -f "$TMP_JSON"
}
trap cleanup EXIT

CONFIG_URL="$BASE_URL/api/models/$MODEL/config"
CALC_URL="$BASE_URL/api/gpu/vram-calculator"

echo "==> GET $CONFIG_URL"
CONFIG_JSON=$(curl -fsS "$CONFIG_URL")
echo "$CONFIG_JSON" | python3 -m json.tool

# Build the calculator query from the effective flag values.
FLAGS_QUERY=$(echo "$CONFIG_JSON" | python3 -c '
import sys, json
cfg = json.load(sys.stdin)
params = []
for f in cfg.get("flags", []):
    name = f.get("name")
    value = f.get("value")
    if name is None or value is None:
        continue
    # The calculator accepts "demucs_segment" (and "segment" as alias).
    if name == "segment":
        name = "demucs_segment"
    params.append(f"{name}={value}")
sys.stdout.write("&".join(params))
')

# Try to use the real duration of an audio file in the data dir.
DURATION=30
AUDIO_FILE=""
SEARCH_DIRS=("$ONDA_DATA_DIR/input" "$SCRIPT_DIR/../.hermes/bench/fixtures" "$SCRIPT_DIR/../.hermes" "$SCRIPT_DIR/../input")
for dir in "${SEARCH_DIRS[@]}"; do
    if [[ -d "$dir" ]]; then
        f=$(find "$dir" -maxdepth 2 -type f \( -name "*.wav" -o -name "*.mp3" -o -name "*.flac" \) | head -n 1 || true)
        if [[ -n "$f" ]]; then
            AUDIO_FILE="$f"
            break
        fi
    fi
done

if [[ -n "$AUDIO_FILE" ]] && command -v ffprobe >/dev/null 2>&1; then
    RAW_DUR=$(ffprobe -v error -show_entries format=duration -of default=noprint_wrappers=1:nokey=1 "$AUDIO_FILE" || true)
    if [[ -n "$RAW_DUR" ]]; then
        DURATION=$(python3 -c "import sys; print(int(float(sys.argv[1])) or 1)" "$RAW_DUR")
    fi
fi

QUERY="models=$MODEL&$FLAGS_QUERY&duration=$DURATION"

echo ""
echo "==> GET $CALC_URL?$QUERY"
RESP_JSON=$(curl -fsS "$CALC_URL?$QUERY")
echo "$RESP_JSON" | python3 -m json.tool
echo "$RESP_JSON" > "$TMP_JSON"

echo ""
echo "==> Veredicto"
python3 - "$TMP_JSON" "$MODEL" <<'PY'
import sys, json

resp_path, model = sys.argv[1], sys.argv[2]
with open(resp_path) as f:
    resp = json.load(f)

models = resp.get("models", [])
if len(models) != 1:
    print(f"FAIL: esperaba 1 modelo, hay {len(models)}")
    sys.exit(1)

m = models[0]
fits = resp.get("fits")
print(f"modelo={m.get('name')} source={m.get('source')} fits={fits} "
      f"vram_mb={m.get('vram_mb')} historical_max_mb={m.get('historical_max_mb')} "
      f"measured_flags={m.get('measured_flags')!r}")

if not fits:
    print("FAIL: fits es false para la configuracion actual")
    sys.exit(1)

if m.get("measured_flags") == "a nivel modelo":
    print("FAIL: se uso la entrada sin flags (a nivel modelo)")
    sys.exit(1)

source = m.get("source")
if source not in ("measured", "estimated"):
    print(f"FAIL: source inesperado: {source}")
    sys.exit(1)

print("PASS: la configuracion actual cabe y no usa la wildcard")
PY
