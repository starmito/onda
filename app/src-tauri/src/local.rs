//! Almacenamiento **local** de entradas y resultados de la app nativa.
//!
//! Regla de la app de escritorio: las listas, altas, borrados y reproducción
//! son locales. El servidor se usa **solo** para inferencia (separar stems) y,
//! tras ella, para descargar el resultado a la carpeta local.
//!
//! Aquí no se llama a la API para listar: solo se recorre el sistema de
//! archivos. La única función que habla con la red es
//! [`download_results_to_local`], y se invoca únicamente tras una inferencia.

use std::collections::BTreeMap;
use std::fs;
use std::path::{Component, Path, PathBuf};

use serde::{Deserialize, Serialize};
use ssstretch::Stretch;

use crate::audio::decoder::decode_file;
use crate::audio::stems::{list_local_stem_groups, AUDIO_EXTENSIONS};

/// Una entrada de audio lista para la cola / el DAW.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct InputEntry {
    /// Nombre del fichero (sin ruta).
    pub name: String,
    /// Ruta **absoluta local** del fichero.
    pub path: String,
    /// Origen lógico: `input` o `daw-data`.
    pub source: String,
    /// Canción a la que pertenece (nombre sin extensión).
    #[serde(skip_serializing_if = "Option::is_none")]
    pub song: Option<String>,
    /// `true` si ya existe un grupo de stems para esta entrada.
    pub processed: bool,
}

/// Un fichero de un grupo de resultados.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ResultFile {
    pub name: String,
    /// Ruta **absoluta local** del fichero.
    pub path: String,
}

/// Un grupo de resultados (carpeta con audio) del disco local.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ResultsGroup {
    pub song: String,
    pub files: Vec<ResultFile>,
}

/// Entrada de stems con pitch (compatibilidad con la UI; vacío por ahora).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct PitchStemEntry {
    pub song: String,
    pub pitch: String,
    pub stem: String,
}

/// Respuesta compatible con `ExportPage` / `DAWPage`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct StemsResponse {
    pub output: BTreeMap<String, Vec<String>>,
    pub pitch: Vec<PitchStemEntry>,
}

/// Un subgrupo de tono con sus ficheros en disco.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct PitchSubgroup {
    pub pitch: i32,
    pub files: Vec<ResultFile>,
}

/// Una subida de tono (fichero suelto o grupo con subgrupos).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct PitchUpload {
    pub name: String,
    /// Ruta **absoluta local**.
    pub path: String,
    pub subgroups: Vec<PitchSubgroup>,
}

/// ¿La ruta tiene una extensión de audio conocida?
fn is_audio_path(path: &Path) -> bool {
    path.extension()
        .and_then(|extension| extension.to_str())
        .map(|extension| {
            AUDIO_EXTENSIONS
                .iter()
                .any(|allowed| extension.eq_ignore_ascii_case(allowed))
        })
        .unwrap_or(false)
}

/// Nombre de canción: el nombre del fichero sin su extensión.
fn song_from_name(name: &str) -> String {
    Path::new(name)
        .file_stem()
        .map(|stem| stem.to_string_lossy().into_owned())
        .unwrap_or_else(|| name.to_string())
}

/// Valida un nombre de fichero: sin rutas ni separadores, no vacío.
fn safe_file_name(name: &str) -> Result<&str, String> {
    let trimmed = name.trim();
    if trimmed.is_empty() {
        return Err("El nombre del fichero no puede estar vacío".to_string());
    }
    let path = Path::new(trimmed);
    let mut components = path.components();
    matches!(components.next(), Some(Component::Normal(_)))
        .then_some(())
        .filter(|_| components.next().is_none() && path.file_name().is_some())
        .ok_or_else(|| "El nombre del fichero no es una ruta válida".to_string())?;
    Ok(trimmed)
}

/// Valida una ruta relativa segura (sin `..`, raíz ni prefijos).
fn safe_relative_dir(name: &str) -> Result<PathBuf, String> {
    let mut relative = PathBuf::new();
    for component in Path::new(name).components() {
        match component {
            Component::Normal(part) => relative.push(part),
            _ => return Err("La ruta del grupo no es válida".to_string()),
        }
    }
    if relative.as_os_str().is_empty() {
        return Err("La ruta del grupo no es válida".to_string());
    }
    Ok(relative)
}

/// Sufijo de tono (`+2`, `-1`…) de un nombre de carpeta `*_pitch±N`.
fn parse_pitch_suffix(name: &str) -> Option<i32> {
    let idx = name.rfind("_pitch")?;
    let suffix = &name[idx + "_pitch".len()..];
    if suffix.is_empty() {
        return None;
    }
    suffix.parse::<i32>().ok()
}

/// Nombre de carpeta de un subgrupo de tono para `song`.
fn pitch_dir_name(song: &str, pitch: i32) -> String {
    let base = Path::new(song)
        .file_name()
        .and_then(|name| name.to_str())
        .unwrap_or(song);
    format!("{base}_pitch{pitch:+}")
}

/// Valida que el tono sea distinto de cero y razonable (±24 semitonos).
fn validate_pitch(pitch: i32) -> Result<(), String> {
    if pitch == 0 {
        return Err("El cambio de tono no puede ser 0 semitonos".to_string());
    }
    if !(-24..=24).contains(&pitch) {
        return Err("El cambio de tono debe estar entre -24 y +24 semitonos".to_string());
    }
    Ok(())
}

/// Recoge los ficheros de audio de una carpeta, ordenados por nombre.
fn collect_audio_files(dir: &Path) -> Vec<ResultFile> {
    let Ok(entries) = fs::read_dir(dir) else {
        return Vec::new();
    };
    let mut files = Vec::new();
    for entry in entries.flatten() {
        let Ok(file_type) = entry.file_type() else {
            continue;
        };
        if !file_type.is_file() {
            continue;
        }
        let path = entry.path();
        if !is_audio_path(&path) {
            continue;
        }
        let Some(name) = path.file_name().and_then(|name| name.to_str()) else {
            continue;
        };
        files.push(ResultFile {
            name: name.to_string(),
            path: path.to_string_lossy().into_owned(),
        });
    }
    files.sort_by(|a, b| a.name.cmp(&b.name));
    files
}

