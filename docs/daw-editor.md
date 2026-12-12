# Editor multipista «Editar Audio»

Documento de diseño y estado. Complementa [`ROADMAP.md`](../ROADMAP.md).

## Objetivo

Editar audio de grupos y subgrupos de stems sin destruir los originales: silenciar tramos,
cambiar el tono y la velocidad por pista y exportar la mezcla. Vive en una pestaña propia
(«Editar Audio»); el DAW anterior se conserva.

## Modelo de proyecto

Un proyecto es un JSON; no se genera audio nuevo hasta exportar.

```ts
type RegionAction = 'play' | 'silence';

interface Region {
  id: string;
  start: number;      // segundos desde el inicio del proyecto
  end: number;
  action: RegionAction;
  fadeIn: number;     // 0.008 s por defecto
  fadeOut: number;
}

interface Track {
  id: string;
  name: string;
  source: { song: string; subgroup: string | null; stem: string };
  gainDb: number;
  pan: number;        // -1 .. 1
  mute: boolean;
  solo: boolean;
  regions: Region[];
}

interface EditProject {
  schema: 1;
  id: string;
  name: string;
  sampleRate: number;
  duration: number;
  tracks: Track[];
  createdAt: string;
  updatedAt: string;
}
```

**Invariante:** crear, mover o borrar regiones nunca cambia `duration`. Un corte es una
región `silence`; el audio sigue en su sitio y al exportar se rellena con silencio.

## API

| Método | Ruta | Función |
|---|---|---|
| `GET` | `/api/edit-audio/sources` | Canciones, subgrupos y stems con duración y URL |
| `GET` | `/api/edit-audio/projects` | Lista de proyectos |
| `POST` | `/api/edit-audio/projects` | Crea un proyecto (id generado si falta) |
| `GET` | `/api/edit-audio/projects/{id}` | Carga un proyecto |
| `PUT` | `/api/edit-audio/projects/{id}` | Guarda cambios (upsert) |

Los proyectos se guardan en `daw-data/projects/<id>.json`, fuera de `output/`, para que
sobrevivan a recrear el contenedor. Validación: `id` `[a-z0-9-]{1,64}`, sin `..` ni
separadores, cuerpo ≤ 1 MB, `duration > 0` y regiones dentro de `[0, duration]`.

Los stems se sirven por la ruta estática `/output/<canción>/...` que ya expone el servidor.

## Reproducción

- Un `AudioContext`; un `AudioBufferSourceNode` por pista, todos con el **mismo `startAt`**.
- Ganancia por pista y **automatización de silencios** con `setValueAtTime` y rampas de
  `fadeIn`/`fadeOut` (8 ms). Nunca se cambia el `offset` de la fuente.
- `seek` detiene y reprograma todas las fuentes con el mismo offset.
- wavesurfer 8 solo dibuja la onda; el motor de audio es Web Audio.
- Si el navegador no permite arrancar el audio, se avisa a los 3 s en vez de quedarse mudo.

## Procesado (F2/F3)

- Rubber Band 4 con `--fine` (motor R3). Para voces, `--formant` conserva los formantes.
- Pitch y tempo en **una sola pasada** (`-p` y `-T` juntos) para no encadenar dos vocoders.
- Entrada/salida **float32** en pasos intermedios; s16 solo en la exportación final.
- `--ignore-clipping` en renders multipista + limitador en el máster: el ajuste automático
  de ganancia de Rubber Band rompería la relación de niveles entre pistas.
- Latencia medida: 43–67 muestras (≈1–1,5 ms); se compensa al mezclar pistas procesadas.
- Caché de renders por hash de `(stem, semitonos, ratio, formant)`.

## Pruebas

- Modelo: normalización de regiones, cobertura `[0, duration]` sin huecos, duración invariante.
- Motor: programación de la envolvente y arranque conjunto de fuentes.
- Componente: crear una región `silence` no cambia la duración.
- Backend: guardar/cargar, listar, id con `../` rechazado, proyecto inválido rechazado.
- E2E en el banco `:3001` con stems reales.

## Riesgos

- **Memoria del navegador**: un WAV de 5 min a 48 kHz estéreo float ocupa ~115 MB; cuatro
  pistas superan los 450 MB. Si la carga se nota pesada, se añadirá una copia de preview a
  44,1 kHz/16 bit y se reservará el WAV para el render final.
- **Sincronía**: cualquier procesado que cambie la duración (tempo) debe decidir entre
  mantener la duración o aceptar desalineación; por defecto se mantiene.
- **Navegadores sin salida de audio** (headless, sin dispositivo): el motor avisa con un
  error claro; no se puede validar la reproducción en ese entorno.
