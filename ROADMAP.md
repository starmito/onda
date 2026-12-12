# Roadmap de Onda

Estado a **12-dic-2026** · versión publicada **v3.5.21**.

Este documento es la vista viva del plan. El detalle de cada cambio está en
[`CHANGELOG.md`](CHANGELOG.md) y las decisiones técnicas en [`docs/`](docs/).

## Completado

| Serie | Hitos |
|---|---|
| **v3.5.21** | «Continuar de todos modos» fiable con la fila desmarcada, GPU real en Ayuda, impacto de flags en calidad/VRAM, barra lateral en 4K, márgenes de VRAM/RAM configurables |
| **v3.5.x** | 6 stems (BS-Roformer SW), medición real de VRAM con reintentos y bloqueo, aviso de novedades por versión, cola con estado de error, motor Roformer actualizado |
| **v3.4.x** | Carpeta de exportación configurable, limpieza automática de temporales, calibración del guard de RAM, sweep de huérfanos seguro |
| **v3.3.x** | Gráfico de calidad en Ajustes de Modelos, etiquetas de sliders, «Completado» reconstruido desde disco, progreso monótono |
| **v3.2.x** | DAW ligero (waveform, BPM, tempo, efectos, piano roll MIDI, mixer), seguridad de API, versionado desde `VERSION` |
| **v3.1.x** | GPU dinámica, contenedor único, ROCm (retirado en v3.5.0) |
| **v3.0.0** | Multiplataforma CUDA/CPU en un solo contenedor |

## En curso — v3.6.0 · Editor multipista «Editar Audio»

Pestaña nueva entre **Cambiar Tono** y **Unir y exportar**. El DAW actual se conserva.

| Fase | Alcance | Estado |
|---|---|---|
| **F1** | Importar grupo o subgrupo de stems, pistas con waveform, transporte sincronizado, cortes con **silencio sin desplazar el audio**, guardar/cargar proyecto | Implementada, pendiente de probar el audio en un navegador con salida real |
| **F2** | Tono por pista con Rubber Band de máxima calidad (`--fine`, `--formant`), caché de renders y A/B original/procesado | Pendiente |
| **F3** | Velocidad por pista (mantener duración o acortar), BPM/snap, ganancia/pan/mute/solo, exportar mezcla y stems | Pendiente |
| **F4** | Undo/redo, loop, medidores, limitador de máster, atajos, zoom y marcadores | Pendiente |

### Decisiones cerradas para v3.6.0

- **Corte = silencio**, nunca *ripple delete*: la duración total no cambia.
- **Velocidad por pista**: por defecto mantiene la duración (time-stretch, no desalinea); opción de acortar/alargar.
- **Proyecto no destructivo**: los stems originales no se sobrescriben.
- **Audio en el navegador** con Web Audio API; wavesurfer solo dibuja.
- **Procesado en el servidor** con Rubber Band 4 (`--fine`), float32 en pasos intermedios.

## Pendiente de decidir

- Empaquetado desktop (Tauri, .deb/.AppImage/.msi, Flatpak, auto-updater).
- Plugin VST3/AU (JUCE, DPF, iPlug2).
- Sustituir el DAW antiguo por el editor cuando F1–F4 estén cerradas.

## Deuda conocida

- `TestHandleVRAMCalculator_ViperxDurationAware` depende de la VRAM libre real: falla si la GPU está ocupada. Regla del proyecto: **datos reales, sin mocks**; se hará determinista leyendo el dato real, no falseándolo.
- El aviso de VRAM del preset 6 Stems sigue apareciendo cuando el margen del 10 % no cabe aunque el requisito real sí: decisión explícita de no tocar los cálculos.
