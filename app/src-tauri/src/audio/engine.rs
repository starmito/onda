//! Estado del transporte y motor de mezcla multipista.
//!
//! El callback de cpal solo toca estructuras sin locks: `ArcSwap` para la
//! instantánea de pistas y el buffer de cada una, y atómicos para
//! posición/estado/parámetros. Los comandos IPC (play, pause, stop, seek,
//! gain, pan, mute, solo) modifican esos mismos atómicos sin bloquear al hilo
//! de audio.

use std::path::Path;
use std::sync::atomic::{AtomicBool, AtomicU32, AtomicU64, AtomicU8, AtomicUsize, Ordering};
use std::sync::mpsc;
use std::sync::{Arc, Mutex};

use arc_swap::ArcSwap;
use serde::Serialize;

use super::decoder::{self, DecodedTrack};
use super::stream;

pub const STATE_STOPPED: u8 = 0;
pub const STATE_PLAYING: u8 = 1;
pub const STATE_PAUSED: u8 = 2;

/// Máximo de pistas simultáneas del mezclador.
pub const MAX_TRACKS: usize = 8;

/// Ventana de suavizado de gain/pan en segundos (evita clicks).
const RAMP_SECS: f32 = 0.015;

fn bits(value: f32) -> u32 {
    value.to_bits()
}

fn from_bits(value: u32) -> f32 {
    f32::from_bits(value)
}

fn gain_linear(db: f32) -> f32 {
    10f32.powf(db / 20.0)
}

/// Ganancias de pan constantes (ley de -3 dB en el centro).
fn pan_gains(pan: f32) -> (f32, f32) {
    let angle = (pan.clamp(-1.0, 1.0) + 1.0) * std::f32::consts::FRAC_PI_4;
    (angle.cos(), angle.sin())
}

/// Avanza un valor suavizado hacia su objetivo sin pasarse.
fn advance(current: f32, target: f32, step: f32) -> f32 {
    let next = current + step;
    if step >= 0.0 {
        next.min(target)
    } else {
        next.max(target)
    }
}

/// Información que ve la UI al cargar o importar una pista.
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

/// Niveles de los medidores (pico absoluto del último bloque).
#[derive(Debug, Clone, Serialize)]
pub struct Levels {
    pub tracks: Vec<f32>,
    pub master: f32,
    pub clipping: bool,
}

/// Resultado de importar un grupo de stems.
#[derive(Debug, Clone, Serialize)]
pub struct ImportResult {
    pub tracks: Vec<TrackInfo>,
    pub warning: Option<String>,
}

/// Una pista del mezclador. Todos los parámetros mutables son atómicos para
/// que el callback de audio los lea sin locks.
pub struct Track {
    pub name: String,
    pub duration_secs: f64,
    pub sample_rate: u32,
    pub channels: u16,
    frames: AtomicUsize,
    samples: ArcSwap<Vec<f32>>,
    gain_db: AtomicU32,
    pan: AtomicU32,
    mute: AtomicBool,
    solo: AtomicBool,
    peak: AtomicU32,
    cur_l: AtomicU32,
    cur_r: AtomicU32,
}

impl Track {
    /// Crea una pista a partir de muestras estéreo intercaladas.
    pub fn from_samples(name: String, samples: Vec<f32>, sample_rate: u32) -> Self {
        let frames = samples.len() / 2;
        let duration_secs = if sample_rate > 0 {
            frames as f64 / sample_rate as f64
        } else {
            0.0
        };
        let (left, right) = pan_gains(0.0);
        Self {
            name,
            duration_secs,
            sample_rate,
            channels: 2,
            frames: AtomicUsize::new(frames),
            samples: ArcSwap::from_pointee(samples),
            gain_db: AtomicU32::new(bits(0.0)),
            pan: AtomicU32::new(bits(0.0)),
            mute: AtomicBool::new(false),
            solo: AtomicBool::new(false),
            peak: AtomicU32::new(bits(0.0)),
            cur_l: AtomicU32::new(bits(left)),
            cur_r: AtomicU32::new(bits(right)),
        }
    }

    pub fn from_decoded(decoded: DecodedTrack) -> Self {
        Self::from_samples(decoded.name, decoded.samples, decoded.sample_rate)
    }

    pub fn info(&self) -> TrackInfo {
        TrackInfo {
            name: self.name.clone(),
            duration_secs: self.duration_secs,
            sample_rate: self.sample_rate,
            channels: self.channels,
        }
    }

    pub fn set_gain_db(&self, db: f32) {
        self.gain_db
            .store(bits(db.clamp(-60.0, 12.0)), Ordering::Release);
    }