/// Ruta relativa de `dir` respecto a `base` con separador `/`.
fn relative_dir_name(base: &Path, dir: &Path) -> Option<String> {
    let relative = dir.strip_prefix(base).ok()?;
    let parts: Vec<String> = relative
        .components()
        .filter_map(|component| match component {
            Component::Normal(part) => Some(part.to_string_lossy().into_owned()),
            _ => None,
        })
        .collect();
    if parts.is_empty() {
        None
    } else {
        Some(parts.join("/"))
    }
}

/// Añade las entradas de `input_dir` a la lista.
fn collect_input_entries(input_dir: &str, stems_dir: &str, out: &mut Vec<InputEntry>) {
    let base = Path::new(input_dir.trim());
    if base.as_os_str().is_empty() {
        return;
    }
    let Ok(entries) = fs::read_dir(base) else {
        return;
    };

    for entry in entries.flatten() {
        let Ok(file_type) = entry.file_type() else {
            continue;
        };
        if !file_type.is_file() {
            continue;
        }
        let path = entry.path();
        if !is_audio_path(&path) {
            continue;
        }
        let Some(name) = path.file_name().and_then(|name| name.to_str()) else {
            continue;
        };
        let song = song_from_name(name);
        let processed =
            !stems_dir.trim().is_empty() && Path::new(stems_dir.trim()).join(&song).is_dir();
        out.push(InputEntry {
            name: name.to_string(),
            path: path.to_string_lossy().into_owned(),
            source: "input".to_string(),
            song: Some(song),
            processed,
        });
    }
}

/// Recorre `projects_dir` y añade sus ficheros de audio.
fn collect_project_entries(projects_dir: &str, out: &mut Vec<InputEntry>) {
    let base = Path::new(projects_dir.trim());
    if base.as_os_str().is_empty() || !base.is_dir() {
        return;
    }
    collect_project_entries_at(base, base, out);
}

fn collect_project_entries_at(base: &Path, dir: &Path, out: &mut Vec<InputEntry>) {
    let Ok(entries) = fs::read_dir(dir) else {
        return;
    };

    let mut subdirs = Vec::new();
    for entry in entries.flatten() {
        let Ok(file_type) = entry.file_type() else {
            continue;
        };
        if file_type.is_symlink() {
            continue;
        }
        let path = entry.path();
        if file_type.is_dir() {
            subdirs.push(path);
        } else if file_type.is_file() && is_audio_path(&path) {
            let Some(name) = path.file_name().and_then(|name| name.to_str()) else {
                continue;
            };
            let relative = path.strip_prefix(base).unwrap_or(&path);
            let components: Vec<String> = relative
                .components()
                .filter_map(|component| match component {
                    Component::Normal(part) => Some(part.to_string_lossy().into_owned()),
                    _ => None,
                })
                .collect();
            let song = components
                .first()
                .map(|song| song_from_name(song))
                .unwrap_or_else(|| song_from_name(name));
            let processed = components
                .iter()
                .any(|part| part.eq_ignore_ascii_case("edits"));
            out.push(InputEntry {
                name: name.to_string(),
                path: path.to_string_lossy().into_owned(),
                source: "daw-data".to_string(),
                song: Some(song),
                processed,
            });
        }
    }

    subdirs.sort();
    for subdir in subdirs {
        collect_project_entries_at(base, &subdir, out);
    }
}

/// Lista los ficheros de audio locales de las carpetas configuradas.
///
/// `include` acepta `input` (por defecto), `daw-data` o `all`. Las entradas de
/// `input_dir` llevan su grupo en `stems_dir` marcado como `processed`.
pub fn list_local_inputs(
    input_dir: &str,
    projects_dir: &str,
    stems_dir: &str,
    include: Option<&str>,
) -> Result<Vec<InputEntry>, String> {
    let include = include.unwrap_or("input");
    let include_input = include == "input" || include == "all";
    let include_daw = include == "daw-data" || include == "all";

    let mut entries = Vec::new();
    if include_input {
        collect_input_entries(input_dir, stems_dir, &mut entries);
    }
    if include_daw {
        collect_project_entries(projects_dir, &mut entries);
    }

    // Originales primero; después por nombre para una lista estable.
    entries.sort_by(|a, b| {
        a.processed
            .cmp(&b.processed)
            .then_with(|| a.name.cmp(&b.name))
    });
    Ok(entries)
}

/// Guarda un fichero de audio en `input_dir` (sobrescribe si ya existe).
pub fn save_local_input(input_dir: &str, name: &str, data: &[u8]) -> Result<InputEntry, String> {
    let dir = input_dir.trim();
    if dir.is_empty() {
        return Err("No hay una carpeta de entradas configurada".to_string());
    }
    let name = safe_file_name(name)?;
    if !is_audio_path(Path::new(name)) {
        return Err("El fichero no tiene una extensión de audio válida".to_string());
    }

    fs::create_dir_all(dir).map_err(|err| format!("No se pudo crear «{dir}»: {err}"))?;
    let path = Path::new(dir).join(name);
    fs::write(&path, data)
        .map_err(|err| format!("No se pudo escribir «{}»: {err}", path.display()))?;

    Ok(InputEntry {
        name: name.to_string(),
        path: path.to_string_lossy().into_owned(),
        source: "input".to_string(),
        song: Some(song_from_name(name)),
        processed: false,
    })
}

/// Borra un fichero de audio de `input_dir`.
pub fn delete_local_input(input_dir: &str, name: &str) -> Result<(), String> {
    let dir = input_dir.trim();
    if dir.is_empty() {
        return Err("No hay una carpeta de entradas configurada".to_string());
    }
    let name = safe_file_name(name)?;
    let path = Path::new(dir).join(name);
    if !path.is_file() {
        return Err(format!("El fichero «{name}» no existe"));
    }
    fs::remove_file(&path).map_err(|err| format!("No se pudo borrar «{name}»: {err}"))
}

