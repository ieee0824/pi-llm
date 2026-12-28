//! Three fixed network shapes, each with FP32 or BF16 group multipliers.
//! No pointer, tensor shape or offset comes from the network peer.
use crate::{checksum, coder3::shape as three, large::shape as big, net::VOCAB, shape, CTX};

const GROUP: usize = 32;

#[derive(Clone, Copy)]
struct Shape {
    d: usize,
    kv: usize,
    f: usize,
    layers: usize,
    head: usize,
    len: usize,
}

const SMALL: Shape = Shape {
    d: shape::D,
    kv: shape::KV,
    f: shape::F,
    layers: shape::LAYERS,
    head: shape::HEAD,
    len: shape::MODEL_LEN,
};
const LARGE: Shape = Shape {
    d: big::D,
    kv: big::KV,
    f: big::F,
    layers: big::LAYERS,
    head: big::HEAD,
    len: big::MODEL_LEN,
};

const CODER3: Shape = Shape {
    d: three::D,
    kv: three::KV,
    f: three::F,
    layers: three::LAYERS,
    head: three::HEAD,
    len: three::MODEL_LEN,
};

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum Format {
    #[default]
    QW41,
    QW4B,
    QW41Large,
    QW4BLarge,
    QW41Coder3,
    QW4BCoder3,
}

impl Format {
    pub(crate) const ALL: [Self; 6] = [
        Self::QW41,
        Self::QW4B,
        Self::QW41Large,
        Self::QW4BLarge,
        Self::QW41Coder3,
        Self::QW4BCoder3,
    ];

    pub fn from_size(n: usize) -> Option<Self> {
        Self::ALL.into_iter().find(|f| f.size() == n)
    }

    pub fn is_large(self) -> bool {
        !matches!(self, Self::QW41 | Self::QW4B)
    }

    pub(crate) fn is_coder3(self) -> bool {
        matches!(self, Self::QW41Coder3 | Self::QW4BCoder3)
    }

    fn shape(self) -> Shape {
        match self {
            Self::QW41 | Self::QW4B => SMALL,
            Self::QW41Large | Self::QW4BLarge => LARGE,
            Self::QW41Coder3 | Self::QW4BCoder3 => CODER3,
        }
    }

    pub(crate) fn width(self) -> usize {
        self.shape().d
    }

    pub fn size(self) -> usize {
        let Shape {
            d,
            kv,
            f,
            layers,
            len,
            ..
        } = self.shape();
        let weights = VOCAB * d + layers * ((d + 2 * kv) * d + d * d + 3 * d * f);
        len - weights / GROUP * (4 - self.scale_size())
    }

    pub fn scale_size(self) -> usize {
        match self {
            Self::QW41 | Self::QW41Large | Self::QW41Coder3 => 4,
            Self::QW4B | Self::QW4BLarge | Self::QW4BCoder3 => 2,
        }
    }

