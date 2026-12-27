//! Two fixed data layouts for the built-in tokenizer and network.
//! No pointer, tensor shape or offset comes from the network peer.
use crate::net::{D, F, KV, VOCAB};
use crate::{checksum, CTX, MODEL_LEN};

const LAYERS: usize = 24;
const GROUP: usize = 32;
const WEIGHTS: usize = VOCAB * D + LAYERS * ((D + 2 * KV) * D + D * D + 3 * D * F);
const SMALL_LEN: usize = MODEL_LEN - WEIGHTS / GROUP * 2;

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum Format {
    #[default]
    QW41,
    QW4B,
}

impl Format {
    pub fn from_size(n: usize) -> Option<Self> {
        match n {
            MODEL_LEN => Some(Self::QW41),
            SMALL_LEN => Some(Self::QW4B),
            _ => None,
        }
    }

    pub fn size(self) -> usize {
        match self {
            Self::QW41 => MODEL_LEN,
            Self::QW4B => SMALL_LEN,
        }
    }

    pub fn scale_size(self) -> usize {
        match self {
            Self::QW41 => 4,
            Self::QW4B => 2,
        }
    }

    pub fn name(self) -> &'static str {
        match self {
            Self::QW41 => "QW41",
            Self::QW4B => "QW4B",
        }
    }

    fn header(self) -> [u8; 64] {
        let mut b = [0; 64];
        b[..5].copy_from_slice(b"SFM2\x64");
        b[5..9].copy_from_slice(self.name().as_bytes());
        for (i, n) in [self.size(), D, KV, F, LAYERS, 64, VOCAB, GROUP, CTX]
            .into_iter()
            .enumerate()
        {
            b[12 + 4 * i..16 + 4 * i].copy_from_slice(&(n as u32).to_le_bytes());
        }
        b
    }

    // The low 16 bits of an FP32 cannot affect whether its exponent is finite.
    fn finite(b: &[u8], stride: usize) -> bool {
        b.chunks_exact(stride).all(|s| {
            let hi = u16::from_le_bytes([s[stride - 2], s[stride - 1]]);
            hi & 0x7f80 != 0x7f80
        })
    }

    pub(crate) fn walk(
        self,
        file: &[u8],
        mut matrix: impl FnMut(usize, usize, usize, &[u8]),
    ) -> Result<(), &'static str> {
        if file.len() != self.size() || file[..64] != self.header() {
            return Err("header");
        }
        let mut b = &file[64..];
        let width = self.scale_size();
        let mut layer = |vectors, rows, cols| {
            let weights = rows * cols;
            let (v, tail) = b.split_at(vectors * 4);
            let (s, tail) = tail[weights / 2..].split_at(weights / GROUP * width);
            let offset = file.len() - b.len() + v.len();
            matrix(offset, rows, cols, &file[offset..file.len() - tail.len()]);
            b = tail;
            Self::finite(v, 4) && Self::finite(s, width)
        };
        if !layer(0, VOCAB, D) {
            return Err("numeric");
        }
        for i in 0..LAYERS {
            // The final norm follows the embedding. Q,K,V share their code plane.
            if !layer(3 * D + 2 * KV + if i == 0 { D } else { 0 }, D + 2 * KV, D)
                || !layer(0, D, D)
                || !layer(0, F, D)
                || !layer(0, F, D)
                || !layer(0, D, F)
            {
                return Err("numeric");
            }
        }
        if !b.is_empty() {
            return Err("layout");
        }
        Ok(())
    }

    pub fn validate(self, file: &[u8]) -> Result<(), &'static str> {
        self.walk(file, |_, _, _, _| {})
    }
}

pub fn crc32(seed: u32, b: &[u8]) -> u32 {
    checksum::crc32(seed, b)
}

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum Kernel {
    #[default]
    Scalar,
    Tile,
    Fast,
    Pi,
    PiMp,
    PiTwin,
    PiRoute,
    PiTrio,
    PiWide,
    PiTrioWide,
    PiTrioMp,
    PiByte,
    PiWideFfn,
    PiByteFfn,
    PiWideMp,
    PiTrioFfn,
    PiTrioWideMp,
    PiAvx2Mp,
    PiTrioAvx2Mp,
}