/// Agrupa las carpetas con audio de `stems_dir` como resultados.
pub fn list_local_results(stems_dir: &str) -> Result<Vec<ResultsGroup>, String> {
    let trimmed = stems_dir.trim();
    if trimmed.is_empty() {
        return Ok(Vec::new());
    }
    let base = Path::new(trimmed);

    let groups = list_local_stem_groups(trimmed)?;
    let mut results = Vec::with_capacity(groups.len());
    for group in groups {
        let group_dir = base.join(Path::new(&group.name));
        let files = group
            .files
            .into_iter()
            .map(|name| {
                let path = group_dir.join(&name);
                ResultFile {
                    name,
                    path: path.to_string_lossy().into_owned(),
                }
            })
            .collect();
        results.push(ResultsGroup {
            song: group.name,
            files,
        });
    }
    Ok(results)
}

/// Devuelve `{ output: { grupo: [ficheros] }, pitch: [] }`.
pub fn list_local_stems(stems_dir: &str) -> Result<StemsResponse, String> {
    let groups = if stems_dir.trim().is_empty() {
        Vec::new()
    } else {
        list_local_stem_groups(stems_dir.trim())?
    };

    let mut output = BTreeMap::new();
    for group in groups {
        output.insert(group.name, group.files);
    }
    Ok(StemsResponse {
        output,
        pitch: Vec::new(),
    })
}

/// Borra la carpeta completa de un grupo dentro de `stems_dir`.
pub fn delete_local_group(stems_dir: &str, group: &str) -> Result<(), String> {
    let base = Path::new(stems_dir.trim());
    if base.as_os_str().is_empty() {
        return Err("No hay una carpeta de stems configurada".to_string());
    }
    let relative = safe_relative_dir(group)?;
    let dir = base.join(&relative);

    let metadata = fs::symlink_metadata(&dir)
        .map_err(|_| format!("El grupo «{group}» no existe en la carpeta de stems"))?;
    if metadata.file_type().is_symlink() || !metadata.is_dir() {
        return Err(format!(
            "El grupo «{group}» no existe en la carpeta de stems"
        ));
    }

    fs::remove_dir_all(&dir).map_err(|err| format!("No se pudo borrar «{group}»: {err}"))
}

/// Borra un stem concreto de un grupo de resultados (`stems_dir/<song>/<file>`).
pub fn delete_local_stem(stems_dir: &str, song: &str, file: &str) -> Result<(), String> {
    let base = Path::new(stems_dir.trim());
    if base.as_os_str().is_empty() {
        return Err("No hay una carpeta de stems configurada".to_string());
    }
    let song_rel = safe_relative_dir(song)?;
    let name = safe_file_name(file)?;
    let path = base.join(song_rel).join(name);
    if !path.is_file() {
        return Err(format!("El fichero «{name}» no existe"));
    }
    fs::remove_file(&path).map_err(|err| format!("No se pudo borrar «{name}»: {err}"))
}

/// Carpeta de un subgrupo de tono (`<song>/<song>_pitch±N` o `<song>/pitch/<n>`).
fn pitch_subgroup_dir(stems_dir: &str, song: &str, pitch: i32) -> Result<Option<PathBuf>, String> {
    let base = Path::new(stems_dir.trim());
    if base.as_os_str().is_empty() {
        return Ok(None);
    }
    let song_rel = safe_relative_dir(song)?;
    let song_dir = base.join(song_rel);

    let direct = song_dir.join(pitch_dir_name(song, pitch));
    if direct.is_dir() {
        return Ok(Some(direct));
    }
    let nested = song_dir.join("pitch").join(pitch.to_string());
    if nested.is_dir() {
        return Ok(Some(nested));
    }
    Ok(None)
}

/// Lista los subgrupos de tono locales de una canción/grupo.
pub fn list_local_pitch_subgroups(stems_dir: &str, song: &str) -> Vec<PitchSubgroup> {
    let Ok(relative) = safe_relative_dir(song) else {
        return Vec::new();
    };
    let base = Path::new(stems_dir.trim());
    if base.as_os_str().is_empty() {
        return Vec::new();
    }
    let song_dir = base.join(relative);
    if !song_dir.is_dir() {
        return Vec::new();
    }

    let mut subgroups: Vec<PitchSubgroup> = Vec::new();
    if let Ok(entries) = fs::read_dir(&song_dir) {
        for entry in entries.flatten() {
            let Ok(file_type) = entry.file_type() else {
                continue;
            };
            if !file_type.is_dir() {
                continue;
            }
            let Some(name) = entry.file_name().to_str().map(str::to_string) else {
                continue;
            };
            let Some(pitch) = parse_pitch_suffix(&name) else {
                continue;
            };
            let files = collect_audio_files(&entry.path());
            if !files.is_empty() {
                subgroups.push(PitchSubgroup { pitch, files });
            }
        }
    }

    let pitch_root = song_dir.join("pitch");
    if let Ok(entries) = fs::read_dir(&pitch_root) {
        for entry in entries.flatten() {
            let Ok(file_type) = entry.file_type() else {
                continue;
            };
            if !file_type.is_dir() {
                continue;
            }
            let Some(name) = entry.file_name().to_str().map(str::to_string) else {
                continue;
            };
            let Ok(pitch) = name.parse::<i32>() else {
                continue;
            };
            let files = collect_audio_files(&entry.path());
            if !files.is_empty() && !subgroups.iter().any(|group| group.pitch == pitch) {
                subgroups.push(PitchSubgroup { pitch, files });
            }
        }
    }

    subgroups.sort_by_key(|group| group.pitch);
    subgroups
}

