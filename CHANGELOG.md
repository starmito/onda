# Changelog

## [Unreleased]

### Novedades

<!-- Escribe aquí, en cristiano, lo que verá el usuario en el aviso. -->

### Añadido

- app: Cambio de tono y borrado de grupos 100% locales <!-- c:38505bc -->
- app: Listas y altas locales de entradas y resultados <!-- c:485693b -->
- ui: Almacenamiento local en Ajustes y DAW sin selector de carpeta <!-- c:791d123 -->
- ui: DAW lista e importa grupos locales sin red <!-- c:c8cfaff -->
- audio: Importa grupos de stems desde el disco local <!-- c:9046494 -->
- ui: Mesa de mezclas e importación de grupos en la pestaña DAW <!-- c:fe37b0d -->
- audio: Mezclador N pistas e importación de grupos de stems <!-- c:29086a7 -->
- ui: Transporte DAW nativo con progreso y atajos <!-- c:7ab73c5 -->
- audio: Motor nativo cpal+symphonia con transporte <!-- c:24b6248 -->
- ui: Componente Select propio y migracion de desplegables <!-- c:9fdec7a -->
- app: Normaliza los ajustes de inferencia y defiende el modo local <!-- c:f277784 -->
- settings: Mueve el servidor de inferencia a Sistema con modo local/servidor <!-- c:b59b68c -->
- settings: Puente de configuracion runtime y pantalla Aplicacion <!-- c:b356411 -->
- app: Esqueleto Tauri 2 con comandos de ajustes <!-- c:cceda69 -->
- help: Enlace al repositorio en la pagina de Ayuda <!-- c:f92157e -->

### Corregido

- audio: Evita que stop sea pisado y seek unico al soltar <!-- c:a9307cb -->
- ui: Unificar el estilo de todos los desplegables <!-- c:f3cfe6e -->
- dev: Aislar la app del backend de produccion <!-- c:d5acaab -->
- settings: Guardado explicito y aviso temporal <!-- c:b3d53c4 -->
- app: Alinea devUrl con el puerto de Vite <!-- c:2bc562e -->
- tools: El generador de CHANGELOG acepta commits sin scope <!-- c:23512be -->
- tools: Al congelar, [Unreleased] queda antes de la version <!-- c:b00e804 -->

### Interno

- app: Requisitos ALSA y comandos del motor de audio <!-- c:92f0d6f -->
- e2e: Actualiza el E2E de ajustes de inferencia a la pestana Sistema <!-- c:5208cbe -->
- app: Requisitos y comandos de la app nativa <!-- c:b25ca33 -->
- Actualiza el roadmap y documenta el editor multipista <!-- c:ea0edeb -->

## [v3.5.21] - 2026-12-12

### Novedades

- **«Continuar de todos modos» funciona siempre.** Cuando la GPU se queda sin memoria y el trabajo espera, el botón retoma ese mismo trabajo aunque la fila se haya quedado sin marcar por el camino. Antes, a veces respondía «marca al menos un archivo».
- **La cola ya no se cancela sola.** Si no hay ningún trabajo bloqueado que continuar, el aviso lo dice y la cola se queda como estaba.
- **Ajustes más claros.** Cada opción de los modelos indica con flechas si al subirla cambia la calidad y la VRAM, y marca con `est.` lo que es una estimación.
- **La GPU de Ayuda dice el modelo real.** Muestra la tarjeta con su memoria (por ejemplo, NVIDIA GeForce RTX 3070 · 8,0 GB), no el nombre de la herramienta que la consulta.
- **Mejor en pantallas grandes y pequeñas.** La barra lateral deja de crecer en 4K, la nota del gráfico Calidad/VRAM ya no se solapa con las etiquetas y las pestañas de Ajustes usan todo el ancho.

### Añadido

- ui: Insignias de impacto en las deslizaderas de flags
- api: Cada flag declara su impacto en calidad y VRAM
- ui: Cabecera más grande (título, versión y tipo de inferencia)
- ui: La base tipográfica sube 2 px y escala con el viewport
- ui: Pestaña Sistema con los márgenes de VRAM y RAM
- api: Margen de VRAM configurable al 10 % por defecto
- ui: Escalado real por tramos y workbench en dos columnas

### Corregido

- ui: El bloqueo por VRAM ya no desmarca la fila de la cola
- ui: Continuar de todos modos continúa el trabajo bloqueado, no la selección
- ui: La barra lateral deja de crecer en pantallas 4K
- ui: La nota del gráfico Calidad/VRAM va en su propia línea
- api: La GPU de Ayuda muestra el modelo real, no el nombre de nvidia-smi
- ui: Las pestañas de Ajustes ocupan todo el ancho, como Interfaz
- ui: La cola distingue marcada-sin-ruta, evita duplicados y comparaciones por prefijo
- ui: Sin topes fijos en px en Ayuda, tono, exportacion, log y ajustes
- ui: Las pantallas de cambio de tono y ajustes usan el ancho disponible
- ui: Las etiquetas de la barra se ocultan de verdad en pantallas estrechas

### Interno

- ui: Las ocho pestañas de Ajustes con el diseño de Interfaz
- ui: Estilos compartidos de Ajustes
- release: PATCH por defecto; MINOR y MAJOR los decide Adri


## [v3.5.20] - 2026-12-10

### Novedades

- **Aviso de novedades.** La primera vez que cada dispositivo entra en una versión nueva, Onda enseña qué ha cambiado. Se puede cerrar o silenciar hasta la próxima actualización, y el texto sale del propio CHANGELOG: no hay notas copiadas a mano.
- **La cola avisa cuando algo falla.** Las canciones que se quedan en error se ven como tal en la cola, en vez de parecer que siguen trabajando.
- **Reintentos por falta de VRAM, explicados.** Si un trabajo no cabe en la tarjeta, la cola muestra cuántos reintentos lleva y por qué está esperando.

### Added
- **API `/api/whatsnew`**: devuelve las novedades de la versión en marcha leyendo el `CHANGELOG.md` de la imagen; si la versión no tiene sección, responde con error descriptivo en vez de inventar contenido.
- **API cola**: el estado expone `blocked_retries`.
- **Frontend**: modal de novedades por dispositivo (clave `onda.whatsnew.dismissed` en `localStorage`), con casilla «No volver a mostrar hasta la próxima actualización».
- **Pruebas**: E2E del aviso en dos dispositivos y del auto-fallo por VRAM con 3 reintentos; unitarios de `queueState` y `queueRetryText`.

### Fixed
- La fila de la cola refleja el estado `error` (antes podía parecer activa).
- El contador de reintentos se lee también desde el aviso de bloqueo.
- El modal explica los reintentos por VRAM en vez de mostrarlos sin contexto.

## [v3.5.19] - 2026-12-08

### Novedades

- **Desde la 3.5.17: separación en 6 stems.** Nuevo modelo BS-Roformer SW 6-stem (voz, batería,
  bajo, guitarra, piano y otros), descargable desde el catálogo.
- **Cola más fiable.** Si la GPU no tiene VRAM suficiente, el trabajo espera y se reintenta; cuando
  la memoria se libera, continúa solo. Borrar una canción desde la cola elimina también su archivo
  de entrada.
- **Medición real de VRAM.** El botón «Probar» mide el consumo real del modelo con tus ajustes y
  avisa si no cabe en la tarjeta. Las medidas se guardan por GPU y configuración, y el indicador de
  prueba ya no se queda colgado.
- **Interfaz.** Iconos Lucide en toda la app, icono y favicon propios, manifest PWA y la página
  declara español para que el navegador no ofrezca traducirla.
- **PolarFormer ONNX.** Disponible para descargar manualmente desde el catálogo, sin importarlo
  automáticamente. Se retiró el modelo `.ckpt` equivocado.
- **Motor Roformer actualizado** (ZFTurbo) y corrección de las dimensiones de MelBand.
- **Pruebas.** Banco de pruebas independiente en el puerto 3001 y pruebas E2E reales desde la
  interfaz.
- **Build más rápido.** Caché de Docker, npm y pip; el banco de pruebas reutiliza la caché.

### Added
- **E2E real desde la interfaz**: Playwright recorre UI -> API -> disco -> UI; el borrado desde la cola se prueba con clics y `confirm`, no con `curl`.
- **Catalogo PolarFormer ONNX**: se ofrece `bgkb/bs_polarformer` (`bs_polarformer_fp16.onnx` + YAML) para descarga manual, sin autoimportar y sin descarga automatica.
- **Pruebas selectivas**: `tools/test-affected.sh` elige solo lo afectado; `pytest` usa markers `slow`/`gpu` y por defecto ejecuta la suite rapida.

### Fixed
- **VRAM**: las mediciones se guardan por GPU (UUID), modelo y flags; `fits` solo usa medicion exacta de esta GPU y estas flags. Si no existe, estimacion. La wildcard de otra GPU ya no bloquea.
- **Borrado desde la cola**: si la fila no tiene job, `DELETE /api/queue/{song}?delete_files=1` devuelve 200, borra `input/` y `output/` y la fila desaparece; si el job esta `processing`, espera y devuelve 409 si no muere.
- **Idioma**: `index.html` declara `lang="es"` y el manifest `"lang": "es"`; el navegador deja de ofrecer traducir la pagina al ingles.

### Changed
- **Build**: Dockerfile separa `go mod download`, usa cache mounts de npm/pip y mueve `ONDAP_VERSION` despues de las capas pesadas; `prueba.sh` reutiliza cache.
- **`banco-dev.sh`**: compila frontend antes que backend para que el binario embeba el `dist` nuevo.

### Removed
- **PolarFormer `.ckpt`**: eliminado el modelo PyTorch equivocado (solo el runner ONNX es valido) y su autoimport.

## [v3.5.18] - 2026-12-08

### Added
- **Iconos Lucide en toda la interfaz**: trazo uniforme de 2 px, icono de app, favicon, `apple-touch-icon`, manifest y SVG fuente. Los emojis y símbolos antiguos desaparecen de los componentes.
- **BS-Roformer SW 6-stem en el catálogo de descargas** (repo Blakus, licencia MIT), con aviso si la ficha del modelo no encaja con el motor y sin descargar si ya existe.
- **Motor ZFTurbo actualizado** (`bs_roformer` y `mel_band_roformer` + `attend`) a la version de 2026-07-27.
- **Banco de pruebas** en el puerto 3001 (`prueba.sh`), separado de produccion.

### Fixed
- **Cola de Onda**: un solo escaneo de VRAM al inicio de la cola y encadenado de trabajos sin volver a medir; los bloqueados se reintentan (hasta 3 veces) en vez de auto-fallarse a los 120 s; el escaneo se reinicia al empezar cada cola; eliminado el deadlock entre validacion y reintento.
- **Mediciones de VRAM**: el hook de muestreo usa un puntero atomico, sin data race en los tests.
- **Descargas de modelos**: el estado se serializa desde una copia bajo lock, sin data race entre la descarga y la UI.
- **MelBandRoformer**: corregidas las dimensiones (`depth`, no `depth-1`).
- **Input**: se borra el fichero correcto y el degradado lateral ocupa toda la barra.

## [v3.5.17] - 2026-09-25

### Fixed
- **El indicador «Probando…» del test de VRAM, ahora si**: el sondeo arranca **al pulsar el boton** (no despues de que responda el POST), ignora cualquier estado «terminado» que no sea de su propio test (identificador) y ya no puede apagarse con el residuo de la prueba anterior — que era lo que dejaba el indicador invisible y enseñaba la medicion vieja como si fuera la recien hecha.
- Identificadores **unicos por test** (verificado con prueba de backend: dos tests seguidos dan ids distintos) expuestos en el POST y en el estado.

## [v3.5.16] - 2026-09-25

### Fixed
- **El indicador «Probando…» del test de VRAM ya se ve**: habia una carrera — la pantalla empezaba a sondear antes de que el backend registrara el test, recibia el estado terminado de la prueba anterior y se apagaba sola, sin indicador y ensenando la medicion vieja como si fuera la recien hecha. Ahora el test tiene identidad propia (`id`/`started_at`) tanto en la respuesta del POST como en el estado, la pantalla ignora cualquier «terminado» que no sea suyo y el sondeo tiene un maximo de 3 minutos con salida limpia.
- **El veredicto de «cabe» cuenta el contexto CUDA**: la medida es la huella del modelo (exacta: coincide al megabyte con `nvidia-smi` pico − base) y para decidir si cabe hay que sumar la linea base (~0,4 GB), que ahora se expone como `baseline_mb`.

## [v3.5.15] - 2026-09-25

### Fixed
- **Las flags del boton «Probar» llegan de verdad al modelo**: hasta ahora el test se ejecutaba con la configuracion guardada del modelo y las flags de los deslizadores solo servian para etiquetar la medida (medidas guardadas con etiquetas falsas). Ahora el backend emite las variables `VOCAL_*` y el pipeline las respeta por encima de la config guardada, asi que la medida corresponde a lo que el usuario tiene en pantalla.
- **Indicador «Probando…» con progreso en el panel de VRAM** mientras el test corre, con su resultado (medido / «no cabe: sin memoria») al terminar.

## [v3.5.14] - 2026-09-25

### Fixed
- **El boton «Probar» guarda la medida con las flags exactas de la pantalla**: hasta ahora, en los modelos Roformer la medida se registraba con `chunk_size` en otra unidad (tramas en vez del valor del deslizador), asi que al volver a mirar la VRAM no aparecia la medida recien hecha. Ahora `chunk_size=0` es un valor valido y la clave lleva exactamente las flags de la UI.
- **Fuera las claves corruptas del almacen de medidas**: se descartan al cargar las entradas imposibles (`chunk_size` fuera del rango de la UI, `segment_size` negativo, `demucs_segment` en modelos que no son Demucs) y se han eliminado los valores corruptos sembrados del modelo de 6 stems que reaparecian solos.
- **Un flag desconocido ya no se ignora en silencio**: el test de VRAM responde 400 con el nombre del flag y no lanza el trabajo.

## [v3.5.13] - 2026-09-25

### Added
- **Boton «Probar» en Ajustes -> Modelos**: mide la VRAM de verdad con las flags que tengas en los sliders, **sin guardarlas**. Lanza un trabajo real y corto con un clip de 45 s que trae la propia aplicacion (sintetico, sin licencias), guarda el pico medido en el almacen de medidas con esas flags exactas y **borra todo lo generado** al terminar. Si no cabe, lo dice claro: «no cabe: sin memoria» (un fallo no escribe ninguna medida). El test no aparece en la cola, ni en el listado de canciones, ni en el inventario de almacenamiento.
- Indicador «Probando…» con progreso en el panel de VRAM mientras dura el test.

