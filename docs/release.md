# Proceso de release de Onda

Publicar una versión es decisión exclusiva de Adri. El trabajo diario no toca `VERSION`, no crea tags
y no añade entradas de `CHANGELOG`; los cambios se acumulan hasta que él ordena publicar.

## Antes de publicar

1. `main` limpio, al día con `origin/main`, y la rama de trabajo mergeada con `--no-ff`.
2. Backup en el host de producción: `compose.yaml`, `.onda-settings.json`, `data/config` y la imagen
   anterior (para el rollback).
3. Cuadrar los cuatro sitios de versión: `VERSION`, `onda/_version.py`, `pyproject.toml` y
   `frontend/package.json`.
4. Entrada en `CHANGELOG.md` con lo que entra y lo que se retira.
5. Tests completos:
   - `cd backend && go test ./... -count=1`
   - `cd frontend && npm run check && npm run test && npm run build`
   - `pytest -q` (con los marcadores que correspondan)
6. Commit `chore(release): vX.Y.Z`, tag `onda-vX.Y.Z`, push de `main` y del tag.

## Build y despliegue

7. Construir la imagen con `ONDAP_VERSION`, `GUI_VERSION` y `ONDA_IMAGE_TAG` de la versión.
8. Actualizar el compose de producción a la imagen nueva y recrear el contenedor.
9. Verificar:
   - health `ok` y versiones de backend, frontend y pipeline en la versión nueva;
   - GPU CUDA y ONNX Runtime disponibles;
   - la UI responde y la pantalla principal carga;
   - el caso funcional concreto que motivó la release.

## Rollback

10. Si falla la verificación: volver a la imagen anterior, restaurar el `compose.yaml` del backup,
    recrear y comprobar el health. No se borra el backup hasta que la release esté cerrada.

## Cierre

11. Cerrar la tarea en Obsidian y anotar la versión, el tag y el backup.
