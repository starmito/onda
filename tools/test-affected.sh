#!/usr/bin/env bash
# tools/test-affected.sh — Ejecuta solo las pruebas del área afectada.
#
# Uso: bash tools/test-affected.sh [BASE]
#   BASE: rama/commit de referencia (default: main)
#
# Examina los ficheros cambiados entre BASE y HEAD, más los cambios sin commit,
# y lanza el subconjunto mínimo de tests que puede romper la modificación.

set -euo pipefail

BASE="${1:-main}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

# ── utilidades ───────────────────────────────────────────────────────────────
log() {
    echo "[test-affected] $*"
}

run() {
    log "Ejecuta: $*"
    "$@"
}

fail() {
    log "FALLO: $*"
    exit 1
}

# ── ficheros cambiados ───────────────────────────────────────────────────────
# Commits entre BASE y HEAD.
mapfile -t COMMITTED < <(git diff --name-only "${BASE}...HEAD" 2>/dev/null || true)
# Cambios sin commit (tracked).
mapfile -t UNCOMMITTED < <(git diff --name-only HEAD 2>/dev/null || true)
# Ficheros nuevos no trackeados.
mapfile -t UNTRACKED < <(git ls-files --others --exclude-standard 2>/dev/null || true)

CHANGED=("${COMMITTED[@]}" "${UNCOMMITTED[@]}" "${UNTRACKED[@]}")

if [ ${#CHANGED[@]} -eq 0 ]; then
    log "No se detectaron cambios; se ejecuta el fallback por defecto."
    run cd backend && go test ./... && cd "$REPO_ROOT" && cd frontend && npm run check
    exit 0
fi

log "Ficheros cambiados (${#CHANGED[@]}):"
printf '  - %s\n' "${CHANGED[@]}" | sort -u

# ── helpers de coincidencia ──────────────────────────────────────────────────
matches() {
    local pattern="$1"
    for f in "${CHANGED[@]}"; do
        if [[ "$f" == $pattern ]]; then
            return 0
        fi
    done
    return 1
}

matches_any() {
    for pattern in "$@"; do
        if matches "$pattern"; then
            return 0
        fi
    done
    return 1
}

# ── banco de pruebas (puerto 3001) ────────────────────────────────────────────
BANKO_URL="http://localhost:3001/api/health"

banco_responde() {
    local code
    code="$(curl -s -o /dev/null -w '%{http_code}' "$BANKO_URL" 2>/dev/null || echo 000)"
    [ "$code" = "200" ]
}

# ── decisiones ───────────────────────────────────────────────────────────────
RAN=false

# 1. VRAM / GPU info (backend)
if matches_any "backend/internal/api/vram_measured.go" "backend/internal/api/gpu_info.go"; then
    RAN=true
    (cd backend && run go test ./internal/api/ -run "Vram|VRAM|Calculator|Calculadora" -count=1)
    if banco_responde; then
        if [ -x "scripts/e2e-vram-config.sh" ]; then
            run bash scripts/e2e-vram-config.sh
        else
            log "scripts/e2e-vram-config.sh no existe; se omite el E2E de VRAM."
        fi
    else
        log "El banco :3001 no responde; se omite scripts/e2e-vram-config.sh."
    fi
fi

# 2. Queue / server (backend)
if matches_any "backend/internal/api/server.go" "backend/internal/api/queue_*.go"; then
    RAN=true
    (cd backend && run go test ./internal/api/ -run "Queue|VRAM|Expire|Worker" -count=1)
fi

# 3. Cualquier cambio en backend no ya cubierto arriba.
# Nota: si ya se ejecutó una regla específica, go test ./... también cubriría el
# resto; aquí preferimos no duplicar si una regla anterior ya corrió.
if matches "backend/**"; then
    if [ "$RAN" = false ]; then
        RAN=true
        (cd backend && run go test ./...)
    fi
fi

# 4. Frontend específico: PipelineView
if matches "frontend/src/lib/PipelineView.svelte"; then
    RAN=true
    (cd frontend && run npx vitest run src/lib/PipelineView.test.ts && run npm run check)
fi

# 5. Cualquier cambio en frontend/src
if matches "frontend/src/**"; then
    if [ "$RAN" = false ]; then
        RAN=true
        (cd frontend && run npx vitest run && run npm run check)
    fi
fi

# 6. index.html / manifest
if matches_any "frontend/index.html" "frontend/public/manifest.webmanifest"; then
    RAN=true
    (cd frontend && run npm run build)
    # El fix de idioma vive en otra rama: solo exigimos lang="es" cuando el
    # cambio toca el atributo lang o cuando el archivo ya lo declara.
    LANG_TOUCHED=false
    if git diff -- frontend/index.html 2>/dev/null | grep -q 'lang='; then
        LANG_TOUCHED=true
    fi
    if git diff "${BASE}...HEAD" -- frontend/index.html 2>/dev/null | grep -q 'lang='; then
        LANG_TOUCHED=true
    fi
    if grep -q 'lang="es"' frontend/index.html 2>/dev/null || \
       grep -q 'lang="es"' frontend/dist/index.html 2>/dev/null; then
        log 'lang="es" presente en index.html'
    elif [ "$LANG_TOUCHED" = true ]; then
        fail 'El cambio toca el atributo lang pero no se encontró lang="es" en index.html'
    else
        log 'index.html no declara lang="es"; el cambio no es de idioma, se omite la comprobación.'
    fi
fi

# 7. Pipeline Python / tests
if matches_any "onda/**" "pipeline.sh" "tests/**"; then
    RAN=true
    # Si el cambio es un único fichero de test, ejecutar solo ese archivo.
    SPECIFIC_TEST=""
    for f in "${CHANGED[@]}"; do
        if [[ "$f" == tests/* ]] && [ -f "$f" ]; then
            if [ -z "$SPECIFIC_TEST" ]; then
                SPECIFIC_TEST="$f"
            else
                SPECIFIC_TEST=""
                break
            fi
        fi
    done
    if [ -n "$SPECIFIC_TEST" ]; then
        run python3 -m pytest "$SPECIFIC_TEST" -m "not slow and not gpu"
    else
        run python3 -m pytest tests/unit -m "not slow and not gpu"
    fi
fi

# 8. Dependencias / contratos
if matches_any "requirements*.txt" "pyproject.toml" "package.json" "go.mod" "go.sum"; then
    RAN=true
    run bash tools/check-gitignore.sh
    run bash tools/check-deps.sh
    run bash tools/check-licenses.sh
    (cd backend && run go test ./...)
    (cd frontend && run npm run check && run npx vitest run && run npm run build)
    run python3 -m pytest tests/unit -m "not slow and not gpu"
fi

# 9. Docker / compose / prueba.sh
if matches_any "Dockerfile" "docker-compose*.yml" "prueba.sh"; then
    RAN=true
    run docker compose config
    run ./prueba.sh --build
fi

# 10. Fallback
if [ "$RAN" = false ]; then
    log "Ninguna regla específica coincidió; se ejecuta fallback."
    (cd backend && run go test ./...)
    (cd frontend && run npm run check)
fi

log "Finalizado correctamente."