## [v3.5.12] - 2026-09-25

### Fixed
- **La pantalla podia ensenar la VRAM de unas flags que no eran las de la configuracion activa**: al buscar la medida, el backend podia quedarse con una entrada cuyas flags no coincidian con la consulta (y etiquetarla como «a nivel modelo»), mostrando un valor inflado por un trabajo que revento. Caso real: el modelo de 6 stems mostraba 11.4 GB en vez de los 4965 MB medidos con sus flags exactas. Ahora gana **siempre** la entrada cuyas flags son identicas a la consulta; la medida del modelo se usa solo si no existe esa coincidencia y se identifica como tal.

## [v3.5.11] - 2026-09-25

### Fixed
- **La medida de VRAM con las flags exactas vuelve a ganar**: la cascada de busqueda preferia la medida del modelo, asi que la pantalla mostraba el techo inflado por un trabajo que revento (Viperx: 14.9 GB / 93 % en vez de los 10.6 GB medidos con su configuracion real). Orden obligatorio: medida con esas flags -> medida del modelo (etiquetada e indicando con que flags se midio) -> estimado.
- **Un trabajo fallido ya no envenena el valor del modelo**: el valor representativo del modelo excluye los trabajos que no terminaron y no es el maximo de todos.
- **La pantalla pedia el modelo equivocado**: al seleccionar el modelo de 6 stems, el calculador recibia otro identificador (`BS-Rofo-SW-Fixed`) y flags ajenas (`batch_size=32`, `segment_size=2048`, `shifts=10`), de ahi el «estimado». Ahora se manda el modelo seleccionado con sus flags reales.

## [v3.5.10] - 2026-09-25

### Fixed
- **La pantalla de modelos no encontraba las medidas de VRAM que sí existian**: la consulta del calculador se construia en otra unidad que la clave del almacen (`num_overlap` se mandaba como fraccion `1/n` en vez de como cuenta) y `chunk_size = 0` (el valor de los dos modelos RoFormer) se omitia por completo, asi que no coincidia nunca ninguna medida y la pantalla caia al estimado o a un valor del modelo. Ahora se manda la cuenta y el 0 se envia como un valor mas. Caso real: 6 stems mostraba «estimado» teniendo 4965 MB medidos.
- **Un valor del modelo podia venir inflado por trabajos que fallaron**: al caer a la medida del modelo se mostraba el maximo de todos los trabajos, incluido uno que revento con `batch_size=8` (14593 MB). Ahora la pantalla indica de donde sale la cifra y con que flags se midio.
- **Medidas falsas de 0 MB**: un trabajo que no llegaba a arrancar podia registrar un pico de 0 MB y machacar una medida buena. Ya no se registra ni se lee una medida sin trabajo real.
- **El ETA mentia al arrancar**: publicaba `eta: 0` cuando todavia no habia datos suficientes (solo se ocultaba en la interfaz). Ahora no se publica ETA hasta tener muestras reales.

### Added
- **La carpeta de exportaciones sale en Almacenamiento**: aparece en el inventario con su tamano y un boton propio para vaciarla, sin tocar stems ni modelos.
- **Borrar un trabajo concreto de la cola**: `DELETE /api/queue/{song}` y una X por fila con confirmacion. Antes la X borraba el fichero de la lista de seleccion y el boton «Limpiar» vaciaba la cola entera.

### Changed
- **Progreso global honesto con varias canciones o pasos**: los trabajos son consecutivos (nunca en paralelo), asi que el global deja de ser una media de pasos y pasa a ser la **suma proporcional al numero de trabajos** (con 2 canciones, la primera terminada = 50 %). Cada cancion tiene su **barra propia**, con el paso en curso y su ETA.

## [v3.5.9] - 2026-09-24

### Fixed
- **La VRAM medida no se aplicaba**: el almacén de medidas emparejaba con una clave que incluía el hash exacto de flags y un cubo de duración, así que en la práctica nunca coincidía y la interfaz seguía mostrando la estimación (caso real: 2000 MB estimados teniendo 4137 MB medidos del modelo de 6 stems). Ahora se empareja por modelo, tipo de paso, dispositivo y solo los flags realmente capturados (los no capturados actúan de comodín), la duración sale de la clave y hay **una sola fuente de verdad** para las medidas. Si no hay medición aplicable, la API lo dice (`fallback_reason`): nunca cae a estimado en silencio.
- **La pantalla de modelos no distinguía medido de estimado**: Ajustes → Modelos muestra ahora «medido (n=…, fecha)» o «estimado» junto al valor.
- **Las exportaciones reaparecían como stems y en el cambio de tono**: el directorio de exportaciones por defecto pasa a ser el subdirectorio `exports` de la raíz de datos (antes el defecto era vacío y el mixdown se escribía junto a los stems). Además las exportaciones se registran en un índice propio y se ocultan de los listados, incluidas las que ya existían antes con la forma de la plantilla de nombres.


## [v3.5.8] - 2026-09-24

### Fixed
- **MDX-C no arrancaba**: `onda/mdx.py` usaba `time.time()` sin importar `time`, así que toda la familia MDX23C fallaba al empezar (`NameError: name 'time' is not defined`).
- **MDX-Net ONNX escribía audio corrupto**: `onda/onnx_mdx.py` interpretaba `overlap` como fracción (herencia de UVR5) mientras Onda le pasa un número de solapes; con `num_overlap ≥ 2` el paso salía negativo, no se procesaba nada y el WAV quedaba a −32768 (DC offset −1.0). Ahora la cuenta se convierte a fracción y el total de trozos se calcula antes de recorrerlos.
- **Progreso y ETA del RoFormer**: `inference_universal.py` no pasaba el total real de trozos en la ruta de canción completa, así que la barra saltaba al 100 % al poco de empezar y el ETA no existía. Se calcula el total antes del bucle: la barra avanza de verdad y el ETA estima.
- **Nombre y tipo del paso**: la interfaz mostraba identificadores internos (`step-1790258542647-a1c3`) y presets con tipo equivocado (`type: demucs` con modelo RoFormer). Ahora nombre y tipo se derivan del modelo real del paso.
- **Procesos huérfanos**: el contenedor arranca con `init`, de modo que los procesos del pipeline que quedan colgados se reapean en vez de acumular `<defunct>`.
- **Plantilla de nombre de exportación**: no era idempotente y generaba nombres anidados (`… (+5) ((6stems)).flac`); repetir la exportación ya no acumula sufijos.

### Added
- **Presets de fábrica borrables**: los presets de fábrica se pueden borrar desde Ajustes → Presets (lápidas en el directorio de configuración), con opción de restaurarlos de fábrica.
- **Directorio de exportaciones configurable**: las exportaciones de «Unir y exportar» van a su propio directorio (Ajustes → Almacenamiento), así que el listado de stems deja de ver los mixdowns anteriores y desaparece el conflicto por construcción.
- **VRAM real medida**: la VRAM mostrada deja de ser una fórmula fija sobre el `segment`. Se mide la VRAM real por modelo y flags durante la inferencia, se guardan los picos y la API y la interfaz distinguen honestamente entre «medido» y «estimado».

### Changed
- **Guardián de tests**: los tests que necesitan el entorno de inferencia se saltan fuera de él en lugar de romper la colección de la suite, de modo que `pytest` arranca siempre y sigue detectando imports rotos donde vive la app.


## [v3.5.7] - 2026-09-24

### Added
- **Aviso de VRAM informativo antes de lanzar**: `VramLaunchInfo.svelte` muestra, para el preset seleccionado, la VRAM estimada por paso, la VRAM libre/total de la tarjeta y si cabe/justo/no cabe, usando `/api/gpu/info` y `/api/gpu/vram-calculator` con las flags guardadas en Ajustes → Modelos.
- **Espectrograma interactivo**: la zona vacía acepta clic para abrir el selector de archivo y la página acepta arrastrar y soltar un audio.

### Changed
- **Migración a wavesurfer.js 8 completada**: los plugins (`regions`, `timeline`, `spectrogram`) se registran con `registerPlugin()` en lugar de pasarse en `create()` —dejó de ser la vía en v7 y en v8 se ignora en silencio—, de modo que en el DAW las regiones y la línea de tiempo vuelven a estar registradas, y el espectrograma se registra igual. Los manejadores de `error` leen el `Error` que envuelve v8 (`message` y `code`), y la baja de eventos usa la función que devuelve `on()` en vez del `un()` deprecado.
- **Fichero de ajustes persistente fuera de la raíz de datos**: `docker-compose.yml` y `deploy.sh` montan `./.onda-settings.json` → `/app/.onda-settings.json`, de modo que los ajustes sobreviven a recrear el contenedor y a cambios de `ONDA_DATA_DIR`.

### Fixed
- **Rutas legacy de audio del DAW**: las referencias guardadas con las rutas anteriores a la migración de monturas se resuelven en las ubicaciones válidas actuales; si el audio ya no existe en ninguna, el error es explícito («El audio de este proyecto ya no está: …») en vez de un 404 seco. Convención documentada en `docs/daw-audio-paths.md`.
- **Limpieza de temporales del pipeline**: los directorios `_step_*` y `_routed` se eliminan también cuando un trabajo encadenado falla, y `pipeline.sh` limpia su propio `.tmp` sin tocar ficheros ajenos.

### Removed
- **Restos legados**: la entrada obsoleta de `bin/` en `.gitignore` (el directorio estaba vacío y ningún código lo usa como ruta del repositorio; el binario compilado se ignora aparte como `onda-backend`). Los demás candidatos (`go/`, `input_rubberband/`, `daw-data/` de la raíz) **se conservan** porque hay referencias vivas: los crea el `Dockerfile` y los verifica un test de contratos de la API.

### Docs
- **Grafo real de dependencias Python** con `deptry` + `vulture`: informe en `docs/task37-dependency-analysis.md` y análisis crudo en `.hermes/deps-deptry.txt` / `.hermes/deps-vulture.txt`. Conclusión: **no hay dependencias muertas demostrables** en este ciclo (los candidatos `torchvision`, `sphn` y `PyYAML` quedan justificados).
- `tools/demucs_worker.py`: documentado que el demucs que manda es el oficial de `/opt/venv`, no la copia `lib_v5`.
- **Pruebas nuevas**: `frontend/src/lib/DAWPage.plugins.test.ts` (registro de plugins y regiones con wavesurfer 8; verificada en rojo con el código anterior y en verde con el arreglo) y pruebas A/B de rutas legacy de audio en `backend/internal/api`.

## [v3.5.6] - 2026-09-23

### Added
- **Medición de rendimiento con base y comparador**: `tools/bench-baseline.sh` mide una versión desplegada hablando con su API (clip de prueba fijo, flags efectivas de Ajustes → Modelos, duración total y por paso, VRAM pico/media vía `nvidia-smi`, dispositivo, stems y versiones) y guarda `.hermes/bench/<fecha>-<etiqueta>.json`; `tools/bench_compare.py` compara dos JSON, muestra deltas y emite un veredicto con umbrales explícitos.
- **Camino ONNX a GPU**: helper compartido `onda/onnx_utils.py` que hace visibles las librerías CUDA 13/cuDNN, precarga DLLs y crea sesiones de ONNX Runtime con verificación de proveedores activos, para evitar un fallback silencioso a CPU; `GET /api/health` expone ahora versión, proveedores disponibles y el proveedor efectivo de una sesión real de onnxruntime. El campo `cuda` es `true`/`false` según el proveedor efectivo; `cuda: null` significa que el sondeo no pudo crear la sesión (por ejemplo, modelo de prueba incompatible), por lo que no se puede afirmar nada sobre la GPU.
- **Chequeo de tipos del frontend**: nuevo script `npm run check` (usa `svelte-check`) registrado en `AGENTS.md` como paso obligatorio antes de commitear.
- **Cobertura de tests**: contratos de API (`api_contracts_test.go`), guardián de raíz de datos única, DSP del DAW, propiedades de audio, flags CLI, capacidad real de VRAM y `sm_75`, helper ONNX, health y benchmarks.

### Changed
- **Dependencias al día**: `onnxruntime-gpu` 1.26.0 → 1.30.0, `numpy` 2.4.6 → 2.5.3 (sincronizados en `requirements-common.txt`, `requirements-docker.txt`, `pyproject.toml` y `entrypoint.sh`). `pytorch_lightning` y `rotary_embedding_torch` ya estaban en sus últimas versiones (2.6.6 y 0.9.1). Frontend: `vite` 8.0.16 → 8.3.0, `svelte` 5.56.3 → 5.57.1, `svelte-check` 4.6.0 → 4.7.6, `@sveltejs/vite-plugin-svelte` 7.3.0 → 7.3.1, `vitest` 4.1.9 → 5.0.1, `wavesurfer.js` 7.12.8 → 8.0.0. `typescript` 7.0.2 se deja en 6.0.3 porque `svelte-check` aún no acepta su peer range.
- **VRAM real**: el guard de VRAM lee uso/máximo reales del dispositivo vía `nvidia-smi`; si no puede leer la GPU, Onda bloquea el trabajo con estado `blocked_no_gpu` en vez de lanzarlo a ciegas. El usuario puede forzar con `force_vram`, pero el bloqueo por defecto es seguro.
- **Rango de flags coherente**: el manifiesto/rango declarado de cada modelo se amplía para que el valor guardado siempre quepa (nunca se recorta en silencio); por ejemplo, `shifts` de `htdemucs_ft` usa el rango real 0–20 del manifiesto.
- **Carga ONNX unificada**: `onnx_mdx.py` y `polarformer.py` usan el helper compartido; `entrypoint.sh` y `pipeline.sh` añaden al `LD_LIBRARY_PATH` las librerías CUDA 13 y cuDNN.
- **Documentación y referencias de versiones antiguas al día**: `README.md`, `ARCHITECTURE.md`, `.env.example`, `Makefile`, `docker-compose*.yml`, `docs/demucs-onnx-setup.md`, `docs/dependencies-notes.md` y saltos de línea literales de 11 planes históricos.

