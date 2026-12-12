//! Listado e importación de grupos de stems generados por Onda.
//!
//! Habla con la API del servidor (`/api/daw/stems` y la descarga de ficheros)
//! y deja los ficheros en `app_data_dir()/imports/<grupo>/`. La decodificación
//! y el alta de pistas vive en el motor; aquí solo se hace la parte de red.

use std::collections::BTreeMap;
use std::fs;
use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};
use serde_json::Value;

/// Grupos de stems listos para importar.
///
/// - `output`: grupo (canción) → ficheros de stems.
/// - `pitch`: subgrupo de tono → ficheros (clave tipo `canción (pitch +1)`).
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct StemGroups {
    pub output: BTreeMap<String, Vec<String>>,
    pub pitch: BTreeMap<String, Vec<String>>,
}

fn client() -> reqwest::Client {
    reqwest::Client::new()
}

fn with_auth(builder: reqwest::RequestBuilder, token: &str) -> reqwest::RequestBuilder {
    if token.is_empty() {
        builder
    } else {
        builder.header("Authorization", format!("Bearer {token}"))
    }
}

fn encode_segment(segment: &str) -> String {
    let mut out = String::with_capacity(segment.len());
    for byte in segment.bytes() {
        let keep = byte.is_ascii_alphanumeric() || matches!(byte, b'-' | b'_' | b'.' | b'~');
        if keep {
            out.push(byte as char);
        } else {
            out.push_str(&format!("%{byte:02X}"));
        }
    }
    out
}

fn normalize_base(base_url: &str) -> String {
    base_url.trim_end_matches('/').to_string()
}

fn collect_files(value: &Value, into: &mut BTreeMap<String, Vec<String>>) {
    let Some(object) = value.as_object() else {
        return;
    };
    for (group, files) in object {
        let Some(list) = files.as_array() else {
            continue;
        };
        let names: Vec<String> = list
            .iter()
            .filter_map(|item| item.as_str().map(|s| s.to_string()))
            .collect();
        if !names.is_empty() {
            into.insert(group.clone(), names);
        }
    }
}

/// Convierte el JSON del backend en grupos normalizados.
///
/// El backend devuelve `output` como objeto y `pitch` como lista de entradas
/// (`song`, `pitch`, `stem`). Se aceptan también `pitch` como objeto para no
/// romper si el contrato cambia a la forma «nombre → ficheros».
fn parse_groups(value: &Value) -> StemGroups {
    let mut groups = StemGroups::default();

    if let Some(output) = value.get("output") {
        collect_files(output, &mut groups.output);
    }

    match value.get("pitch") {
        Some(Value::Object(_)) => {
            if let Some(pitch) = value.get("pitch") {
                collect_files(pitch, &mut groups.pitch);
            }
        }
        Some(Value::Array(entries)) => {
            for entry in entries {
                let song = entry.get("song").and_then(|v| v.as_str());
                let pitch = entry.get("pitch").and_then(|v| v.as_str());
                let stem = entry.get("stem").and_then(|v| v.as_str());
                if let (Some(song), Some(pitch), Some(stem)) = (song, pitch, stem) {
                    let key = format!("{song} (pitch {pitch})");
                    groups.pitch.entry(key).or_default().push(stem.to_string());
                }
            }
            for files in groups.pitch.values_mut() {
                files.sort();
                files.dedup();
            }
        }
        _ => {}
    }

    groups
}

/// Consulta `GET /api/daw/stems` y devuelve los grupos disponibles.
pub async fn list_stem_groups(base_url: &str, token: &str) -> Result<StemGroups, String> {
    let url = format!("{}/api/daw/stems", normalize_base(base_url));
    let response = with_auth(client().get(&url), token)
        .send()
        .await
        .map_err(|err| format!("No se pudo consultar los grupos de stems: {err}"))?;

    if !response.status().is_success() {
        return Err(format!(
            "El servidor respondió {} al listar los stems",
            response.status()
        ));
    }

    let body = response
        .text()
        .await
        .map_err(|err| format!("Respuesta de stems no válida: {err}"))?;
    let value: Value = serde_json::from_str(&body)
        .map_err(|err| format!("Respuesta de stems no válida: {err}"))?;

    Ok(parse_groups(&value))
}

/// Limpia el nombre del grupo para usarlo como directorio seguro.
fn safe_dir(name: &str) -> String {
    let cleaned: String = name
        .chars()
        .map(|c| {
            if c.is_ascii_alphanumeric() || matches!(c, ' ' | '-' | '_' | '(' | ')' | '+' | '.') {
                c
            } else {
                '_'
            }
        })
        .collect();
    let cleaned = cleaned.trim().to_string();
    if cleaned.is_empty() || cleaned == "." || cleaned == ".." {
        "grupo".to_string()
    } else {
        cleaned
    }
}

