//! Creación del stream de salida de cpal.

use std::sync::Arc;

use cpal::traits::{DeviceTrait, HostTrait};
use cpal::{BuildStreamError, SampleFormat, StreamConfig};

use super::engine::PlayerCore;

/// Crea el stream de salida usando el dispositivo por defecto.
///
/// Devuelve `(stream, sample_rate, canales)`. Intenta primero un buffer de
/// 256 frames y, si el dispositivo no lo acepta, usa el tamaño por defecto.
pub fn build_output_stream(core: Arc<PlayerCore>) -> Result<(cpal::Stream, u32, u16), String> {
    let host = cpal::default_host();
    let device = host
        .default_output_device()
        .ok_or_else(|| "No hay dispositivo de salida de audio".to_string())?;

    let supported = device
        .default_output_config()
        .map_err(|err| format!("No hay dispositivo de salida de audio: {err}"))?;

    let sample_format = supported.sample_format();
    let mut config: StreamConfig = supported.config();
    let sample_rate = config.sample_rate.0;
    let channels = config.channels;

    config.buffer_size = cpal::BufferSize::Fixed(256);
    let mut stream = build_stream(&device, &config, core.clone(), sample_format);

    if stream.is_err() {
        config.buffer_size = cpal::BufferSize::Default;
        stream = build_stream(&device, &config, core, sample_format);
    }

    let stream = stream.map_err(|err| format!("No se pudo abrir la salida de audio: {err}"))?;

    Ok((stream, sample_rate, channels))
}

fn build_stream(
    device: &cpal::Device,
    config: &StreamConfig,
    core: Arc<PlayerCore>,
    sample_format: SampleFormat,
) -> Result<cpal::Stream, BuildStreamError> {
    let channels = config.channels as usize;

    macro_rules! build {
        ($sample:ty) => {
            device.build_output_stream::<$sample, _, _>(
                config,
                move |data, _info| core.render(data, channels),
                |_err| {},
                None,
            )
        };
    }

    match sample_format {
        SampleFormat::F32 => build!(f32),
        SampleFormat::F64 => build!(f64),
        SampleFormat::I16 => build!(i16),
        SampleFormat::U16 => build!(u16),
        SampleFormat::I32 => build!(i32),
        SampleFormat::U32 => build!(u32),
        SampleFormat::I8 => build!(i8),
        SampleFormat::U8 => build!(u8),
        SampleFormat::I64 => build!(i64),
        SampleFormat::U64 => build!(u64),
        _ => Err(BuildStreamError::BackendSpecific {
            err: cpal::BackendSpecificError {
                description: format!("Formato de muestra no soportado: {sample_format:?}"),
            },
        }),
    }
}