### Fixed
- **Sondeo ONNX sin falsos negativos**: el modelo de prueba en `onda/onnx_utils.py` se construye con `ir_version=13` y opset 13 (ambos soportados por `onnxruntime-gpu 1.30.0`), y un fallo del sondeo reporta `cuda: null` con `verification: invalid_probe_model` en vez de acusar a la GPU con `cuda: false`.
- **Chequeo de tipos del frontend a cero**: `svelte-check` destapó y se corrigieron bugs reales:
  - sincronía de la posición del DAW y manejo del borde de regiones con `wavesurfer.js` 8,
  - picos reales en el preview de tono,
  - aviso de cola con el tipo correcto,
  - tipos que mentían en `api.ts` y en el downloader,
  - claves duplicadas en un test.
- Tipado de props/handlers y eliminación de avisos de accesibilidad en componentes del frontend.

### Removed
- **`dora-search` y `openunmix`** de las dependencias Docker/`requirements.lock`, con guardián en `tools/check-deps.sh` que impide su vuelta.
- **6 dependencias Python muertas** (`onnx2pytorch`, `pydub`, `resampy`, `samplerate`, `segmentation-models-pytorch`, `spafe`) tras comprobación doble: sin imports en Onda/`lib_v5` y `pip show <pkg> -> Required-by: NADIE`. Se añadieron pruebas negativas en `tools/check-deps.sh`.

## [v3.5.5] - 2026-09-23

### Fixed
- **Progreso global monótono**: ya no retrocede al cambiar de paso en trabajos encadenados; el tracker guarda el máximo publicado y `pipeline.sh` no marca el último paso como terminado en invocaciones intermedias del backend.
- **Un único origen para las flags de modelo**: `shifts`, `segment`, `batch`, `jobs` y `device` se leen **solo** del modelo guardado en Ajustes → Modelos. La petición ya no puede sobreescribirlas (esos campos se han eliminado de `SeparateRequest`) y el rango de `shifts` sale del manifiesto real del modelo (htdemucs_ft: 20, antes se recortaba a 10 en silencio).
- **Estado temporal huérfano**: `pipeline_status.json.tmp` (y el del tracker) se limpian al arrancar y al cerrar un trabajo, para que un cierre brusco no deje restos.
- **ETA honesto**: se elimina el suelo de `1 s`; mientras no haya datos suficientes se publica `0` (la interfaz lo oculta) y un paso al `100 %` antes de cerrarse ya no muestra un segundo inventado.

## [v3.5.4] - 2026-09-23

### Fixed
- **Progreso global de un trabajo calculado como media real de sus pasos** (antes se quedaba clavado en 99 %).
- **ETA por paso honesto**: no se publica hasta tener datos suficientes y se estabiliza (se acabaron el «≈ 1 s» al arrancar y los valores absurdos en trabajos cortos).
- **Stems mostrados según lo que el proceso genera de verdad** (número y nombre, desde el manifiesto) y cada uno con su icono propio.
- **Peso real de los modelos Demucs instalados en `/api/models/list`** (antes 0 MB).
- **Desplegable TIPO del editor de presets con las categorías reales del backend**.
- **Fichero de ajustes (`ONDA_SETTINGS_FILE`) dentro de la raíz montada** + carpeta de configuración elegible dentro de la raíz de datos.
- **Caché de modelos de HuggingFace (`HF_HOME`) dentro de la raíz de datos**: los modelos descargados **ya no se pierden** al recrear el contenedor, y el panel de Almacenamiento reporta su uso real en la fila **Caché de modelos** sin contar dos veces los pesos ya registrados bajo `models/`.

## [v3.5.3] - 2026-09-23

### Added
- **Barra de progreso por proceso**: el pipeline publica la lista de pasos con el progreso real de cada uno, el backend la expone y la interfaz la pinta, con el total como resumen.
- **Flags de modelo explicadas**: cada flag lleva descripción y hacia qué lado está la calidad, la VRAM o la velocidad, con etiquetas en las esquinas del slider; manifiesto propio para demucs (adiós a la tabla fija) y rango real de `shifts`.
- **Guardián del repo**: test que falla si `.hermes/` vuelve a quedar bajo control de versiones.

### Fixed
- **Vigilante del paso demucs**: comprueba la identidad real del worker (no solo que el PID exista) y tiene tiempo límite de paso además del de silencio; un trabajo no puede quedarse «en curso» para siempre.
- **Subida de modelos**: al subir un modelo se lee su `.yaml` y se asocia bien (también al resubir solo el config).
- **Calculadora de VRAM**: responde al troceado, modela SCNet por duración y no puede lanzar excepción.
- **Una barra por paso de verdad**: un trabajo de varios pasos conserva todos sus pasos en la lista `steps`, con su estado (pendiente / en curso / terminado), su porcentaje y su tiempo, de modo que la interfaz puede pintar una barra por paso y los terminados no desaparecen al empezar el siguiente. El porcentaje global sigue sin llegar a 100 mientras el trabajo no está terminado.
- **Estado por canción**: el fichero de estado del pipeline (y el del tracker) se escriben dentro de la carpeta del trabajo (`data/output/<canción>/`); antes podían quedar sueltos en la raíz de `data/output/`.

## [v3.5.2] - 2026-09-22

### Fixed
- **Separador vocal**: la salida ya tiene la misma longitud que la entrada; si no puede garantizarlo, el pipeline falla con las dos longitudes en el mensaje en vez de dejar el trabajo colgado.
- **Pipeline**: un worker que muere nunca deja el estado en `running`; se detecta incluso si queda como zombi.
- **Cola**: publica el progreso real del paso, el ETA y el tiempo transcurrido (antes iban a cero y el ETA no se veía nunca).
- **ETA honesto**: se calcula por tasa reciente y puede subir y bajar (antes solo bajaba y se congelaba); se mantiene el último valor si la fase se atasca en vez de ponerlo a `0`.
- **Progreso por pasos**: cada paso arranca su progreso en `0` y el `overall` pondera los pasos (antes era media simple y un paso al 100 % con otro al 0 daba 50 %).
- **Escritura atómica del fichero de estado**: nadie puede leer un JSON a medias.

### Changed
- **Interfaz**: mientras hay un trabajo activo de una canción manda el trabajo, no el disco (se acabó el 100 % al arrancar); el ETA se muestra en formato legible; «Completado» exige dos sondeos seguidos y un periodo de gracia, y no se descarta un trabajo porque el pipeline borre un fichero intermedio.

## [v3.5.0] - 2026-09-21

### Added
- **Descarga de modelos por enlace de HuggingFace**: nuevos endpoints `POST /api/models/resolve` (valida el enlace y lista los ficheros del repositorio) y `POST /api/models/download-hf` (descarga pesos y configuración con progreso real y cancelación).
- **PolarFormer disponible vía ONNX**: runner ONNX propio en el pipeline para RoFormer con `use_pope`, sin depender de `PoPE` ni de `flash-attn`.
- **Kim Vocal 2 (Mel-Band Roformer, MIT)** en el catálogo vocal por defecto, con sus parámetros reales de inferencia.
- **Pestaña Demucs (oficial)** en el gestor de modelos, con `/api/models/catalog/demucs` leyendo los repos de `adefossez` en HuggingFace.
- **Cancelación de descargas de modelo** y mensajes de error visibles en la interfaz.
- **Guardianes del repo**: nuevo `tools/check-licenses.sh` que bloquea licencias prohibidas (AGPL-*, GPL-2.0, GPL-3.0, SSPL-*, BUSL-*) en dependencias de producción del frontal, dependencias Python conocidas y código vendorizado (`lib_v5/`), y verifica que `go mod tidy -diff` esté vacío. Integrado en la suite como `tests/unit/test_guards.py`.
- **`tools/verify-deps.sh`**: script para comparar la salida del pipeline entre la imagen actual y la misma imagen con paquetes candidatos instalados encima. Usa audio sintético, monta el volumen CUDA en solo lectura, no arranca servidor y devuelve código `0` solo si duración y niveles están dentro del umbral.
- **Detección de tonalidad en el backend** con `librosa` (licencia ISC): nuevo endpoint `POST /api/key` que recibe un archivo de audio y devuelve tonalidad, escala, fuerza, alternativas y flag `dubious`. Usa `librosa.estimate_tuning`, `chroma_cqt` y perfiles de Krumhansl-Schmuckler con mediana para robustez.
- **Documentación de procedencia de `lib_v5/`**: nuevo `lib_v5/PROVENANCE.md` y ficheros de licencia originales (`LICENSE-ZFTurbo.txt`, `LICENSE-UVR.txt`) (MIT) para el código vendorizado.

### Fixed
- **mute/solo funcional y compartido** en todos los reproductores multi-stem y de pistas (auditoría completa del frontal).
- **Cola de proceso**: estado real leído de disco, reproceso con sufijo `(copiaNN)` y el check de la fila ya no navega por su cuenta.
- **Unir y exportar**: grupos y subgrupos con tono en el mismo directorio base, botón de borrar grupo con confirmación y posición corregida.
- **Rubberband**: motor fino **R3** (`--fine`) por defecto en todas las invocaciones.
- **Precedencia de configuración unificada** (ajustes del usuario > JSON del modelo > catálogo) para todos los tipos de modelo, con los overrides de RoFormer aplicados de verdad en la inferencia.
- **Resolución de modelos por nombre** tolerante, con error detallado, y estimador de VRAM con inferencia efectiva.
- **Trim de padding** seguro cuando `overlap=1` o los chunks son cortos.
- **Diagnóstico de fallo del pipeline**: se conserva el diagnóstico (`_failed_*`) y se elimina el doble reporte.
- **Descargas de modelos en Go puro** (sin `wget`) con progreso real; dos URLs muertas del catálogo UVR repuntadas al espejo de HuggingFace.
- **Interfaz**: stems fantasma eliminados, perfiles de exportación que ya no se quedan cargando, títulos de grupo que no se cortan, stems de subgrupos de tono servidos por `pitchDownloadUrl` y selección por defecto solo de canciones `pending` en la cola de presets.
- **`tools/check-licenses.sh`**: el resumen final ahora cuenta correctamente los avisos impresos por el script Python (p. ej. el aviso de `lib_v5/ -> no se detectaron cabeceras ni ficheros LICENSE*`), de modo que las líneas `[WARN]`/`[FAIL]` y el contador del resumen cuadran siempre.

### Changed
- **Base Ubuntu 26.04 con Python 3.14 nativo** y apps del sistema; `torch` 2.14.0 y `demucs` 4.0.1 fijados tras validación en GPU.
- **Pines de dependencias Python actualizados y validados** en GPU con `tools/verify-deps.sh`: `librosa` 0.11.0 → 1.0.0, `omegaconf` 2.3.0 → 2.3.1, `soundfile` 0.13.1 → 0.14.0, `onnx` 1.21.0 → 1.23.0, `scipy` 1.17.1 → 1.18.1. `requirements.lock` regenerado a partir del freeze de la imagen `onda:deps-20260920` (114 paquetes).
- **`demucs` se mantiene en `4.0.1`**: la versión `4.1.0` falla al 65 % de su paso en GPU (exit 1, sin mensaje, solo 2 de 4 pistas escritas) y arrastra `sphn`. Se documenta en `docs/dependencies-notes.md`; no se sube hasta entender el motivo. La retirada de `torchaudio` queda aparcada porque dependía de `demucs 4.1.0`.
- La detección de tonalidad pasa del frontal (`essentia.js`) al backend (`keydetect.py`), unificando el procesamiento de audio en el servidor.
- **`tools/verify-deps.sh`** ahora ejecuta el pipeline en **GPU** (`cuda` por defecto, configurable con `DEVICE`), monta el modelo vocal real de producción (`BS_Roformer_Viperx`) en solo lectura y usa `htdemucs_ft`, mostrando evidencia de CUDA en la salida.
- **`tools/verify-deps.sh`**: el veredicto se basa ahora en la energía media (`mean_volume`), no en el pico; el pico (`max_volume`) se sigue mostrando en la tabla solo como información. El ruido de medición se calcula con **tres corridas A/A**, y una pista con ruido excesivo se marca como **no concluyente**. La duración y los bytes siguen siendo bloqueantes.

### Removed
- **Retirada la dependencia y el componente de Tauri** del frontal (código muerto), junto con artefactos, scripts y restos sin uso del repositorio.
- **Retirados `diffq` y `torchcodec`** (no los usa el pipeline).
- **Retirado el bloque Apollo (`lib_v5/apollo_model_data/`)** por licencia **CC BY-SA 4.0** (cláusula ShareAlike) y ausencia total de importadores activos en el pipeline. `lib_v5/` queda al 100 % bajo licencias permisivas (MIT). Se conserva el registro en `lib_v5/PROVENANCE.md`.
- **Retirado `lib_v5/results.py`** (Matchering/Sergree) por licencia **GPL-3.0+**; no estaba en uso (hoja suelta sin importadores activos). El guardián `tools/check-licenses.sh` ya no necesita excepciones.
- **Retirada la ruta AMD/ROCm** (`Dockerfile.amd`, `docker-compose.rocm.yml`, `requirements-docker-amd.txt` y la rama ROCm de `entrypoint.sh`). Decisión: a medio plazo no se trabaja en ella; recuperable desde la historia de git. Ver `docs/retired-rocm.md`.
- Retirada la copia parcial y obsoleta de `demucs` del repo; el pipeline usa el demucs instalado por pip (4.0.1).
- **Retirado `essentia.js` del frontend** (licencia AGPL-3.0); la detección de tonalidad se realiza ahora en el backend mediante `librosa`.

## [v3.4.14] - 2026-09-19

### Fixed
- **Sweep de huérfanos limitado al propio contenedor**: el sweep de procesos huérfanos ahora es seguro en entornos cgroup y no invoca `/proc` fuera de su contexto.
- **Sweep inerte en tests**: la suite de tests ya no ejecuta el sweep real contra `/proc`; el sweep es inerte por defecto durante los tests.
- **Calibración del estimador de RAM del guard**: el estimador de RAM del guard se ha calibrado con mediciones reales (`BS_Roformer_Viperx`).

## [v3.4.13] - 2026-09-19

### Added
- **Carpeta de exportación configurable**: el usuario puede elegir la carpeta de destino de las exportaciones (audio del DAW, «Unir y exportar», MIDI), con validación real (existe/escribible/sin `..`), persistencia en los ajustes y precedencia entorno > ajustes > defecto. La descarga se sirve por la nueva ruta `GET /api/export/files/{file}`.
- **UI de carpeta de destino en Ajustes**: nuevo bloque en Ajustes → Almacenamiento para configurar la carpeta de exportaciones.
- **Limpieza automática de temporales del DAW**: borra solo `daw-data/<canción>/tmp/` (edad mínima 5 min), salta canciones con job en vuelo, se ejecuta en arranque y al terminar cada job, con registro `Deletion: kind=auto-tmp`.