/// Subgrupos de tono de un fichero de `input_rubberband` (`<base>_pitch±N`).
fn upload_pitch_subgroups(input_dir: &Path, base_name: &str) -> Vec<PitchSubgroup> {
    let Ok(entries) = fs::read_dir(input_dir) else {
        return Vec::new();
    };
    let mut subgroups = Vec::new();
    for entry in entries.flatten() {
        let Ok(file_type) = entry.file_type() else {
            continue;
        };
        if !file_type.is_dir() {
            continue;
        }
        let Some(name) = entry.file_name().to_str().map(str::to_string) else {
            continue;
        };
        let Some(pitch) = parse_pitch_suffix(&name) else {
            continue;
        };
        let expected = format!("{base_name}_pitch");
        if !name.starts_with(&expected) {
            continue;
        }
        let files = collect_audio_files(&entry.path());
        if !files.is_empty() {
            subgroups.push(PitchSubgroup { pitch, files });
        }
    }
    subgroups.sort_by_key(|group| group.pitch);
    subgroups
}

/// Recorre `stems_dir` y anota las carpetas padre de subgrupos `*_pitch±N`.
fn collect_pitch_groups(base: &Path, dir: &Path, out: &mut BTreeMap<String, PathBuf>) {
    let Ok(entries) = fs::read_dir(dir) else {
        return;
    };
    let mut subdirs = Vec::new();
    for entry in entries.flatten() {
        let Ok(file_type) = entry.file_type() else {
            continue;
        };
        if !file_type.is_dir() || file_type.is_symlink() {
            continue;
        }
        let path = entry.path();
        let name = entry.file_name();
        let Some(name) = name.to_str() else {
            continue;
        };
        if parse_pitch_suffix(name).is_some() {
            if let Some(relative) = relative_dir_name(base, dir) {
                out.entry(relative).or_insert_with(|| dir.to_path_buf());
            }
            continue;
        }
        subdirs.push(path);
    }
    subdirs.sort();
    for subdir in subdirs {
        collect_pitch_groups(base, &subdir, out);
    }
}

/// Lista las subidas de tono locales: ficheros de `input_rubberband_dir` y
/// grupos de `stems_dir` que tengan subcarpetas de tono.
pub fn list_local_pitch_uploads(input_rubberband_dir: &str, stems_dir: &str) -> Vec<PitchUpload> {
    let mut uploads = Vec::new();

    let input = Path::new(input_rubberband_dir.trim());
    if !input.as_os_str().is_empty() {
        if let Ok(entries) = fs::read_dir(input) {
            for entry in entries.flatten() {
                let Ok(file_type) = entry.file_type() else {
                    continue;
                };
                if !file_type.is_file() {
                    continue;
                }
                let path = entry.path();
                if !is_audio_path(&path) {
                    continue;
                }
                let Some(name) = path.file_name().and_then(|name| name.to_str()) else {
                    continue;
                };
                let base_name = song_from_name(name);
                uploads.push(PitchUpload {
                    name: name.to_string(),
                    path: path.to_string_lossy().into_owned(),
                    subgroups: upload_pitch_subgroups(input, &base_name),
                });
            }
        }
    }

    let stems = Path::new(stems_dir.trim());
    if !stems.as_os_str().is_empty() && stems.is_dir() {
        let mut groups = BTreeMap::new();
        collect_pitch_groups(stems, stems, &mut groups);
        for (name, path) in groups {
            let subgroups = list_local_pitch_subgroups(stems_dir, &name);
            if subgroups.is_empty() {
                continue;
            }
            uploads.push(PitchUpload {
                name,
                path: path.to_string_lossy().into_owned(),
                subgroups,
            });
        }
    }

    uploads.sort_by(|a, b| a.name.cmp(&b.name));
    uploads
}

/// Borra una subida de tono de `input_rubberband`.
pub fn delete_local_pitch_upload(input_rubberband_dir: &str, name: &str) -> Result<(), String> {
    let dir = input_rubberband_dir.trim();
    if dir.is_empty() {
        return Err("No hay una carpeta de subidas de tono configurada".to_string());
    }
    let name = safe_file_name(name)?;
    let path = Path::new(dir).join(name);
    if !path.is_file() {
        return Err(format!("El fichero «{name}» no existe"));
    }
    fs::remove_file(&path).map_err(|err| format!("No se pudo borrar «{name}»: {err}"))
}

/// Borra un subgrupo de tono completo.
pub fn delete_local_pitch_subgroup(stems_dir: &str, song: &str, pitch: i32) -> Result<(), String> {
    validate_pitch(pitch)?;
    let dir = pitch_subgroup_dir(stems_dir, song, pitch)?
        .ok_or_else(|| format!("El subgrupo de tono {pitch:+} de «{song}» no existe"))?;
    fs::remove_dir_all(&dir).map_err(|err| format!("No se pudo borrar el subgrupo de tono: {err}"))
}

/// Borra un stem concreto de un subgrupo de tono.
pub fn delete_local_pitch_stem(
    stems_dir: &str,
    song: &str,
    pitch: i32,
    file: &str,
) -> Result<(), String> {
    validate_pitch(pitch)?;
    let name = safe_file_name(file)?;
    let dir = pitch_subgroup_dir(stems_dir, song, pitch)?
        .ok_or_else(|| format!("El subgrupo de tono {pitch:+} de «{song}» no existe"))?;
    let path = dir.join(name);
    if !path.is_file() {
        return Err(format!("El fichero «{name}» no existe"));
    }
    fs::remove_file(&path).map_err(|err| format!("No se pudo borrar «{name}»: {err}"))
}

