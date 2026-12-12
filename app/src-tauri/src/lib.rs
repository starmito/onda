mod audio;
mod local;

use serde::{Deserialize, Serialize};
use std::fs;
use std::path::{Path, PathBuf};
use tauri::Manager;

/// Carpetas locales de la aplicación de escritorio.
///
/// Todo es local: el servidor solo se usa para inferencia. Cada carpeta se
/// configura en **Ajustes → Almacenamiento** y persiste dentro de `Settings`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct LocalStorage {
    /// Carpeta raíz (`~/Onda`).
    #[serde(default)]
    pub root_dir: String,
    /// Entradas / cola de separación (`<raíz>/input`).
    #[serde(default)]
    pub input_dir: String,
    /// Resultados / grupos del DAW (`<raíz>/stems`).
    #[serde(default)]
    pub stems_dir: String,
    /// Subidas para cambio de tono (`<raíz>/input_rubberband`).
    #[serde(default)]
    pub input_rubberband_dir: String,
    /// Proyectos del DAW (`<raíz>/projects`).
    #[serde(default)]
    pub projects_dir: String,
    /// Exportaciones (`<raíz>/exports`).
    #[serde(default)]
    pub exports_dir: String,
    /// Caché (`<raíz>/cache`).
    #[serde(default)]
    pub cache_dir: String,
    /// Modelos (`<raíz>/models`).
    #[serde(default)]
    pub models_dir: String,
    /// Registros (`<raíz>/logs`).
    #[serde(default)]
    pub logs_dir: String,
}

impl LocalStorage {
    /// Construye la estructura completa a partir de una raíz.
    pub fn from_root(root: String) -> Self {
        let root_path = PathBuf::from(root.trim());
        let join = |sub: &str| root_path.join(sub).to_string_lossy().into_owned();
        Self {
            root_dir: root.trim().to_string(),
            input_dir: join("input"),
            stems_dir: join("stems"),
            input_rubberband_dir: join("input_rubberband"),
            projects_dir: join("projects"),
            exports_dir: join("exports"),
            cache_dir: join("cache"),
            models_dir: join("models"),
            logs_dir: join("logs"),
        }
    }
}

impl Default for LocalStorage {
    fn default() -> Self {
        Self::from_root(default_root_dir())
    }
}

/// Ajustes de conexión + almacenamiento local de la aplicación nativa.
///
/// Persisten en `app_data_dir()/onda-settings.json` y permiten que la UI Svelte
/// hable con un servidor Onda local o remoto sin recompilar el frontal.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Settings {
    pub server_url: String,
    pub server_token: String,
    pub mode: String,
    /// Carpetas locales de la app (entrada, stems, proyectos, etc.).
    pub storage: LocalStorage,
}

/// Compatibilidad con el JSON antiguo, que guardaba un `stems_dir` plano.
impl<'de> Deserialize<'de> for Settings {
    fn deserialize<D>(deserializer: D) -> Result<Self, D::Error>
    where
        D: serde::Deserializer<'de>,
    {
        #[derive(Deserialize)]
        struct Raw {
            #[serde(default)]
            server_url: Option<String>,
            #[serde(default)]
            server_token: Option<String>,
            #[serde(default)]
            mode: Option<String>,
            #[serde(default)]
            storage: Option<LocalStorage>,
            #[serde(default)]
            stems_dir: Option<String>,
        }

        let raw = Raw::deserialize(deserializer)?;
        let mut settings = Settings::default();

        if let Some(value) = raw.server_url {
            if !value.trim().is_empty() {
                settings.server_url = value;
            }
        }
        if let Some(value) = raw.server_token {
            settings.server_token = value;
        }
        if let Some(value) = raw.mode {
            if !value.trim().is_empty() {
                settings.mode = value;
            }
        }
        if let Some(storage) = raw.storage {
            settings.storage = storage;
        }
        // El `stems_dir` plano anterior -> `storage.stems_dir`.
        if let Some(legacy) = raw.stems_dir {
            if !legacy.trim().is_empty() {
                settings.storage.stems_dir = legacy;
            }
        }

        Ok(settings)
    }
}