### Removed
- **Directorio legacy `onda-gui`**: eliminado completamente del repositorio.

## [v3.4.12] - 2026-09-19

### Fixed
- **Modelo real al lanzar por preset**: `current_model` y el log de arranque del paso muestran el **modelo real** (resuelto con `stepModelName()`), no el nombre del preset.
- **«Ejecutar» sin preset**: el botón ya no queda silencioso; la UI muestra un aviso claro cuando no hay preset seleccionado.

### Test
- **Validación de ejecución**: tests con vitest para `executeValidation.ts`.

## [v3.4.11] - 2026-09-19

### Fixed
- **Directorio de trabajo configurable**: una sola raíz de datos con todo dentro (`input/`, `output/`, `daw-data/`, `input_rubberband/`, `config/`, `logs/`, `models/`). Ninguna ruta de datos fija: backend y `pipeline.sh` resuelven siempre la raíz configurada.
- **Montajes**: de 13 (con duplicados) a **3** sin duplicidad.
- **DAW (Importar pistas)**: secciones **Subidas** (sube a `input/`), **Resultados** (stems) y **Cambio de tono**; fuera la pestaña efímera «Subir desde PC». Reproducir y efectos ya no dan 404 (el frontend usa `path`/`url`/`name` que devuelve la API) y se conserva el nombre de la canción.
- **Ejecución por checks**: se procesan los ficheros **marcados**, no los que simplemente están pendientes.
- **Guardas**: RAM ya no bloquea (aviso y sigue); VRAM nunca exige más de lo que cabe en la tarjeta.
- **Observabilidad**: modelo y flags efectivos por paso, en el log y en la UI junto a «Running».

### Added
- **Selector en Ajustes > Almacenamiento** (`GET/POST /api/storage/config`): raíz actual, de dónde sale (entorno/ajustes/defecto), estado, las carpetas, validación (existe y se puede escribir) y aplicación en caliente; lo que se carga en memoria se recarga al cambiar la raíz.
- **Test-guardian** que falla si reaparece una ruta de datos fija.

### Test
- **Tests blindados**: la suite no escribe fuera de su raíz temporal y hay tests de cambio de raíz en caliente.

## [v3.4.10] - 2026-09-19

### Fixed
- **Guard de VRAM con picos reales medidos**: el guard usa el pico real del modelo (`BS_Roformer_Viperx = 14.944 MiB`) y añade un guard de RAM del host para evitar lanzar jobs que no caben en memoria.
- **`pipeline_status.json` limpio al arrancar el job**: el fichero de estado se limpia al inicio de cada job, evitando estados residuales de ejecuciones anteriores.
- **Cola en vivo desde disco**: la cola se refresca cada 20 s y al volver a la pestaña, reconstruyendo el estado real desde el disco.
- **Subidas de `input/` borrables**: los archivos subidos a **Detectar velocidad** muestran botón de borrado.
- **Reproductor mantiene el estado al volver a la pestaña**: se aplica un store de módulo para conservar el estado del reproductor en **Cambio de tono** y **Resultados**.

### Added
- **Árbol por canción en `daw-data/`**: los datos del DAW se organizan en `daw-data/{canción}/original|edits|imports|tmp`.
- **Borrar una canción entera del DAW**: nuevo endpoint `DELETE /api/daw/songs/{song}` con validación anti-traversal y registro en el log.
- **Botón de borrar canción en la lista de subidas**: la lista **Canciones ya subidas** permite borrar una canción completa del DAW, con confirmación, refresco y aviso del espacio liberado.
- **Panel Almacenamiento en Ajustes**: muestra el uso por carpeta y permite limpieza manual de temporales, ediciones huérfanas y todas las ediciones.
- **Cada borrado queda en el log**: el registro incluye tipo, nombre, ficheros, bytes, IP y User-Agent.

### Test
- **Suite API hermética con `TestMain`**: los tests nunca tocan datos reales gracias a un root de test aislado.

## [v3.4.9] - 2026-09-19

### Added
- **Observabilidad del pipeline**: el backend registra el código de salida y la señal que termina el proceso, incluye las últimas 40 líneas / 8 KB de salida en el error, guarda la configuración completa del job en el log y escribe `pipeline_status.json` con estado `failed`, paso, código y señal.
- **Salida del pipeline sin buffer**: se activa `PYTHONUNBUFFERED=1` y se lanza `python3 -u` para que los logs lleguen en tiempo real.

### Test
- **Cobertura de observabilidad del pipeline**: más de 250 líneas de tests para los nuevos estados de fallo, códigos de salida y cola de salida.

## [v3.4.8] - 2026-09-19

### Fixed
- **Importar canciones ya subidas en el DAW**: se corrige el error 404 al pinchar un audio de la pestaña nueva; los ficheros de `daw-data/` se envían ahora con su origen real en lugar de forzarlos como `source: input`.
- **Lista limpia de canciones ya subidas**: los originales (`input/`, `upload_*` e `import_*`) aparecen primero, mientras que los derivados de la cadena de efectos (renders) quedan en un apartado secundario, ordenados por fecha descendente y con texto que indica su procedencia.
- **Aviso de bloqueo por VRAM**: ya no muestra `model "unknown"`; indica el modelo o preset real que se iba a utilizar.

## [v3.4.7] - 2026-09-18

### Fixed
- **Nombres de canción con caracteres especiales saneados en la subida**: los caracteres reales de canciones (acentos, paréntesis, `&`, comas, apóstrofes…) ya no devuelven HTTP 400 "filename contains invalid characters" ni rompen la subida en **Detectar velocidad**.
- **Tempo indetectable reportado con error comprensible**: cuando `aubio` no puede detectar el BPM (`unknown bpm`), el backend devuelve un mensaje entendible en lugar de un error 500.
- **Interfaz usable tras cancelar un job bloqueado por VRAM**: tras pulsar **Detener** en el aviso de VRAM insuficiente, la UI ya no se queda bloqueada; `separating` solo refleja trabajo real (waiting/processing), el modal de VRAM no depende de `separating` y la interfaz se autocorrige cuando no hay trabajo activo.

### Added
- **Importar canciones ya subidas en el DAW**: en **Importar pistas** del DAW hay un apartado nuevo con las canciones ya subidas al servidor, para importarlas sin volver a subirlas.

## [v3.4.6] - 2026-09-18

### Fixed
- **Rango de reverb alineado con SoX**: los sliders de `room_size` y `decay` usan ahora la escala 0..100 %, coherente con lo que espera SoX, para que el efecto sea claramente audible en valores altos.
- **`threshold = 0` válido en el compresor**: el backend distingue campo ausente de valor explícito 0 mediante punteros, devolviendo 0 en los parámetros aplicados en lugar del default.
- **Validación de rangos de efectos DAW**: errores 400 con mensajes claros cuando un parámetro sale de rango.

## [v3.4.5] - 2026-09-18

### Fixed
- **Reprocesar filas completadas**: las filas done de la cola se pueden volver a marcar para reprocesar la canción con el mismo método u otro.
- **Aviso de VRAM insuficiente como ventana emergente**: el aviso de memoria GPU pasa a ser una modal con botón **Detener** (cancela la inferencia pendiente), botón **Continuar de todos modos** y aviso de auto-cancelación a los 120 s.

### Added
- **Logs de servicio con retención de una semana**: rotación por tamaño con fecha en el nombre y purga por edad, sin límite de generaciones.

### Test
- **Tests de cola sin GPU real**: se inyecta el proveedor de GPU en los tests de la cola, eliminando los fallos por `blocked_no_gpu`.

## [v3.4.4] - 2026-09-18

### Fixed
- **Deploy seguro de bind dirs**: `deploy.sh` repara el owner de `output/`, `input/`, `config/` y `daw-data/` sin borrar su contenido (elimina el `rm -rf` previo).
- **Pitch legible en exportación**: la lista de **Unir y exportar** muestra el valor de pitch entre paréntesis (p. ej. `Canción (-1)`) en vez de la clave cruda del backend.
- **Essentia local**: `essentia.js` se carga desde el bundle local, eliminando la dependencia del CDN externo.
- **Audio faltante en el DAW**: se muestra un error estructurado con aviso claro en la UI cuando falta un archivo de audio.

### Added
- **Logs de servicio persistentes**: el backend escribe logs de los servicios a fichero con rotación y captura la salida del pipeline.

## [v3.4.3] - 2026-09-06

### Fixed
- **Merge de subgrupos pitch**: el backend ahora resuelve correctamente la subcarpeta `output/{canción}/{canción}_pitchN/` al detectar `" (pitch N)"` en el nombre, permitiendo exportar/mergear un subgrupo pitch sin mezclarlo con el resto de stems.

## [v3.4.2] - 2026-09-06

### Added
- **Plantilla de nombre configurable** para exportaciones: ahora se puede personalizar el patrón de salida con `{song}`, `{pitches}` y `{suffix}`.
- **Campo de sufijo entre paréntesis** en la pestaña **Unir y exportar** para añadir un identificador personalizado al nombre exportado.
- **Backend de fusión de stems** acepta ahora `outputName` personalizado en `POST /api/stems/merge`.

### Changed
- Renombrada la sub-pestaña de ajustes de exportación de **"Perfiles de salida"** a **"Exportación"**.

## [v3.4.1] - 2026-09-06

### Added
- **Detección de VRAM real** vía `nvidia-smi` para estimaciones más precisas antes de lanzar pipelines.
- **Bloqueo por VRAM insuficiente**: estado `blocked_no_gpu` con ruta de override `force_vram` para forzar el proceso cuando el usuario lo decida.
- **Endpoint de estado en tiempo real** `GET /api/processes/status` que expone cola, proceso activo y métricas de GPU.
- **UI de estado de proceso en tiempo real** con aviso de memoria GPU y botones **Cancelar / Continuar** desde el panel de separación.
- **Auto-expiración de `blocked_no_gpu`**: los jobs bloqueados por GPU pasan a error automáticamente tras 120 s si no se resuelven.

### Fixed
- **Pitch de archivo suelto**: ahora se lista como subgrupo aparte en la exportación, evitando que se mezcle con el resto de stems.

## [v3.4.0] - 2026-09-06

### Added
- **Exportación de stems mixdown float** y **perfiles de salida por formato** WAV/FLAC/MP3 con sliders y gráfico de calidad, persistente en config/.
- Backend: `POST /api/stems/merge` + `GET/POST /api/export/profiles`.
- Frontend: pestaña **Unir y exportar** + subtab **Perfiles de salida**.

## [v3.3.5] - 2026-08-30

### Fixed
- **Estado Completado desde disco**: las filas done se reconstruyen del disco al recargar; borrar un stem actualiza el job y lo limpia si queda vacío; los jobs done verifican que sus archivos existen; el arranque limpia temporales _vocal/_demucs de reinicios duros.
- **Progreso monótono de demucs**: ya no baja al cambiar de stem (stems completados + % actual / total).
- **input_rubberband excluido del repo**.

### Added
- **Gráfico de calidad** en Ajustes de Modelos: debajo del selector, señala el punto de más/menos calidad y el comportamiento de VRAM.
- **Etiquetas de sliders** (min/max) con calidad, VRAM y velocidad por extremo.
- **Tipo de modelo clasificado** en el calculador de VRAM.

## [v3.3.4] - 2026-08-30

### Fixed
- **Progreso >100%**: normalizada la mezcla de unidades (fracción 0-1 vs 0-100) del progreso multi-paso y añadido clamp en el frontend.
- **Carpetas fantasma**: `_vocal`/`_demucs` se limpian con `trap EXIT` también en cancelación/error.
- **Polling de cola robusto**: la UI ya no abandona el seguimiento de un job por un tick transitorio vacío (3 ticks consecutivos) y re-sincroniza al volver de pestaña.
- **Cachés persistentes**: TORCH_HOME/NUMBA/XDG/HF bajo `/app/.cache` — el checkpoint de demucs sobrevive a rebuilds (sin re-descarga de 320 MB).
- **Log de cancelación**: `cancelCurrentJob` registra la canción cancelada.

### Added
- **Pitch de archivo suelto**: slider de semitonos + botón en el reproductor de archivos subidos (`POST /api/pitch/file`); el resultado aparece como subgrupo con reproductor (sin slider), mismo patrón que los grupos de stems.
- **Listado de zona de tono** (`GET /api/uploads/pitch`): los archivos subidos a Cambiar Tono se cargan al entrar en la pantalla.
- **Borrar stem individual del subgrupo de tono** en PitchPage.

## [v3.3.3] - 2026-08-30

### Fixed
- **Calculadora de VRAM para SCNet**: usa el `chunk_size` real en la estimación de memoria, corrigiendo el cálculo para canciones procesadas por fragmentos.

## [v3.3.2] - 2026-08-30

### Fixed
- **Robustez en entrypoint.sh**: verifica y reinstala `onnxruntime` en la caché del backend GPU si falta, asegurando que el runtime ONNX esté disponible tras recrear el contenedor.

### Changed
- **Fórmula empírica de VRAM para MDX y SCNet**: ajustadas las estimaciones de memoria con datos medidos, mejorando la precisión del calculador de VRAM para estos modelos.

## [v3.3.1] - 2026-08-30

### Fixed
- **COPY inference_onnx.py en Dockerfile**: se incluye el script de inferencia ONNX en la imagen para evitar fallos de ejecución en contenedores.
- **Fix rama single-step ONNX en pipeline.sh**: corrige la selección de la rama de procesamiento ONNX de un solo paso.
- **LD_LIBRARY_PATH para onnxruntime CUDA**: asegura que las librerías CUDA de onnxruntime se encuentren disponibles en runtime.
- **Resolución automática de configs MDXNet ONNX**: el pipeline resuelve automáticamente las configuraciones asociadas a modelos MDXNet exportados a ONNX.

## [v3.3.0] - 2026-08-30

### Added
- **Soporte MDXNet ONNX** en el pipeline headless (`inference_onnx.py`, `onda/onnx_mdx.py`), con detección y ejecución de modelos MDX-Net exportados a ONNX.
- **UI ModelManager editable para MDX/SCNet/MDXNet**: Ajustes → Modelos permite editar parámetros de MDX, SCNet y MDXNet directamente desde la interfaz, además de Roformer y Demucs.
- **Batch MDX** y ajustes al catálogo de modelos y cálculo de VRAM para MDXNet/SCNet.
- **UI de cola mejorada** con tooltip informativo, polling robusto del estado y visualización de errores por job.

