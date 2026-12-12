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

/// URL de inferencia local. Se usa como valor fijo del modo local y como
/// relleno cuando el modo servidor no trae URL.
const LOCAL_URL: &str = "http://127.0.0.1:3000";

impl Default for Settings {
    fn default() -> Self {
        Self {
            server_url: LOCAL_URL.to_string(),
            server_token: String::new(),
            mode: "local".to_string(),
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
        settings.server_url = LOCAL_URL.to_string();
        settings.server_token = String::new();
    }
    if settings.mode == "server" && settings.server_url.trim().is_empty() {
        settings.server_url = LOCAL_URL.to_string();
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
        .invoke_handler(tauri::generate_handler![load_settings, save_settings])
        .run(tauri::generate_context!())
        .expect("error al arrancar Onda");
}

#[cfg(test)]
mod tests {
    use super::{normalize_settings, Settings, LOCAL_URL};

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
    fn default_settings_are_local() {
        let settings = Settings::default();
        assert_eq!(settings.server_url, LOCAL_URL);
        assert_eq!(settings.server_token, "");
        assert_eq!(settings.mode, "local");
    }

    #[test]
    fn saving_local_forces_url_and_token() {
        let normalized = normalize_settings(Settings {
            server_url: "http://192.168.1.87:3000".to_string(),
            server_token: "token-secreto".to_string(),
            mode: "local".to_string(),
        });

        assert_eq!(normalized.mode, "local");
        assert_eq!(normalized.server_url, LOCAL_URL);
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
        assert_eq!(normalized.server_url, LOCAL_URL);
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