/// URL de inferencia local por defecto según el perfil de compilación.
///
/// En desarrollo (`debug`) apunta al banco de pruebas (`:3001`) para no tocar
/// nunca el backend de producción. En release apunta al servidor de producto
/// de la misma máquina (`:3000`).
fn default_server_url() -> String {
    if cfg!(debug_assertions) {
        "http://127.0.0.1:3001".to_string()
    } else {
        "http://127.0.0.1:3000".to_string()
    }
}

fn home_dir() -> Option<PathBuf> {
    std::env::var_os("HOME")
        .or_else(|| std::env::var_os("USERPROFILE"))
        .map(PathBuf::from)
}

/// Carpeta raíz por defecto: `~/Onda` (`%USERPROFILE%\Onda` en Windows).
fn default_root_dir() -> String {
    match home_dir() {
        Some(home) => home.join("Onda").to_string_lossy().into_owned(),
        None => "Onda".to_string(),
    }
}

impl Default for Settings {
    fn default() -> Self {
        let mode = if cfg!(debug_assertions) {
            "server"
        } else {
            "local"
        };
        Self {
            server_url: default_server_url(),
            server_token: String::new(),
            mode: mode.to_string(),
            storage: LocalStorage::default(),
        }
    }
}

/// Rellena una ruta vacía con `<raíz>/<sub>`.
fn fill_if_empty(value: &mut String, root: &Path, sub: &str) {
    if value.trim().is_empty() {
        *value = root.join(sub).to_string_lossy().into_owned();
    }
}

/// Crea todas las carpetas locales si no existen.
fn ensure_storage_dirs(storage: &LocalStorage) -> Result<(), String> {
    let dirs = [
        &storage.root_dir,
        &storage.input_dir,
        &storage.stems_dir,
        &storage.input_rubberband_dir,
        &storage.projects_dir,
        &storage.exports_dir,
        &storage.cache_dir,
        &storage.models_dir,
        &storage.logs_dir,
    ];
    for path in dirs {
        if path.trim().is_empty() {
            return Err("Las carpetas locales no pueden estar vacías".to_string());
        }
        fs::create_dir_all(path.trim())
            .map_err(|err| format!("No se pudo crear «{path}»: {err}"))?;
    }
    Ok(())
}

/// Normaliza los ajustes antes de guardarlos o después de cargarlos.
///
/// - Un modo desconocido o vacío se convierte en `local`.
/// - En modo `local`, la URL y el token son fijos y no dependen de la UI.
/// - Las carpetas vacías se rellenan con sus valores por defecto bajo la raíz.
fn normalize_settings(mut settings: Settings) -> Settings {
    if settings.mode != "local" && settings.mode != "server" {
        settings.mode = "local".to_string();
    }
    if settings.mode == "local" {
        settings.server_url = default_server_url();
        settings.server_token = String::new();
    }
    if settings.mode == "server" && settings.server_url.trim().is_empty() {
        settings.server_url = default_server_url();
    }

    if settings.storage.root_dir.trim().is_empty() {
        settings.storage.root_dir = default_root_dir();
    }
    let root = PathBuf::from(settings.storage.root_dir.trim());
    fill_if_empty(&mut settings.storage.input_dir, &root, "input");
    fill_if_empty(&mut settings.storage.stems_dir, &root, "stems");
    fill_if_empty(
        &mut settings.storage.input_rubberband_dir,
        &root,
        "input_rubberband",
    );
    fill_if_empty(&mut settings.storage.projects_dir, &root, "projects");
    fill_if_empty(&mut settings.storage.exports_dir, &root, "exports");
    fill_if_empty(&mut settings.storage.cache_dir, &root, "cache");
    fill_if_empty(&mut settings.storage.models_dir, &root, "models");
    fill_if_empty(&mut settings.storage.logs_dir, &root, "logs");

    settings
}

fn settings_path(app: &tauri::AppHandle) -> Result<PathBuf, String> {
    let dir = app.path().app_data_dir().map_err(|e| e.to_string())?;
    fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    Ok(dir.join("onda-settings.json"))
}

