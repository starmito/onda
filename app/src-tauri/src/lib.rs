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

impl Default for Settings {
    fn default() -> Self {
        Self {
            server_url: "http://192.168.1.87:3000".to_string(),
            server_token: String::new(),
            mode: "server".to_string(),
        }
    }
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
        Ok(content) => serde_json::from_str(&content).unwrap_or_default(),
        Err(_) => Settings::default(),
    }
}

/// Guarda los ajustes en el directorio de datos de la aplicación.
#[tauri::command]
fn save_settings(app: tauri::AppHandle, settings: Settings) -> Result<(), String> {
    let path = settings_path(&app)?;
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
    use super::Settings;

    #[test]
    fn settings_round_trip() {
        let settings = Settings {
            server_url: "http://localhost:3000".to_string(),
            server_token: "token-secreto".to_string(),
            mode: "local".to_string(),
        };

        let json = serde_json::to_string(&settings).expect("serializa");
        let restored: Settings = serde_json::from_str(&json).expect("deserializa");

        assert_eq!(settings, restored);
    }

    #[test]
    fn default_settings_are_sane() {
        let settings = Settings::default();
        assert_eq!(settings.server_url, "http://192.168.1.87:3000");
        assert_eq!(settings.server_token, "");
        assert_eq!(settings.mode, "server");
    }
}
