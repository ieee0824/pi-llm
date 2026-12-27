//! The 1.5B profile uses the same network code and tokenizer as 0.5B.
//! All dimensions are compile-time constants, independent of uploaded bytes.
pub(crate) mod shape {
    pub const D: usize = 1536;
    pub const F: usize = 8960;
    pub const KV: usize = 256;
    pub const HEAD: usize = 128;
    pub const LAYERS: usize = 28;
    pub const MODEL_LEN: usize = 965_310_528;
    pub const ROPE: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/rope-128.bin"));
}

#[path = "../../ja/sarashina/src/qwen/net.rs"]
#[allow(unexpected_cfgs, dead_code)]
pub(crate) mod net;