fn read_settings(app: &tauri::AppHandle) -> Settings {
    let settings = match settings_path(app) {
        Ok(path) => match fs::read_to_string(path) {
            Ok(content) => serde_json::from_str(&content)
                .map(normalize_settings)
                .unwrap_or_default(),
            Err(_) => Settings::default(),
        },
        Err(_) => Settings::default(),
    };
    // Las carpetas se crean solas la primera vez. Si no se pueden crear, los
    // ajustes siguen siendo válidos y la UI mostrará el aviso.
    let _ = ensure_storage_dirs(&settings.storage);
    settings
}

fn write_settings(app: &tauri::AppHandle, settings: Settings) -> Result<(), String> {
    let settings = normalize_settings(settings);
    ensure_storage_dirs(&settings.storage)?;
    let path = settings_path(app)?;
    let content = serde_json::to_string_pretty(&settings).map_err(|e| e.to_string())?;
    fs::write(path, content).map_err(|e| e.to_string())
}

/// Lee los ajustes persistidos. Si el fichero no existe o no se puede leer,
/// devuelve los valores por defecto.
#[tauri::command]
fn load_settings(app: tauri::AppHandle) -> Settings {
    read_settings(&app)
}

/// Guarda los ajustes de inferencia (URL, token y modo).
///
/// **No** toca `storage`: se conserva el almacenamiento local ya configurado.
#[tauri::command]
fn save_settings(app: tauri::AppHandle, settings: Settings) -> Result<(), String> {
    let mut current = read_settings(&app);
    current.server_url = settings.server_url;
    current.server_token = settings.server_token;
    current.mode = settings.mode;
    write_settings(&app, current)
}

/// Devuelve las carpetas locales configuradas (sin tocar el servidor).
#[tauri::command]
fn load_local_storage(app: tauri::AppHandle) -> LocalStorage {
    read_settings(&app).storage
}

/// Cambia y persiste las carpetas locales.
///
/// **No** toca `server_url`, `server_token` ni `mode`.
#[tauri::command]
fn save_local_storage(app: tauri::AppHandle, storage: LocalStorage) -> Result<(), String> {
    let mut current = read_settings(&app);
    current.storage = storage;
    write_settings(&app, current)
}

/// Abre el diálogo nativo de carpetas y devuelve la elegida.
#[tauri::command]
async fn pick_folder(app: tauri::AppHandle, initial: String) -> Option<String> {
    use tauri_plugin_dialog::DialogExt;

    let mut builder = app.dialog().file();
    if !initial.trim().is_empty() {
        builder = builder.set_directory(initial.trim());
    }
    builder
        .blocking_pick_folder()
        .and_then(|path| path.into_path().ok())
        .map(|path| path.to_string_lossy().into_owned())
}

/// Uso local (ficheros y bytes) de las carpetas configuradas.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct FolderUsage {
    pub key: String,
    pub label: String,
    pub path: String,
    pub files: u64,
    pub bytes: u64,
}

fn collect_usage(path: &Path, files: &mut u64, bytes: &mut u64) {
    let entries = match fs::read_dir(path) {
        Ok(entries) => entries,
        Err(_) => return,
    };
    for entry in entries.flatten() {
        let entry_path = entry.path();
        let meta = match entry.metadata() {
            Ok(meta) => meta,
            Err(_) => continue,
        };
        if meta.is_dir() {
            collect_usage(&entry_path, files, bytes);
        } else if meta.is_file() {
            *files += 1;
            *bytes += meta.len();
        }
    }
}

/// Calcula el tamaño y nº de ficheros de cada carpeta local.
#[tauri::command]
fn local_storage_usage(app: tauri::AppHandle) -> Result<Vec<FolderUsage>, String> {
    let storage = read_settings(&app).storage;
    let folders = [
        ("input_dir", "Entradas", &storage.input_dir),
        ("stems_dir", "Resultados / stems", &storage.stems_dir),
        (
            "input_rubberband_dir",
            "Subidas de tono",
            &storage.input_rubberband_dir,
        ),
        ("projects_dir", "Proyectos", &storage.projects_dir),
        ("exports_dir", "Exportaciones", &storage.exports_dir),
        ("cache_dir", "Caché", &storage.cache_dir),
        ("models_dir", "Modelos", &storage.models_dir),
        ("logs_dir", "Registros", &storage.logs_dir),
    ];

    Ok(folders
        .into_iter()
        .map(|(key, label, path)| {
            let mut files = 0u64;
            let mut bytes = 0u64;
            collect_usage(Path::new(path.trim()), &mut files, &mut bytes);
            FolderUsage {
                key: key.to_string(),
                label: label.to_string(),
                path: path.clone(),
                files,
                bytes,
            }
        })
        .collect())
}

