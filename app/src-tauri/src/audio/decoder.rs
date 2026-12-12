//! Decodificación de audio local con symphonia.
//!
//! Carga WAV, FLAC y MP3, normaliza a estéreo intercalado en `f32` y, si hace
//! falta, resamplea al sample rate del dispositivo de salida con rubato.

use std::fs::File;
use std::path::Path;

use audioadapter_buffers::direct::InterleavedSlice;
use rubato::{
    calculate_cutoff, Async, FixedAsync, Resampler, SincInterpolationParameters,
    SincInterpolationType, WindowFunction,
};
use symphonia::core::audio::SampleBuffer;
use symphonia::core::codecs::DecoderOptions;
use symphonia::core::errors::Error;
use symphonia::core::formats::FormatOptions;
use symphonia::core::io::MediaSourceStream;
use symphonia::core::meta::MetadataOptions;
use symphonia::core::probe::Hint;

/// Pista decodificada y lista para reproducir.
#[derive(Debug, Clone)]
pub struct DecodedTrack {
    /// Muestras estéreo intercaladas en `f32`.
    pub samples: Vec<f32>,
    /// Sample rate final (el del dispositivo si se resampleó).
    pub sample_rate: u32,
    /// Canales finales (siempre 2).
    pub channels: u16,
    /// Duración en segundos.
    pub duration_secs: f64,
    /// Nombre legible del fichero.
    pub name: String,
}

/// Decodifica un fichero de audio soportado por symphonia.
///
/// `target_rate` es el sample rate del dispositivo de salida. Si difiere del
/// fichero, se resamplea con rubato. Si es `None`, se mantiene el original.
pub fn decode_file(path: &Path, target_rate: Option<u32>) -> Result<DecodedTrack, String> {
    let name = path
        .file_name()
        .and_then(|n| n.to_str())
        .unwrap_or("audio")
        .to_string();

    let file = File::open(path).map_err(|e| format!("No se pudo abrir «{name}»: {e}"))?;

    let mut hint = Hint::new();
    if let Some(ext) = path.extension().and_then(|e| e.to_str()) {
        hint.with_extension(ext);
    }

    let stream = MediaSourceStream::new(Box::new(file), Default::default());
    let probed = symphonia::default::get_probe()
        .format(
            &hint,
            stream,
            &FormatOptions::default(),
            &MetadataOptions::default(),
        )
        .map_err(|e| format!("Formato de audio no reconocido en «{name}»: {e}"))?;

    let mut format = probed.format;
    let track = format
        .default_track()
        .ok_or_else(|| format!("«{name}» no contiene ninguna pista de audio"))?;
    let track_id = track.id;

    let mut decoder = symphonia::default::get_codecs()
        .make(&track.codec_params, &DecoderOptions::default())
        .map_err(|e| format!("Códec no soportado en «{name}»: {e}"))?;

    let mut source_rate: Option<u32> = track.codec_params.sample_rate;
    let mut stereo: Vec<f32> = Vec::new();
    let mut sample_buf: Option<SampleBuffer<f32>> = None;

    loop {
        let packet = match format.next_packet() {
            Ok(packet) => packet,
            Err(Error::IoError(err)) if err.kind() == std::io::ErrorKind::UnexpectedEof => break,
            Err(Error::ResetRequired) => break,
            Err(err) => return Err(format!("Error leyendo «{name}»: {err}")),
        };

        if packet.track_id() != track_id {
            continue;
        }

        let decoded = match decoder.decode(&packet) {
            Ok(decoded) => decoded,
            Err(Error::DecodeError(_)) => continue,
            Err(Error::IoError(err)) if err.kind() == std::io::ErrorKind::UnexpectedEof => break,
            Err(err) => return Err(format!("Error decodificando «{name}»: {err}")),
        };

        let spec = *decoded.spec();
        source_rate.get_or_insert(spec.rate);
        let channels = spec.channels.count().max(1);

        if sample_buf
            .as_ref()
            .map(|buf| buf.capacity() < decoded.capacity())
            .unwrap_or(true)
        {
            sample_buf = Some(SampleBuffer::<f32>::new(decoded.capacity() as u64, spec));
        }

        let buf = sample_buf.as_mut().expect("sample buffer recién creado");
        buf.copy_interleaved_ref(decoded);
        let interleaved = buf.samples();

        for frame in interleaved.chunks(channels) {
            let (left, right) = match channels {
                1 => (frame[0], frame[0]),
                _ => (frame[0], frame[1]),
            };
            stereo.push(left);
            stereo.push(right);
        }
    }

    let source_rate = source_rate.ok_or_else(|| format!("«{name}» no declara sample rate"))?;

    let (samples, final_rate) = match target_rate {
        Some(target) if target != 0 && target != source_rate => {
            (resample_stereo(&stereo, source_rate, target)?, target)
        }
        _ => (stereo, source_rate),
    };

    let duration_secs = if final_rate > 0 {
        (samples.len() / 2) as f64 / final_rate as f64
    } else {
        0.0
    };

    Ok(DecodedTrack {
        samples,
        sample_rate: final_rate,
        channels: 2,
        duration_secs,
        name,
    })
}

