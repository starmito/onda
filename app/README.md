# Onda — App nativa (Tauri 2)

Esqueleto de la aplicación de escritorio de Onda. Envuelve la UI Svelte que ya
vive en `frontend/` en una ventana nativa usando [Tauri 2](https://v2.tauri.app/)
y añade una pantalla de **Ajustes → Aplicación** para configurar el servidor.

La web (`frontend/`) sigue funcionando exactamente igual: el puente de
configuración solo actúa cuando `window.__TAURI__` existe.

## Estructura

```
app/
├── package.json            # scripts de Tauri (CLI)
├── README.md
└── src-tauri/
    ├── Cargo.toml
    ├── build.rs
    ├── tauri.conf.json
    ├── capabilities/default.json
    ├── icons/              # iconos de la app
    └── src/
        ├── main.rs
        └── lib.rs          # comandos load_settings / save_settings
```

Los ajustes se guardan en `app_data_dir()/onda-settings.json`
(`~/.local/share/org.starmito.onda/onda-settings.json` en Linux).

## Requisitos

### Linux (Ubuntu / Debian)

```bash
sudo apt update
sudo apt install -y libwebkit2gtk-4.1-dev build-essential curl wget file \
  libssl-dev libayatana-appindicator3-dev librsvg2-dev patchelf \
  libasound2-dev
```

Además necesitas Rust (recomendado vía [rustup](https://rustup.rs/)) y Node.js 18+.

> Sin `libwebkit2gtk-4.1-dev` y `libgtk-3-dev` el crate `tauri` no compila:
> `cargo check` fallará en `pkg-config`/`gdk-sys`. Es un requisito del sistema,
> no del código.

> Sin `libasound2-dev` el motor de audio (`cpal`) no compila en Linux: falla en
> `pkg-config`/`alsa-sys`. También es un requisito del sistema.

### Windows

- **Rust** con el toolchain MSVC (`rustup default stable-msvc`).
- **Visual Studio Build Tools** con el workload «Desarrollo para el escritorio con C++».
- **WebView2 Runtime** (viene preinstalado en Windows 10/11 modernos; si no,
  instálalo desde la web de Microsoft).
- Node.js 18+.

## Instalación y uso

Desde `app/`:

```bash
npm install          # instala la CLI de Tauri (@tauri-apps/cli)
npm run tauri dev    # desarrollo: arranca Vite + ventana nativa
npm run tauri build  # build de producción (instaladores en src-tauri/target/release/bundle)
```

`npm run tauri dev` ejecuta `npm --prefix ../frontend run dev` y carga
`build.devUrl`. `npm run tauri build` ejecuta `npm --prefix ../frontend run build`
y empaqueta `frontend/dist`.

### Nota sobre el puerto de desarrollo

`frontend/vite.config.ts` escucha en el puerto **1420** (`strictPort: true`) y
`tauri.conf.json` define `build.devUrl` como `http://localhost:1420`, de modo que
`npm run tauri dev` conecta la ventana con Vite. Si cambias el puerto en Vite,
actualiza también `build.devUrl` para que coincidan.

### Nota sobre los tests

Los tests de la librería se ejecutan con `cargo test --lib`. `cargo test` sin
flags solo ejecuta el binario, porque el `crate-type` de `Cargo.toml` separa la
librería del ejecutable.

## Comandos Tauri expuestos al frontal

| Comando         | Firma (Rust)                                   | Descripción                         |
| --------------- | ---------------------------------------------- | ----------------------------------- |
| `load_settings` | `(app) -> Settings`                            | Lee los ajustes; si no existen, usa los valores por defecto. |
| `save_settings` | `(app, settings: Settings) -> Result<(), String>` | Persiste los ajustes en disco.   |
| `load_stems_dir` | `(app) -> String`                            | Carpeta local de stems del DAW.     |
| `save_stems_dir` | `(app, stems_dir) -> Result<(), String>`    | Persiste la carpeta local de stems. |
| `open_audio_dialog` | `(app) -> Option<String>`                 | Diálogo nativo de WAV/FLAC/MP3.     |
| `open_stems_dir_dialog` | `(app) -> Option<String>`             | Diálogo nativo de carpetas.         |
| `load_track` | `(engine, path) -> Result<TrackInfo, String>` | Decodifica y prepara la pista.      |
| `list_local_stem_groups` | `(stems_dir) -> Result<Vec<StemGroup>, String>` | Lista carpetas locales con audio (sin red). |
| `import_local_stem_group` | `(engine, stems_dir, group) -> Result<ImportResult, String>` | Lee un grupo del disco y lo mezcla (sin red). |
| `list_local_inputs` | `(app, input_dir, include?) -> Result<Vec<InputEntry>, String>` | Lista entradas locales (input y, si se pide, projects). Sin red. |
| `save_local_input` | `(input_dir, name, data) -> Result<InputEntry, String>` | Guarda un fichero de audio local. |
| `delete_local_input` | `(input_dir, name) -> Result<(), String>` | Borra un fichero de audio local. |
| `list_local_results` | `(stems_dir) -> Result<Vec<ResultsGroup>, String>` | Agrupa carpetas de stems como resultados. Sin red. |
| `list_local_stems` | `(stems_dir) -> Result<StemsResponse, String>` | `{ output, pitch }` desde el disco local. |
| `download_results_to_local` | `(base_url, token, song, stems_dir) -> Result<Vec<String>, String>` | Descarga a disco los resultados de una inferencia (única llamada de red, además de separar). |
| `play` / `pause` / `stop` | `(engine) -> Result<(), String>` / `()` | Control del transporte.        |
| `seek` | `(engine, seconds: f64)`                    | Salto de posición, clampeado.       |
| `transport_state` | `(engine) -> TransportState`            | Estado, posición y duración.        |

`Settings { server_url, server_token, mode, storage: LocalStorage }`, con las
carpetas (`input`, `stems`, `projects`, `exports`, `cache`, `models`, `logs`)
bajo `~/Onda` por defecto. El servidor solo se usa para inferencia: listar,
reproducir y borrar son siempre locales. Pendiente para una próxima pasada:
migrar el listado de **pitch** (`input_rubberband_dir` y subcarpetas de stems)
al disco local; mientras tanto, en la app nativa no se lista el servidor.

