//! Pi and 0.5B NUC network dimensions. The Pi loads only this shape.
pub const D: usize = 896;
pub const F: usize = 4864;
pub const KV: usize = 128;
pub const HEAD: usize = 64;
pub const LAYERS: usize = 24;
pub const MODEL_LEN: usize = crate::MODEL_LEN;
pub const ROPE: &[u8] = include_bytes!(concat!(env!("SARA_ASSETS"), "/rope.bin"));