    pub fn set_pan(&self, pan: f32) {
        self.pan
            .store(bits(pan.clamp(-1.0, 1.0)), Ordering::Release);
    }

    pub fn set_mute(&self, mute: bool) {
        self.mute.store(mute, Ordering::Release);
    }

    pub fn set_solo(&self, solo: bool) {
        self.solo.store(solo, Ordering::Release);
    }
}

/// Núcleo compartido entre los comandos y el hilo de audio de cpal.
pub struct PlayerCore {
    tracks: ArcSwap<Vec<Arc<Track>>>,
    frames: AtomicUsize,
    position: AtomicUsize,
    state: AtomicU8,
    seek_frame: AtomicUsize,
    seek_pending: AtomicBool,
    sample_rate: AtomicU32,
    generation: AtomicU64,
    master_gain_db: AtomicU32,
    master_cur: AtomicU32,
    master_peak: AtomicU32,
    clipping: AtomicBool,
}

impl Default for PlayerCore {
    fn default() -> Self {
        Self {
            tracks: ArcSwap::from_pointee(Vec::new()),
            frames: AtomicUsize::new(0),
            position: AtomicUsize::new(0),
            state: AtomicU8::new(STATE_STOPPED),
            seek_frame: AtomicUsize::new(0),
            seek_pending: AtomicBool::new(false),
            sample_rate: AtomicU32::new(0),
            generation: AtomicU64::new(0),
            master_gain_db: AtomicU32::new(bits(0.0)),
            master_cur: AtomicU32::new(bits(1.0)),
            master_peak: AtomicU32::new(bits(0.0)),
            clipping: AtomicBool::new(false),
        }
    }
}

impl PlayerCore {
    /// Instala una única pista ya decodificada (estéreo intercalado).
    pub fn install(&self, samples: Vec<f32>, sample_rate: u32) {
        let track = Arc::new(Track::from_samples(
            "pista".to_string(),
            samples,
            sample_rate,
        ));
        self.replace(vec![track]);
    }

    /// Reemplaza todas las pistas y reinicia el transporte.
    fn replace(&self, tracks: Vec<Arc<Track>>) {
        self.state.store(STATE_STOPPED, Ordering::Release);
        self.position.store(0, Ordering::Release);
        self.seek_frame.store(0, Ordering::Release);
        self.seek_pending.store(false, Ordering::Release);
        self.clipping.store(false, Ordering::Release);
        self.master_peak.store(bits(0.0), Ordering::Release);
        self.generation.fetch_add(1, Ordering::AcqRel);
        self.tracks.store(Arc::new(tracks));
        self.recompute();
    }

    /// Recalcula duración (máximo de pistas) y sample rate compartido.
    fn recompute(&self) {
        let tracks = self.tracks.load();
        let mut frames = 0;
        let mut rate = 0;
        for track in tracks.iter() {
            frames = frames.max(track.frames.load(Ordering::Acquire));
            rate = rate.max(track.sample_rate);
        }
        self.frames.store(frames, Ordering::Release);
        if rate > 0 {
            self.sample_rate.store(rate, Ordering::Release);
        }
    }

    /// Añade pistas decodificadas al mezclador (hasta `MAX_TRACKS`).
    /// Devuelve la información de las pistas efectivamente añadidas.
    pub fn append_decoded(&self, decoded: Vec<DecodedTrack>) -> Vec<TrackInfo> {
        let current = self.tracks.load_full();
        let mut tracks: Vec<Arc<Track>> = current.iter().cloned().collect();
        let mut infos = Vec::new();

        for item in decoded {
            if tracks.len() >= MAX_TRACKS {
                break;
            }
            let track = Arc::new(Track::from_decoded(item));
            infos.push(track.info());
            tracks.push(track);
        }

        self.tracks.store(Arc::new(tracks));
        self.recompute();
        infos
    }

    pub fn clear_tracks(&self) {
        self.replace(Vec::new());
    }

    pub fn has_track(&self) -> bool {
        self.frames.load(Ordering::Acquire) > 0
    }

    #[cfg(test)]
    pub fn track_count(&self) -> usize {
        self.tracks.load().len()
    }

    pub fn set_track_gain(&self, id: usize, db: f32) {
        if let Some(track) = self.tracks.load().get(id) {
            track.set_gain_db(db);
        }
    }

    pub fn set_track_pan(&self, id: usize, pan: f32) {
        if let Some(track) = self.tracks.load().get(id) {
            track.set_pan(pan);
        }
    }