/// Aplica un cambio de tono a `samples` (intercalado) con Signalsmith Stretch.
///
/// Replica el procesado «exacto» de la biblioteca: pre-roll, compensación de
/// latencia y volcado final, de modo que la duración se conserva y no se pierde
/// el final del audio.
fn shift_samples(samples: &[f32], sample_rate: u32, channels: u16, pitch: i32) -> Vec<f32> {
    let channel_count = channels.max(1) as usize;
    let frames = samples.len() / channel_count;
    if frames == 0 {
        return Vec::new();
    }

    let mut planar: Vec<Vec<f32>> = vec![vec![0.0f32; frames]; channel_count];
    for (frame_index, frame) in samples.chunks_exact(channel_count).enumerate() {
        for (channel, value) in frame.iter().enumerate() {
            planar[channel][frame_index] = *value;
        }
    }

    let mut stretch = Stretch::new();
    stretch.preset_default(channel_count as i32, sample_rate as f32);
    stretch.set_transpose_semitones(pitch as f32, None);

    let input_latency = stretch.input_latency().max(0) as usize;
    let output_latency = stretch.output_latency().max(0) as usize;
    if frames < output_latency * 2 {
        return samples.to_vec();
    }

    // Pre-roll con el centro del audio de entrada.
    let seek_len = input_latency.min(frames);
    if seek_len > 0 {
        let seek_inputs: Vec<Vec<f32>> = planar
            .iter()
            .map(|channel| channel[..seek_len].to_vec())
            .collect();
        stretch.seek_vec(&seek_inputs, seek_len as i32, 1.0);
    }

    // Entrada rellenada con ceros desde el centro, como en `exact`.
    let mut padded: Vec<Vec<f32>> = vec![vec![0.0f32; frames]; channel_count];
    for channel in 0..channel_count {
        for index in 0..frames {
            let source = input_latency + index;
            if source < frames {
                padded[channel][index] = planar[channel][source];
            }
        }
    }

    let mut output: Vec<Vec<f32>> = vec![vec![0.0f32; frames]; channel_count];
    stretch.process_vec(&padded, frames as i32, &mut output, frames as i32);

    // Pliega el primer tramo sobre sí mismo y desplaza la latencia de salida.
    let fold = (frames - output_latency).min(output_latency);
    for channel in 0..channel_count {
        for index in 0..fold {
            output[channel][index + output_latency] -= output[channel][output_latency - 1 - index];
        }
        for index in 0..frames - output_latency {
            output[channel][index] = output[channel][index + output_latency];
        }
    }

    // Volcado final en la cola del buffer.
    if output_latency > 0 {
        let mut flushed: Vec<Vec<f32>> = vec![vec![0.0f32; output_latency]; channel_count];
        stretch.flush_vec(&mut flushed, output_latency as i32);
        let offset = frames - output_latency;
        for channel in 0..channel_count {
            for index in 0..output_latency {
                output[channel][offset + index] = flushed[channel][index];
            }
        }
    }

    let mut interleaved = vec![0.0f32; frames * channel_count];
    for frame_index in 0..frames {
        for channel in 0..channel_count {
            interleaved[frame_index * channel_count + channel] = output[channel][frame_index];
        }
    }
    interleaved
}

/// Escribe muestras `f32` intercaladas como WAV de 32 bits float.
fn write_wav_f32(
    path: &Path,
    samples: &[f32],
    sample_rate: u32,
    channels: u16,
) -> Result<(), String> {
    let spec = hound::WavSpec {
        channels,
        sample_rate,
        bits_per_sample: 32,
        sample_format: hound::SampleFormat::Float,
    };
    let mut writer = hound::WavWriter::create(path, spec)
        .map_err(|err| format!("No se pudo crear «{}»: {err}", path.display()))?;
    for sample in samples {
        writer
            .write_sample(*sample)
            .map_err(|err| format!("No se pudo escribir «{}»: {err}", path.display()))?;
    }
    writer
        .finalize()
        .map_err(|err| format!("No se pudo cerrar «{}»: {err}", path.display()))
}

/// Aplica el cambio de tono a un fichero y lo escribe en `output`.
fn pitch_file_to_wav(input: &Path, output: &Path, pitch: i32) -> Result<(), String> {
    let decoded = decode_file(input, None)?;
    let shifted = shift_samples(
        &decoded.samples,
        decoded.sample_rate,
        decoded.channels,
        pitch,
    );
    write_wav_f32(output, &shifted, decoded.sample_rate, decoded.channels)
}

/// Aplica el cambio de tono a todos los stems del grupo y guarda el subgrupo.
pub fn pitch_local_group(stems_dir: &str, song: &str, pitch: i32) -> Result<Vec<String>, String> {
    validate_pitch(pitch)?;
    let base = Path::new(stems_dir.trim());
    if base.as_os_str().is_empty() {
        return Err("No hay una carpeta de stems configurada".to_string());
    }
    let song_rel = safe_relative_dir(song)?;
    let song_dir = base.join(&song_rel);
    if !song_dir.is_dir() {
        return Err(format!(
            "El grupo «{song}» no existe en la carpeta de stems"
        ));
    }

    let out_dir = song_dir.join(pitch_dir_name(song, pitch));
    fs::create_dir_all(&out_dir)
        .map_err(|err| format!("No se pudo crear «{}»: {err}", out_dir.display()))?;

    let entries = fs::read_dir(&song_dir)
        .map_err(|err| format!("No se pudo leer «{}»: {err}", song_dir.display()))?;

    let suffix = format!("_pitch{pitch:+}");
    let mut written = Vec::new();
    for entry in entries.flatten() {
        let Ok(file_type) = entry.file_type() else {
            continue;
        };
        if !file_type.is_file() {
            continue;
        }
        let input_path = entry.path();
        if !is_audio_path(&input_path) {
            continue;
        }
        let Some(name) = input_path.file_name().and_then(|name| name.to_str()) else {
            continue;
        };

        let output_path = if name.to_lowercase().contains("drums") {
            let destination = out_dir.join(name);
            fs::copy(&input_path, &destination)
                .map_err(|err| format!("No se pudo copiar el stem de batería «{name}»: {err}"))?;
            destination
        } else {
            let stem = song_from_name(name);
            let destination = out_dir.join(format!("{stem}{suffix}.wav"));
            pitch_file_to_wav(&input_path, &destination, pitch)?;
            destination
        };
        written.push(output_path.to_string_lossy().into_owned());
    }

    if written.is_empty() {
        return Err(format!(
            "El grupo «{song}» no contiene ficheros de audio para cambiar de tono"
        ));
    }

    written.sort();
    Ok(written)
}

