//! QW41: a fixed, contiguous image in the RAM loader envelope.
pub(crate) use crate::checksum::crc32;
#[cfg(feature = "qwen-fast")]
#[path = "stripe.rs"]
pub(crate) mod stripe;
use crate::{CTX, MODEL_CRC, MODEL_LEN};

pub fn u32at(b: &[u8], p: usize) -> u32 {
    u32::from_le_bytes(b[p..p + 4].try_into().unwrap())
}

pub fn validate(file: &[u8]) -> Result<(), &'static str> {
    if file.len() != MODEL_LEN
        || file.get(..9) != Some(b"SFM2\x64QW41")
        || [MODEL_LEN, 896, 128, 4864, 24, 64, 151936, 32, CTX]
            .into_iter()
            .enumerate()
            .any(|(i, x)| u32at(file, 12 + 4 * i) as usize != x)
    {
        return Err("model header");
    }
    let mut crc = 0;
    for bytes in file.chunks(65536) {
        crate::service();
        crc = crc32(crc, bytes)
    }
    if crc != MODEL_CRC {
        return Err("model crc32");
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn reject_other_formats() {
        for b in [&b""[..], b"SFM2\x64", b"SFM2\x64QW41", b"SFM2\x64QW42"] {
            assert_eq!(validate(b), Err("model header"));
        }
    }
}
