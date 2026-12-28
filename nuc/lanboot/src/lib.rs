//! Authentication for this NUC's one-shot LAN boot. No filesystem writes,
//! mutable boot variables, raw jumps or firmware policy overrides.
#![no_std]
use ed25519_dalek::{Signature, VerifyingKey};
use sha2::{Digest, Sha256};

pub const HEADER: usize = 4 + 32 + 64;
pub const MAX: usize = 32 * 1024 * 1024;
pub const MIN: usize = 64 * 1024;
const DOMAIN: &[u8] = b"pi-llm/uefi/lanboot/1\0";
type Message = [u8; DOMAIN.len() + 32 + 36];

fn message(nonce: &[u8; 32], header: &[u8; HEADER]) -> Message {
    let mut m = [0u8; DOMAIN.len() + 32 + 36];
    m[..DOMAIN.len()].copy_from_slice(DOMAIN);
    m[DOMAIN.len()..DOMAIN.len() + 32].copy_from_slice(nonce);
    m[DOMAIN.len() + 32..].copy_from_slice(&header[..36]);
    m
}

pub struct Manifest {
    size: usize,
    digest: [u8; 32],
}

impl Manifest {
    pub fn verify(
        key: &[u8; 32],
        nonce: &[u8; 32],
        header: &[u8; HEADER],
    ) -> Result<Self, &'static str> {
        let size = u32::from_le_bytes(header[..4].try_into().unwrap()) as usize;
        if !(MIN..=MAX).contains(&size) {
            return Err("size");
        }
        if nonce == &[0; 32] {
            return Err("nonce");
        }
        let public = VerifyingKey::from_bytes(key).map_err(|_| "key")?;
        let sig = Signature::from_slice(&header[36..]).map_err(|_| "signature")?;
        public
            .verify_strict(&message(nonce, header), &sig)
            .map_err(|_| "signature")?;
        Ok(Self {
            size,
            digest: header[4..36].try_into().unwrap(),
        })
    }

    pub fn size(&self) -> usize {
        self.size
    }

    pub fn check(self, image: &[u8]) -> Result<[u8; 32], &'static str> {
        if image.len() != self.size || Sha256::digest(image)[..] != self.digest {
            return Err("digest");
        }
        if !application(image) {
            return Err("application");
        }
        Ok(self.digest)
    }
}

// Narrow to the intended pi-llm RAM app. This is a format check after
// authentication. Firmware LoadImage still makes the final policy decision.
fn application(image: &[u8]) -> bool {
    if image.len() < MIN || !image.starts_with(b"MZ") {
        return false;
    }
    let offset = u32::from_le_bytes(image[60..64].try_into().unwrap()) as usize;
    if offset < 64 || offset > image.len() - 96 {
        return false;
    }
    let h = &image[offset..];
    h.starts_with(b"PE\0\0\x64\x86")
        && h[24..26] == [0x0b, 0x02]
        && h[92..94] == [10, 0]
        && [
            b"READY pillm-nuc/1".as_slice(),
            b"NUC RAM waiting for model",
        ]
        .iter()
        .all(|marker| image.windows(marker.len()).any(|v| v == *marker))
}

#[cfg(test)]
mod tests;
