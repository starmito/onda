# Aviso de novedades por dispositivo

Onda muestra un aviso con las novedades de la versión en marcha la primera vez que un
dispositivo (navegador/perfil) entra en una versión nueva. El contenido sale del
`CHANGELOG.md` del repositorio; no hay que copiar notas a mano.

## Por qué por dispositivo

La preferencia vive en el `localStorage` del navegador (`onda.whatsnew.dismissed`), con la
versión normalizada (`vX.Y.Z`). No se guarda estado en el servidor ni por usuario:

- **X**: cierra el aviso solo en esa visita. No escribe nada; al recargar o volver a entrar
  en la página, el aviso reaparece.
- **Casilla «No volver a mostrar hasta la próxima actualización» + Entendido**: guarda la
  versión actual en `localStorage` y no vuelve a salir hasta la siguiente versión.
- **Otro dispositivo/perfil**: tiene su propio `localStorage`, así que ve el aviso aunque
  otro lo haya silenciado.
- Borrar datos del navegador o usar incógnito hace que el aviso reaparezca; es esperado.

## Endpoint

`GET /api/whatsnew`

```json
{
  "version": "v3.5.19",
  "date": "2026-12-08",
  "sections": [
    { "title": "Novedades", "items": ["...", "..."] }
  ]
}
```

- La ruta se registra junto a `/api/health` en `backend/internal/api/server.go`.
- La versión sale de `api.Version` (inyectada en build o leída de `VERSION`) y se normaliza
  quitando los sufijos `-prueba` y `-dev`.
- El fichero se resuelve con `ONDA_CHANGELOG` si está definido; si no, se prueban
  `/app/CHANGELOG.md` (imagen), `<ONDA_APP_DIR>/CHANGELOG.md` (nativo) y `./CHANGELOG.md`.
- El resultado se cachea con `sync.Once`: la versión no cambia dentro del contenedor.
- Si falta el fichero o la versión, responde **200** con `sections: []` y deja un aviso en el
  log. La interfaz simplemente no muestra nada; la app no se rompe.

## Fuente del contenido

El parser (`backend/internal/api/whatsnew.go`) busca la sección `## [vX.Y.Z]` (acepta
`## [v3.5.19] - 2026-12-08`) y termina en el siguiente `## [`.

Reglas:

1. Si existe `### Novedades`, usa **solo** esa sección.
2. Si no existe, mapea las secciones técnicas:
   - `Added` → `Novedades`
   - `Fixed` → `Arreglos`
   - `Changed` → `Cambios`
   - `Removed` → `Retirado`
3. Lee viñetas `- ...`; las líneas siguientes con sangría se acumulan a la viñeta.
4. Limpia Markdown: quita `**`, backticks y convierte `[texto](url)` en `texto`.
   El texto se sirve como texto plano (la UI nunca usa `{@html}`).
5. Límites: máximo **8 viñetas por sección** y **400 caracteres por viñeta**.

## Sufijos de versión

- `-prueba` (banco `:3001`): **sí** se muestra, normalizado a `vX.Y.Z`, para que se pueda
  probar el aviso.
- `-dev`: **no** se muestra.

## Frontier (UI)

- `frontend/src/lib/whatsnew.ts`: clave, normalización y decisión de mostrado.
- `frontend/src/lib/WhatsNewModal.svelte`: overlay `role="dialog"`, X, casilla y «Entendido».
- `frontend/src/App.svelte`: pide `getWhatsNew()` en `onMount` y renderiza el modal antes de
  `</main>`. Si `/api/whatsnew` falla, el error se ignora y la app sigue arrancando.

## Checklist de release

1. Decidir la versión (solo Adri) y actualizar `VERSION` y los ficheros de versión.
2. Añadir la sección `## [vX.Y.Z] - AAAA-MM-DD` a `CHANGELOG.md` con **`### Novedades`**
   (3-6 viñetas para el usuario, sin jerga). El parser la prefiere.
3. Ejecutar los tests y `bash tools/check-changelog.sh`.
4. Tag `onda-vX.Y.Z` y `gui-vX.Y.Z`.
5. Build y despliegue.

`tools/check-changelog.sh` se engancha en `build.sh` (nativo y Docker) después de
`check_version_files`: un release sin su sección en `CHANGELOG.md` no compila. Salta en
builds de desarrollo (`-prueba`/`-dev`).

## E2E

`frontend/e2e/whatsnew.spec.ts` cubre dos contextos de navegador: X solo en esa visita,
casilla persistente por dispositivo, otro dispositivo, cambio a `v0.0.0`, respuesta sin
secciones y contenido. Los specs existentes llaman a `suppressWhatsNew()` para que el modal
no tape sus clics.

## Cómo se mantiene (automático)

El texto no se copia a mano: se deriva de los commits.

- `python3 tools/changelog.py --update` regenera la sección `[Unreleased]` agrupando los commits
  convencionales desde el último tag (`feat` → Añadido, `fix` → Corregido, `perf` → Rendimiento,
  el resto → Interno). Es idempotente y **no toca** `### Novedades`.
- `.githooks/pre-push` lo ejecuta en cada push y aborta si el CHANGELOG cambió, para que lo revises
  y lo commitees. Se activa una vez con `git config core.hooksPath .githooks`.
- `python3 tools/changelog.py --check` falla si algún `feat`/`fix`/`perf` no está reflejado; corre en
  `tests/unit/test_guards.py`.
- Al publicar: `python3 tools/changelog.py --release vX.Y.Z` congela `[Unreleased]` con su fecha,
  quita los marcadores `<!-- c:sha -->` y **exige** que `### Novedades` tenga texto: es lo que ve el usuario.
- `/api/whatsnew` solo enseña `### Novedades`; el resto de secciones es documentación interna.
