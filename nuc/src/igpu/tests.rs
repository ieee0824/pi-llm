use super::control::*;
use Domain::{Gt, Render};

fn tgl() -> Config {
    Config {
        id: TGL,
        class: 0x0300_0001,
        command: 6,
        pm: 0,
        bar: 0x60_0000_0004,
        base: 0x60_0000_0000,
        size: BAR_SIZE,
    }
}
#[derive(Default)]
struct Mock {
    writes: Vec<(Domain, bool)>,
    reads: Vec<u64>,
    bits: [u32; 2],
    pending: Option<(Domain, bool)>,
    lag: usize,
    time: usize,
    no_ack: Option<(Domain, bool)>,
    err_read: Option<u64>,
    err_write: Option<(Domain, bool)>,
}

impl Device for Mock {
    fn read(&mut self, r: u64) -> Result<u32> {
        self.reads.push(r);
        if self.err_read == Some(r) {
            return Err("injected");
        }
        match r {
            GT_ACK => Ok(self.bits[0]),
            RENDER_ACK => Ok(self.bits[1]),
            CORE => Ok(0),
            _ => {
                assert_eq!(self.bits, [1, 1]);
                assert!(SAMPLES.iter().any(|x| x.1 == r));
                Ok(r as u32)
            }
        }
    }
    fn request(&mut self, d: Domain, on: bool) -> Result<()> {
        self.writes.push((d, on));
        assert!(matches!(d.request(), 0xa188 | 0xa278));
        if self.no_ack != Some((d, on)) {
            self.pending = Some((d, on));
            self.lag = 2;
        }
        if self.err_write == Some((d, on)) {
            return Err("posted");
        }
        Ok(())
    }
    fn delay(&mut self) {
        self.time += 1;
        if let Some((d, on)) = self.pending {
            self.lag -= 1;
            if self.lag == 0 {
                self.bits[usize::from(d == Render)] = on as u32;
                self.pending = None;
            }
        }
    }
}

#[test]
fn gated_pci_access() {
    let c = tgl();
    for bad in [
        Config {
            id: 0x12348086,
            ..c
        },
        Config {
            class: 0x02000000,
            ..c
        },
        Config { command: 4, ..c },
        Config {
            bar: c.bar | 8,
            ..c
        },
        Config {
            bar: c.bar - 4,
            ..c
        },
        Config { pm: 3, ..c },
        Config {
            size: BAR_SIZE / 2,
            ..c
        },
        Config {
            base: 0,
            bar: 4,
            ..c
        },
        Config {
            base: 0x2000001,
            bar: 0x2000005,
            ..c
        },
    ] {
        let mut mock = Mock::default();
        assert!(measure(&mut mock, &bad, true, &mut Snapshot::default()).is_err());
        assert!(mock.reads.is_empty() && mock.writes.is_empty());
    }
}
#[test]
fn passive_and_occupied_never_write() {
    for bits in [
        [0, 0],
        [1, 0],
        [0, 1],
        [0, 4],
        [0, 0x8000],
        [1, 1],
        [u32::MAX, 0],
    ] {
        let mut m = Mock {
            bits,
            ..Mock::default()
        };
        let mut s = Snapshot::default();
        assert_eq!(
            measure(&mut m, &tgl(), false, &mut s).is_ok(),
            bits[0] != u32::MAX
        );
        if bits != [0, 0] {
            assert!(measure(&mut m, &tgl(), true, &mut s).is_err());
        }
        assert!(m.writes.is_empty() && !s.attempted);
        assert!(m
            .reads
            .iter()
            .all(|r| matches!(*r, GT_ACK | RENDER_ACK | CORE)));
    }
}
const ORDER: [(Domain, bool); 4] = [(Gt, true), (Render, true), (Render, false), (Gt, false)];
#[test]
fn delayed_ack_and_reverse_release() {
    let mut m = Mock::default();
    let mut s = Snapshot::default();
    measure(&mut m, &tgl(), true, &mut s).unwrap();
    assert_eq!(m.writes, ORDER);
    assert_eq!(s.active, [1, 1]);
    assert_eq!(s.after, [0, 0]);
    assert_eq!(m.bits, [0, 0]);
    assert_eq!(s.samples, SAMPLES.map(|x| x.1 as u32));
}

#[test]
fn failure_at_any_sample_or_submission_releases_both() {
    for (_, r) in SAMPLES {
        let mut m = Mock {
            err_read: Some(r),
            ..Mock::default()
        };
        assert_eq!(
            measure(&mut m, &tgl(), true, &mut Snapshot::default()),
            Err("injected")
        );
        assert_eq!(m.writes, ORDER);
        assert_eq!(m.bits, [0, 0]);
    }
    for domain in [Gt, Render] {
        let mut m = Mock {
            err_write: Some((domain, true)),
            ..Mock::default()
        };
        assert_eq!(
            measure(&mut m, &tgl(), true, &mut Snapshot::default()),
            Err("posted")
        );
        assert_eq!(m.writes.last(), Some(&(Gt, false)));
        assert!(m.writes.contains(&(domain, false)));
        assert_eq!(m.bits, [0, 0]);
    }
}
#[test]
fn timeout_and_failed_release_are_bounded() {
    for d in [Gt, Render] {
        for on in [true, false] {
            let mut m = Mock {
                no_ack: Some((d, on)),
                ..Mock::default()
            };
            let err = measure(&mut m, &tgl(), true, &mut Snapshot::default()).unwrap_err();
            assert_eq!(err, if on { "acquire-timeout" } else { "restore" });
            assert!(m.time >= 500 && m.time < 525);
            assert_eq!(m.writes.last(), Some(&(Gt, false)));
            if on {
                assert_eq!(m.bits, [0, 0]);
            }
        }
    }
}