### Fixed
- **Worker congelado** al cancelar pipelines: se evita el bloqueo del worker y se barren procesos huérfanos.
- **Recuperación de componentes DAW perdidos** en el merge anterior (`feat/v3.2.0`), restaurando paneles y endpoints backend asociados.

## [v3.2.5] - 2026-08-29

### Added
- **UI de configuración por tipos de modelo**: Ajustes → Modelos ahora tiene pestañas Roformer / Demucs / MDX / SCNet, cada una con sus modelos y parámetros. Roformer y Demucs editan desde sliders; MDX y SCNet muestran los valores del YAML (solo lectura).
- **Config de Demucs aplicada de verdad** al procesar (shifts / segment / jobs):
  - El backend lee la config guardada en `config/model_configs/htdemucs_ft.yaml` cuando la petición incluye demucs.
  - Fallback en `pipeline.sh`: si la petición no especifica demucs, el pipeline lee la config guardada igualmente.

### Fixed
- Config de Demucs guardada desde la UI pero ignorada en la inferencia (el pipeline usaba siempre shifts 1 / segment 0 / jobs 0).
- Clasificación de modelos por categoría (`VR_Arch` agrupaba Roformer/MDX/SCNet y rompía las pestañas): ahora se clasifica por nombre del modelo.

## [v3.2.4] - 2026-08-29

### Added
- **Soporte MDX23C (MDX-Net) y SCNet en el pipeline headless** (`inference_mdx.py`, `onda/mdx.py`, `inference_scnet.py`, `onda/scnet.py`), con detección automática por tipo de modelo.
- **Calculadora de VRAM empírica** (`/api/gpu/vram-calculator`): fórmula real medida con audio largo — viperx `1100 + (106 + 6.72×segment_size) × batch` (el batch multiplica), demucs 1572/1106 según segmento, MDX 2476, SCNet 1828. Avisa `fits:false` cuando no cabe.
- **Parámetro Chunk Size conectado de verdad** (divide la canción en trozos de N segundos con crossfade suave; reduce VRAM en canciones largas).
- **Cancel de jobs fiable**: se mata el grupo de procesos completo (no deja el worker colgado).
- **Clampeo del segmento de demucs** a 7 s entero + manejo de errores limpio.
- **Configs de modelo guardadas y aplicadas** al procesar (segment/overlap/batch/chunk desde YAML).
- Tests unitarios Go y Python de la auditoría (40+), seguridad de uploads (path traversal), CORS configurable.

### Fixed
- Fórmula VRAM (era aditiva con cap falso; ahora multiplicativa real).
- Worker colgado al cancelar un job.
- Demucs colgado con segmento >7 s.
- Import de stems transpuestos de pitch.
- Texto desactualizado de la UI sobre carpeta de resultados.
- RuntimeError device mismatch en SCNet (ventana de mezcla en CPU).
- Pipeline colgado si faltaba el wrapper de inferencia en la imagen.

## [v3.2.3] - 2026-06-21

### Added
- **DAW ligero integrado**:
  - Backend MIDI con librería `gomidi` y piano roll frontend.
  - Endpoint `GET /api/daw/audio/{filename}` para servir audio del DAW.

## [v3.2.3] - 2026-06-21

### Added
- **DAW ligero integrado**:
  - Backend MIDI con librería `gomidi` y piano roll frontend.
  - Endpoint `GET /api/daw/audio/{filename}` para servir audio del DAW.
  - Página de espectrograma + detección de tonalidad con `essentia.js`.
  - `DAWWorkspace` con modos Basic (effects + EQ), Medium (+ piano roll + spectrogram) y Full (+ mixer strips con inserts).

### Changed
- **Infraestructura**:
  - Eliminado nginx: el frontend compilado se sirve directamente desde el backend Go (desde disco en Docker + embed en build nativo).
  - Unificación de todos los paths del contenedor bajo `/app/` (`/app/input`, `/app/output`, `/app/config`, `/app/daw-data`).
  - `VERSION` se copia a `/app/VERSION` para compatibilidad con `resolveProjectRoot`.
  - `findProjectRoot` usado para directorios de datos; `resolveProjectRoot` solo para el frontend.
  - Frontend copiado a la etapa runtime en el Dockerfile.

### Security
- **API hardening**:
  - Sanitización de uploads y rechazo de path traversal en multipart antes de la normalización de Go.
  - Cancelación segura de la cola (`/api/queue/cancel`) y CORS configurable via `ONDA_CORS_ORIGINS`.
  - Middleware de logging de peticiones 404.

### Fixed
- Rangos de parámetros de efectos DAW y parámetros SoX flanger/phaser corregidos.
- Subida de archivos MIDI permitida.
- Audio del DAW servido por query param en vez de `PathValue` para evitar problemas con caracteres especiales.
- Depth ranges corregidos en `DAWWorkspace`.

## [v3.2.2] - 2026-06-22
### Added
- **EQ paramétrico**: endpoint `POST /api/daw/eq` con 7 tipos de filtro (lowpass, highpass, bandpass, notch, peak, lowshelf, highshelf) usando go-equalizer (biquad RBJ)
- **8 efectos DSP**: endpoints con SoX CLI
  - `POST /api/daw/compressor` — compresor dinámico via sox compand
  - `POST /api/daw/reverb` — reverberación via sox reverb
  - `POST /api/daw/delay` — delay/echo via sox echo
  - `POST /api/daw/chorus` — chorus via sox chorus
  - `POST /api/daw/flanger` — flanger via sox flanger
  - `POST /api/daw/phaser` — phaser via sox phaser
  - `POST /api/daw/tremolo` — tremolo via sox tremolo
  - `POST /api/daw/noisegate` — noise gate via sox compand

## [v3.2.1] - 2026-06-22
### Added
- **SoX CLI**: installed in Docker image for audio effects processing
- **sox.go**: wrapper Go con struct SoxEffect y función ApplySox para ejecutar efectos SoX desde Go

### Changed
- **trim/fade**: reemplazada implementación Go con go-audio/wav por SoX CLI
  - trim: `sox input output trim start =end` — más robusto, misma API
  - fade: pipeline SoX de 3 pasos (extract → fade → concat) para fades en cualquier posición
  - concatSox helper para concatenación de múltiples segmentos con SoX

### Removed
- Dependencia go-audio/wav eliminada de trim.go y fade.go (se mantiene en tempo_per_bar.go)

## [v3.2.0] - 2026-06-19
### Added
- DAW light integration: waveform interactivo con wavesurfer.js (T1)
- BPM detection endpoint GET /api/audio/tempo (T2)
- Global tempo shift endpoint POST /api/audio/tempo (T3)
- DAW data directory (daw-data/) with volume mapping

### Changed
- Replaced nginx with Go embed for frontend serving (T0)
- Static files /output/ and /input_rubberband/ served directly by Go
- All os.MkdirAll 0755 changed to 0o755 octal notation
- Hardcoded paths replaced with findProjectRoot() + daw-data directory

### Fixed
- BPM parsing: regex instead of TrimPrefix for variable aubio output format
- Docker compose volume mapping for daw-data persistence

## [3.1.4] - 2026-06-19
### Fixed
- **PYTHONPATH**: prepend GPU backend path for correct torch priority — evita que el CPU backend tenga preferencia sobre ROCm/CUDA
- **freqs_per_bands**: convertido de lista a tupla para compatibilidad con beartype en inference_universal.py
- **Config type**: eliminado campo `type` del config antes de instanciar modelo (fix error de parámetro inesperado)
- **HelpPage**: GPU type dinámico en frontend (rocm/cuda/cpu) en vez de CUDA hardcodeado
- **ResultsPanel**: eliminado completamente del frontend (tab + ruta + componente)
- **pipeline.sh**: LOOP_LAST_ETA inicializado, fix `find -type f`, symlink /models
- **Docker**: appuser genérico (no hardcoded starmito), pipeline.sh copiado a /app/ para docker exec, test fixtures montados
- **ROCm**: HSA_OVERRIDE_GFX_VERSION pasado correctamente a docker exec, torch wheels alineados con ROCm host 7.1, overlap/segment ajustados para BACKEND=rocm
### Docs
- **README**: reescrito completo — requisitos, despliegue CUDA/ROCm/CPU, advertencias de seguridad HSA_OVERRIDE, arquitectura single-container, roadmap actualizado
- **docker-compose.rocm.yml**: advertencias extensas sobre HSA_OVERRIDE (no soportado oficialmente, riesgos conocidos)
- **.env.example**: sección ROCm con advertencias

## [3.1.3] - 2026-06-17
### Added
- **infer_model_arch.py**: script de fallback para detectar arquitectura del modelo desde el checkpoint
- **post-download hooks**: verificación de integridad tras descarga de modelos
### Fixed
- **fallback arquitectura**: si no se especifica, detecta automáticamente desde el archivo .ckpt
### Fixed
- **B2**: device reporting consistente — GPU_TYPE real en status JSON (rocm/cuda/cpu)
- **B3**: eliminado entrypoint.sh huérfano de onda-gui (no usado desde v3.1.0)
- **B5**: progreso de descarga de modelos con polling + barra de porcentaje en la UI
- **L2**: PYTHONPATH incluye /app/lib_v5/ para imports de inference_universal.py
- **L3**: sincronizadas versiones de torch/torchaudio/torchvision (CPU, CUDA y ROCm)
### Refactor
- **L1**: renombrado viperx→vocal como tipo de step interno, con retrocompatibilidad total

## [3.1.1] - 2026-06-16
### Fixed
- **detect_gpu.sh**: detección ROCm simplificada a solo `/dev/kfd` (sin lspci).
  `/dev/kfd` (Kernel Fusion Driver) es un character device creado EXCLUSIVAMENTE
  por el kernel amdgpu cuando tiene soporte ROCm. No necesita lspci, rocm-smi
  ni ningún paquete extra. Funciona tanto en host (Ubuntu 26.04) como dentro
  del contenedor Docker con `--device=/dev/kfd`.
### Added
- **Arquitectura unificada**: un solo contenedor con Go backend + Nginx + Frontend Svelte + Python inference
- **Auto-detección de hardware**: entrypoint detecta GPU (CUDA → ROCm → CPU) e instala solo el backend de PyTorch necesario
- **Cache persistente**: volumen `pytorch-cache` para mantener torch entre recreaciones del contenedor
- **Deploy automático**: `deploy.sh` detecta GPU y selecciona la config Docker correcta
- **Soporte ROCm 7.2**: torch 2.11.0+rocm7.2 para GPUs AMD RDNA 3+ (Radeon 780M, RX 7900, etc.)
- **Soporte CPU**: torch 2.12.0+cpu para hardware sin GPU o iGPU no soportada

### Changed
- **Unificación de contenedores**: `onda` (inferencia) y `onda-gui` (frontend) ahora son UN solo contenedor
- **Go backend**: eliminadas todas las llamadas a `docker exec` — ahora ejecuta Python/rubberband directamente
- **docker-compose.yml**: un solo servicio con overrides para CUDA y ROCm
- **detect_gpu.sh**: ahora detecta ROCm también por presencia de /dev/kfd + /dev/dri (LXC)
- **nginx.conf**: unificado, sirve frontend + proxy API + archivos de audio

### Removed
- **Contenedor onda separado**: ya no existe — todo corre en el mismo contenedor
- **Contenedor onda-gui separado**: ya no existe — fusionado con el contenedor principal
- **Dependencia de Docker socket**: el backend ya no necesita /var/run/docker.sock
- **docker exec en backend**: reemplazado por ejecución directa de comandos
### Added
- Multi-platform Dockerfile: soporte para CUDA, ROCm y CPU via --build-arg DEVICE
- Script detect_gpu.sh: detección automática de GPU (NVIDIA, AMD, o ninguna)
- pipeline.sh: auto-detect de device si no se pasa --device explícitamente
- Health endpoint: reporta tipo de GPU (cuda/rocm/cpu) con warning en CPU
- Frontend: indicador de GPU type en header y banner de aviso en CPU
- scripts/validate.sh: validación del entorno de Onda
- docker-compose.yml: documentación de configuraciones para AMD ROCm y CPU

## v2.9.4 (2026-06-14) — Rubberband-cli restaurado + pipeline.sh auto-detect

### Fixed
- **Pitch shift: rubberband-cli restaurado** — se había cambiado erróneamente a `ffmpeg -af rubberband` (error mío). Vuelve a usar `rubberband-cli`, la herramienta profesional de calidad para pitch shifting, con timeout 180s.
- **Pipeline.sh auto-detect steps** — ahora detecta qué pasos ejecutar según los flags recibidos. Cada flag (`--vocal-model`, `--viperx-model`, `--stem-model`, `--pitch`) activa solo su paso correspondiente. Sin flags → ejecuta todos (backward compat). Esto evita que en modo multi-step se ejecuten ViperX+Demucs+Rubberband simultáneamente.
- **Flag `--vocal-model` reparado** — antes setaba `VOCAL_MODEL` (variable nunca leída). Ahora setea `VIPERX_MODEL` directamente, usado como fallback si no se proporciona `--viperx-model`.

### Removed
- **Flags legacy de pipeline.sh**: `--viperx`, `--demucs`, `--rubberband` (booleanos), `--demucs-model` — huérfanos, el backend nunca los pasaba. Reemplazados por auto-detección desde flags específicos.

## v2.9.3 (2026-06-14) — Pitch fix (paths contenedor)

### Fixed
- **Pitch shift: paths de contenedor** — rubberband ahora recibe rutas válidas dentro del contenedor (`/output/...`) en vez de rutas del host (`/home/starmito/...`).

## v2.9.2 (2026-06-14) — UI settings persistente + limpieza legacy

### Added
- **Persistencia de configuración de interfaz**: las opciones de Ajustes (acento, tema claro/oscuro, tamaño de fuente, escala UI) ahora se guardan en el servidor mediante endpoint `GET/POST /api/settings/ui` en `/config/ui_settings.json`. Sobreviven a cambios de navegador/dispositivo
  - Backend: nuevo archivo `ui_settings.go` con load/save + handlers REST
  - Frontend: carga desde API al iniciar (fallback a localStorage si falla), guarda en API + localStorage en cada cambio