    pub fn name(self) -> &'static str {
        if self.scale_size() == 4 {
            "QW41"
        } else {
            "QW4B"
        }
    }

    fn header(self) -> [u8; 64] {
        let mut b = [0; 64];
        b[..5].copy_from_slice(b"SFM2\x64");
        b[5..9].copy_from_slice(self.name().as_bytes());
        let Shape {
            d,
            kv,
            f,
            layers,
            head,
            ..
        } = self.shape();
        for (i, n) in [self.size(), d, kv, f, layers, head, VOCAB, GROUP, CTX]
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
        let Shape {
            d, kv, f, layers, ..
        } = self.shape();
        if !layer(0, VOCAB, d) {
            return Err("numeric");
        }
        for i in 0..layers {
            // The final norm follows the embedding. Q,K,V share their code plane.
            if !layer(3 * d + 2 * kv + if i == 0 { d } else { 0 }, d + 2 * kv, d)
                || !layer(0, d, d)
                || !layer(0, f, d)
                || !layer(0, f, d)
                || !layer(0, d, f)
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
    PiFusedAvx2Mp,
    PiStreamAvx2Mp,
    PiBlockAvx2Mp,
    PiCopyAvx2Mp,
    PiBlockCopyAvx2Mp,
    PiGuideAvx2Mp,
    PiBlockGuideAvx2Mp,
    PiBlockGuidePool3,
    PiBlockGuidePool4,
}

impl Kernel {
    /// The original Pi route/trio weights only fit 0.5B. Larger targets
    /// disable that draft. Guide weights have to match the target width.
    /// A swap to a build without the optional 3B guide selects a plain kernel.
    pub fn for_format(self, format: Format) -> Self {
        if !format.is_large() {
            return self;
        }
        if format.is_coder3() && !crate::trio::HAS_GUIDE3 {
            match self {
                Self::PiGuideAvx2Mp => return Self::PiAvx2Mp,
                Self::PiBlockGuideAvx2Mp | Self::PiBlockGuidePool3 | Self::PiBlockGuidePool4 => {
                    return Self::PiBlockAvx2Mp
                }
                _ => {}
            }
        }
        match self {
            Self::PiRoute | Self::PiTrio => Self::Pi,
            Self::PiTrioWide => Self::PiWide,
            Self::PiTrioMp => Self::PiMp,
            Self::PiTrioFfn => Self::PiWideFfn,
            Self::PiTrioWideMp => Self::PiWideMp,
            Self::PiTrioAvx2Mp => Self::PiAvx2Mp,
            k => k,
        }
    }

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
            "pi-fused-avx2-mp" => Some(Self::PiFusedAvx2Mp),
            "pi-stream-avx2-mp" => Some(Self::PiStreamAvx2Mp),
            "pi-block-avx2-mp" => Some(Self::PiBlockAvx2Mp),
            "pi-copy-avx2-mp" => Some(Self::PiCopyAvx2Mp),
            "pi-block-copy-avx2-mp" => Some(Self::PiBlockCopyAvx2Mp),
            "pi-guide-avx2-mp" => Some(Self::PiGuideAvx2Mp),
            "pi-block-guide-avx2-mp" => Some(Self::PiBlockGuideAvx2Mp),
            "pi-block-guide-avx2-pool3" => Some(Self::PiBlockGuidePool3),
            "pi-block-guide-avx2-pool4" => Some(Self::PiBlockGuidePool4),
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
            Self::PiFusedAvx2Mp => "pi-fused-avx2-mp",
            Self::PiStreamAvx2Mp => "pi-stream-avx2-mp",
            Self::PiBlockAvx2Mp => "pi-block-avx2-mp",
            Self::PiCopyAvx2Mp => "pi-copy-avx2-mp",
            Self::PiBlockCopyAvx2Mp => "pi-block-copy-avx2-mp",
            Self::PiGuideAvx2Mp => "pi-guide-avx2-mp",
            Self::PiBlockGuideAvx2Mp => "pi-block-guide-avx2-mp",
            Self::PiBlockGuidePool3 => "pi-block-guide-avx2-pool3",
            Self::PiBlockGuidePool4 => "pi-block-guide-avx2-pool4",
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
        matches!(self, Self::PiAvx2Mp | Self::PiTrioAvx2Mp) || self.fused()
    }

    pub(crate) fn pool(self) -> Option<usize> {
        match self {
            Self::PiBlockGuidePool3 => Some(3),
            Self::PiBlockGuidePool4 => Some(4),
            _ => None,
        }
    }

    pub(crate) fn fused(self) -> bool {
        matches!(
            self,
            Self::PiFusedAvx2Mp
                | Self::PiStreamAvx2Mp
                | Self::PiBlockAvx2Mp
                | Self::PiCopyAvx2Mp
                | Self::PiBlockCopyAvx2Mp
                | Self::PiGuideAvx2Mp
                | Self::PiBlockGuideAvx2Mp
        ) || self.pool().is_some()
    }

    pub fn stream(self) -> bool {
        self.fused() && self != Self::PiFusedAvx2Mp
    }

    pub fn block(self) -> bool {
        matches!(
            self,
            Self::PiBlockAvx2Mp | Self::PiBlockCopyAvx2Mp | Self::PiBlockGuideAvx2Mp
        ) || self.pool().is_some()
    }

    /// Only these 8-row AVX2 modes are included in the port comparison.
    pub fn port_trial(self) -> bool {
        matches!(self, Self::PiBlockAvx2Mp | Self::PiBlockGuideAvx2Mp) || self.pool().is_some()
    }

    pub fn guided(self) -> bool {
        matches!(self, Self::PiGuideAvx2Mp | Self::PiBlockGuideAvx2Mp) || self.pool().is_some()
    }

    pub(crate) fn lookahead(self) -> usize {
        match self {
            Self::PiCopyAvx2Mp
            | Self::PiBlockCopyAvx2Mp
            | Self::PiGuideAvx2Mp
            | Self::PiBlockGuideAvx2Mp
            | Self::PiBlockGuidePool3
            | Self::PiBlockGuidePool4 => 3,
            _ => 0,
        }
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
        ) || self.fused()
    }
}

