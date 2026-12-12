mod audio;

use serde::{Deserialize, Serialize};
use std::fs;
use std::path::PathBuf;
use tauri::Manager;

/// Ajustes de conexión de la aplicación nativa.
///
/// Persisten en `app_data_dir()/onda-settings.json` y permiten que la UI Svelte
/// hable con un servidor Onda local o remoto sin recompilar el frontal.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Settings {
    pub server_url: String,
    pub server_token: String,
    pub mode: String,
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
        }
    }
}

/// Normaliza los ajustes antes de guardarlos o después de cargarlos.
///
/// - Un modo desconocido o vacío se convierte en `local`.
/// - En modo `local`, la URL y el token son fijos y no dependen de la UI.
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
    settings
}

fn settings_path(app: &tauri::AppHandle) -> Result<PathBuf, String> {
    let dir = app.path().app_data_dir().map_err(|e| e.to_string())?;
    fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    Ok(dir.join("onda-settings.json"))
}

/// Lee los ajustes persistidos. Si el fichero no existe o no se puede leer,
/// devuelve los valores por defecto.
#[tauri::command]
fn load_settings(app: tauri::AppHandle) -> Settings {
    let path = match settings_path(&app) {
        Ok(path) => path,
        Err(_) => return Settings::default(),
    };
    match fs::read_to_string(path) {
        Ok(content) => serde_json::from_str(&content)
            .map(normalize_settings)
            .unwrap_or_default(),
        Err(_) => Settings::default(),
    }
}

/// Guarda los ajustes en el directorio de datos de la aplicación.
#[tauri::command]
fn save_settings(app: tauri::AppHandle, settings: Settings) -> Result<(), String> {
    let path = settings_path(&app)?;
    let settings = normalize_settings(settings);
    let content = serde_json::to_string_pretty(&settings).map_err(|e| e.to_string())?;
    fs::write(path, content).map_err(|e| e.to_string())
}

pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .manage(audio::engine::AudioEngine::new())
        .invoke_handler(tauri::generate_handler![
            load_settings,
            save_settings,
            audio::commands::open_audio_dialog,
            audio::commands::load_track,
            audio::commands::play,
            audio::commands::pause,
            audio::commands::stop,
            audio::commands::seek,
            audio::commands::transport_state,
            audio::commands::list_stem_groups,
            audio::commands::import_stem_group,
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
    use super::{default_server_url, normalize_settings, Settings};

    #[test]
    fn settings_round_trip() {
        let settings = Settings {
            server_url: "http://localhost:3000".to_string(),
            server_token: "token-secreto".to_string(),
            mode: "server".to_string(),
        };

        let json = serde_json::to_string(&settings).expect("serializa");
        let restored: Settings = serde_json::from_str(&json).expect("deserializa");

        assert_eq!(settings, restored);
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
    }

    #[test]
    fn saving_local_forces_url_and_token() {
        let normalized = normalize_settings(Settings {
            server_url: "http://192.168.1.87:3000".to_string(),
            server_token: "token-secreto".to_string(),
            mode: "local".to_string(),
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
        });

        assert_eq!(normalized.mode, "server");
        assert_eq!(normalized.server_url, "http://192.168.1.87:3000");
        assert_eq!(normalized.server_token, "token-secreto");
    }
}