/// Lista los ficheros de audio locales de las carpetas configuradas.
///
/// No hace ninguna petición de red. `include` acepta `input` (por defecto),
/// `daw-data` o `all`; para `projects_dir` y `stems_dir` se usan las carpetas
/// configuradas en **Ajustes → Almacenamiento**.
#[tauri::command]
fn list_local_inputs(
    app: tauri::AppHandle,
    input_dir: String,
    include: Option<String>,
) -> Result<Vec<local::InputEntry>, String> {
    let storage = read_settings(&app).storage;
    local::list_local_inputs(
        &input_dir,
        &storage.projects_dir,
        &storage.stems_dir,
        include.as_deref(),
    )
}

/// Guarda un fichero de audio en la carpeta de entradas local.
#[tauri::command]
fn save_local_input(
    input_dir: String,
    name: String,
    data: Vec<u8>,
) -> Result<local::InputEntry, String> {
    local::save_local_input(&input_dir, &name, &data)
}

/// Borra un fichero de audio de la carpeta de entradas local.
#[tauri::command]
fn delete_local_input(input_dir: String, name: String) -> Result<(), String> {
    local::delete_local_input(&input_dir, &name)
}

/// Agrupa las carpetas con audio de `stems_dir` como resultados locales.
#[tauri::command]
fn list_local_results(stems_dir: String) -> Result<Vec<local::ResultsGroup>, String> {
    local::list_local_results(&stems_dir)
}

/// Devuelve `{ output: { grupo: [ficheros] }, pitch: [] }` desde el disco local.
#[tauri::command]
fn list_local_stems(stems_dir: String) -> Result<local::StemsResponse, String> {
    local::list_local_stems(&stems_dir)
}

/// Borra la carpeta completa de un grupo de stems (`stems_dir/<group>`).
#[tauri::command]
fn delete_local_group(stems_dir: String, group: String) -> Result<(), String> {
    local::delete_local_group(&stems_dir, &group)
}

/// Lista las subidas de tono locales (input_rubberband y grupos con subgrupos).
#[tauri::command]
fn list_local_pitch_uploads(
    input_rubberband_dir: String,
    stems_dir: String,
) -> Vec<local::PitchUpload> {
    local::list_local_pitch_uploads(&input_rubberband_dir, &stems_dir)
}

/// Lista los subgrupos de tono locales de una canción/grupo.
#[tauri::command]
fn list_local_pitch_subgroups(stems_dir: String, song: String) -> Vec<local::PitchSubgroup> {
    local::list_local_pitch_subgroups(&stems_dir, &song)
}

/// Borra una subida de tono de `input_rubberband`.
#[tauri::command]
fn delete_local_pitch_upload(input_rubberband_dir: String, name: String) -> Result<(), String> {
    local::delete_local_pitch_upload(&input_rubberband_dir, &name)
}

/// Borra un subgrupo de tono de una canción/grupo.
#[tauri::command]
fn delete_local_pitch_subgroup(stems_dir: String, song: String, pitch: i32) -> Result<(), String> {
    local::delete_local_pitch_subgroup(&stems_dir, &song, pitch)
}

/// Borra un stem concreto de un subgrupo de tono.
#[tauri::command]
fn delete_local_pitch_stem(
    stems_dir: String,
    song: String,
    pitch: i32,
    file: String,
) -> Result<(), String> {
    local::delete_local_pitch_stem(&stems_dir, &song, pitch, &file)
}

/// Borra un stem concreto de un grupo de resultados.
#[tauri::command]
fn delete_local_stem(stems_dir: String, song: String, file: String) -> Result<(), String> {
    local::delete_local_stem(&stems_dir, &song, &file)
}