    pub fn set_track_mute(&self, id: usize, mute: bool) {
        if let Some(track) = self.tracks.load().get(id) {
            track.set_mute(mute);
        }
    }

    pub fn set_track_solo(&self, id: usize, solo: bool) {
        if let Some(track) = self.tracks.load().get(id) {
            track.set_solo(solo);
        }
    }

    pub fn set_master_gain(&self, db: f32) {
        self.master_gain_db
            .store(bits(db.clamp(-60.0, 12.0)), Ordering::Release);
    }

    pub fn levels(&self) -> Levels {
        let tracks = self.tracks.load();
        Levels {
            tracks: tracks
                .iter()
                .map(|track| from_bits(track.peak.load(Ordering::Acquire)))
                .collect(),
            master: from_bits(self.master_peak.load(Ordering::Acquire)),
            clipping: self.clipping.load(Ordering::Acquire),
        }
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
        self.clipping.store(false, Ordering::Release);
        self.master_peak.store(bits(0.0), Ordering::Release);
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
    /// Sin locks, sin asignaciones y sin logs. El buffer de cada pista es
    /// estéreo intercalado; aquí se mezclan todas y se adapta el resultado al
    /// número de canales del dispositivo.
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
        let zero = T::from_sample(0.0f32);

        let tracks = self.tracks.load();
        let count = tracks.len().min(MAX_TRACKS);

        let sample_rate = self.sample_rate.load(Ordering::Acquire) as f32;
        let ramp_frames = (sample_rate * RAMP_SECS).max(1.0);

        let master_db = from_bits(self.master_gain_db.load(Ordering::Acquire));
        let master_target = gain_linear(master_db);
        let mut master_cur = from_bits(self.master_cur.load(Ordering::Acquire));
        let master_step = (master_target - master_cur) / ramp_frames;

        let any_solo = (0..count).any(|i| tracks[i].solo.load(Ordering::Acquire));

        let mut target_l = [0f32; MAX_TRACKS];
        let mut target_r = [0f32; MAX_TRACKS];
        let mut cur_l = [0f32; MAX_TRACKS];
        let mut cur_r = [0f32; MAX_TRACKS];
        let mut step_l = [0f32; MAX_TRACKS];
        let mut step_r = [0f32; MAX_TRACKS];
        let mut active = [false; MAX_TRACKS];
        let mut track_frames = [0usize; MAX_TRACKS];
        let mut peaks = [0f32; MAX_TRACKS];
        let mut track_samples: [Option<Arc<Vec<f32>>>; MAX_TRACKS] = std::array::from_fn(|_| None);
        let mut master_peak = 0f32;

        for i in 0..count {
            let track = &tracks[i];
            let db = from_bits(track.gain_db.load(Ordering::Acquire));
            let pan = from_bits(track.pan.load(Ordering::Acquire));
            let (pan_l, pan_r) = pan_gains(pan);
            let gain = gain_linear(db);
            let t_l = gain * pan_l;
            let t_r = gain * pan_r;
            let c_l = from_bits(track.cur_l.load(Ordering::Acquire));
            let c_r = from_bits(track.cur_r.load(Ordering::Acquire));
            target_l[i] = t_l;
            target_r[i] = t_r;
            cur_l[i] = c_l;
            cur_r[i] = c_r;
            step_l[i] = (t_l - c_l) / ramp_frames;
            step_r[i] = (t_r - c_r) / ramp_frames;
            active[i] = (!any_solo || track.solo.load(Ordering::Acquire))
                && !track.mute.load(Ordering::Acquire);
            track_frames[i] = track.frames.load(Ordering::Acquire);
            track_samples[i] = Some(track.samples.load_full());
        }

        for frame in 0..out_frames {
            let base = frame * out_channels;

            if state == STATE_PLAYING {
                if position >= frames {
                    state = STATE_STOPPED;
                    self.state.store(STATE_STOPPED, Ordering::Release);
                    for channel in data[base..base + out_channels].iter_mut() {
                        *channel = zero;
                    }
                    continue;
                }

                master_cur = advance(master_cur, master_target, master_step);
                let mut left = 0.0f32;
                let mut right = 0.0f32;

                for i in 0..count {
                    cur_l[i] = advance(cur_l[i], target_l[i], step_l[i]);
                    cur_r[i] = advance(cur_r[i], target_r[i], step_r[i]);

                    if active[i] && position < track_frames[i] {
                        if let Some(buf) = &track_samples[i] {
                            let sample_l = *buf.get(position * 2).unwrap_or(&0.0);
                            let sample_r = *buf.get(position * 2 + 1).unwrap_or(&0.0);
                            let out_l = sample_l * cur_l[i];
                            let out_r = sample_r * cur_r[i];
                            left += out_l;
                            right += out_r;
                            let abs = out_l.abs().max(out_r.abs());
                            if abs > peaks[i] {
                                peaks[i] = abs;
                            }
                        }
                    }
                }

                left *= master_cur;
                right *= master_cur;
                let abs = left.abs().max(right.abs());
                if abs > master_peak {
                    master_peak = abs;
                }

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

                position += 1;
                continue;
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

        for i in 0..count {
            let track = &tracks[i];
            track.peak.store(bits(peaks[i]), Ordering::Release);
            track.cur_l.store(bits(cur_l[i]), Ordering::Release);
            track.cur_r.store(bits(cur_r[i]), Ordering::Release);
        }
        self.master_cur.store(bits(master_cur), Ordering::Release);
        self.master_peak.store(bits(master_peak), Ordering::Release);
        if master_peak > 1.0 {
            self.clipping.store(true, Ordering::Release);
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
        let target_rate = self.ensure_stream().ok().map(|(rate, _)| rate);
        let decoded = decoder::decode_file(Path::new(path), target_rate)?;
        let info = decoded.info();
        self.core.install(decoded.samples, decoded.sample_rate);
        Ok(info)
    }

    /// Añade pistas ya decodificadas al mezclador.
    pub fn add_decoded(&self, decoded: Vec<DecodedTrack>) -> Vec<TrackInfo> {
        self.core.append_decoded(decoded)
    }

    pub fn clear_tracks(&self) {
        self.core.clear_tracks();
    }

    pub fn set_track_gain(&self, id: usize, db: f64) {
        self.core.set_track_gain(id, db as f32);
    }

    pub fn set_track_pan(&self, id: usize, pan: f64) {
        self.core.set_track_pan(id, pan as f32);
    }

    pub fn set_track_mute(&self, id: usize, mute: bool) {
        self.core.set_track_mute(id, mute);
    }

    pub fn set_track_solo(&self, id: usize, solo: bool) {
        self.core.set_track_solo(id, solo);
    }

    pub fn set_master_gain(&self, db: f64) {
        self.core.set_master_gain(db as f32);
    }

    pub fn levels(&self) -> Levels {
        self.core.levels()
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

impl DecodedTrack {
    fn info(&self) -> TrackInfo {
        TrackInfo {
            name: self.name.clone(),
            duration_secs: self.duration_secs,
            sample_rate: self.sample_rate,
            channels: self.channels,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{AudioEngine, PlayerCore, Track, STATE_PLAYING, STATE_STOPPED};
    use std::sync::Arc;

    fn core_with_track() -> Arc<PlayerCore> {
        let core = Arc::new(PlayerCore::default());
        // 1 segundo a 1000 Hz: 1000 frames estéreo.
        let samples: Vec<f32> = (0..2000).map(|i| (i as f32) / 2000.0).collect();
        core.install(samples, 1000);
        core
    }

    /// Señal constante alterna (+amp / -amp) con `frames` frames estéreo.
    fn alternating(amplitude: f32, frames: usize) -> Vec<f32> {
        let mut samples = Vec::with_capacity(frames * 2);
        for _ in 0..frames {
            samples.push(amplitude);
            samples.push(-amplitude);
        }
        samples
    }

    fn replace_with(core: &PlayerCore, tracks: Vec<Track>) {
        let tracks = tracks.into_iter().map(Arc::new).collect();
        core.replace(tracks);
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

    #[test]
    fn mixer_sums_two_tracks_with_different_gains() {
        let core = Arc::new(PlayerCore::default());
        let a = Track::from_samples("a".to_string(), alternating(1.0, 1000), 1000);
        let b = Track::from_samples("b".to_string(), alternating(1.0, 1000), 1000);
        // b a -6.02 dB ≈ 0.5 lineal.
        b.set_gain_db(-6.0206);
        replace_with(&core, vec![a, b]);

        core.play();
        let mut output = vec![0.0f32; 60 * 2];
        core.render(&mut output, 2);

        // Pan centrado -3 dB: (1.0 + 0.5) * cos(pi/4).
        let expected = (1.0 + 0.5) * std::f32::consts::FRAC_1_SQRT_2;
        let last_left = output[output.len() - 2];
        assert!(
            (last_left - expected).abs() < 0.02,
            "left={last_left} expected≈{expected}"
        );
        assert_eq!(core.track_count(), 2);
    }

    #[test]
    fn mute_silences_a_track() {
        let core = Arc::new(PlayerCore::default());
        let a = Track::from_samples("a".to_string(), alternating(1.0, 1000), 1000);
        let b = Track::from_samples("b".to_string(), alternating(1.0, 1000), 1000);
        b.set_mute(true);
        replace_with(&core, vec![a, b]);

        core.play();
        let mut output = vec![0.0f32; 60 * 2];
        core.render(&mut output, 2);

        let expected = std::f32::consts::FRAC_1_SQRT_2;
        let last_left = output[output.len() - 2];
        assert!((last_left - expected).abs() < 0.02);
        // El medidor de la pista muteada queda a cero.
        assert_eq!(core.levels().tracks[1], 0.0);
    }

    #[test]
    fn solo_isolates_selected_track() {
        let core = Arc::new(PlayerCore::default());
        let a = Track::from_samples("a".to_string(), alternating(1.0, 1000), 1000);
        let b = Track::from_samples("b".to_string(), alternating(1.0, 1000), 1000);
        b.set_solo(true);
        replace_with(&core, vec![a, b]);

        core.play();
        let mut output = vec![0.0f32; 60 * 2];
        core.render(&mut output, 2);

        let expected = std::f32::consts::FRAC_1_SQRT_2;
        let last_left = output[output.len() - 2];
        assert!((last_left - expected).abs() < 0.02);
    }

    #[test]
    fn pan_moves_signal_between_channels() {
        let core = Arc::new(PlayerCore::default());
        let a = Track::from_samples("a".to_string(), alternating(1.0, 1000), 1000);
        a.set_pan(-1.0);
        replace_with(&core, vec![a]);
        core.play();

        let mut output = vec![0.0f32; 60 * 2];
        core.render(&mut output, 2);
        let (left, right) = (output[output.len() - 2], output[output.len() - 1]);
        assert!(left.abs() > 0.9, "left={left}");
        assert!(right.abs() < 0.01, "right={right}");

        // Pan a la derecha: se invierte.
        core.stop();
        core.set_track_pan(0, 1.0);
        core.play();
        core.render(&mut output, 2);
        let (left, right) = (output[output.len() - 2], output[output.len() - 1]);
        assert!(left.abs() < 0.01, "left={left}");
        assert!(right.abs() > 0.9, "right={right}");
    }

    #[test]
    fn meters_reflect_signal_and_clipping() {
        let core = Arc::new(PlayerCore::default());
        let a = Track::from_samples("a".to_string(), alternating(1.0, 1000), 1000);
        // Gain positivo > 3 dB lleva el master por encima de 1.0.
        a.set_gain_db(6.0);
        replace_with(&core, vec![a]);
        core.play();

        let mut output = vec![0.0f32; 60 * 2];
        core.render(&mut output, 2);

        let levels = core.levels();
        assert!(levels.tracks[0] > 0.0);
        assert!(levels.master > 1.0);
        assert!(levels.clipping);
    }

    #[test]
    fn master_gain_scales_output() {
        let core = Arc::new(PlayerCore::default());
        let a = Track::from_samples("a".to_string(), alternating(1.0, 1000), 1000);
        replace_with(&core, vec![a]);
        core.set_master_gain(-6.0206);
        core.play();

        let mut output = vec![0.0f32; 60 * 2];
        core.render(&mut output, 2);

        let expected = std::f32::consts::FRAC_1_SQRT_2 * 0.5;
        let last_left = output[output.len() - 2];
        assert!((last_left - expected).abs() < 0.02);
    }

    #[test]
    fn append_decoded_adds_tracks_and_caps_at_max() {
        use super::super::decoder::decode_file;
        use std::path::PathBuf;

        let fixture = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
            .join("tests")
            .join("fixtures")
            .join("tone.wav");
        let decoded = decode_file(&fixture, Some(44_100)).expect("decodifica fixture");

        let core = Arc::new(PlayerCore::default());
        let mut many = Vec::new();
        for _ in 0..(super::MAX_TRACKS + 2) {
            many.push(decoded.clone());
        }
        let infos = core.append_decoded(many);
        assert_eq!(infos.len(), super::MAX_TRACKS);
        assert_eq!(core.track_count(), super::MAX_TRACKS);
        assert!(infos[0].duration_secs > 0.1);

        core.clear_tracks();
        assert_eq!(core.track_count(), 0);
        assert!(!core.has_track());
    }

    #[test]
    fn clear_tracks_resets_transport() {
        let core = core_with_track();
        core.play();
        core.clear_tracks();
        assert_eq!(core.track_count(), 0);
        assert_eq!(core.transport().position_secs, 0.0);
        assert_eq!(core.transport().duration_secs, 0.0);
    }
}
