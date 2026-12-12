//! Listado e importación de grupos de stems **locales**.
//!
//! El DAW es 100 % local: no habla con la API del servidor. Un grupo es una
//! carpeta dentro de `stems_dir` que contiene al menos un fichero de audio; su
//! nombre es la ruta relativa a `stems_dir` y los subgrupos anidados aparecen
//! como grupos propios (`canción`, `canción/+1`, ...).
//!
//! Aquí no hay HTTP ni URLs: solo el sistema de archivos.

use std::fs;
use std::path::{Component, Path, PathBuf};

use serde::{Deserialize, Serialize};

/// Extensiones que se consideran stems de audio.
pub const AUDIO_EXTENSIONS: &[&str] = &["wav", "flac", "mp3", "ogg", "m4a", "aiff"];

/// Un grupo de stems listo para importar.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct StemGroup {
    /// Ruta relativa a `stems_dir`, con separador `/`.
    pub name: String,
    /// Nombres de fichero de audio del grupo, ordenados.
    pub files: Vec<String>,
}

fn is_audio_file(path: &Path) -> bool {
    path.extension()
        .and_then(|extension| extension.to_str())
        .map(|extension| {
            AUDIO_EXTENSIONS
                .iter()
                .any(|allowed| extension.eq_ignore_ascii_case(allowed))
        })
        .unwrap_or(false)
}