/// Aplica el cambio de tono a todos los stems de un grupo (CPU, local).
#[tauri::command]
async fn pitch_local_group(
    stems_dir: String,
    song: String,
    pitch: i32,
) -> Result<Vec<String>, String> {
    tauri::async_runtime::spawn_blocking(move || local::pitch_local_group(&stems_dir, &song, pitch))
        .await
        .map_err(|err| format!("El cambio de tono falló: {err}"))?
}

/// Aplica el cambio de tono a un fichero suelto (CPU, local).
#[tauri::command]
async fn pitch_local_file(
    input_rubberband_dir: String,
    file: String,
    pitch: i32,
) -> Result<String, String> {
    tauri::async_runtime::spawn_blocking(move || {
        local::pitch_local_file(&input_rubberband_dir, &file, pitch)
    })
    .await
    .map_err(|err| format!("El cambio de tono falló: {err}"))?
}

/// Descarga los ficheros de un grupo desde el servidor a `stems_dir/song`.
///
/// **Solo** se llama tras una inferencia; nunca para listar o reproducir.
#[tauri::command]
async fn download_results_to_local(
    base_url: String,
    token: String,
    song: String,
    stems_dir: String,
) -> Result<Vec<String>, String> {
    local::download_results_to_local(&base_url, &token, &song, &stems_dir).await
}

pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_fs::init())
        .manage(audio::engine::AudioEngine::new())
        .invoke_handler(tauri::generate_handler![
            load_settings,
            save_settings,
            load_local_storage,
            save_local_storage,
            pick_folder,
            local_storage_usage,
            list_local_inputs,
            save_local_input,
            delete_local_input,
            list_local_results,
            list_local_stems,
            delete_local_group,
            list_local_pitch_uploads,
            list_local_pitch_subgroups,
            delete_local_pitch_upload,
            delete_local_pitch_subgroup,
            delete_local_pitch_stem,
            delete_local_stem,
            pitch_local_group,
            pitch_local_file,
            download_results_to_local,
            audio::commands::open_audio_dialog,
            audio::commands::load_track,
            audio::commands::play,
            audio::commands::pause,
            audio::commands::stop,
            audio::commands::seek,
            audio::commands::transport_state,
            audio::commands::list_local_stem_groups,
            audio::commands::import_local_stem_group,
            audio::commands::set_track_gain,
            audio::commands::set_track_pan,
            audio::commands::set_track_mute,
            audio::commands::set_track_solo,
            audio::commands::set_master_gain,
            audio::commands::track_levels,
            audio::commands::clear_tracks,
        ])
        .run(tauri::generate_context!())
        .expect("error al arrancar Onda");
}

#[cfg(test)]
mod tests {
    use super::{default_root_dir, default_server_url, normalize_settings, LocalStorage, Settings};

    fn sample_storage() -> LocalStorage {
        LocalStorage::from_root("/home/onda/Onda".to_string())
    }

    #[test]
    fn default_storage_lives_under_onda_home() {
        let storage = LocalStorage::default();
        let root = default_root_dir();

        assert_eq!(storage.root_dir, root);
        assert!(storage.root_dir.ends_with("Onda"));
        assert_eq!(storage.input_dir, format!("{root}/input"));
        assert_eq!(storage.stems_dir, format!("{root}/stems"));
        assert_eq!(
            storage.input_rubberband_dir,
            format!("{root}/input_rubberband")
        );
        assert_eq!(storage.projects_dir, format!("{root}/projects"));
        assert_eq!(storage.exports_dir, format!("{root}/exports"));
        assert_eq!(storage.cache_dir, format!("{root}/cache"));
        assert_eq!(storage.models_dir, format!("{root}/models"));
        assert_eq!(storage.logs_dir, format!("{root}/logs"));
    }

    #[test]
    fn settings_round_trip_keeps_storage() {
        let settings = Settings {
            server_url: "http://localhost:3000".to_string(),
            server_token: "token-secreto".to_string(),
            mode: "server".to_string(),
            storage: sample_storage(),
        };

        let json = serde_json::to_string(&settings).expect("serializa");
        let restored: Settings = serde_json::from_str(&json).expect("deserializa");

        assert_eq!(settings, restored);
        assert_eq!(restored.storage, sample_storage());
    }