### Removed
- **Sin restos de presets legacy**: verificado que no hay `getHardcodedPreset()`, `lockedPresetNames`, ni código huérfano de presets antiguos en frontend. Los flags `--viperx`, `--demucs` en backend son solo aliases CLI de compatibilidad

## v2.9.1 (2026-06-14) — Recovery + permisos no-root + pitch fix + stem display

### Added
- **Format友好的 nombres de stems pitch**: los stems procesados ahora se muestran como `vocals (+1)` o `drums (-2)` en vez del nombre raw `vocals_pitch+1.wav` (ResultsPanel, PitchPage)

### Fixed
- **Pitch shift permissions (recuperado del stash)**: el directorio de salida se crea dentro del contenedor `onda` con `docker exec mkdir -p` en vez de `os.MkdirAll` en el host. Rubberband (uid 1000) ahora puede escribir correctamente resolviendo el bug de "solo drums se reproduce"
- **Logging detallado de pitch shift**: añadidos logs info/debug/error en cada paso del pitch shift para facilitar debugging

### Changed
- **Todos los servicios corren como user no-root (UID 1000)**:
  - Contenedor `onda`: ahora ejecuta Python/PyTorch como usuario `starmito` (no root)
  - Contenedor `onda-gui`: nginx ahora corre como `starmito` (su-exec 1000:1000), Go backend ya corría como 1000:983
  - nginx.conf: directiva `user starmito;` añadida
  - entrypoint.sh: `exec su-exec 1000:1000 nginx -g "daemon off;"` en vez de root
  - Dockerfiles: creación de usuario `starmito` en ambos contenedores

### Docs
- **CHANGELOG recuperado**: historial completo del proyecto (v2.1.1→v2.7.12) restaurado desde git, limpiado de prefijos de línea corruptos


## v2.7.12 (2026-06-11)

### Fixed
- Barras de peak meter ahora muestran RMS en vivo (no el valor pico topeado)
- Línea blanca vertical (peak marker) sobre cada barra indicando el pico máximo
- Etiquetas dB superiores siguen mostrando el valor pico acumulado
- Ancho fijo de 100px en .stem-name para alineación vertical de todos los peak meters

### Changed
- VERSION actualizado a v2.7.12 (no reflejaba cambios previos)
## v2.9.1 (2026-06-14) — Recovery + permisos no-root + pitch fix + stem display

### Added
- **Format友好的 nombres de stems pitch**: los stems procesados ahora se muestran como `vocals (+1)` o `drums (-2)` en vez del nombre raw `vocals_pitch+1.wav` (ResultsPanel, PitchPage)

### Fixed
- **Pitch shift permissions (recuperado del stash)**: el directorio de salida se crea dentro del contenedor `onda` con `docker exec mkdir -p` en vez de `os.MkdirAll` en el host. Rubberband (uid 1000) ahora puede escribir correctamente resolviendo el bug de "solo drums se reproduce"
- **Logging detallado de pitch shift**: añadidos logs info/debug/error en cada paso del pitch shift para facilitar debugging

### Changed
- **Todos los servicios corren como user no-root (UID 1000)**:
  - Contenedor `onda`: ahora ejecuta Python/PyTorch como usuario `starmito` (no root)
  - Contenedor `onda-gui`: nginx ahora corre como `starmito` (su-exec 1000:1000), Go backend ya corría como 1000:983
  - nginx.conf: directiva `user starmito;` añadida
  - entrypoint.sh: `exec su-exec 1000:1000 nginx -g "daemon off;"` en vez de root
  - Dockerfiles: creación de usuario `starmito` en ambos contenedores

### Docs
- **CHANGELOG recuperado**: historial completo del proyecto (v2.1.1→v2.7.12) restaurado desde git, limpiado de prefijos de línea corruptos

## v2.8.0 (2026-06-14) — Presets reales + player unificado + pipeline chaining

### Fixed
- **Cancel ahora para el proceso real**: se ejecuta `pkill -f pipeline.sh` y `pkill -f python` dentro del contenedor `onda`, no solo el cliente docker local
- **Status de archivos tras cancelar**: ahora muestra 'waiting' (listo para re-ejecutar) en vez de 'uploading'

## v2.7.3 — Resultados navegables + progreso individual + PitchPage con outputs (2026-06-11)

### Added
- **Resultados navegables**: al hacer clic en un archivo completado de la cola, navega automáticamente a la pestaña Resultados
- **Progreso individual por pista**: cada fila de la cola muestra "Paso X/Y: StepName" con su propia barra de progreso y porcentaje
- **PitchPage: grupos de salida**: sección superior que lista los stems de output/ (excepto drums) con control de pitch shift por grupo

### Changed
- **PitchPage**: ahora también acepta `results` y `onResultsChange` props para mostrar y procesar stems existentes

## v2.7.2 — Clear queue on execute + Stop button (2026-06-11)

### Added
- **Backend: `DELETE /api/queue`**: limpia toda la cola de trabajos y cancela el proceso en ejecución
- **Backend: `POST /api/queue/cancel`**: cancela solo el trabajo actual sin limpiar la cola
- **Frontend: Clear automático**: al hacer clic en cualquier botón "Ejecutar", se limpia la cola primero
- **Frontend: Botón "⏹ Detener"**: aparece junto a cada botón de ejecutar cuando hay un proceso activo

### Fixed
- **Error 409 "song already queued"**: ya no se queda atascado al reintentar un trabajo fallido

## v2.7.1 — YAML config en Go puro, sin Python en onda-gui (2026-06-10)

### Changed
- **onda-gui/Dockerfile**: eliminado `COPY pipeline.sh` innecesario — el backend ejecuta pipeline.sh vía `docker exec onda bash /pipeline.sh`, no localmente
- **Go backend**: lectura/escritura de YAML con `gopkg.in/yaml.v3` en Go puro, elimina dependencia de Python en onda-gui
- **Dockerfile**: `go mod tidy` incluido en build para dependencias Go limpias

### Fixed
- **Parámetros de inferencia**: ahora se escriben como `!!int` en YAML (no strings), usando `strconv.Itoa` para `yaml.v3`
- **`!!python/tuple`**: el código Go ignora estos valores YAML específicos de Python sin errores

### Removed
- **Python + py3-yaml** de onda-gui Dockerfile — ya no se necesita, Go maneja YAML directamente
- **`COPY pipeline.sh /pipeline.sh`** de onda-gui — código muerto, pipeline.sh solo necesario en contenedor `onda`

## v2.6.4 — PitchPage: uploaded files with full player (2026-06-10)

### Added
- **Nginx location `/input_rubberband/`**: serves uploaded pitch audio files with CORS and proper MIME types
- **`pitchInputDownloadUrl()`** in api.ts: URL builder for pitch upload serving
- **`deletePitchUpload()`** in api.ts: client-side function for deleting uploaded pitch files
- **`DELETE /api/uploads/pitch/{name}`** endpoint in Go backend: deletes files from `input_rubberband/` with path traversal protection
- **Full per-file player in PitchPage.svelte**: each uploaded audio file now shows an independent player with:
  - Waveform visualization (real audio data on first play, deterministic fallback)
  - Play / Pause / Stop transport controls
  - Seek slider with time display (current / duration)
  - Volume slider with percentage label
  - Download button (⬇)
  - Delete button (🗑) with confirmation and server-side cleanup
  - Upload status (uploading/ready/error) with toast notifications

### Fixed
- **Entrypoint.sh**: `mkdir -p /config/model_configs` now fails gracefully when /config is root-owned

### Changed
- **VERSION** aligned to `v2.6.4` (consistent `v` prefix across backend, frontend, pipeline)

### Added
- **Endpoint `POST /api/upload/pitch`**: guarda archivos en `input_rubberband/` independiente
- **`uploadPitchAudio()`** en api.ts para el frontend
- **Volumen `input_rubberband`** en docker-compose (persistente)
- **Prop `onError`** en PipelineView para errores visibles (toast)

### Fixed
- **PipelineView**: si el preset no existe en el servidor, muestra error en vez de fallar silenciosamente
- **Personalizado**: cambiar preset en el desplegable ahora actualiza `selectedPresetName` correctamente (prop `onPresetChange`)
- **PitchPage**: ahora sube a `input_rubberband/` en vez de a la cola general

## v2.6.2-alpha — Refactor de pestañas: 4 presets directos, Personalizado, PitchPage (2026-06-10)

### Added
- **Nueva pestaña "Personalizado"** en el sidebar — con selector de presets para elegir qué preset ejecutar
- **PitchPage.svelte** — nueva página para Cambiar Tono con resultados existentes arriba y dropzone independiente abajo
- **IconUser** en icons.ts

### Changed
- **Sidebar reorganizado**: 4 presets hardcodeados (Separador Voces Total ⭐, Eliminador de Voz 🎤, Separador Completo 〰️, Solo Instrumentos 🎸) + Personalizado 👤
- Cada preset se ejecuta directamente al pulsar ▶ Ejecutar, sin selector de presets
- Sidebar ya no carga presets dinámicamente de la API
- **PipelineView**: nueva prop `hidePresetSelector` — cuando true, oculta el selector de presets y muestra botón ejecutar directo con barra de progreso

### Fixed
- **PipelineEditor**: los 4 presets predefinidos están bloqueados para eliminación (muestran 🔒)
- **Persistencia**: font-size y scale ahora se cargan al iniciar la app (no solo al entrar a Ajustes → Interfaz)
- **Sidebar texto**: nombres ahora envuelven a 2 líneas correctamente (white-space: normal)

## v2.6.1-alpha — Pulido UI: colores púrpura, iconos SVG, sidebar vertical, layout fluido (2026-06-10)

