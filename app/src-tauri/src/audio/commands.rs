//! Comandos IPC que expone el motor de audio a la UI.

use tauri::Manager;
use tauri::State;
use tauri_plugin_dialog::DialogExt;

use super::decoder;
use super::engine::{AudioEngine, ImportResult, Levels, TrackInfo, TransportState, MAX_TRACKS};
use super::stems::{self, StemGroups};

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

/// Carga y prepara un fichero de audio (sustituye al mezclador actual).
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

/// Lista los grupos de stems generados por Onda.
#[tauri::command]
pub async fn list_stem_groups(base_url: String, token: String) -> Result<StemGroups, String> {
    stems::list_stem_groups(&base_url, &token).await
}

/// Descarga y añade un grupo completo de stems al mezclador.
#[tauri::command]
pub async fn import_stem_group(
    app: tauri::AppHandle,
    engine: State<'_, AudioEngine>,
    base_url: String,
    token: String,
    group: String,
    files: Vec<String>,
) -> Result<ImportResult, String> {
    if files.is_empty() {
        return Err("El grupo seleccionado no tiene ficheros".to_string());
    }

    let app_data_dir = app
        .path()
        .app_data_dir()
        .map_err(|err| format!("No se pudo resolver el directorio de datos: {err}"))?;

    let paths = stems::download_group(&app_data_dir, &base_url, &token, &group, &files).await?;

    let target_rate = engine.ensure_stream().ok().map(|(rate, _)| rate);

    let limit = paths.len().min(MAX_TRACKS);
    let mut decoded = Vec::with_capacity(limit);
    for path in paths.iter().take(limit) {
        decoded.push(decoder::decode_file(path, target_rate)?);
    }

    // La importación de un grupo abre una sesión nueva en el mezclador.
    engine.clear_tracks();
    let tracks = engine.add_decoded(decoded);

    let warning = if files.len() > MAX_TRACKS {
        Some(format!(
            "Se importaron {} de {} stems (máximo {} por grupo).",
            tracks.len(),
            files.len(),
            MAX_TRACKS
        ))
    } else {
        None
    };

    Ok(ImportResult { tracks, warning })
}

/// Ajusta la ganancia de una pista en dB.
#[tauri::command]
pub fn set_track_gain(engine: State<'_, AudioEngine>, id: usize, db: f64) {
    engine.set_track_gain(id, db);
}

/// Ajusta el pan de una pista (-1.0 izquierda, 1.0 derecha).
#[tauri::command]
pub fn set_track_pan(engine: State<'_, AudioEngine>, id: usize, pan: f64) {
    engine.set_track_pan(id, pan);
}

/// Silencia o reactiva una pista.
#[tauri::command]
pub fn set_track_mute(engine: State<'_, AudioEngine>, id: usize, mute: bool) {
    engine.set_track_mute(id, mute);
}

/// Aísla o devuelve una pista al mezclador.
#[tauri::command]
pub fn set_track_solo(engine: State<'_, AudioEngine>, id: usize, solo: bool) {
    engine.set_track_solo(id, solo);
}

/// Ajusta la ganancia del bus master en dB.
#[tauri::command]
pub fn set_master_gain(engine: State<'_, AudioEngine>, db: f64) {
    engine.set_master_gain(db);
}

/// Niveles de los medidores (pistas + master + clipping).
#[tauri::command]
pub fn track_levels(engine: State<'_, AudioEngine>) -> Levels {
    engine.levels()
}

/// Vacía el mezclador.
#[tauri::command]
pub fn clear_tracks(engine: State<'_, AudioEngine>) {
    engine.clear_tracks();
}