    #[test]
    fn legacy_flat_stems_dir_loads_into_storage() {
        let restored: Settings = serde_json::from_str(
            r#"{"server_url":"http://127.0.0.1:3001","server_token":"","mode":"server","stems_dir":"/música/mis-stems"}"#,
        )
        .expect("deserializa ajustes antiguos");

        assert_eq!(restored.storage.stems_dir, "/música/mis-stems");
        // El resto de carpetas usa los valores por defecto.
        assert_eq!(
            restored.storage.input_dir,
            LocalStorage::default().input_dir
        );
    }

    #[test]
    fn normalize_fills_empty_paths_from_root() {
        let normalized = normalize_settings(Settings {
            server_url: default_server_url(),
            server_token: String::new(),
            mode: "server".to_string(),
            storage: LocalStorage {
                root_dir: "/tmp/Onda-test".to_string(),
                input_dir: "  ".to_string(),
                stems_dir: String::new(),
                input_rubberband_dir: String::new(),
                projects_dir: String::new(),
                exports_dir: String::new(),
                cache_dir: String::new(),
                models_dir: String::new(),
                logs_dir: String::new(),
            },
        });

        assert_eq!(normalized.storage.input_dir, "/tmp/Onda-test/input");
        assert_eq!(normalized.storage.stems_dir, "/tmp/Onda-test/stems");
        assert_eq!(
            normalized.storage.input_rubberband_dir,
            "/tmp/Onda-test/input_rubberband"
        );
        assert_eq!(normalized.storage.logs_dir, "/tmp/Onda-test/logs");
        assert!(!normalized.storage.stems_dir.trim().is_empty());
    }

    #[test]
    fn normalize_keeps_custom_paths() {
        let normalized = normalize_settings(Settings {
            server_url: default_server_url(),
            server_token: String::new(),
            mode: "server".to_string(),
            storage: LocalStorage {
                root_dir: "/home/onda/Onda".to_string(),
                input_dir: "/música/mis-stems".to_string(),
                stems_dir: "/música/mis-stems".to_string(),
                input_rubberband_dir: String::new(),
                projects_dir: String::new(),
                exports_dir: String::new(),
                cache_dir: String::new(),
                models_dir: String::new(),
                logs_dir: String::new(),
            },
        });

        assert_eq!(normalized.storage.stems_dir, "/música/mis-stems");
    }

    #[test]
    fn default_server_url_is_test_bench_in_debug() {
        assert_eq!(default_server_url(), "http://127.0.0.1:3001");
    }

    #[test]
    fn default_settings_use_server_mode_in_debug() {
        let settings = Settings::default();
        assert_eq!(settings.server_url, default_server_url());
        assert_eq!(settings.server_url, "http://127.0.0.1:3001");
        assert_eq!(settings.server_token, "");
        assert_eq!(settings.mode, "server");
        assert_eq!(settings.storage, LocalStorage::default());
    }

    #[test]
    fn saving_local_forces_url_and_token() {
        let normalized = normalize_settings(Settings {
            server_url: "http://192.168.1.87:3000".to_string(),
            server_token: "token-secreto".to_string(),
            mode: "local".to_string(),
            storage: sample_storage(),
        });

        assert_eq!(normalized.mode, "local");
        assert_eq!(normalized.server_url, default_server_url());
        assert_eq!(normalized.server_token, "");
    }

    #[test]
    fn invalid_mode_falls_back_to_local() {
        let normalized = normalize_settings(Settings {
            server_url: "http://192.168.1.87:3000".to_string(),
            server_token: "token-secreto".to_string(),
            mode: "banana".to_string(),
            storage: sample_storage(),
        });

        assert_eq!(normalized.mode, "local");
        assert_eq!(normalized.server_url, default_server_url());
        assert_eq!(normalized.server_token, "");
    }

    #[test]
    fn server_mode_keeps_url_and_token() {
        let normalized = normalize_settings(Settings {
            server_url: "http://192.168.1.87:3000".to_string(),
            server_token: "token-secreto".to_string(),
            mode: "server".to_string(),
            storage: sample_storage(),
        });

        assert_eq!(normalized.mode, "server");
        assert_eq!(normalized.server_url, "http://192.168.1.87:3000");
        assert_eq!(normalized.server_token, "token-secreto");
    }
}