fn file_name(file: &str) -> String {
    Path::new(file)
        .file_name()
        .and_then(|name| name.to_str())
        .unwrap_or("stem.wav")
        .to_string()
}

/// Divide `canción (pitch +1)` en `("canción", "+1")`.
fn split_pitch_group(group: &str) -> Option<(&str, &str)> {
    let marker = " (pitch ";
    let index = group.rfind(marker)?;
    if !group.ends_with(')') {
        return None;
    }
    let song = &group[..index];
    let pitch = &group[index + marker.len()..group.len() - 1];
    if song.is_empty() || pitch.is_empty() {
        None
    } else {
        Some((song, pitch))
    }
}

fn file_url(base: &str, group: &str, file: &str) -> String {
    let encoded_file = encode_segment(file);
    if let Some((song, pitch)) = split_pitch_group(group) {
        format!(
            "{base}/api/pitch/files/{}/{}/{}",
            encode_segment(song),
            encode_segment(pitch),
            encoded_file
        )
    } else {
        format!(
            "{base}/api/files/{}/{}",
            encode_segment(group),
            encoded_file
        )
    }
}

/// Descarga cada fichero del grupo a `app_data_dir/imports/<grupo>/`.
///
/// Devuelve las rutas descargadas en el mismo orden que `files`.
pub async fn download_group(
    app_data_dir: &Path,
    base_url: &str,
    token: &str,
    group: &str,
    files: &[String],
) -> Result<Vec<PathBuf>, String> {
    if files.is_empty() {
        return Err("El grupo seleccionado no tiene ficheros".to_string());
    }

    let base = normalize_base(base_url);
    let dir = app_data_dir.join("imports").join(safe_dir(group));
    fs::create_dir_all(&dir)
        .map_err(|err| format!("No se pudo crear «{}»: {err}", dir.display()))?;

    let http = client();
    let mut paths = Vec::with_capacity(files.len());

    for file in files {
        let url = file_url(&base, group, file);
        let response = with_auth(http.get(&url), token)
            .send()
            .await
            .map_err(|err| format!("No se pudo descargar «{file}»: {err}"))?;

        if !response.status().is_success() {
            return Err(format!(
                "El servidor respondió {} al descargar «{file}»",
                response.status()
            ));
        }

        let bytes = response
            .bytes()
            .await
            .map_err(|err| format!("No se pudo leer «{file}»: {err}"))?;
        let dest = dir.join(file_name(file));
        fs::write(&dest, &bytes)
            .map_err(|err| format!("No se pudo guardar «{}»: {err}", dest.display()))?;
        paths.push(dest);
    }

    Ok(paths)
}

#[cfg(test)]
mod tests {
    use super::{parse_groups, safe_dir, split_pitch_group};
    use serde_json::json;

    #[test]
    fn parses_output_and_pitch_array() {
        let value = json!({
            "output": {
                "OJOS NEGROS(+1)": ["bass.wav", "drums.wav", "piano.wav"]
            },
            "pitch": [
                {"song": "OJOS NEGROS(+1)", "pitch": "+2", "stem": "bass.wav"},
                {"song": "OJOS NEGROS(+1)", "pitch": "+2", "stem": "drums.wav"}
            ]
        });

        let groups = parse_groups(&value);
        assert_eq!(groups.output["OJOS NEGROS(+1)"].len(), 3);
        let pitch = &groups.pitch["OJOS NEGROS(+1) (pitch +2)"];
        assert_eq!(
            pitch,
            &vec!["bass.wav".to_string(), "drums.wav".to_string()]
        );
    }

    #[test]
    fn parses_pitch_object_form() {
        let value = json!({
            "output": {},
            "pitch": { "canción (pitch -1)": ["vocals.wav"] }
        });
        let groups = parse_groups(&value);
        assert_eq!(groups.pitch["canción (pitch -1)"], vec!["vocals.wav"]);
    }

    #[test]
    fn splits_pitch_group_names() {
        assert_eq!(
            split_pitch_group("OJOS NEGROS(+1) (pitch +2)"),
            Some(("OJOS NEGROS(+1)", "+2"))
        );
        assert_eq!(split_pitch_group("OJOS NEGROS(+1)"), None);
    }

    #[test]
    fn sanitizes_group_directories() {
        assert_eq!(safe_dir("OJOS NEGROS(+1)"), "OJOS NEGROS(+1)");
        assert_eq!(safe_dir("../../etc/passwd"), ".._.._etc_passwd");
        assert_eq!(safe_dir(""), "grupo");
    }
}