/// Resamplea estéreo intercalado `f32` con rubato (sinc, FFT opcional).
fn resample_stereo(input: &[f32], from: u32, to: u32) -> Result<Vec<f32>, String> {
    if input.is_empty() {
        return Ok(Vec::new());
    }
    if from == 0 || to == 0 {
        return Err("Sample rate inválido para resamplear".to_string());
    }

    let input_frames = input.len() / 2;
    let ratio = to as f64 / from as f64;

    let sinc_len = 128;
    let oversampling_factor = 256;
    let window = WindowFunction::BlackmanHarris2;
    let params = SincInterpolationParameters {
        sinc_len,
        f_cutoff: calculate_cutoff(sinc_len, window),
        interpolation: SincInterpolationType::Linear,
        oversampling_factor,
        window,
    };

    let mut resampler = Async::<f32>::new_sinc(ratio, 1.0, &params, 1024, 2, FixedAsync::Input)
        .map_err(|e| format!("No se pudo crear el resampler: {e}"))?;

    let needed_frames = resampler.process_all_needed_output_len(input_frames);
    let mut output = vec![0.0f32; needed_frames * 2];

    let input_adapter = InterleavedSlice::new(input, 2, input_frames)
        .map_err(|e| format!("Buffer de entrada inválido: {e}"))?;
    let mut output_adapter = InterleavedSlice::new_mut(&mut output, 2, needed_frames)
        .map_err(|e| format!("Buffer de salida inválido: {e}"))?;

    let (_in_frames, out_frames) = resampler
        .process_all_into_buffer(&input_adapter, &mut output_adapter, input_frames, None)
        .map_err(|e| format!("Fallo al resamplear: {e}"))?;

    output.truncate(out_frames * 2);
    Ok(output)
}

#[cfg(test)]
mod tests {
    use super::decode_file;
    use std::path::PathBuf;

    fn fixture(name: &str) -> PathBuf {
        PathBuf::from(env!("CARGO_MANIFEST_DIR"))
            .join("tests")
            .join("fixtures")
            .join(name)
    }

    fn assert_decodes(name: &str, expected_rate: u32) {
        let track = decode_file(&fixture(name), None).expect("decodifica");
        assert_eq!(track.channels, 2);
        assert_eq!(track.sample_rate, expected_rate);
        assert!(!track.samples.is_empty());
        assert!(track.duration_secs > 0.1);
        assert!(track.duration_secs < 5.0);
        assert_eq!(track.name, name);
    }

    #[test]
    fn decodes_wav() {
        assert_decodes("tone.wav", 44_100);
    }

    #[test]
    fn decodes_flac() {
        assert_decodes("tone.flac", 44_100);
    }

    #[test]
    fn decodes_mp3() {
        let track = decode_file(&fixture("tone.mp3"), None).expect("decodifica mp3");
        assert_eq!(track.channels, 2);
        assert!(!track.samples.is_empty());
        assert!(track.duration_secs > 0.1);
    }

    #[test]
    fn resamples_to_target_rate() {
        let track = decode_file(&fixture("tone.wav"), Some(48_000)).expect("remuestrea");
        assert_eq!(track.sample_rate, 48_000);
        assert_eq!(track.channels, 2);
        assert!((track.duration_secs - 1.0).abs() < 0.15);
    }
}
