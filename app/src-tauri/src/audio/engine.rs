//! Estado del transporte y motor de reproducción.
//!
//! El callback de cpal solo toca estructuras sin locks: `ArcSwap` para el
//! buffer y atómicos para posición/estado. Los comandos IPC (play, pause,
//! stop, seek) modifican esos mismos atómicos.

use std::path::Path;
use std::sync::atomic::{
    AtomicBool, AtomicU16, AtomicU32, AtomicU64, AtomicU8, AtomicUsize, Ordering,
};
use std::sync::mpsc;
use std::sync::{Arc, Mutex};

use arc_swap::ArcSwap;
use serde::Serialize;

use super::decoder;
use super::stream;

pub const STATE_STOPPED: u8 = 0;
pub const STATE_PLAYING: u8 = 1;
pub const STATE_PAUSED: u8 = 2;

/// Información que ve la UI al cargar una pista.
#[derive(Debug, Clone, Serialize)]
pub struct TrackInfo {
    pub name: String,
    pub duration_secs: f64,
    pub sample_rate: u32,
    pub channels: u16,
}

/// Estado que la UI consulta cada 100 ms.
#[derive(Debug, Clone, Serialize)]
pub struct TransportState {
    pub state: String,
    pub position_secs: f64,
    pub duration_secs: f64,
}

/// Núcleo compartido entre los comandos y el hilo de audio de cpal.
pub struct PlayerCore {
    samples: ArcSwap<Vec<f32>>,
    frames: AtomicUsize,
    position: AtomicUsize,
    state: AtomicU8,
    seek_frame: AtomicUsize,
    seek_pending: AtomicBool,
    sample_rate: AtomicU32,
    channels: AtomicU16,
    generation: AtomicU64,
}

impl Default for PlayerCore {
    fn default() -> Self {
        Self {
            samples: ArcSwap::from_pointee(Vec::new()),
            frames: AtomicUsize::new(0),
            position: AtomicUsize::new(0),
            state: AtomicU8::new(STATE_STOPPED),
            seek_frame: AtomicUsize::new(0),
            seek_pending: AtomicBool::new(false),
            sample_rate: AtomicU32::new(0),
            channels: AtomicU16::new(2),
            generation: AtomicU64::new(0),
        }
    }
}

impl PlayerCore {
    /// Instala una pista ya decodificada (estéreo intercalado).
    pub fn install(&self, samples: Vec<f32>, sample_rate: u32) {
        // Detener antes de cambiar el buffer para que el callback no mezcle
        // muestras nuevas con un contador de frames viejo.
        self.state.store(STATE_STOPPED, Ordering::Release);
        self.position.store(0, Ordering::Release);
        self.seek_pending.store(false, Ordering::Release);

        let frames = samples.len() / 2;
        self.samples.store(Arc::new(samples));
        self.frames.store(frames, Ordering::Release);
        self.sample_rate.store(sample_rate, Ordering::Release);
        self.channels.store(2, Ordering::Release);
    }

    pub fn has_track(&self) -> bool {
        self.frames.load(Ordering::Acquire) > 0
    }

    /// Arranca la reproducción. Si ya estaba al final, vuelve al principio.
    pub fn play(&self) {
        let frames = self.frames.load(Ordering::Acquire);
        if frames == 0 {
            return;
        }
        if self.position.load(Ordering::Acquire) >= frames {
            self.position.store(0, Ordering::Release);
        }
        self.state.store(STATE_PLAYING, Ordering::Release);
    }

    pub fn pause(&self) {
        let _ = self.state.compare_exchange(
            STATE_PLAYING,
            STATE_PAUSED,
            Ordering::AcqRel,
            Ordering::Acquire,
        );
    }

    pub fn stop(&self) {
        // Invalida cualquier guardado de posición de un `render` en curso.
        self.generation.fetch_add(1, Ordering::AcqRel);
        self.state.store(STATE_STOPPED, Ordering::Release);
        self.position.store(0, Ordering::Release);
        self.seek_frame.store(0, Ordering::Release);
        self.seek_pending.store(false, Ordering::Release);
    }