impl Kernel {
    pub fn parse(s: &str) -> Option<Self> {
        match s {
            "scalar" => Some(Self::Scalar),
            "tile" => Some(Self::Tile),
            "fast" => Some(Self::Fast),
            "pi" => Some(Self::Pi),
            "pi-mp" => Some(Self::PiMp),
            "pi-twin" => Some(Self::PiTwin),
            "pi-route" => Some(Self::PiRoute),
            "pi-trio" => Some(Self::PiTrio),
            "pi-wide" => Some(Self::PiWide),
            "pi-trio-wide" => Some(Self::PiTrioWide),
            "pi-trio-mp" => Some(Self::PiTrioMp),
            "pi-byte" => Some(Self::PiByte),
            "pi-wide-ffn" => Some(Self::PiWideFfn),
            "pi-byte-ffn" => Some(Self::PiByteFfn),
            "pi-wide-mp" => Some(Self::PiWideMp),
            "pi-trio-ffn" => Some(Self::PiTrioFfn),
            "pi-trio-wide-mp" => Some(Self::PiTrioWideMp),
            "pi-avx2-mp" => Some(Self::PiAvx2Mp),
            "pi-trio-avx2-mp" => Some(Self::PiTrioAvx2Mp),
            _ => None,
        }
    }

    pub fn name(self) -> &'static str {
        match self {
            Self::Scalar => "scalar",
            Self::Tile => "tile",
            Self::Fast => "fast",
            Self::Pi => "pi",
            Self::PiMp => "pi-mp",
            Self::PiTwin => "pi-twin",
            Self::PiRoute => "pi-route",
            Self::PiTrio => "pi-trio",
            Self::PiWide => "pi-wide",
            Self::PiTrioWide => "pi-trio-wide",
            Self::PiTrioMp => "pi-trio-mp",
            Self::PiByte => "pi-byte",
            Self::PiWideFfn => "pi-wide-ffn",
            Self::PiByteFfn => "pi-byte-ffn",
            Self::PiWideMp => "pi-wide-mp",
            Self::PiTrioFfn => "pi-trio-ffn",
            Self::PiTrioWideMp => "pi-trio-wide-mp",
            Self::PiAvx2Mp => "pi-avx2-mp",
            Self::PiTrioAvx2Mp => "pi-trio-avx2-mp",
        }
    }

    pub fn uses_panels(self) -> bool {
        !matches!(self, Self::Scalar | Self::Tile | Self::Fast)
    }

    pub(crate) fn routed(self) -> bool {
        self == Self::PiRoute || self.joint()
    }

    pub(crate) fn joint(self) -> bool {
        matches!(
            self,
            Self::PiTrio
                | Self::PiTrioWide
                | Self::PiTrioMp
                | Self::PiTrioFfn
                | Self::PiTrioWideMp
                | Self::PiTrioAvx2Mp
        )
    }

    pub(crate) fn parallel(self) -> bool {
        matches!(
            self,
            Self::PiMp | Self::PiTrioMp | Self::PiWideMp | Self::PiTrioWideMp
        ) || self.avx2()
    }

    pub(crate) fn avx2(self) -> bool {
        matches!(self, Self::PiAvx2Mp | Self::PiTrioAvx2Mp)
    }

    pub(crate) fn wide(self) -> bool {
        matches!(
            self,
            Self::PiWide
                | Self::PiTrioWide
                | Self::PiWideFfn
                | Self::PiWideMp
                | Self::PiTrioFfn
                | Self::PiTrioWideMp
        ) || self.byte()
    }

    pub(crate) fn byte(self) -> bool {
        matches!(self, Self::PiByte | Self::PiByteFfn)
    }

    pub(crate) fn shared_ffn(self) -> bool {
        matches!(
            self,
            Self::PiWideFfn
                | Self::PiByteFfn
                | Self::PiTrioFfn
                | Self::PiTrioWideMp
                | Self::PiTrioAvx2Mp
        )
    }
}

#[derive(Clone, Copy, Default)]
pub struct Options {
    pub format: Format,
    pub kernel: Kernel,
}

#[test]
fn fixed_formats() {
    for f in [Format::QW41, Format::QW4B] {
        assert_eq!(Format::from_size(f.size()), Some(f));
        assert_eq!(Format::from_size(f.size() - 1), None);
        assert_eq!(&f.header()[5..9], f.name().as_bytes());
        assert_eq!(f.validate(&f.header()), Err("header"));
    }
    assert!(!Format::finite(&f32::NAN.to_le_bytes(), 4));
    assert!(!Format::finite(&[0x80, 0xff], 2));
    assert!(Format::finite(&[0x80, 0xbf], 2));
    assert_eq!(crc32(crc32(0, b"1234"), b"56789"), 0xcbf43926);
}
