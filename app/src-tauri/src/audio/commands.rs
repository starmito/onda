//! Comandos IPC que expone el motor de audio a la UI.

use tauri::State;
use tauri_plugin_dialog::DialogExt;

use super::engine::{AudioEngine, TrackInfo, TransportState};

/// Abre el diálogo nativo para elegir un WAV, FLAC o MP3.
#[tauri::command]
pub async fn open_audio_dialog(app: tauri::AppHandle) -> Option<String> {
    let file = app
        .dialog()
        .file()
        .add_filter("Audio", &["wav", "flac", "mp3"])
        .blocking_pick_file();

    file.and_then(|path| path.into_path().ok())
        .map(|path| path.to_string_lossy().into_owned())
}

/// Carga y prepara un fichero de audio.
#[tauri::command]
pub fn load_track(engine: State<'_, AudioEngine>, path: String) -> Result<TrackInfo, String> {
    engine.load(&path)
}

/// Arranca o reanuda la reproducción.
#[tauri::command]
pub fn play(engine: State<'_, AudioEngine>) -> Result<(), String> {
    engine.play()
}

/// Pausa la reproducción conservando la posición.
#[tauri::command]
pub fn pause(engine: State<'_, AudioEngine>) {
    engine.pause();
}

/// Detiene la reproducción y vuelve al inicio.
#[tauri::command]
pub fn stop(engine: State<'_, AudioEngine>) {
    engine.stop();
}

/// Salta a una posición en segundos.
#[tauri::command]
pub fn seek(engine: State<'_, AudioEngine>, seconds: f64) {
    engine.seek(seconds);
}

/// Estado actual del transporte.
#[tauri::command]
pub fn transport_state(engine: State<'_, AudioEngine>) -> TransportState {
    engine.transport()
}
