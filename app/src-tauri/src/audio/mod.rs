//! Motor de audio nativo de Onda (cpal + symphonia).
//!
//! Todo el audio se decodifica en Rust y se reproduce por IPC desde la UI.
//! No se usa Web Audio en ningún punto.

pub mod commands;
pub mod decoder;
pub mod engine;
pub mod stems;
pub mod stream;
