//! A fixed-shape Render Command Streamer arithmetic probe, not an EU kernel.
//! The host encodes four-bit coefficients as additions/subtractions. No CPU
//! products or reductions are used as immediates. See TGL PRM vol. 8 pp. 23-29.
//! No arbitrary register numbers or commands come from a network peer.
use alloc::vec::Vec;

const LOAD: u32 = 0x080 << 20;
const STORE: u32 = 0x180 << 20;
const ADD: u32 = 0x100 << 20;
const SUB: u32 = 0x101 << 20;
const LRI: u32 = 0x22 << 23;
const MATH: u32 = 0x1a << 23;
const GLOBAL: u32 = 1 << 22;
const SRM: u32 = (0x24 << 23) | GLOBAL | 2;
const SDI: u32 = (0x20 << 23) | GLOBAL | 2;
const GPR: u32 = 0x2600;
pub const TAG: u32 = 0x5157_3431;
pub const OFFSET: u32 = 128;
const PAGE: u32 = 4096;

/// Separate aligned page for a signed 64-bit result and a 32-bit marker.
#[derive(Clone, Copy)]
pub struct Output(u32);
impl Output {
    pub fn new(page: u32) -> Option<Self> {
        (page >= PAGE && page % PAGE == 0 && page.checked_add(PAGE).is_some()).then_some(Self(page))
    }
    pub fn address(self) -> u32 {
        self.0 + OFFSET
    }
}

fn op(dst: u32, a: u32, b: u32, opcode: u32, words: &mut Vec<u32>) {
    // Bits 31:20 = ALU opcode, 19:10 = dest, 9:0 = source.
    words.extend_from_slice(&[
        LOAD | (0x20 << 10) | a,
        LOAD | (0x21 << 10) | b,
        opcode,
        STORE | (dst << 10) | 0x31,
    ]);
}

fn imm(words: &mut Vec<u32>, r: u32, value: i64) {
    let offset = GPR + 8 * r;
    words.extend_from_slice(&[offset, value as u32, offset + 4, (value >> 32) as u32]);
}

/// Each subgroup loads eight signed activations, zeroing R0 only once.
/// R0 is the running sum. No multiplication of activations occurs here.
pub fn encode(codes: &[u8; 32], x: &[i16; 32], out: Output) -> Option<Vec<u32>> {
    if codes.iter().any(|&c| c >= 16) {
        return None;
    }
    let mut words = Vec::with_capacity(832);
    for k in 0..4 {
        let len = 8 + usize::from(k == 0);
        // A leading MI_NOOP before each register load. No byte disables.
        words.extend_from_slice(&[0, LRI | ((len as u32) * 4 - 1)]);
        if k == 0 {
            imm(&mut words, 0, 0);
        }
        for i in 0..8 {
            imm(&mut words, 1 + i as u32, i64::from(x[k * 8 + i]));
        }
        let header = words.len();
        words.push(0);
        for i in 0..8 {
            let w = (codes[8 * k + i] as i32) - 8;
            let mut magnitude = w.unsigned_abs();
            let r = 1 + i as u32;
            while magnitude > 0 {
                if magnitude & 1 == 1 {
                    op(0, 0, r, if w < 0 { SUB } else { ADD }, &mut words);
                }
                magnitude >>= 1;
                if magnitude > 0 {
                    op(r, r, r, ADD, &mut words);
                }
            }
        }
        let len = words.len() - header - 1;
        if len != 0 {
            if len > 256 {
                return None;
            }
            words[header] = MATH | (len as u32 - 1);
        } // Empty block remains MI_NOOP.
    }
    let target = out.address();
    // SRM reads the actual 64-bit accumulator's two halves from GPR0.
    // Hardware acceptance additionally requires idle and guard checks.
    words.extend_from_slice(&[
        SRM,
        GPR,
        target,
        0,
        SRM,
        GPR + 4,
        target + 4,
        0,
        SDI,
        target + 8,
        0,
        TAG,
    ]);
    while words.len() % 16 != 0 {
        words.push(0);
    }
    // Keep the end of this one-page ring available for prefetch padding.
    (words.len() * 4 <= PAGE as usize - 128).then_some(words)
}

#[cfg(test)]
mod tests;