/// Nombre relativo a `base` con separador `/`; `None` para la propia raíz.
fn relative_name(base: &Path, dir: &Path) -> Option<String> {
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

fn collect_groups(base: &Path, dir: &Path, out: &mut Vec<StemGroup>) {
    let Ok(entries) = fs::read_dir(dir) else {
        return;
    };

    let mut subdirs = Vec::new();
    let mut files = Vec::new();

    for entry in entries.flatten() {
        let Ok(file_type) = entry.file_type() else {
            continue;
        };
        // No seguimos enlaces simbólicos: evita ciclos y rutas fuera de base.
        if file_type.is_symlink() {
            continue;
        }
        let path = entry.path();
        if file_type.is_dir() {
            subdirs.push(path);
        } else if file_type.is_file() && is_audio_file(&path) {
            if let Some(name) = path.file_name().and_then(|name| name.to_str()) {
                files.push(name.to_string());
            }
        }
    }

    if !files.is_empty() {
        if let Some(name) = relative_name(base, dir) {
            files.sort();
            out.push(StemGroup { name, files });
        }
    }

    subdirs.sort();
    for subdir in subdirs {
        collect_groups(base, &subdir, out);
    }
}

/// Escanea `stems_dir` y devuelve las carpetas que contienen audio.
///
/// Si la carpeta no existe o está vacía devuelve una lista vacía: no es un
/// error, la UI lo muestra como un aviso suave.
pub fn list_local_stem_groups(stems_dir: &str) -> Result<Vec<StemGroup>, String> {
    let trimmed = stems_dir.trim();
    if trimmed.is_empty() {
        return Ok(Vec::new());
    }
    let base = Path::new(trimmed);
    if !base.is_dir() {
        return Ok(Vec::new());
    }

    let mut groups = Vec::new();
    collect_groups(base, base, &mut groups);
    groups.sort_by(|a, b| a.name.cmp(&b.name));
    Ok(groups)
}

/// Valida que `group` sea una ruta relativa segura (sin `..`, raíz ni prefijo).
fn relative_group(group: &str) -> Result<PathBuf, String> {
    let mut relative = PathBuf::new();
    for component in Path::new(group).components() {
        match component {
            Component::Normal(part) => relative.push(part),
            _ => return Err("El grupo seleccionado no es una ruta válida".to_string()),
        }
    }
    if relative.as_os_str().is_empty() {
        return Err("El grupo seleccionado no es una ruta válida".to_string());
    }
    Ok(relative)
}

/// Devuelve las rutas absolutas de los ficheros de audio del grupo.
pub fn local_group_files(stems_dir: &str, group: &str) -> Result<Vec<PathBuf>, String> {
    let trimmed = stems_dir.trim();
    if trimmed.is_empty() {
        return Err("No hay una carpeta de stems configurada".to_string());
    }
    let base = Path::new(trimmed);
    if !base.is_dir() {
        return Err(format!("La carpeta de stems no existe: {}", base.display()));
    }

    let relative = relative_group(group)?;
    let dir = base.join(relative);
    if !dir.is_dir() {
        return Err(format!(
            "El grupo «{group}» no existe en la carpeta de stems"
        ));
    }

    let mut paths = Vec::new();
    let entries =
        fs::read_dir(&dir).map_err(|err| format!("No se pudo leer «{}»: {err}", dir.display()))?;
    for entry in entries.flatten() {
        let Ok(file_type) = entry.file_type() else {
            continue;
        };
        let path = entry.path();
        if file_type.is_file() && is_audio_file(&path) {
            paths.push(path);
        }
    }

    if paths.is_empty() {
        return Err(format!("El grupo «{group}» no contiene ficheros de audio"));
    }

    paths.sort();
    Ok(paths)
}

#[cfg(test)]
mod tests {
    use super::{list_local_stem_groups, local_group_files, StemGroup};
    use std::fs;
    use std::path::PathBuf;

    /// Crea un árbol temporal dentro del target de Cargo (nunca `/tmp`).
    fn temp_stems_dir() -> PathBuf {
        let unique = format!(
            "onda-stems-test-{}-{}",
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

    fn touch(path: &PathBuf) {
        if let Some(parent) = path.parent() {
            fs::create_dir_all(parent).expect("crea padres");
        }
        fs::write(path, b"audio").expect("escribe fichero");
    }

    #[test]
    fn lists_folders_with_audio_and_nested_subgroups() {
        let base = temp_stems_dir();
        touch(&base.join("a").join("bass.wav"));
        touch(&base.join("a").join("drums.wav"));
        touch(&base.join("b").join("otro.wav"));
        touch(&base.join("c").join("notas.txt"));
        touch(&base.join("OJOS NEGROS(+1)").join("+1").join("vocals.flac"));

        let groups = list_local_stem_groups(base.to_str().unwrap()).expect("lista");

        assert_eq!(
            groups,
            vec![
                StemGroup {
                    name: "OJOS NEGROS(+1)/+1".to_string(),
                    files: vec!["vocals.flac".to_string()],
                },
                StemGroup {
                    name: "a".to_string(),
                    files: vec!["bass.wav".to_string(), "drums.wav".to_string()],
                },
                StemGroup {
                    name: "b".to_string(),
                    files: vec!["otro.wav".to_string()],
                },
            ]
        );

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn ignores_empty_and_missing_folders() {
        let base = temp_stems_dir();
        fs::create_dir_all(base.join("vacia")).expect("crea vacía");
        touch(&base.join("vacia").join("portada.png"));

        assert!(list_local_stem_groups(base.to_str().unwrap())
            .expect("lista")
            .is_empty());
        assert!(list_local_stem_groups("/ruta/que/no/existe")
            .expect("lista")
            .is_empty());

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn lists_audio_files_of_a_group() {
        let base = temp_stems_dir();
        touch(&base.join("a").join("drums.wav"));
        touch(&base.join("a").join("bass.WAV"));
        touch(&base.join("a").join("leeme.txt"));

        let files = local_group_files(base.to_str().unwrap(), "a").expect("ficheros");
        let names: Vec<String> = files
            .iter()
            .map(|path| path.file_name().unwrap().to_string_lossy().into_owned())
            .collect();

        assert_eq!(names, vec!["bass.WAV".to_string(), "drums.wav".to_string()]);

        fs::remove_dir_all(&base).ok();
    }

    #[test]
    fn rejects_groups_that_escape_the_stems_dir() {
        let base = temp_stems_dir();
        assert!(local_group_files(base.to_str().unwrap(), "../fuera").is_err());
        assert!(local_group_files(base.to_str().unwrap(), "").is_err());

        fs::remove_dir_all(&base).ok();
    }
}