    /// Busca una posición en segundos, clampeada a `[0, duración]`.
    pub fn seek(&self, seconds: f64) {
        let rate = self.sample_rate.load(Ordering::Acquire);
        if rate == 0 {
            return;
        }
        let frames = self.frames.load(Ordering::Acquire);
        let target = if seconds.is_finite() {
            (seconds.max(0.0) * rate as f64).round() as usize
        } else {
            0
        };
        let target = target.min(frames);

        // Invalida cualquier guardado de posición de un `render` en curso.
        self.generation.fetch_add(1, Ordering::AcqRel);
        self.position.store(target, Ordering::Release);

        if self.state.load(Ordering::Acquire) == STATE_PLAYING {
            // El callback aplica el salto al inicio del siguiente bloque.
            self.seek_frame.store(target, Ordering::Release);
            self.seek_pending.store(true, Ordering::Release);
        } else {
            self.seek_frame.store(target, Ordering::Release);
            self.seek_pending.store(false, Ordering::Release);
        }
    }

    pub fn transport(&self) -> TransportState {
        let rate = self.sample_rate.load(Ordering::Acquire);
        let frames = self.frames.load(Ordering::Acquire);
        let position = self.position.load(Ordering::Acquire).min(frames);

        let duration_secs = if rate > 0 {
            frames as f64 / rate as f64
        } else {
            0.0
        };
        let position_secs = if rate > 0 {
            position as f64 / rate as f64
        } else {
            0.0
        };

        let state = match self.state.load(Ordering::Acquire) {
            STATE_PLAYING => "playing",
            STATE_PAUSED => "paused",
            _ => "stopped",
        };

        TransportState {
            state: state.to_string(),
            position_secs,
            duration_secs,
        }
    }

    /// Rellena un bloque de salida de cpal.
    ///
    /// Sin locks, sin asignaciones y sin logs. El buffer siempre es estéreo
    /// intercalado; aquí se adapta al número de canales del dispositivo.
    pub fn render<T>(&self, data: &mut [T], out_channels: usize)
    where
        T: cpal::SizedSample + cpal::FromSample<f32>,
    {
        if out_channels == 0 {
            return;
        }

        let frames = self.frames.load(Ordering::Acquire);
        let gen = self.generation.load(Ordering::Acquire);
        let mut position = self.position.load(Ordering::Acquire);

        if self.seek_pending.swap(false, Ordering::AcqRel) {
            position = self.seek_frame.load(Ordering::Acquire).min(frames);
        }

        let mut state = self.state.load(Ordering::Acquire);
        let out_frames = data.len() / out_channels;
        let samples = self.samples.load();
        let zero = T::from_sample(0.0f32);

        for frame in 0..out_frames {
            let base = frame * out_channels;

            if state == STATE_PLAYING {
                if position >= frames {
                    state = STATE_STOPPED;
                    self.state.store(STATE_STOPPED, Ordering::Release);
                } else {
                    let left = *samples.get(position * 2).unwrap_or(&0.0);
                    let right = *samples.get(position * 2 + 1).unwrap_or(&0.0);
                    position += 1;

                    match out_channels {
                        1 => {
                            data[base] = T::from_sample((left + right) * 0.5);
                        }
                        2 => {
                            data[base] = T::from_sample(left);
                            data[base + 1] = T::from_sample(right);
                        }
                        _ => {
                            data[base] = T::from_sample(left);
                            data[base + 1] = T::from_sample(right);
                            for channel in data[base + 2..base + out_channels].iter_mut() {
                                *channel = zero;
                            }
                        }
                    }
                    continue;
                }
            }

            for channel in data[base..base + out_channels].iter_mut() {
                *channel = zero;
            }
        }

        // Si un comando (stop/seek) cambió la generación mientras rellenábamos,
        // ese comando ya fijó la posición correcta: no la pisamos.
        if self.generation.load(Ordering::Acquire) == gen {
            self.position.store(position.min(frames), Ordering::Release);
        }
    }

    #[cfg(test)]
    fn position(&self) -> usize {
        self.position.load(Ordering::Acquire)
    }