#[derive(Clone, Copy, Default)]
pub struct Options {
    pub format: Format,
    pub kernel: Kernel,
}

impl Options {
    // Give each (kernel, image layout) pair a distinct KV reuse key.
    pub(crate) fn prefix_mode(self) -> u8 {
        const FORMATS: usize = Format::ALL.len();
        const _: () = assert!((Kernel::PiBlockGuidePool4 as usize + 1) * FORMATS <= 256);
        (self.kernel as u8) * FORMATS as u8 + self.format as u8
    }
}

#[test]
fn fixed_formats() {
    assert_eq!(
        Format::ALL.map(Format::size),
        [
            309_012_032,
            278_139_456,
            965_310_528,
            868_837_440,
            1_929_527_360,
            1_736_671_296
        ]
    );
    for f in Format::ALL {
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

#[test]
fn learned_drafts_are_width_specific() {
    for format in Format::ALL.into_iter().filter(|f| f.is_large()) {
        for (draft, plain) in [
            (Kernel::PiRoute, Kernel::Pi),
            (Kernel::PiTrio, Kernel::Pi),
            (Kernel::PiTrioWide, Kernel::PiWide),
            (Kernel::PiTrioMp, Kernel::PiMp),
            (Kernel::PiTrioFfn, Kernel::PiWideFfn),
            (Kernel::PiTrioWideMp, Kernel::PiWideMp),
            (Kernel::PiTrioAvx2Mp, Kernel::PiAvx2Mp),
        ] {
            assert!(draft.routed());
            assert_eq!(draft.for_format(format), plain);
            assert_eq!(plain.for_format(format), plain);
            assert_eq!(draft.for_format(Format::QW41), draft);
            assert_eq!(draft.for_format(Format::QW4B), draft);
        }
        assert_eq!(Kernel::PiTwin.for_format(format), Kernel::PiTwin);
    }
}

#[test]
fn guide_selection_follows_the_loaded_profile() {
    for (guide, plain) in [
        (Kernel::PiGuideAvx2Mp, Kernel::PiAvx2Mp),
        (Kernel::PiBlockGuideAvx2Mp, Kernel::PiBlockAvx2Mp),
        (Kernel::PiBlockGuidePool3, Kernel::PiBlockAvx2Mp),
        (Kernel::PiBlockGuidePool4, Kernel::PiBlockAvx2Mp),
    ] {
        for f in Format::ALL {
            let available = !f.is_coder3() || crate::trio::HAS_GUIDE3;
            assert_eq!(guide.for_format(f), if available { guide } else { plain });
        }
    }
}

#[test]
fn large_header_matches_the_packer() {
    for (f, n, d, ff, layers) in [
        (Format::QW41Large, 965_310_528, 1536, 8960, 28),
        (Format::QW4BLarge, 868_837_440, 1536, 8960, 28),
        (Format::QW41Coder3, 1_929_527_360, 2048, 11008, 36),
        (Format::QW4BCoder3, 1_736_671_296, 2048, 11008, 36),
    ] {
        let h = f.header();
        assert_eq!(h[..5], *b"SFM2\x64");
        for (i, v) in [n, d, 256, ff, layers, 128, 151936, 32, 4096]
            .into_iter()
            .enumerate()
        {
            assert_eq!(crate::sfm::u32at(&h, 12 + 4 * i), v);
        }
        assert_eq!(&h[48..], &[0; 16]);
        assert_eq!(Format::from_size(n as usize + 1), None);
    }
}
