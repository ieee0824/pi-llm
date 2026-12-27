//! Qwen2.5-Coder-3B has eight query heads per KV head. Its rotation
//! table is identical to the 1.5B table, but it has a separate KV cache.
pub(crate) mod shape {
    pub const D: usize = 2048;
    pub const F: usize = 11008;
    pub const KV: usize = 256;
    pub const HEAD: usize = 128;
    pub const LAYERS: usize = 36;
    pub const MODEL_LEN: usize = 1_929_527_360;
    pub const ROPE: &[u8] = crate::large::shape::ROPE;
}

#[path = "../../ja/sarashina/src/qwen/net.rs"]
#[allow(unexpected_cfgs, dead_code)]
pub(crate) mod net;
