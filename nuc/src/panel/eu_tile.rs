//! Fixed diagnostic projection. Keep CPU answers separate from device inputs.
use super::*;

pub(crate) struct Inputs {
    pub codes: Vec<u32>,
    pub scales: Vec<u32>,
    pub pairs: Vec<u32>,
    pub factors: Vec<u32>,
}

pub(crate) struct Reference {
    pub dots: Vec<u32>,
    pub terms: Vec<u32>,
    pub scores: [u32; 16],
}

pub(crate) fn fixture(data: &[u8]) -> Result<(Inputs, Reference), &'static str> {
    // This CRC guards against the wrong model slice. It is not authentication.
    if data.len() != crate::igpu::TILE_BYTES || crate::model::crc32(0, data) != 0x7153_9c3d {
        return Err("tile-integrity");
    }
    prepare(data)
}

pub(super) fn prepare(data: &[u8]) -> Result<(Inputs, Reference), &'static str> {
    if data.len() != crate::igpu::TILE_BYTES {
        return Err("tile-length");
    }
    let (raw, hidden) = data.split_at(20480);
    let word = |s: &[u8]| u32::from_le_bytes(s.try_into().unwrap());
    let hidden: Vec<_> = hidden
        .chunks_exact(4)
        .map(|s| f32::from_bits(word(s)))
        .collect();
    if hidden.iter().any(|v| !v.is_finite() || v.abs() > 65536.) {
        return Err("tile-hidden");
    }
    let mut packed = alloc::vec![0; raw.len()];
    pack_rows::<16>(Format::QW41Coder3, raw, 16, 2048, &mut packed);
    let input: Vec<_> = hidden.chunks_exact(32).map(Input::new).collect();
    let mut gpu = Inputs {
        codes: Vec::with_capacity(4096),
        scales: Vec::with_capacity(1024),
        pairs: Vec::with_capacity(1024),
        factors: Vec::with_capacity(64),
    };
    let mut cpu = Reference {
        dots: Vec::with_capacity(1024),
        terms: Vec::with_capacity(1024),
        scores: [0; 16],
    };
    for (p, x) in packed.chunks_exact(320).zip(&input) {
        gpu.codes.extend(p[..256].chunks_exact(4).map(word));
        gpu.factors.push(x.factor.to_bits());
        gpu.pairs.extend(x.pairs.iter().map(|&a| a as u32));
        for row in 0..16 {
            let s = scale(p, row, 16);
            if !s.is_finite() || s.abs() > 65536. {
                return Err("tile-scale");
            }
            gpu.scales.push(s.to_bits());
            let dot: i32 = (0..32)
                .map(|c| {
                    let a = (x.pairs[c / 2] >> (16 * (c % 2))) as i16;
                    (code(p, row, c, 16) - 8) * i32::from(a)
                })
                .sum();
            cpu.dots.push(dot as u32);
            cpu.terms.push(((dot as f32 * x.factor) * s).to_bits());
        }
    }
    // Run the original four-row CPU projection for the final score check.
    for (base, four) in cpu.scores.chunks_exact_mut(4).enumerate() {
        #[cfg(target_arch = "x86_64")]
        let [v] = product::<1, false, 16>(&packed, 320, &input, 64, &[], 4 * base);
        #[cfg(not(target_arch = "x86_64"))]
        let [v] = scalar::<1>(&packed, 320, &input, 64, 16, 4 * base);
        four.copy_from_slice(&v.map(f32::to_bits));
    }
    Ok((gpu, cpu))
}

#[test]
fn bad_tile_is_never_accepted() {
    let mut raw = alloc::vec![0; crate::igpu::TILE_BYTES];
    assert!(fixture(&raw).is_err());
    assert!(prepare(&raw[1..]).is_err());
    raw[20480..20484].copy_from_slice(&f32::NAN.to_le_bytes());
    assert!(matches!(prepare(&raw), Err("tile-hidden")));
    raw[20480..20484].fill(0);
    raw[16384..16388].copy_from_slice(&f32::INFINITY.to_le_bytes());
    assert!(matches!(prepare(&raw), Err("tile-scale")));
}