/// Aplica el cambio de tono a un fichero suelto de `input_rubberband`.
pub fn pitch_local_file(
    input_rubberband_dir: &str,
    file: &str,
    pitch: i32,
) -> Result<String, String> {
    validate_pitch(pitch)?;
    let dir = input_rubberband_dir.trim();
    if dir.is_empty() {
        return Err("No hay una carpeta de subidas de tono configurada".to_string());
    }
    let name = safe_file_name(file)?;
    let input_path = Path::new(dir).join(name);
    if !input_path.is_file() {
        return Err(format!("El fichero «{name}» no existe"));
    }

    let base_name = song_from_name(name);
    let suffix = format!("_pitch{pitch:+}");
    let out_dir = Path::new(dir).join(format!("{base_name}{suffix}"));
    fs::create_dir_all(&out_dir)
        .map_err(|err| format!("No se pudo crear «{}»: {err}", out_dir.display()))?;
    let output_path = out_dir.join(format!("{base_name}{suffix}.wav"));
    pitch_file_to_wav(&input_path, &output_path, pitch)?;

    Ok(output_path.to_string_lossy().into_owned())
}

/// Codifica un segmento de ruta para usarlo en una URL.
fn encode_segment(value: &str) -> String {
    let mut out = String::with_capacity(value.len());
    for byte in value.bytes() {
        match byte {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => {
                out.push(byte as char)
            }
            _ => out.push_str(&format!("%{byte:02X}")),
        }
    }
    out
}

fn url_segments(relative: &Path) -> String {
    relative
        .components()
        .filter_map(|component| match component {
            Component::Normal(part) => Some(encode_segment(&part.to_string_lossy())),
            _ => None,
        })
        .collect::<Vec<_>>()
        .join("/")
}

fn auth_get(client: &reqwest::Client, url: &str, token: &str) -> reqwest::RequestBuilder {
    let request = client.get(url);
    if token.trim().is_empty() {
        request
    } else {
        request.bearer_auth(token.trim())
    }
}

/// Descarga los ficheros del grupo `song` desde el servidor a `stems_dir/song`.
///
/// **Solo** se llama después de una inferencia. Nunca se usa para listar o
/// reproducir. Devuelve las rutas absolutas escritas en disco.
pub async fn download_results_to_local(
    base_url: &str,
    token: &str,
    song: &str,
    stems_dir: &str,
) -> Result<Vec<String>, String> {
    let base = base_url.trim().trim_end_matches('/');
    if base.is_empty() {
        return Err("No hay un servidor configurado para descargar resultados".to_string());
    }
    let dir = stems_dir.trim();
    if dir.is_empty() {
        return Err("No hay una carpeta de resultados configurada".to_string());
    }
    let song_rel = safe_relative_dir(song)?;

    let client = reqwest::Client::builder()
        .build()
        .map_err(|err| format!("No se pudo crear el cliente HTTP: {err}"))?;

    let results_url = format!("{base}/api/results");
    let response = auth_get(&client, &results_url, token)
        .send()
        .await
        .map_err(|err| format!("No se pudo consultar el servidor: {err}"))?;
    if !response.status().is_success() {
        return Err(format!(
            "El servidor respondió {} al listar resultados",
            response.status()
        ));
    }
    let body = response
        .bytes()
        .await
        .map_err(|err| format!("No se pudo leer la respuesta del servidor: {err}"))?;
    let groups: Vec<ResultsGroup> = serde_json::from_slice(&body)
        .map_err(|err| format!("Respuesta de resultados inválida: {err}"))?;

    let group = groups
        .into_iter()
        .find(|group| group.song == song)
        .ok_or_else(|| format!("El servidor no tiene resultados para «{song}»"))?;

    let destination = Path::new(dir).join(&song_rel);
    fs::create_dir_all(&destination)
        .map_err(|err| format!("No se pudo crear «{}»: {err}", destination.display()))?;

    let song_url = url_segments(&song_rel);
    let mut written = Vec::with_capacity(group.files.len());
    for file in group.files {
        let name = safe_file_name(&file.name)?;
        let file_url = format!("{base}/api/files/{song_url}/{}", encode_segment(name));
        let response = auth_get(&client, &file_url, token)
            .send()
            .await
            .map_err(|err| format!("No se pudo descargar «{name}»: {err}"))?;
        if !response.status().is_success() {
            return Err(format!(
                "El servidor respondió {} al descargar «{name}»",
                response.status()
            ));
        }
        let data = response
            .bytes()
            .await
            .map_err(|err| format!("No se pudo leer «{name}»: {err}"))?;

        let out_path = destination.join(name);
        fs::write(&out_path, &data)
            .map_err(|err| format!("No se pudo escribir «{}»: {err}", out_path.display()))?;
        written.push(out_path.to_string_lossy().into_owned());
    }

    Ok(written)
}

#[cfg(test)]
mod tests {
    use super::{
        delete_local_group, delete_local_input, delete_local_pitch_stem,
        delete_local_pitch_subgroup, delete_local_pitch_upload, list_local_inputs,
        list_local_pitch_subgroups, list_local_pitch_uploads, list_local_results, list_local_stems,
        pitch_local_file, pitch_local_group, save_local_input,
    };
    use std::fs;
    use std::path::PathBuf;

    /// Crea un árbol temporal dentro del target de Cargo (nunca `/tmp`).
    fn temp_dir(label: &str) -> PathBuf {
        let unique = format!(
            "onda-local-{label}-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .expect("reloj")
                .as_nanos()
        );
        let base = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
            .join("target")
            .join("test-data")
            .join(unique);
        fs::create_dir_all(&base).expect("crea carpeta temporal");
        base
    }

    fn touch(path: &PathBuf, bytes: &[u8]) {
        if let Some(parent) = path.parent() {
            fs::create_dir_all(parent).expect("crea padres");
        }
        fs::write(path, bytes).expect("escribe fichero");
    }

