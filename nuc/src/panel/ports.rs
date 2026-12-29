//! The PORT experiment is independent of the draft and thread policy.
//! Only the scratch-only microbenchmark may select the expanded layout.
use core::sync::atomic::{AtomicU64, AtomicUsize, Ordering};

#[repr(u8)]
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum Port {
    #[default]
    Stock = 0,
    Gpr,
    Direct,
    Pipe,
    Shuffle,
    Fold,
    Split,
    Mix,
    SplitOne,
    Expanded,
    Yword,
    Ybyte,
    Zword,
    Zbyte,
    ZwordPf,
    ZbytePf,
    Zword3,
    Zswap,
    Zvbmi,
    Zlocal,
    Zpair,
    Ztable,
    Zgrain,
    Znext,
}

impl Port {
    pub const AVX2: [Self; 10] = [
        Self::Stock,
        Self::Gpr,
        Self::Direct,
        Self::Pipe,
        Self::Shuffle,
        Self::Fold,
        Self::Split,
        Self::Mix,
        Self::SplitOne,
        Self::Expanded,
    ];

    pub const VNNI: [Self; 8] = [
        Self::Yword,
        Self::Ybyte,
        Self::Zword,
        Self::Zbyte,
        Self::ZwordPf,
        Self::ZbytePf,
        Self::Zword3,
        Self::Zswap,
    ];

    // Keep VNNICHECK's portable feature set and wire contract intact.
    pub const PAIR: [Self; 3] = [Self::Zvbmi, Self::Zlocal, Self::Zpair];

    pub const FFN: [Self; 3] = [Self::Ztable, Self::Zgrain, Self::Znext];

    pub fn vbmi(self) -> bool {
        matches!(self, Self::Zvbmi | Self::Zpair) || Self::FFN.contains(&self)
    }

    pub fn local(self) -> bool {
        matches!(self, Self::Zlocal | Self::Zpair) || Self::FFN.contains(&self)
    }

    pub fn vnni(self) -> bool {
        Self::VNNI.contains(&self) || Self::PAIR.contains(&self) || Self::FFN.contains(&self)
    }

    pub fn zmm(self) -> bool {
        self.triples()
            || matches!(
                self,
                Self::Zword | Self::Zbyte | Self::ZwordPf | Self::ZbytePf
            )
    }

    pub fn triples(self) -> bool {
        matches!(self, Self::Zword3 | Self::Zswap)
            || Self::PAIR.contains(&self)
            || Self::FFN.contains(&self)
    }

    pub fn lanes(self, kernel: crate::model::Kernel) -> usize {
        if self.zmm() && kernel.port_trial() {
            16
        } else if kernel.block() {
            8
        } else {
            4
        }
    }

    pub(super) fn byte_dot(self) -> bool {
        matches!(self, Self::Ybyte | Self::Zbyte | Self::ZbytePf)
    }

    pub fn name(self) -> &'static str {
        match self {
            Self::Stock => "stock",
            Self::Gpr => "gpr",
            Self::Direct => "direct",
            Self::Pipe => "pipe",
            Self::Shuffle => "shuffle",
            Self::Fold => "fold",
            Self::Split => "split",
            Self::Mix => "mix",
            Self::SplitOne => "split1",
            Self::Expanded => "expanded",
            Self::Yword => "yword",
            Self::Ybyte => "ybyte",
            Self::Zword => "zword",
            Self::Zbyte => "zbyte",
            Self::ZwordPf => "zwordpf",
            Self::ZbytePf => "zbytepf",
            Self::Zword3 => "zword3",
            Self::Zswap => "zswap",
            Self::Zvbmi => "zvbmi",
            Self::Zlocal => "zlocal",
            Self::Zpair => "zpair",
            Self::Ztable => "ztable",
            Self::Zgrain => "zgrain",
            Self::Znext => "znext",
        }
    }

    pub fn parse(name: &str) -> Option<Self> {
        Self::AVX2
            .into_iter()
            .chain(Self::VNNI)
            .chain(Self::PAIR)
            .chain(Self::FFN)
            .find(|v| v.name() == name)
    }
}

#[derive(Default)]
#[cfg_attr(not(target_arch = "x86_64"), allow(dead_code))]
pub(crate) struct Trial {
    pub port: Port,
    pub timed: bool,
    pub shadow: bool,
    pub batch_finish: bool,
    pub checked: AtomicUsize,
    pub mismatches: AtomicUsize,
    pub ticks: AtomicU64,
    pub blocks: [AtomicUsize; 4],
}

impl Trial {
    pub(crate) fn new(port: Port, timed: bool) -> Self {
        Self {
            port,
            timed,
            ..Default::default()
        }
    }

    #[cfg(target_arch = "x86_64")]
    pub(super) fn record(&self, n: usize, panels: usize, ticks: u64) {
        if self.timed {
            self.ticks.fetch_add(ticks, Ordering::Relaxed);
        }
        let counts = if self.port.triples() && n % 4 == 3 {
            [0, 0, 1, n / 4]
        } else {
            [n % 2, (n / 2) % 2, 0, n / 4]
        };
        for (total, count) in self.blocks.iter().zip(counts) {
            if count != 0 && panels != 0 {
                total.fetch_add(count * panels, Ordering::Relaxed);
            }
        }
    }

    pub(crate) fn snapshot(&self) -> [usize; 4] {
        core::array::from_fn(|i| self.blocks[i].load(Ordering::Relaxed))
    }
}

#[test]
fn distinct_protocol_names() {
    for p in Port::AVX2
        .into_iter()
        .chain(Port::VNNI)
        .chain(Port::PAIR)
        .chain(Port::FFN)
    {
        assert_eq!(Port::parse(p.name()), Some(p));
    }
    for bad in ["", "split ", "split2", "expanded\n", "STOCK"] {
        assert_eq!(Port::parse(bad), None);
    }
    assert_eq!(Port::default(), Port::Stock);
}

#[cfg(target_arch = "x86_64")]
#[test]
fn record_is_per_batch_not_per_input() {
    let trial = Trial::new(Port::Fold, false);
    for n in 1..=16 {
        trial.record(n, 64, 123);
    }
    let [one, two, three, four] = trial.snapshot();
    assert_eq!(three, 0);
    assert_eq!([one, two, four], [8 * 64, 8 * 64, 28 * 64]);
    assert_eq!(one + 2 * two + 4 * four, 64 * 16 * 17 / 2);
    assert_eq!(trial.ticks.load(Ordering::Relaxed), 0);
    for port in [Port::Zword3, Port::Zswap]
        .into_iter()
        .chain(Port::PAIR)
        .chain(Port::FFN)
    {
        let fused = Trial::new(port, false);
        for n in 1..=16 {
            fused.record(n, 64, 123);
        }
        let [a, b, c, d] = fused.snapshot();
        assert_eq!([a, b, c, d], [4 * 64, 4 * 64, 4 * 64, 28 * 64]);
        assert_eq!(a + 2 * b + 3 * c + 4 * d, 64 * 16 * 17 / 2);
    }
}