    #[cfg(test)]
    fn state_value_for_test(&self) -> u8 {
        self.state.load(Ordering::Acquire)
    }

    #[cfg(test)]
    fn generation_value_for_test(&self) -> u64 {
        self.generation.load(Ordering::Acquire)
    }
}

/// Motor de audio de la aplicación.
///
/// `cpal::Stream` no es `Send`, así que vive en un hilo dedicado que se queda
/// aparcado mientras suena. El resto del motor solo guarda el sample rate y
/// los canales del dispositivo.
pub struct AudioEngine {
    core: Arc<PlayerCore>,
    stream_info: Mutex<Option<(u32, u16)>>,
}

impl Default for AudioEngine {
    fn default() -> Self {
        Self::new()
    }
}

impl AudioEngine {
    pub fn new() -> Self {
        Self {
            core: Arc::new(PlayerCore::default()),
            stream_info: Mutex::new(None),
        }
    }

    #[cfg(test)]
    pub fn core(&self) -> &Arc<PlayerCore> {
        &self.core
    }

    /// Carga y prepara una pista. Sin dispositivo de salida la carga funciona
    /// igualmente, usando el sample rate original del fichero.
    pub fn load(&self, path: &str) -> Result<TrackInfo, String> {
        let target_rate = match self.ensure_stream() {
            Ok((rate, _channels)) => Some(rate),
            Err(_) => None,
        };

        let decoded = decoder::decode_file(Path::new(path), target_rate)?;

        let info = TrackInfo {
            name: decoded.name.clone(),
            duration_secs: decoded.duration_secs,
            sample_rate: decoded.sample_rate,
            channels: decoded.channels,
        };

        self.core.install(decoded.samples, decoded.sample_rate);
        Ok(info)
    }

    pub fn play(&self) -> Result<(), String> {
        if !self.core.has_track() {
            return Err("No hay ninguna pista cargada".to_string());
        }
        self.ensure_stream()?;
        self.core.play();
        Ok(())
    }

    pub fn pause(&self) {
        self.core.pause();
    }

    pub fn stop(&self) {
        self.core.stop();
    }

    pub fn seek(&self, seconds: f64) {
        self.core.seek(seconds);
    }

    pub fn transport(&self) -> TransportState {
        self.core.transport()
    }

    /// Garantiza que el hilo de audio tiene un stream vivo. Devuelve el sample
    /// rate y los canales efectivos del dispositivo.
    pub fn ensure_stream(&self) -> Result<(u32, u16), String> {
        let mut guard = self
            .stream_info
            .lock()
            .map_err(|_| "Estado del motor de audio corrupto".to_string())?;

        if let Some(info) = *guard {
            return Ok(info);
        }

        let core = self.core.clone();
        let (tx, rx) = mpsc::channel();

        std::thread::Builder::new()
            .name("onda-audio".to_string())
            .spawn(move || match stream::build_output_stream(core) {
                Ok((stream, rate, channels)) => {
                    use cpal::traits::StreamTrait;
                    if let Err(err) = stream.play() {
                        let _ =
                            tx.send(Err(format!("No se pudo iniciar la salida de audio: {err}")));
                        return;
                    }
                    let _ = tx.send(Ok((rate, channels)));
                    // Mantener vivo el stream (y el hilo) durante toda la app.
                    loop {
                        std::thread::park();
                    }
                }
                Err(err) => {
                    let _ = tx.send(Err(err));
                }
            })
            .map_err(|err| format!("No se pudo crear el hilo de audio: {err}"))?;

        let result = rx
            .recv()
            .map_err(|_| "No hay dispositivo de salida de audio".to_string())?;

        if let Ok(info) = result {
            *guard = Some(info);
        }
        result
    }
}

#[cfg(test)]
mod tests {
    use super::{AudioEngine, PlayerCore, STATE_PLAYING, STATE_STOPPED};
    use std::sync::Arc;

