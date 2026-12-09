#!/usr/bin/env bash
# check-changelog.sh — guard de release: exige una seccion en CHANGELOG.md
# para la version de VERSION. Salta en builds de desarrollo (-prueba/-dev).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

V="$(tr -d '[:space:]' < VERSION)"
case "$V" in
    *-prueba|*-dev) exit 0 ;;
esac

if ! grep -qE "^## \[${V}\]" CHANGELOG.md; then
    echo "ERROR: falta la seccion '## [${V}]' en CHANGELOG.md" >&2
    exit 1
fi
