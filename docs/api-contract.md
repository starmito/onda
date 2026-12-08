# Contrato de API del backend

Todas las rutas `/api/...` registradas en `backend/internal/api/server.go` (`NewServer`).
Las rutas sin método explícito se documentan como `ANY`. Este documento lo verifica
`TestContract_DocumentedRoutesExist`: si una ruta registrada no está aquí, o al revés, el test falla.

## Salud

| Método | Ruta | Descripción |
|---|---|---|
| ANY | `/api/health` | Estado del backend, frontend, pipeline, GPU y disco |

## Cola

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/queue/status` | Estado de la cola y progreso global |
| DELETE | `/api/queue` | Vacía la cola de trabajos |
| DELETE | `/api/queue/{song}` | Elimina un trabajo de la cola por canción |
| POST | `/api/queue/cancel` | Cancela el trabajo en curso |

## Procesos

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/processes/status` | Estado de los procesos en ejecución |

## Resultados

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/results` | Lista los resultados agrupados por canción |

## Entradas y subidas

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/inputs` | Lista los ficheros de entrada disponibles |
| DELETE | `/api/inputs/{name}` | Elimina un fichero de entrada |
| POST | `/api/upload` | Sube un fichero de audio |
| POST | `/api/upload/pitch` | Sube un fichero para cambio de tono |
| GET | `/api/uploads/pitch` | Lista las subidas para cambio de tono |
| DELETE | `/api/uploads/pitch/{name}` | Elimina una subida de cambio de tono |

## Presets

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/presets` | Lista los presets disponibles |
| POST | `/api/presets` | Guarda un preset |
| DELETE | `/api/presets/{name}` | Elimina un preset |
| POST | `/api/presets/restore-defaults` | Restaura los presets por defecto |
| GET | `/api/presets/default` | Obtiene el preset por defecto |
| POST | `/api/presets/default` | Establece el preset por defecto |

## Ajustes

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/settings/ui` | Obtiene los ajustes de la interfaz |
| POST | `/api/settings/ui` | Guarda los ajustes de la interfaz |

## Exportación

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/export/profiles` | Obtiene los perfiles de exportación |
| POST | `/api/export/profiles` | Guarda los perfiles de exportación |
| GET | `/api/export/files/{file}` | Sirve un fichero exportado |

## Almacenamiento

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/storage/usage` | Uso de almacenamiento por carpeta |
| POST | `/api/storage/clean` | Limpia el almacenamiento |
| POST | `/api/storage/exports/clean` | Limpia las exportaciones |
| GET | `/api/storage/config` | Obtiene la configuración de almacenamiento |
| POST | `/api/storage/config` | Guarda la configuración de almacenamiento |

## Logs

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/logs` | Obtiene los logs del backend |
| GET | `/api/logs/services` | Obtiene los logs de los servicios |

## Modelos

| Método | Ruta | Descripción |
|---|---|---|
| ANY | `/api/models` | Información general de modelos |
| GET | `/api/models/list` | Lista los modelos disponibles |
| GET | `/api/models/uploads` | Lista los modelos subidos |
| POST | `/api/models/upload` | Sube un modelo |
| POST | `/api/models/resolve` | Resuelve un modelo |
| POST | `/api/models/download` | Descarga un modelo |
| POST | `/api/models/download-hf` | Descarga un modelo desde Hugging Face |
| GET | `/api/models/download/status` | Estado de la descarga de modelos |
| DELETE | `/api/models/download` | Cancela la descarga de modelos |
| GET | `/api/models/{name}/config` | Obtiene la configuración de un modelo |
| POST | `/api/models/{name}/config` | Guarda la configuración de un modelo |
| POST | `/api/models/{name}/vram-test` | Lanza una prueba de VRAM de un modelo |
| GET | `/api/models/vram-test/status` | Estado de la prueba de VRAM |
| GET | `/api/models/catalog` | Catálogo de modelos |
| GET | `/api/models/catalog/hf` | Catálogo de modelos de Hugging Face |
| GET | `/api/models/catalog/demucs` | Catálogo de modelos Demucs |
| DELETE | `/api/models/{name}` | Elimina un modelo |

## GPU

| Método | Ruta | Descripción |
|---|---|---|
| ANY | `/api/gpu` | Información de la GPU |
| GET | `/api/gpu/info` | Información detallada de la GPU |
| GET | `/api/gpu/vram-calculator` | Calculadora de VRAM |

## Separación

| Método | Ruta | Descripción |
|---|---|---|
| ANY | `/api/separate` | Lanza la separación de fuentes |

## Pitch

| Método | Ruta | Descripción |
|---|---|---|
| POST | `/api/pitch` | Cambia el tono de un fichero |
| GET | `/api/pitch/{song}` | Lista los subgrupos de tono de una canción |
| DELETE | `/api/pitch/{song}/{pitch}` | Elimina un subgrupo de tono |
| DELETE | `/api/pitch/{song}/{pitch}/{file}` | Elimina un stem de un subgrupo de tono |
| GET | `/api/pitch/files/{song}/{pitch}/{file}` | Sirve un fichero de tono |
| POST | `/api/pitch/file` | Procesa un fichero para cambio de tono |

## Audio

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/audio/tempo` | Obtiene el tempo |
| GET | `/api/audio/tempo-grid` | Obtiene la rejilla de tempo |
| POST | `/api/audio/tempo` | Cambia el tempo |
| POST | `/api/audio/tempo-per-bar` | Cambia el tempo por compás |
| POST | `/api/audio/trim` | Recorta el audio |
| POST | `/api/audio/fade` | Aplica un fundido al audio |
| POST | `/api/audio/export` | Exporta el audio |
| ANY | `/api/key` | Detecta la tonalidad |

## Stems

| Método | Ruta | Descripción |
|---|---|---|
| POST | `/api/stems/merge` | Mezcla stems |

## DAW

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/daw/stems` | Lista los stems del DAW |
| DELETE | `/api/daw/songs/{song}` | Elimina una canción del DAW |
| POST | `/api/daw/import` | Importa un stem al DAW |
| POST | `/api/daw/upload` | Sube un audio al DAW |
| POST | `/api/daw/eq` | Aplica ecualización |
| POST | `/api/daw/compressor` | Aplica compresión |
| POST | `/api/daw/reverb` | Aplica reverberación |
| POST | `/api/daw/delay` | Aplica delay |
| POST | `/api/daw/chorus` | Aplica chorus |
| POST | `/api/daw/flanger` | Aplica flanger |
| POST | `/api/daw/phaser` | Aplica phaser |
| POST | `/api/daw/tremolo` | Aplica trémolo |
| POST | `/api/daw/noisegate` | Aplica puerta de ruido |
| POST | `/api/daw/midi/parse` | Procesa un MIDI |
| POST | `/api/daw/midi/export` | Exporta MIDI |
| GET | `/api/daw/midi/devices` | Lista los dispositivos MIDI |
| GET | `/api/daw/audio` | Sirve audio del DAW |

## Ficheros

| Método | Ruta | Descripción |
|---|---|---|
| GET | `/api/files/{song}/{file}` | Sirve un fichero de resultado |
| DELETE | `/api/files/{song}` | Elimina una canción y sus ficheros |
| DELETE | `/api/delete` | Elimina un fichero |

## Backend

| Método | Ruta | Descripción |
|---|---|---|
| POST | `/api/backend/start` | Arranca el backend |
| POST | `/api/backend/stop` | Detiene el backend |
| POST | `/api/backend/restart` | Reinicia el backend |