    fn core_with_track() -> Arc<PlayerCore> {
        let core = Arc::new(PlayerCore::default());
        // 1 segundo a 1000 Hz: 1000 frames estéreo.
        let samples: Vec<f32> = (0..2000).map(|i| (i as f32) / 2000.0).collect();
        core.install(samples, 1000);
        core
    }

    #[test]
    fn engine_can_be_created_without_device() {
        let engine = AudioEngine::new();
        assert!(!engine.core().has_track());
        assert_eq!(engine.transport().position_secs, 0.0);
    }

    #[test]
    fn initial_transport_is_stopped_at_zero() {
        let core = core_with_track();
        let transport = core.transport();
        assert_eq!(transport.state, "stopped");
        assert_eq!(transport.position_secs, 0.0);
        assert!((transport.duration_secs - 1.0).abs() < 1e-9);
    }

    #[test]
    fn play_advances_position_and_pause_freezes_it() {
        let core = core_with_track();
        core.play();
        assert_eq!(core.state_value_for_test(), STATE_PLAYING);

        let mut output = vec![0.0f32; 100 * 2];
        core.render(&mut output, 2);
        assert!((core.transport().position_secs - 0.1).abs() < 1e-6);

        core.pause();
        let before = core.position();
        core.render(&mut output, 2);
        assert_eq!(core.position(), before);
        assert_eq!(core.transport().state, "paused");
    }

    #[test]
    fn seek_is_clamped_and_updates_paused_position() {
        let core = core_with_track();
        core.seek(0.5);
        assert!((core.transport().position_secs - 0.5).abs() < 1e-6);

        core.seek(99.0);
        assert!((core.transport().position_secs - 1.0).abs() < 1e-6);

        core.seek(-3.0);
        assert_eq!(core.transport().position_secs, 0.0);
    }

    #[test]
    fn stop_returns_to_zero() {
        let core = core_with_track();
        core.play();
        let mut output = vec![0.0f32; 50 * 2];
        core.render(&mut output, 2);
        assert!(core.position() > 0);

        core.stop();
        assert_eq!(core.position(), 0);
        assert_eq!(core.transport().state, "stopped");
        assert_eq!(core.transport().position_secs, 0.0);
    }

    #[test]
    fn render_after_stop_does_not_restore_old_position() {
        let core = core_with_track();
        core.play();
        let mut output = vec![0.0f32; 50 * 2];
        core.render(&mut output, 2);
        assert!(core.position() > 0);

        core.stop();
        assert_eq!(core.position(), 0);

        // Un render posterior (callback que empezó con la generación vieja) no
        // debe devolver la posición perdida.
        core.render(&mut output, 2);
        assert_eq!(core.position(), 0);
        assert_eq!(core.transport().position_secs, 0.0);
    }

    #[test]
    fn generation_changes_on_stop_and_seek() {
        let core = core_with_track();
        let initial = core.generation_value_for_test();

        core.seek(0.3);
        let after_seek = core.generation_value_for_test();
        assert_ne!(after_seek, initial);

        core.stop();
        let after_stop = core.generation_value_for_test();
        assert_ne!(after_stop, after_seek);
    }

    #[test]
    fn end_of_track_stops_at_duration() {
        let core = core_with_track();
        core.play();
        core.seek(0.95);

        let mut output = vec![0.0f32; 100 * 2];
        core.render(&mut output, 2);

        assert_eq!(core.state_value_for_test(), STATE_STOPPED);
        assert!((core.transport().position_secs - 1.0).abs() < 1e-6);
    }

    #[test]
    fn render_maps_stereo_to_mono_and_extra_channels() {
        let core = core_with_track();
        core.play();

        let mut mono = vec![0.0f32; 10];
        core.render(&mut mono, 1);
        assert!(mono.iter().any(|sample| *sample != 0.0));

        core.stop();
        core.play();
        let mut surround = vec![0.0f32; 10 * 4];
        core.render(&mut surround, 4);
        // Los dos primeros canales llevan señal; el resto, silencio.
        assert!(surround.chunks(4).any(|frame| frame[0] != 0.0));
        assert!(surround
            .chunks(4)
            .all(|frame| frame[2] == 0.0 && frame[3] == 0.0));
    }
}