    #[test]
    fn lists_local_inputs_with_names_and_paths() {
        let base = temp_dir("inputs");
        let input = base.join("input");
        let stems = base.join("stems");
        fs::create_dir_all(&input).unwrap();
        touch(&input.join("BURRITO SABANERO-con coros (0).flac"), b"audio");
        touch(&input.join("otra.flac"), b"audio");
        touch(&input.join("notas.txt"), b"texto");
        fs::create_dir_all(stems.join("otra")).unwrap();

        let entries = list_local_inputs(
            input.to_str().unwrap(),
            base.join("projects").to_str().unwrap(),
            stems.to_str().unwrap(),
            Some("input"),
        )
        .expect("lista entradas");

        let names: Vec<&str> = entries.iter().map(|entry| entry.name.as_str()).collect();
        assert_eq!(
            names,
            vec!["BURRITO SABANERO-con coros (0).flac", "otra.flac"]
        );
        assert!(entries
            .iter()
            .all(|entry| PathBuf::from(&entry.path).is_absolute()));
        assert!(entries.iter().all(|entry| entry.source == "input"));

        let processed = entries
            .iter()
            .find(|entry| entry.name == "otra.flac")
            .expect("otra");
        assert!(processed.processed, "otra.flac tiene grupo en stems");
        let not_processed = entries
            .iter()
            .find(|entry| entry.name.starts_with("BURRITO"))
            .expect("burrito");
        assert!(!not_processed.processed);

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn list_local_inputs_includes_projects_when_asked() {
        let base = temp_dir("projects");
        let input = base.join("input");
        let projects = base.join("projects");
        fs::create_dir_all(&input).unwrap();
        touch(
            &projects.join("cancion").join("original").join("voz.wav"),
            b"a",
        );
        touch(
            &projects.join("cancion").join("edits").join("voz_corte.wav"),
            b"a",
        );

        let entries = list_local_inputs(
            input.to_str().unwrap(),
            projects.to_str().unwrap(),
            "",
            Some("all"),
        )
        .expect("lista entradas");

        assert_eq!(entries.len(), 2);
        assert!(entries.iter().all(|entry| entry.source == "daw-data"));
        let cortada = entries
            .iter()
            .find(|entry| entry.name == "voz_corte.wav")
            .expect("edit");
        assert!(cortada.processed);
        assert_eq!(cortada.song.as_deref(), Some("cancion"));

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn save_and_delete_local_input_round_trip() {
        let base = temp_dir("save");
        let input = base.join("input");

        let entry = save_local_input(input.to_str().unwrap(), "nueva.wav", b"datos")
            .expect("guarda entrada");
        assert_eq!(entry.name, "nueva.wav");
        assert_eq!(fs::read(&entry.path).unwrap(), b"datos");

        // Sobrescribir no duplica.
        save_local_input(input.to_str().unwrap(), "nueva.wav", b"otros").expect("sobrescribe");
        assert_eq!(fs::read(&entry.path).unwrap(), b"otros");
        assert_eq!(fs::read_dir(&input).unwrap().count(), 1);

        delete_local_input(input.to_str().unwrap(), "nueva.wav").expect("borra");
        assert!(!PathBuf::from(&entry.path).exists());
        assert!(delete_local_input(input.to_str().unwrap(), "nueva.wav").is_err());

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn save_local_input_rejects_bad_names() {
        let base = temp_dir("badnames");
        let input = base.join("input");

        assert!(save_local_input(input.to_str().unwrap(), "../fuera.wav", b"x").is_err());
        assert!(save_local_input(input.to_str().unwrap(), "", b"x").is_err());
        assert!(save_local_input(input.to_str().unwrap(), "sin_extension", b"x").is_err());

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn lists_local_results_grouped_by_folder() {
        let base = temp_dir("results");
        let stems = base.join("stems");
        touch(&stems.join("cancion").join("vocals.wav"), b"a");
        touch(&stems.join("cancion").join("drums.wav"), b"a");
        touch(
            &stems.join("OJOS NEGROS(+1)").join("+1").join("bass.flac"),
            b"a",
        );

        let groups = list_local_results(stems.to_str().unwrap()).expect("lista resultados");

        assert_eq!(groups.len(), 2);
        let cancion = groups
            .iter()
            .find(|group| group.song == "cancion")
            .expect("cancion");
        assert_eq!(cancion.files.len(), 2);
        assert!(cancion
            .files
            .iter()
            .all(|file| PathBuf::from(&file.path).is_absolute()));
        let nested = groups
            .iter()
            .find(|group| group.song == "OJOS NEGROS(+1)/+1")
            .expect("subgrupo");
        assert_eq!(nested.files[0].name, "bass.flac");

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn list_local_stems_returns_output_and_empty_pitch() {
        let base = temp_dir("stems");
        let stems = base.join("stems");
        touch(&stems.join("cancion").join("vocals.wav"), b"a");
        touch(&stems.join("cancion").join("drums.wav"), b"a");

        let response = list_local_stems(stems.to_str().unwrap()).expect("lista stems");

        assert_eq!(
            response.output.get("cancion").cloned().unwrap_or_default(),
            vec!["drums.wav".to_string(), "vocals.wav".to_string()]
        );
        assert!(response.pitch.is_empty());

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn delete_local_group_removes_the_folder_and_rejects_escape() {
        let base = temp_dir("delete-group");
        let stems = base.join("stems");
        touch(&stems.join("cancion").join("vocals.wav"), b"a");
        touch(&stems.join("cancion").join("drums.wav"), b"a");

        delete_local_group(stems.to_str().unwrap(), "cancion").expect("borra grupo");
        assert!(!stems.join("cancion").exists());
        assert!(delete_local_group(stems.to_str().unwrap(), "cancion").is_err());

        assert!(delete_local_group(stems.to_str().unwrap(), "../fuera").is_err());
        assert!(delete_local_group(stems.to_str().unwrap(), "/etc").is_err());

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn lists_local_pitch_subgroups_from_folder_names() {
        let base = temp_dir("pitch-subgroups");
        let stems = base.join("stems");
        touch(
            &stems
                .join("cancion")
                .join("cancion_pitch+2")
                .join("vocals_pitch+2.wav"),
            b"a",
        );
        touch(
            &stems
                .join("cancion")
                .join("cancion_pitch-1")
                .join("drums.wav"),
            b"a",
        );
        touch(&stems.join("cancion").join("vocals.wav"), b"a");

        let subgroups = list_local_pitch_subgroups(stems.to_str().unwrap(), "cancion");
        assert_eq!(subgroups.len(), 2);
        assert_eq!(subgroups[0].pitch, -1);
        assert_eq!(subgroups[0].files[0].name, "drums.wav");
        assert_eq!(subgroups[1].pitch, 2);
        assert!(PathBuf::from(&subgroups[1].files[0].path).is_absolute());

        assert!(list_local_pitch_subgroups(stems.to_str().unwrap(), "otra").is_empty());

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn lists_local_pitch_uploads_from_input_and_groups() {
        let base = temp_dir("pitch-uploads");
        let input = base.join("input_rubberband");
        let stems = base.join("stems");
        touch(&input.join("tema.wav"), b"a");
        touch(&input.join("tema_pitch-1").join("tema_pitch-1.wav"), b"a");
        touch(
            &stems
                .join("grupo")
                .join("grupo_pitch+3")
                .join("voz_pitch+3.wav"),
            b"a",
        );
        touch(&stems.join("grupo").join("voz.wav"), b"a");

        let uploads = list_local_pitch_uploads(input.to_str().unwrap(), stems.to_str().unwrap());
        assert_eq!(uploads.len(), 2);

        let tema = uploads
            .iter()
            .find(|upload| upload.name == "tema.wav")
            .expect("subida");
        assert_eq!(tema.subgroups.len(), 1);
        assert_eq!(tema.subgroups[0].pitch, -1);

        let grupo = uploads
            .iter()
            .find(|upload| upload.name == "grupo")
            .expect("grupo con pitch");
        assert_eq!(grupo.subgroups[0].pitch, 3);
        assert!(PathBuf::from(&grupo.path).is_absolute());

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn deletes_pitch_uploads_subgroups_and_stems() {
        let base = temp_dir("pitch-delete");
        let input = base.join("input_rubberband");
        let stems = base.join("stems");
        touch(&input.join("tema.wav"), b"a");
        touch(
            &stems
                .join("cancion")
                .join("cancion_pitch+1")
                .join("vocals.wav"),
            b"a",
        );
        touch(
            &stems
                .join("cancion")
                .join("cancion_pitch+2")
                .join("vocals.wav"),
            b"a",
        );

        delete_local_pitch_upload(input.to_str().unwrap(), "tema.wav").expect("borra subida");
        assert!(!input.join("tema.wav").exists());
        assert!(delete_local_pitch_upload(input.to_str().unwrap(), "tema.wav").is_err());

        delete_local_pitch_stem(stems.to_str().unwrap(), "cancion", 1, "vocals.wav")
            .expect("borra stem");
        assert!(!stems
            .join("cancion")
            .join("cancion_pitch+1")
            .join("vocals.wav")
            .exists());

        delete_local_pitch_subgroup(stems.to_str().unwrap(), "cancion", 2).expect("borra subgrupo");
        assert!(!stems.join("cancion").join("cancion_pitch+2").exists());

        assert!(
            delete_local_pitch_stem(stems.to_str().unwrap(), "cancion", 2, "vocals.wav").is_err()
        );
        assert!(
            delete_local_pitch_stem(stems.to_str().unwrap(), "cancion", 1, "../fuera.wav").is_err()
        );

        fs::remove_dir_all(&base).ok();
    }

    fn write_sine_wav(path: &PathBuf, sample_rate: u32, frames: usize) {
        if let Some(parent) = path.parent() {
            fs::create_dir_all(parent).expect("crea padres");
        }
        let spec = hound::WavSpec {
            channels: 2,
            sample_rate,
            bits_per_sample: 32,
            sample_format: hound::SampleFormat::Float,
        };
        let mut writer = hound::WavWriter::create(path, spec).expect("crea wav");
        for frame in 0..frames {
            let value = ((frame as f32 / sample_rate as f32) * 440.0 * std::f32::consts::TAU).sin();
            writer.write_sample(value).expect("muestra L");
            writer.write_sample(value).expect("muestra R");
        }
        writer.finalize().expect("cierra wav");
    }

    #[test]
    fn pitch_local_file_shift_writes_an_audio_wav() {
        let base = temp_dir("pitch-shift");
        let input = base.join("input_rubberband");
        fs::create_dir_all(&input).unwrap();

        let sample_rate = 44_100;
        write_sine_wav(&input.join("tema.wav"), sample_rate, 44_100 / 2);

        let output = pitch_local_file(input.to_str().unwrap(), "tema.wav", 2).expect("pitch");
        let output_path = PathBuf::from(&output);
        assert!(output_path.is_file());
        assert!(output.contains("tema_pitch+2"));

        let mut reader = hound::WavReader::open(&output_path).expect("lee wav");
        assert_eq!(reader.spec().sample_rate, sample_rate);
        let energy: f32 = reader
            .samples::<f32>()
            .filter_map(Result::ok)
            .map(|sample| sample * sample)
            .sum();
        assert!(energy > 0.0, "el WAV de salida debe tener señal");

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn pitch_local_group_writes_subgroup_and_copies_drums() {
        let base = temp_dir("pitch-group");
        let stems = base.join("stems");
        let song = stems.join("cancion");
        write_sine_wav(&song.join("vocals.wav"), 44_100, 44_100 / 2);
        write_sine_wav(&song.join("drums.wav"), 44_100, 44_100 / 2);

        let written = pitch_local_group(stems.to_str().unwrap(), "cancion", 1).expect("pitch");
        assert_eq!(written.len(), 2);
        let out_dir = song.join("cancion_pitch+1");
        assert!(out_dir.join("vocals_pitch+1.wav").is_file());
        assert!(out_dir.join("drums.wav").is_file());

        let subgroups = list_local_pitch_subgroups(stems.to_str().unwrap(), "cancion");
        assert_eq!(subgroups.len(), 1);
        assert_eq!(subgroups[0].pitch, 1);
        assert_eq!(subgroups[0].files.len(), 2);

        fs::remove_dir_all(&base).ok();
    }
}
