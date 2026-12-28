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
}

impl Port {
    pub const ALL: [Self; 10] = [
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
        }
    }

    pub fn parse(name: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|v| v.name() == name)
    }
}

#[derive(Default)]
#[cfg_attr(not(target_arch = "x86_64"), allow(dead_code))]
pub(crate) struct Trial {
    pub port: Port,
    pub timed: bool,
    pub ticks: AtomicU64,
    pub blocks: [AtomicUsize; 3],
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
        for (total, count) in self.blocks.iter().zip([n % 2, (n / 2) % 2, n / 4]) {
            if count != 0 && panels != 0 {
                total.fetch_add(count * panels, Ordering::Relaxed);
            }
        }
    }

    pub(crate) fn snapshot(&self) -> [usize; 3] {
        core::array::from_fn(|i| self.blocks[i].load(Ordering::Relaxed))
    }
}

#[test]
fn distinct_protocol_names() {
    for p in Port::ALL {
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
    let [one, two, four] = trial.snapshot();
    assert_eq!([one, two, four], [8 * 64, 8 * 64, 28 * 64]);
    assert_eq!(one + 2 * two + 4 * four, 64 * 16 * 17 / 2);
    assert_eq!(trial.ticks.load(Ordering::Relaxed), 0);
}
