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
        delete_local_input, list_local_inputs, list_local_results, list_local_stems,
        save_local_input,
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
}