### Fixed
- **Títulos de preset**: Ahora muestran el nombre original (ej. "Separador Voces Total") en vez del ID con guiones ("separador-voces-total")
- **Paleta de colores**: Reemplazado acento azul (#00d4ff) por púrpura (#6c5ce7) en toda la interfaz — checkboxes, botones, gradientes, bordes, barras de progreso
- **Iconos SVG**: Reemplazados emojis por iconos SVG line-art al estilo vocalremover.org (18 iconos: menú, estrella, música, tono, tempo, DAW, ayuda, ajustes, subida, modelo, descarga, presets, logs, onda, cerrar, refrescar)
- **Sidebar vertical**: Items cambian a layout vertical (icono arriba, texto debajo) con borde activo inferior púrpura
- **Layout fluido**: Interfaz ocupa todo el viewport y escala con la ventana. Eliminado `max-width: 800px` — contenido principal limitado a 900px para legibilidad

## v2.6.0-alpha — Rediseño UI con sidebar vertical al estilo vocalremover.org

## v2.5.1 (2026-06-09)

### Added
- **Default preset persistente**: endpoint `GET/POST /api/presets/default` que guarda el preset predeterminado en `/config/default_preset.json`. El frontend lo carga automáticamente al iniciar.
- **Botón "Establecer como predeterminado"** en el Gestor de Presets, con confirmación visual verde.
- **Reorganización del Gestor de Presets** en dos categorías: "Crear Presets" (configuración + guardar) y "Editor de Presets" (un solo selector para establecer predeterminado y eliminar).

### Changed
- **Selector de presets unificado**: un solo dropdown en "Editor de Presets" sirve para ambas acciones (predeterminado y eliminar). Eliminado el selector duplicado de la sección de eliminar.
- Botón "Ejecutar" en PresetsPanel se deshabilita si no hay preset seleccionado.

## v2.5.0-alpha (2026-06-09)

### Added
- **Botón 🎛 Gestor de Presets** en la UI principal que abre el editor en modal fullscreen.
- **PresetsPanel**: nuevo componente con selector de preset, botón Ejecutar y barra de progreso integrada.
- **Cabecera de cola**: fila de encabezado con checkbox maestro, columnas "Título", "Progreso" y "Estado".
- **Banner de confirmación**: tras guardar un preset, banner verde "✅ Preset guardado correctamente" durante 5 segundos.
- **Sección "🗑 Eliminar Presets"** con confirmación explícita antes de borrar.

### Changed
- **PipelineEditor renombrado** a "Gestor de Presets" con etiquetas descriptivas: "Modelo separador de Voces/Stems", "Separación de Voces/Stems".
- **Botón Guardar Preset** grande y centrado (💾), con estilo verde prominente.
- **Ventana de Logs**: convertida a modal fullscreen unificado (mismo patrón que ModelManager/ModelDownloader).
- **✕ reemplaza "← Volver"** en ModelManager y ModelDownloader para consistencia visual.

### Fixed
- **Ventanas fullscreen unificadas**: PresetEditor y Logs usan `.fullscreen` (pantalla completa), mismo patrón que ModelManager. Eliminado `modal-overlay`/`modal-panel`.
- **Barra de progreso en idle**: ya no muestra 100% falso — solo se activa con `status === 'running'`.
- **PresetsPanel estrecho**: anchura ampliada para mejor legibilidad.
- **Botón ✕ alineado**: header flex con ✕ a la izquierda y título centrado en todas las ventanas.
- **Refresco de presets**: al cerrar el Editor, la lista de presets se recarga automáticamente.
- **Tamaños de ventana inconsistentes**: todas las modales usan las mismas dimensiones y estilos.

## v2.4.4 (2026-06-10)

### Fixed
- **Barra de progreso individual**: Python escribe `pipeline_status.json` directamente en cada chunk (~1% por actualización). Eliminado el frágil `report_progress` en bash.
- **Barra de progreso total**: solo cuenta jobs del batch actual (ignora jobs históricos). Peso igual por paso: 1 canción × 2 pasos = 50% cada paso, 2 canciones × 1 paso = 50% cada una.
- **Polling rápido**: frontend consulta `/api/queue/status` cada 500ms (eventos) y 200ms (pipeline_status.json).
- **Pestaña Servicios**: sin auto-refresh (solo botón manual) para permitir revisar logs antiguos.
- **`set -u` crash**: variables en heredocs de `report_progress` usan `${VAR:-default}` para evitar crash por unbound variable.
- **Timestamps**: `LogWithNano()` con nano decreciente por línea para orden correcto en logs.
- **Filtro "Todos"**: `<select>` usa `onchange` + `parseInt()` en vez de `bind:value` para evitar coerción string↔number.
- **Versión frontend**: `ONDA_VERSION` se inyecta desde entorno; Dockerfile multi-stage sin valor fijo.
- **pipeline_status.json**: se limpia al iniciar pipeline (ya no muestra estado "done" residual).
- Reporte de progreso inicial en ViperX y Demucs (barra arranca en 0%, no vacío).
- Progreso intermedio para Demucs (conteo de stems generados vs esperados).

## v2.4.3-alpha (2026-06-10)

### Fixed
- VRAM: race condition corregida (loadConfig async causaba primera llamada con defaults)
- Progreso: jobs "done" ahora muestran 100% en vez de 0%
- Progreso: barra total calculada ponderando todos los jobs en cola

## v2.4.2-alpha (2026-06-10)

### Fixed
- VRAM calculator: reactividad Svelte 5 corregida (sliders ahora disparan recálculo)
- Device indicator: muestra "Ejecutando en GPU/CPU" durante inferencia activa
- Eliminado banner GPU estático del header (no aportaba información)

## v2.4.1-alpha (2026-06-09)

### Fixed
- VRAM calculator: reconoce nombres completos de modelo (BS_Roformer_Viperx, no solo "viperx")
- VRAM calculator: incluye segment_size, overlap, batch_size en la fórmula
- Progreso: barra de progreso lee valor real del queue status (ya no se queda en 0%)
- Device indicator: muestra "Ejecutando en GPU/CPU" durante inferencia activa

## v2.4.0-alpha (2026-06-09)

### v2.4.0-alpha.2 (2026-06-09)

- Fix: VRAM calculator UI ahora usa endpoint del backend (chunk_size y shifts afectan)
- Feat: indicador GPU/CPU en la interfaz
- Fix: progreso de inferencia usa set_progress_bar nativo de UVR (por chunk, no cada 10)
- Feat: auto-refresh de logs (3s Eventos, 5s Servicios) + botón refrescar manual

- Fix: VRAM calculator ahora incluye chunk_size en ViperX/Roformer
- Fix: VRAM calculator ahora incluye shifts en modelos Demucs
- Feat: progreso por paso en la cola (Paso 1/2 ViperX 65%)
- Fix: timestamps de pipeline verificados (LogWithNano intacto)

### v2.4.0-alpha.1 (2026-06-09)

- Fix: presets API restaurada (regresión por limpieza agresiva en 4ab3cc1)

### Fase 7 — Optimización y limpieza

- Eliminadas ~880 líneas de código muerto (Go, Svelte, Python)
- 3 duplicidades unificadas (copyFile, loaders catálogo, groupBySong)
- 4 requirements.txt consolidados en 2 (NVIDIA + AMD)
- 5 funciones API + 4 interfaces huérfanas eliminadas del frontend
- Componente PipelinePanel.svelte (441 líneas) eliminado
- Dependencia @tauri-apps/api no usada eliminada
- Presets legacy + tests rotos eliminados
- onda.sh reparado (referencias rotas a compose files)
- validate.sh reparado (bug en chequeo git)
- CSS huérfano eliminado

## v2.3.8 (2026-06-09)

### Fixed
- Timestamps de docker logs mostraban hora actual — ahora se parsea el timestamp real de nginx
- Filtro "Todos" en Servicios no funcionaba por coerción string↔number

## v2.3.7 (2026-06-09)

### Fixed
- Timestamps de docker logs idénticos en pestaña Servicios — ahora cada línea tiene nano decreciente

## v2.3.6 (2026-06-09)

### Fixed
- Upload de archivos se quedaba en "uploading" hasta refrescar — reactividad Svelte 5 corregida
- Timestamps de logs de pipeline idénticos — ahora cada línea tiene nano decreciente
- Eventos mostraba líneas detalladas de pipeline — ahora solo resúmenes
- Servicios no tenía filtro — ahora dropdown: Últimos 50/100/500/Todos

## v2.3.5 (2026-06-09)

### Fixed
- Archivos arrastrados se pierden al refrescar — ahora se suben al servidor inmediatamente al arrastrar
- Logs de pipeline/inferencia no visibles — ahora cada línea de stdout/stderr de pipeline.sh se guarda en el ring buffer

## v2.3.4 (2026-06-10)

### Fixed
- Presets guardan y restauran el estado COMPLETO del pipeline (pasos activos, stems, modelos)
- Errores de pipeline muestran la salida real de stderr en los logs (antes solo "exit status 1")

### Added
- Campo `service` en logs (backend, pipeline, inference)
- Panel de detalle al hacer click en un log (mensaje completo + metadata + botón copiar)
- Pestaña "Servicios" con logs reales de docker (onda, onda-gui)
- Colores por servicio en el visor de logs

## v2.3.3 (2026-06-10)

### Fixed
- Model configs se pierden al redeploy — ahora persisten en /config/model_configs/
- Presets de usuario no persisten — ahora guardados en /config/presets_user.json
- Errores desaparecen muy rápido — ahora banner persistente con botón copiar

### Added
- Sistema de logs con ring buffer en memoria (GET /api/logs)
- Panel de logs en la UI con colores y detalle expandible

## v2.3.2 — Regresiones corregidas + bajos + UI 🧹

### 🔴 Regresiones de v2.3.1 corregidas

- **Rubberband paths rotos en contenedor**: `findProjectRoot()` devolvía `/` dentro del contenedor, causando que `strings.Replace` eliminara la barra inicial. Ahora se pasan paths absolutos del contenedor directamente.
- **chmod 0755 impedía escritura uid 1000**: rubberband corre como uid 1000 en el contenedor `onda`. Restaurado `0777` en el directorio de salida del pitch.

### 🟠 Medios corregidos

- **Stale download status**: dos modelos con misma URL de dependencia se sobrescribían. Key compuesta `filename@URL`.
- **pitchStr sin sanitizar** en `handlePitchFileServe`. Añadido `filepath.Clean()`.
- **Check `_pitch` demasiado amplio**: bloqueaba archivos legítimos con `_pitch` en el nombre. Ahora verifica el directorio padre.

### 🟢 Bajos backend corregidos

- **copyFile sin Sync()** → añadido `out.Sync()` antes de `Close()`
- **404 vs 200 vacío**: cuando un directorio no existe, devuelve 404 en vez de 200 con array vacío
- **pip install silencioso**: ahora loggea errores de instalación
- **Verificación de pip**: comprueba que pip existe antes de usarlo
- **Upload sin check de disco**: verifica espacio libre antes de parsear 500MB en RAM
- **Catálogo HF con sync.Once**: ahora se recarga en cada request

### 🔵 UI frontend corregidos

- **Progreso de cola no se actualizaba**: polling ahora actualiza pipelineStep, pipelineModel, pipelineEta
- **AudioContext por waveform**: compartido un solo OfflineAudioContext para decodificar waveforms
- **$inspect residual en producción**: eliminado
- **onDestroy sin cancelación**: añadido AbortController para requests de pitch
- **Errores red silenciados**: ahora muestra toast al fallar carga de subgrupos
- **syncSubgroupGains ignoraba pausa**: ahora aplica cambios de volumen incluso si el player está pausado

## v2.3.1 — Bugfix masivo: pitch shift, seguridad, player 🔧

### 🐛 Bugs críticos corregidos

- **Pitch shift no funcionaba**: `docker exec rubberband` recibía paths del host en vez de paths del contenedor (`/output/...`). Corregido convirtiendo paths automáticamente. Añadido timeout de 60s.
- **PitchResponse devolvía paths absolutos del servidor**: el frontend recibía `/home/starmito/.../output/...` en vez de URLs HTTP. Nuevo endpoint `GET /api/pitch/files/{song}/{pitch}/{file}` para servir archivos de subgrupos.
- **Reproductor de subgrupos no cargaba audio**: las URLs de descarga no coincidían con la estructura de directorios del servidor. Nuevo helper `pitchDownloadUrl()` en el frontend.
- **Waveform y enlaces de descarga rotos**: usaban `stem.path` (ruta absoluta del servidor) como href. Corregido usando URLs HTTP.

### 🟠 Bugs graves corregidos

- **Inyección de código Python en descarga HF**: el parámetro `repo` se interpolaba directamente en un script Python sin sanitizar. Corregido escapando comillas simples.
- **Path traversal en upload**: `header.Filename` iba directo a `filepath.Join` sin sanitizar. Corregido con `filepath.Base()`.
- **handleDeleteFile**: permitía borrar archivos en subdirectorios arbitrarios de `output/`. Corregido rechazando paths que contengan `_pitch`.
- **stopSubgroup()**: no reseteaba `duration`, `buffers`, `gainNodes`. El slider de seek mostraba tiempo incorrecto tras stop.
- **toggleSubgroupSolo()**: no silenciaba los demás stems cuando se activaba Solo. Nueva función `syncSubgroupGains()`.
- **handleSubgroupSeekChange()**: no reiniciaba el timer de reproducción tras hacer seek. Corregido cancelando y reiniciando `startSubgroupTimer()`.

### 🟡 Bugs medios corregidos

- **Chmod 0777** en directorios de pitch → 0755
- **Race condition en presets**: `saveUserPresets()` fuera del write lock. Movido dentro.
- **handleDeleteModel**: error de limpieza de config silencioso → incluye warning en respuesta
- **Prefix check sin trailing separator**: `HasPrefix(absPath, outputPrefix)` podía dar falso positivo
- **loadModelConfig**: errores de parseo silenciosos → ahora logea warning
- **Colisión en tracker de descargas**: dos modelos con misma dependencia se sobrescribían. Key compuesta `filename@URL`.
- **handleSeekInput**: no actualizaba `pauseOffset` → al pausar tras arrastrar slider, la reanudación iba a posición incorrecta
- **$effect loadPitchSubgroups**: race conditions con respuestas fuera de orden. Añadido contador de versión.
- **waveformDrawn**: memory leak (Set nunca se limpiaba). Limpiado en `onDestroy`.
- **Último stem de subgrupo**: al borrarlo, el subgrupo quedaba vacío. Ahora se elimina automáticamente.
- **buildConfig()**: no incluía `preset` → siempre usaba default. Corregido.
- **demucsVocalsAutoDisabled**: no chequeaba `demucsEnabled` → se autodesactivaba innecesariamente.

## v2.3.0 — Pitch shift + subgrupos + limpieza de pipeline 🎛️

### 🎵 Nuevas funcionalidades

- **Pitch shift post-procesamiento**: nuevo endpoint `POST /api/pitch`. Slider de tono debajo de cada grupo de stems en ResultsPanel con botón "🎵 Cambiar tono".
- **Subgrupos con pitch**: al cambiar el tono, se genera un subgrupo anidado con reproducción independiente (▶⏸⏹ seek). Cada stem tiene Mute, Solo, Volumen, Descargar y Eliminar.
- **Múltiples subgrupos**: se pueden tener varios subgrupos por canción (+2, -5, +12...) independientes entre sí.
- **Persistencia**: los subgrupos se guardan en el servidor y sobreviven a recargas del navegador.
- **Drums sin procesar**: los stems de drums se copian sin aplicar pitch shift.

### 🗑️ Limpieza

- **PipelinePanel eliminado**: la sección redundante con ViperX/Demucs/Pitch ya no se muestra. PipelineEditor es la única interfaz de configuración del pipeline.
- **ConfigPanel eliminado**: el desplegable "Configuración avanzada" no estaba conectado al pipeline real.
- **Selector de presets duplicado eliminado**: PipelinePanel ya no tenía su propio selector — todo se gestiona desde PipelineEditor.

### 🐛 Bugs corregidos

- **Rubberband en contenedor equivocado**: el backend ejecutaba `rubberband` como comando local en `onda-gui` donde no estaba instalado. Corregido ejecutando dentro del contenedor `onda` via `docker exec`.
- **Permisos de escritura**: el directorio de salida del pitch se creaba como root pero rubberband corre como uid 1000. Corregido con `os.Chmod(outDir, 0777)`.
- **Download URL de subgrupos**: usaba la API incorrecta (404). Corregido usando la ruta directa servida por nginx.
- **Delete stem individual**: daba 405 por usar DELETE en estáticos de nginx. Nuevo endpoint `DELETE /api/pitch/{song}/{pitch}/{file}`.
- **Waveform de subgrupos**: no se dibujaba por usar URL incorrecta. Nueva función `waveformFromUrl` con ruta directa.
- **Path traversal en POST /api/pitch**: no tenía guard de seguridad a diferencia de GET y DELETE.

### 🎨 UI

- **Reproductores de stems responsive**: los botones ya no se salen del cuadro al hacer zoom en el navegador (flex-wrap, tamaños reducidos).
- **SVG del editor corregido**: altura dinámica para que los 3 stems de Demucs se vean completos (ya no se corta el tercero).

## v2.2.0 — Interfaces unificadas + pantalla completa 🖥️

### 🎨 UI (08-jun-2026)

- **ModelDownloader y ModelManager convertidos a pantalla completa** con botón "← Volver" en la cabecera (antes eran paneles laterales deslizantes).
- **Catálogo HF integrado** en ModelDownloader — los modelos de Politrees/UVR_resources ahora aparecen en la misma pantalla que los modelos UVR.
- **Filtros de fuente**: 3 botones tipo pill debajo del buscador — "Todas las fuentes", "UVR", "Hugging Face" — para mostrar solo los modelos de una fuente.
- **Badge de fuente** en cada modelo: etiqueta "UVR" (verde) o "HF" (azul) al lado del botón de descargar.
- **Descarga .yaml automática**: al descargar un checkpoint (.ckpt/.pth) de HF, también se descarga su archivo .yaml asociado.
- **API extendida**: `downloadModel()` acepta `filename` opcional; nueva función `getHfCatalog()`.
- **CatalogPanel eliminado**: toda la funcionalidad absorbida en ModelDownloader.

### 🐛 Bugs corregidos (08-jun-2026)

- **Versión centralizada**: ahora se lee del archivo `VERSION` en la raíz del proyecto. El backend usa `api.Version` (leído vía `init()`), el frontend lo obtiene del health endpoint. Ya no hay texto hardcodeado en `App.svelte`, `server.go` ni `main.go`.
- **Build frontend en Docker**: el Dockerfile ahora es multi-stage con un `frontend-builder` que compila el Svelte dentro del Docker build. Ya no necesita rsync ni build manual.
- **htdemucs_ft con 0MB corregido**: ahora muestra correctamente 2800 MB en la lista de modelos instalados (su VRAM real).
- **Skill de despliegue actualizada**: documenta el workflow correcto con build multi-stage y versión centralizada.
- **Presets persistentes en backend**: nueva API REST (`GET/POST/DELETE /api/presets`) con persistencia en archivo JSON. PipelineEditor guarda/carga presets desde el servidor. Se unifican presets built-in (turbo, balance, master, ultimate) con los del usuario.
- **Selector de presets duplicado eliminado**: PipelinePanel ya no tiene su propio selector de presets — todo se gestiona desde PipelineEditor.
- **ConfigPanel eliminado**: el desplegable "Configuración avanzada" no estaba conectado al pipeline real.
- **Reproductores de stems responsive**: los botones ya no se salen del cuadro al hacer zoom en el navegador (flex-wrap, tamaños reducidos).
- **SVG del editor corregido**: altura dinámica para que los 3 stems de Demucs se vean completos (ya no se corta el tercero).

## v2.1.1 — Catálogo de modelos UVR funcional + fixes de UI ✅

### 🐛 Catálogo de modelos — 4 bugs críticos arreglados (31-may-2026)

El catálogo de descarga de modelos (ModelDownloader) no funcionaba por 4 bugs encadenados:

- **Fix (crítico):** `each_key_duplicate` — 10 modelos del catálogo UVR tenían nombres/filenames duplicados. El `{#each}` de Svelte 5 craseaba el componente entero. Solución: eliminar la key del each + deduplicación inteligente.
- **Fix (crítico):** `state_unsafe_mutation` — la función `groupedCatalog` mutaba `display_name` dentro de `$derived`. Svelte 5 prohíbe mutar `$state` en derivados. Solución: `flatMap` + spread operator para crear copias.
- **Fix:** Catálogo mostraba "Cargando..." infinito — el `$effect` de Svelte 5 no disparaba reactividad con `catalog = data`. Solución: `catalog = [...data]` (spread assignment).
- **Fix:** Botón "Descargar" siempre deshabilitado — backend envía `download_url`, frontend esperaba `huggingface_repo`. Solución: mapeo en `getModelCatalog()`.

### 📏 Tamaños de archivo reales (31-may-2026)

- **Fix:** Los 98 modelos del catálogo mostraban 0 MB. Script Python que obtiene tamaños vía HTTP HEAD (GitHub Releases, HuggingFace, Facebook CDN) + filesystem para modelos ya descargados.
- **Fix:** Modelos built-in de Demucs (`htdemucs_ft`, `htdemucs`, `htdemucs_6s`, `hdemucs_mmi`) ahora muestran su tamaño VRAM real (1400–3200 MB).
- **Fix:** URL rota de `deverb_bs_roformer` (typo en repo name + path incorrecto).

### 🧹 Limpieza del catálogo (31-may-2026)

- **Fix:** 31 sub-componentes UUID de Demucs (`.th` internos) ocultos del catálogo. Son archivos que Demucs descarga automáticamente.
- **Fix:** Deduplicación por `display_name` — los archivos `.yaml` (0 MB) ya no aparecen junto a los `.ckpt` (X MB) del mismo modelo.
- **Fix:** Versiones v2/v3 de Demucs renombradas: `demucs (v2)` vs `demucs (v3)` para evitar confusión.

### 🎨 UI (31-may-2026)

- **Fix:** Panel de ModelDownloader ampliado de 340px → 440px (+30%) para mejor visibilidad de nombres largos.
- **Fix:** Icono favicon añadido (`public/icon.png`).

### 🔧 Eliminación de modelos (31-may-2026)

- **Fix:** El botón de papelera ahora borra el archivo físico real (antes solo lo quitaba de la lista en memoria).
- **Fix:** Volumen `/models` cambiado de `:ro` a lectura-escritura para permitir borrar.

### Commits (10 fixes)

`c262734`, `ac6361a`, `615bab7`, `bcc5628`, `f62498f`, `edbebd7`, `b042382`, `005c43b`, `185d765`, `37e8645`

### 🐛 Bug fixes en GPU info y frontend (1-jun-2026)

- **Fix:** `vram_used_mb` desaparecía del JSON cuando valía 0 (GPU idle). Quitado `omitempty` del struct Go.
- **Fix:** VRAM calculator (`/api/gpu/vram-calculator`) siempre devolvía 0. Ahora busca en catálogo UVR + fallback 2000 MB.
- **Fix:** Header mostrando `v2.0.0-alpha` hardcodeado → `v2.1.1`.
- **Fix:** `API_BASE` hardcodeada a `192.168.1.87` → URLs relativas (funciona desde cualquier IP).

### 📦 Catálogo y descargas (1-jun-2026)

- **Feat:** Filtrado de modelos `size_mb=0` (config files) del catálogo visible. De 98 → 72 modelos.
- **Feat:** Descarga de dependencias: al bajar un modelo (.ckpt/.pth) se descargan automáticamente sus archivos .yaml asociados.
- **Feat:** Añadido `hf_models.json` con 380 modelos del repo HuggingFace Politrees/UVR_resources organizados en 11 categorías.

### 📦 Catálogo HF — Tamaños reales y normalización de nombres (8-jun-2026)

- **Feat:** Tamaños reales de los 380 modelos HF obtenidos vía API de HuggingFace (300 checkpoints con tamaño, 80 YAML de configuración). Todos resueltos correctamente sin errores.
- **Feat:** Normalización de nombres de modelos stem — 8 modelos `kuielab_*` ahora muestran su fuente (ej: `kuielab_a (bass stem)`).
- **Fix:** `ModelManager.svelte` ahora muestra `display_name || name` en selectores y cabeceras.

---

## v2.1.0-alpha — Fase 5: Modelos configurables + Editor visual de pipeline ✅

### Fixes recuperados del 28-may + modelsBasePath (31-may-2026, sesión mañana)

Los commits originales de estos fixes (46898d0-c8c52fd) se perdieron en un git reset. Reimplementados hoy.

- **Fix (crítico):** `handleSeparate` ahora ejecuta pipeline.sh dentro del contenedor `onda` (`docker exec onda bash /pipeline.sh`) en vez de en `onda-gui`. Esto resuelve "demucs: command not found" y "inference_universal.py not found".
- **Fix:** `Dockerfile` de onda copia `pipeline.sh` → `/pipeline.sh` en la imagen.
- **Fix:** `resolveModelDir()` — traduce nombres de modelo a rutas de directorio en el contenedor (`model_bs_roformer...` → `/app/models/VR_Models/BS_Roformer_Viperx`). Resuelve "ViperX model not found".
- **Fix:** Dual-config loading — `handleSeparate` carga configs de ViperX y Demucs por separado (antes solo cargaba una). Demucs ya no ignora `shifts`/`segment`/`jobs` guardados.
- **Fix:** `PipelineStatus` +8 campos (`segment_size`, `overlap`, `chunk_size`, `batch_size`, `device`, `shifts`, `demucs_segment`, `jobs`) — el frontend ahora recibe los flags reales.
- **Fix:** Error handler preserva flags — al fallar el pipeline, lee el JSON existente (escrito por pipeline.sh vía trap) y solo actualiza `status` + `error`.
- **Fix:** `modelsBasePath` ahora es dinámico — detecta `/models` en Docker, usa `ONDA_MODEL_DIR`/`MODEL_DIR` si existen, fallback al path legacy. Resuelve que `listModels()` solo devolvía htdemucs_ft.
- **Fix:** `isDemucs` scope en frontend — separado en `isDemucs` (solo htdemucs_ft) e `isDemucsFamily` (todos). Demucs ONNX ya no muestra sliders inaplicables.
- **Fix:** VRAM base sin ajustes — `estimateVRAM()` devuelve valores raw (sin aplicar config guardada). El frontend aplica sliders → sin doble multiplicación.
- **Commits:** effd554, 858557f, abc7257, 32580b8

### StatusBar versionado + CORS fix + GPU check (31-may-2026)

- **Fix:** CORS duplicado — nginx ya no añade `Access-Control-Allow-Origin` (solo el backend Go), resolviendo indicadores rojos en navegador
- **Feat:** `StatusBar.svelte` reescrito: muestra Backend, Frontend, Pipeline (apps primero) + GPU, Disco, Docker (infra) con versiones
- **Feat:** `version_mismatch` en `/api/health` — detecta y reporta divergencias entre backend, frontend y pipeline
- **Fix:** `handleHealth` en server.go completo: frontend version (lee `/usr/share/nginx/html/VERSION`), pipeline version (lee `/VERSION`), version_mismatch con detalle de componente conflictivo
- **Fix:** `checkGPU()` usa PyTorch en vez de `nvidia-smi` (el contenedor `onda` no lo tiene)
- **Fix:** `main.go` — flag `--addr` con default `:3001` (antes hardcodeado `:3000`, rompía nginx)
- **Fix:** versiones unificadas: `const version = "v2.1.0-alpha"` en server.go + `ONDA_VERSION=v2.1.0-alpha` en Dockerfile
- **Fix:** `entrypoint.sh` arranca backend Go (`/usr/bin/onda-backend serve --addr :3001`) en vez de Python
- **Fix:** Dockerfile multi-stage: `golang:1.26-alpine` (go.mod requiere >=1.26)
- **Fix:** Despliegue con `docker compose -f docker-compose.yml -f docker-compose.nvidia.yml` para acceso GPU
- **Refactor:** `docker-compose.yml` unificado — GPU integrada, un solo `docker compose up -d --build` levanta todo. Eliminados `docker-compose.nvidia.yml` y `.amd.yml`.
- **Feat:** Health check en `onda` (verifica CUDA con PyTorch). `onda-gui` espera con `condition: service_healthy`.
- **Chore:** Limpiado `.env` — eliminadas variables obsoletas (`GPU_TYPE`, `GPU_DOCKERFILE`). Solo queda `MODEL_DIR`.
- **Build:** `frontend/dist/` gitignored — construir con `npm run build` antes de `docker compose build`
- **Commits:** 6bc3c3e, af1d6c7, 39fdc39, ad78c1b, 99c9edd, 3bcfec0, 97a52e0

### Infraestructura unificada — paths, usuarios, permisos (31-may-2026, sesión tarde)

- **Fix:** Paths unificados — ambos contenedores (`onda`, `onda-gui`) mapean el mismo volumen `/models`. Sin paths divergentes ni mounts separados.
- **Fix:** Usuario `1000:1000` en `onda` — el pipeline se ejecuta como usuario del host, sin `--user` forzado en `docker exec` (hereda el `user:` del compose).
- **Fix:** `rm -rf` del output previo recuperado — seguro porque el pipeline corre como uid 1000 (mismo owner que los archivos).
- **Fix:** `onda-gui` usa root (necesario para entrypoint nginx/gestión de usuarios).
- **Fix:** `STATUS_FILE` unificado a `/output/pipeline_status.json` — antes `pipeline.sh` escribía en `/tmp/pipeline_status.json` pero `server.go` leía de `/output/pipeline_status.json` (mismatch de paths).
- **Refactor:** Eliminados `docker-compose.nvidia.yml` y `docker-compose.amd.yml` — un solo compose con GPU integrada vía `deploy.resources.reservations.devices`.
- **Refactor:** Sin `chmod 777`, sin `--user 0:0`, sin `docker cp` — todo resuelto mediante código y docker compose.
- **Commits:** 1d5c7d5, f9492be, 3fb1c69, 118b830

### Fixes VRAM — fórmula realista + NaN (31-may-2026, sesión tarde)

- **Fix (crítico):** Fórmula de VRAM estimada en ModelManager — cambiada de cadena multiplicativa a modelo aditivo. Antes: `base × (seg/256) × (1+overlap) × batch × (chunk/1024)` → ViperX con valores máximos daba 76.8 GB (factor 24×). Ahora: `(base + activationMemory) × batch` donde `activationMemory = base × 0.25 × (seg/256) × (1+overlap)`. ViperX máx: 7.8 GB, MelBand máx: 10.3 GB. El chunk_size ya no escala la VRAM del modelo (nunca debió — solo afecta al throughput de audio).
- **Fix:** NaN en barra de VRAM — cuando la GPU no estaba disponible, el backend Go omitía `vram_total_mb` del JSON (`omitempty` en struct tag). El frontend recibía `undefined`, las guardas `!== null` no protegían, y `undefined/undefined` → NaN → "NaN%". Solución: quitar `omitempty`, retornar HTTP 503 en vez de 200 cuando GPU no disponible, validar `gpu.ok` + `isFinite()` en frontend, y cambiar guardas a `== null`.
- **Commits:** 313fa20, 53ce03a
### GPU info via PyTorch + VRAM Demucs (31-may-2026, sesión tarde)

- **Fix:** GPU info ahora usa PyTorch (`torch.cuda`) vía `docker exec onda python3`. El contenedor `onda` (python:slim) no tiene `nvidia-smi`, lo que causaba `ok:false` y ocultaba la barra de VRAM en el frontend. Ahora obtiene VRAM total/usada/libre, nombre, uso% y temperatura desde PyTorch + pynvml.
- **Feat:** Fórmula VRAM para Demucs (htdemucs_ft) — considera `segment` (escala lineal vs default 7.8s) y `jobs` (escala sub-lineal: `1 + (n-1) × 0.3`). Shifts se ignora (procesamiento secuencial, no escala VRAM).
- **Fix:** `estimateVRAM()` en backend — eliminados todos los hardcodes por modelo (ViperX=3200, MelBand=4200, Polarformer=4800, etc.). Mediciones reales en RTX 5060 Ti muestran que los pesos en fp16 cargan 1:1 en VRAM vs disco (ViperX 609 MB disco → 616 MB VRAM). Nueva lógica: sizeMB para .ckpt/.pth, sizeMB×2 para ONNX, 2800 MB para htdemucs_ft.
- **Commits:** 9ea7793, f9a1149, f2b2d17

### Cola secuencial + Resultados acumulados (31-may-2026, sesión noche)

- **Feat:** Cola secuencial FIFO en backend — worker único consume del channel `jobQueue`. Cada `POST /api/separate` encola en vez de lanzar goroutine. Solo 1 pipeline ejecutándose a la vez → GPU sin saturar.
- **Feat:** `GET /api/queue/status` — estado de toda la cola (waiting/processing/done/error), ordenado por prioridad.
- **Feat:** Cola visible en frontend (PipelinePanel) — emojis de estado por canción, mensaje de error si falla.
- **Feat:** Resultados acumulados (ResultsPanel) — stems de cada canción aparecen como grupos independientes, no se reemplazan. Controles de reproducción/borrado por grupo.
- **Refactor:** Eliminado código obsoleto — `/api/status`, `/api/events` (SSE), `pipeline_status.json` único.
- **Commits:** e896323, 18b3335
+### Fixes cola — orden FIFO + persistencia (31-may-2026, sesión noche)
+
