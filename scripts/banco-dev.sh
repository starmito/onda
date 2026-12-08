#!/usr/bin/env bash
# scripts/banco-dev.sh — Iteración rápida en el banco de pruebas (:3001).
#
# Compila backend y frontend en el host, copia los binarios al contenedor
# onda-prueba y lo reinicia. NO reconstruye la imagen Docker.
#
# IMPORTANTE: este script es solo para iterar durante el desarrollo. El E2E
# final y la validación de la imagen deben hacerse siempre con ./prueba.sh.

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

CONTAINER="onda-prueba"
BANKO_URL="http://localhost:3001/api/health"
BACKEND_DEV=".hermes/onda-backend-dev"

die() {
    echo "[banco-dev] ERROR: $*" >&2
    exit 1
}

log() {
    echo "[banco-dev] $*"
}

# ── validación previa ────────────────────────────────────────────────────────
if ! docker ps --format '{{.Names}}' | grep -qx "$CONTAINER"; then
    die "El contenedor $CONTAINER no existe o no está corriendo. Lánzalo primero con ./prueba.sh"
fi

mkdir -p .hermes

# ── compilar frontend (primero, el backend lo embebe al compilar) ─────────────
log "Compilando frontend..."
(cd frontend && npm run build)

# Sincronizar el dist recién generado al directorio que embebe el backend
# (mismo paso que hace el Dockerfile antes de compilar el backend).
log "Sincronizando frontend/dist -> backend/internal/api/dist..."
rm -rf backend/internal/api/dist
cp -a frontend/dist backend/internal/api/dist

# ── compilar backend (embebe el dist recién generado) ────────────────────────
log "Compilando backend..."
(cd backend && CGO_ENABLED=0 go build -o "../$BACKEND_DEV" ./cmd/onda/)

# ── copiar al contenedor ─────────────────────────────────────────────────────
log "Copiando binario y frontend a $CONTAINER..."
docker cp "$BACKEND_DEV" "$CONTAINER:/usr/local/bin/onda-backend"
# El backend embebe los assets al compilar, por lo que copiar el binario ya
# actualiza el frontend. Mantenemos la copia a /app/backend/internal/api/dist/
# como respaldo visible y para posibles futuras rutas de desarrollo.
docker exec "$CONTAINER" mkdir -p /app/backend/internal/api/dist
docker cp frontend/dist/. "$CONTAINER:/app/backend/internal/api/dist/"

# ── reiniciar y esperar health ───────────────────────────────────────────────
log "Reiniciando $CONTAINER..."
docker restart "$CONTAINER"

log "Esperando health en $BANKO_URL..."
for i in $(seq 1 60); do
    if curl -s -o /dev/null -w '%{http_code}' "$BANKO_URL" 2>/dev/null | grep -q '^200$'; then
        break
    fi
    sleep 1
done

if ! curl -s -o /dev/null -w '%{http_code}' "$BANKO_URL" 2>/dev/null | grep -q '^200$'; then
    die "El banco no respondió con health OK en $BANKO_URL"
fi

log "Banco listo."

# ── mostrar versión y GPU ────────────────────────────────────────────────────
log "Versión del backend:"
docker exec "$CONTAINER" onda-backend version 2>/dev/null || true

log "GPU detectada:"
docker exec "$CONTAINER" bash /usr/local/bin/detect_gpu.sh 2>/dev/null || true

log "Listo. Recuerda: el E2E final debe ejecutarse con ./prueba.sh"
