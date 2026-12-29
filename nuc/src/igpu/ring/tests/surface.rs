use super::*;

const SCREEN_PTE: u64 = 0x9000_0001;
fn fill(bus: &mut Mock, window: Window, first: u64, step: u64) {
    for n in 0..PAGES + 2 {
        bus.pt
            .insert(window.pte(0) - 8 + (n * 8) as u64, first + n as u64 * step);
    }
}
fn alias_bus() -> Mock {
    let mut b = Mock::cold();
    b.pt.insert(PTE_BASE, SCREEN_PTE);
    for a in WINDOWS {
        fill(&mut b, Window(a), 0x5043_2001, 0);
    }
    fill(
        &mut b,
        Window(STRIP),
        SCREEN_PTE + STRIP as u64 - PAGE as u64,
        PAGE as u64,
    );
    b
}
fn inspect(bus: &mut Mock) -> scan::Report {
    let mut report = scan::Report::default();
    scan::inspect(bus, Some(SCREEN_PTE - 1), &mut report, Idle::default()).unwrap();
    report
}
struct View(Rc<Mem>, bool);
impl Buffer for View {
    fn word(&self, index: usize) -> u32 {
        self.0.word(index)
    }
    fn attached(&self, im: &Image) -> Result<()> {
        assert_eq!(im.window.addr(), STRIP);
        if self.1 {
            Ok(())
        } else {
            Err("aperture-mismatch")
        }
    }
}
fn surface() -> (Mock, Image, View) {
    let mut b = alias_bus();
    let report = inspect(&mut b);
    let im = Image::from_plan(report.choice(true).unwrap(), 0x3000_0000).unwrap();
    let ram = Rc::new(Mem(RefCell::new(im.words.clone())));
    b.ram = Some(ram.clone());
    (b, im, View(ram, true))
}
#[test]
fn scan_distinguishes_scratch_and_invalid_without_writing() {
    let mut b = alias_bus();
    let r = inspect(&mut b);
    assert!(r.in_stolen && r.free.is_none() && r.display.is_some());
    for s in r.windows {
        assert_eq!((s.zero, s.present, s.same, s.sequential), (0, 98, 98, 1));
    }
    assert_eq!(r.strip.sequential, 98);
    assert!(r.choice(false).is_err());
    for val in [u64::MAX, 0xffff_ffff_ffff_fffe, 0x1001] {
        fill(&mut b, Window(WINDOWS[1]), val, 0);
        assert!(inspect(&mut b).free.is_none());
    }
    fill(&mut b, Window(WINDOWS[3]), 0x1234_5000, 0);
    assert!(inspect(&mut b).choice(true).is_err());
    fill(&mut b, Window(WINDOWS[4]), 0, 0);
    assert_eq!(inspect(&mut b).choice(false).unwrap().window.0, WINDOWS[4]);
    assert!(b.writes.is_empty());
}
#[test]
fn invalid_nonzero_mapping_is_restored_exactly() {
    let mut b = alias_bus();
    fill(&mut b, Window(WINDOWS[0]), 0x1234_5000, 0);
    let r = inspect(&mut b);
    let im = Image::from_plan(r.choice(false).unwrap(), 0x2000_0000).unwrap();
    let mem = Mem(RefCell::new(im.words.clone()));
    let old = b.pt.clone();
    run(&mut b, &mem, &im, false, &mut Trial::default()).unwrap();
    assert_eq!(b.pt, old);
}
#[test]
fn broken_linear_layout_overlap_and_out_of_bounds_are_refused() {
    let mut b = alias_bus();
    let r = inspect(&mut b);
    let p = r.choice(true).unwrap();
    for dma in [
        0x9000_0000,
        0x8fff_f000,
        0x907e_8000,
        0x1_0000_0000,
        u64::MAX,
    ] {
        assert!(Image::from_plan(p, dma).is_err());
    }
    let w = Window(STRIP);
    for i in 0..PAGES + 2 {
        let at = w.pte(0) - 8 + i as u64 * 8;
        assert_eq!(Window::is_strip_pte(at), (1..=PAGES).contains(&i));
        assert_eq!(pte_access(at, true), (1..=PAGES).contains(&i));
        *b.pt.get_mut(&at).unwrap() ^= 4096;
        assert!(inspect(&mut b).choice(true).is_err());
        *b.pt.get_mut(&at).unwrap() ^= 4096;
    }
    assert!(b.writes.is_empty());
}
#[test]
fn screen_posted_failures_and_alias_check_restore_the_original_entries() {
    let (mut b, im, mut view) = surface();
    let old = b.pt.clone();
    for n in 1..=PAGES + 4 {
        b.writes.clear();
        b.fail_at = n;
        let mut t = Trial::default();
        assert!(run(&mut b, &view, &im, true, &mut t).is_err());
        assert!(t.touched && !t.pinned && !t.submitted);
        assert_eq!(b.pt, old);
    }
    b.fail_at = 0;
    view.1 = false;
    let mut t = Trial::default();
    assert_eq!(
        run(&mut b, &view, &im, true, &mut t),
        Err("aperture-mismatch")
    );
    assert!(!t.submitted && t.touched && !t.pinned);
    assert_eq!(b.pt, old);
    view.1 = true;
    for execute in [false, false, false, true] {
        let mut t = Trial::default();
        run(&mut b, &view, &im, execute, &mut t).unwrap();
        assert_eq!(t.submitted, execute);
        assert_eq!(t.drained, execute);
        assert_eq!((t.bound, t.detached), (96, 96));
        assert_eq!(b.pt, old);
    }
}
#[test]
fn cannot_mix_paths_or_submit_before_three_successes() {
    use scan::next;
    for (dry, submit, other) in [
        ("IGPU MAP", "IGPU ALU", "IGPU DOT"),
        ("IGPU STRIP", "IGPU DOT", "IGPU ALU"),
    ] {
        let mut stage = 0;
        for op in ["IGPU PROBE", "IGPU SCAN", dry, dry, dry] {
            assert!(next(stage, submit).is_err());
            assert!(next(stage, other).is_err());
            stage = next(stage, op).unwrap().1;
        }
        assert!(next(stage, dry).is_err());
        assert!(next(stage, other).is_err());
        assert_eq!(next(stage, submit).unwrap().1, 0);
    }
    assert!(next(1, "IGPU STRIP").is_err());
    assert!(next(6, "IGPU PROBE").is_err());
    assert!(next(4, "IGPU STRIP").is_err());
    assert!(next(7, "IGPU MAP").is_err());
}

#[cfg(feature = "native-session")]
mod session {
    use super::*;

    const END: u32 = 0x3200;
    fn complete(previous: Idle, csb: u32) -> Trial {
        Trial {
            previous,
            csb,
            status: 0x18001,
            status_hi: (u32::from(previous.count()) + 1) << 5,
            mi: 0x200,
            head: END,
            tail: END,
            start: Window(STRIP).page(COMMANDS),
            ctl: 0x3000,
            ccid: 0x80,
            tags: [stream::TAG; 3],
            touched: true,
            bound: PAGES,
            detached: PAGES,
            drained: true,
            submitted: true,
            times: Some([1; head::STAMPS]),
            ..Trial::default()
        }
    }

    fn ready() -> (Mock, Image, View, Idle) {
        let (mut bus, im, view) = surface();
        let prior = complete(Idle::default(), 0x1001);
        for (reg, value) in [
            (STATUS, prior.status),
            (STATUS + 4, prior.status_hi),
            (CSB, prior.csb),
            (0x2030, END),
            (0x2034, END),
            (0x2038, prior.start),
            (0x203c, prior.ctl),
            (0x2180, prior.ccid),
        ] {
            bus.regs.insert(reg, value);
        }
        (bus, im, view, Idle::completed(&prior, END).unwrap())
    }

    #[cfg(feature = "native-generate")]
    #[test]
    fn generation_never_reuses_a_context_id_or_accepts_an_unfinished_launch() {
        let prior = Idle::default();
        assert!(Idle::generated(&complete(prior, 0x1001), END).is_err());
        let mut receipt = Idle::completed(&complete(prior, 0x1001), END).unwrap();
        let im = surface().1;
        for id in 2..=0x7ff {
            let mut r = complete(receipt, if id % 2 == 0 { 0x2002 } else { 0x1001 });
            assert_eq!(
                (receipt.descriptor(&im) >> 37) & 0x7ff,
                u64::from(id as u16)
            );
            r.status_hi = (id - 1) << 5;
            assert!(Idle::generated(&r, END).is_err());
            r.status_hi = id << 5;
            r.pinned = true;
            assert!(Idle::generated(&r, END).is_err());
            r.pinned = false;
            receipt = Idle::generated(&r, END).unwrap();
            assert_eq!(receipt.serial(), id as u16);
            assert_eq!(receipt.count(), 1);
        }
        let mut illegal = complete(receipt, 0x2002);
        illegal.status_hi = 0;
        assert!(Idle::generated(&illegal, END).is_err());
    }

    #[test]
    fn session_compares_each_register_and_the_entire_queue() {
        let (mut bus, im, view, receipt) = ready();
        let mut s = Snapshot {
            active: [1, 1],
            samples: [
                0, 7, END, END, 0x7c8000, 0x3000, 0, 0x200, 0x18001, 0x20, 0, 0x1001, 2, 3, END,
            ],
            ..Default::default()
        };
        receipt.snapshot(&s).unwrap();
        assert!(Idle::default().snapshot(&s).is_err());
        for i in 0..15 {
            s.samples[i] ^= 1;
            assert!(receipt.snapshot(&s).is_err(), "register {i}");
            s.samples[i] ^= 1;
        }
        receipt.check(&mut bus).unwrap();
        assert!(Idle::default().check(&mut bus).is_err());
        for at in [
            STATUS,
            STATUS + 4,
            MI,
            CSB,
            0x229c,
            HWS,
            0x2030,
            0x2034,
            0x2038,
            0x203c,
            0x2180,
            FAULT,
        ]
        .into_iter()
        .chain((0..16).map(|i| SQ + 4 * i))
        {
            *bus.regs.entry(at).or_default() ^= 1;
            let mut trial = Trial {
                previous: receipt,
                ..Trial::default()
            };
            assert!(run(&mut bus, &view, &im, true, &mut trial).is_err());
            assert!(bus.writes.is_empty());
            *bus.regs.entry(at).or_default() ^= 1;
        }
        let mut report = scan::Report::default();
        scan::inspect(&mut bus, Some(SCREEN_PTE - 1), &mut report, receipt).unwrap();
        assert_eq!(report.choice(true).unwrap().window.0, STRIP);
    }

    #[test]
    fn session_rewake_accepts_only_complete_tuples() {
        let (mut bus, im, view, receipt) = ready();
        // board-12a-stop: both heads, tail, start, ctl and ELS high
        // cleared together. The CSB pointer and ELS low did not reset.
        let mut s = Snapshot {
            active: [1, 1],
            samples: [0, 7, 0, 0, 0, 0, 0, 0x200, 0x18001, 0, 0, 0x1001, 2, 3, 0],
            ..Default::default()
        };
        let fields = [
            (2, 0x2030, END),
            (3, 0x2034, END),
            (4, 0x2038, 0x7c8000),
            (5, 0x203c, 0x3000),
            (9, STATUS + 4, 0x20),
        ];
        for mask in 0..32 {
            for (bit, (idx, reg, value)) in fields.into_iter().enumerate() {
                s.samples[idx] = if mask & (1 << bit) == 0 { 0 } else { value };
                bus.regs.insert(reg, s.samples[idx]);
            }
            s.samples[14] = s.samples[3];
            let ok = matches!(mask, 0 | 31);
            assert_eq!(receipt.snapshot(&s).is_ok(), ok);
            assert_eq!(receipt.check(&mut bus).is_ok(), ok);
            assert!(Idle::default().snapshot(&s).is_err());
            if !ok {
                let mut trial = Trial {
                    previous: receipt,
                    ..Trial::default()
                };
                assert!(run(&mut bus, &view, &im, true, &mut trial).is_err());
                assert!(bus.writes.is_empty());
            }
        }
        for (_, reg, _) in fields {
            bus.regs.insert(reg, 0);
        }
        for ccid in [1, 0x81, 0x1000, u32::MAX, 0] {
            bus.regs.insert(0x2180, ccid);
            assert_eq!(receipt.check(&mut bus).is_ok(), ccid == 0);
        }
        for reg in [STATUS, MI, CSB, FAULT, 0x229c, HWS, SQ, SQ + 60] {
            *bus.regs.entry(reg).or_default() ^= 1;
            assert!(receipt.check(&mut bus).is_err());
            *bus.regs.entry(reg).or_default() ^= 1;
        }
        let mut trial = Trial {
            previous: receipt,
            ..Trial::default()
        };
        run(&mut bus, &view, &im, true, &mut trial).unwrap();
        assert!(bus
            .writes
            .contains(&(SQ, (im.descriptor() & 0xffff_ffff) | 4)));
        assert!(trial.drained && trial.submitted && !trial.pinned);
    }

    #[test]
    fn session_takes_fresh_completion_and_rejects_stale_status() {
        for stale in [true, false] {
            let (mut bus, im, view, mut receipt) = ready();
            let prior_pt = bus.pt.clone();
            if stale {
                // The simulated bus always reports 0x7001 and writes all tags.
                bus.regs.insert(CSB, 0x7001);
                receipt = Idle::completed(&complete(Idle::default(), 0x7001), END).unwrap();
            }
            let mut trial = Trial {
                previous: receipt,
                ..Trial::default()
            };
            let result = run(&mut bus, &view, &im, true, &mut trial);
            assert!(bus.writes.contains(&(SQ + 4, 2 << 5)));
            assert!(trial.submitted);
            if stale {
                assert!(result.is_err() && trial.pinned && !trial.drained);
                assert_eq!(trial.detached, 0);
            } else {
                result.unwrap();
                assert!(trial.drained && !trial.pinned);
                assert_eq!(bus.pt, prior_pt);
                assert_eq!(trial.detached, PAGES);
            }
        }
    }

    #[cfg(feature = "native-rated")]
    #[test]
    fn rate_scope_covers_only_an_owned_warm_submission() {
        for fault in ["timeout", "moved", "unowned", "non-head", "stock"] {
            let (mut bus, mut im, view, receipt) = ready();
            let regs = [0x0004_0019, 0xe00, 12 << 23, 0];
            let saved = Some(rated::State::from_regs(regs, 1));
            for (offset, word) in head::weights::RPS.into_iter().zip(regs) {
                bus.regs.insert(offset, word);
            }
            bus.regs.insert(rated::GUC_STATUS, 1);
            let mut trial = Trial {
                previous: receipt,
                rate: rated::Record {
                    previous: saved,
                    initial: saved,
                    level: rated::Level::Rated,
                    ..Default::default()
                },
                ..Default::default()
            };
            im.full = true;
            bus.timeout = true;
            match fault {
                "moved" => {
                    bus.regs.insert(rated::REQUEST, 15 << 23);
                }
                "unowned" => {
                    bus.regs.insert(rated::GUC_STATUS, 0);
                }
                "non-head" => im.full = false,
                "stock" => trial.rate.level = rated::Level::Stock,
                _ => {}
            }
            assert!(run(&mut bus, &view, &im, true, &mut trial).is_err());
            let sequence: Vec<_> = bus
                .writes
                .iter()
                .copied()
                .filter(|&(at, _)| at == rated::REQUEST || at == LOAD)
                .collect();
            match fault {
                "timeout" => {
                    assert_eq!(
                        sequence,
                        [
                            (rated::REQUEST, 75 << 23),
                            (LOAD, 1),
                            (rated::REQUEST, 12 << 23)
                        ]
                    );
                    assert_eq!(trial.rate.restored, Some(12 << 23));
                    assert!(trial.pinned && trial.submitted && !trial.drained);
                }
                "stock" => assert_eq!(sequence, [(LOAD, 1)]),
                _ => assert!(sequence.is_empty() && !trial.submitted),
            }
        }
    }

    #[test]
    fn session_does_not_accept_failures_or_repeat_ids() {
        for fault in 0..17 {
            let mut t = complete(Idle::default(), 0x1001);
            match fault {
                0 => t.submitted = false,
                1 => t.drained = false,
                2 => t.pinned = true,
                3 => t.bound -= 1,
                4 => t.detached -= 1,
                5 => t.status = 1,
                6 => t.csb = 0x7007,
                7 => t.fault = 1,
                8 => t.head += 64,
                9 => t.tail += 64,
                10 => t.tags[2] = 0,
                11 => t.times = None,
                12 => t.mi |= 1,
                13 => t.ctl = 0x3001,
                14 => t.status_hi = 2 << 5,
                15 => t.ccid |= 1,
                _ => t.start = 0,
            }
            assert!(Idle::completed(&t, END).is_err());
        }
        let (_, im, _, mut receipt) = ready();
        assert_eq!(receipt.request("IGPU NEXT 2 low"), Ok(64));
        assert_eq!(receipt.request("IGPU NEXT 2 one"), Ok(112));
        assert_eq!(receipt.request("IGPU NEXT 2 two"), Ok(224));
        for mode in [
            "huge",
            "direct",
            "directhuge",
            "cache",
            "cachehuge",
            "llc",
            "llchuge",
        ] {
            let cmd = alloc::format!("IGPU NEXT 2 {mode}");
            assert_eq!(
                receipt.request(&cmd).is_ok(),
                cfg!(feature = "native-stream")
            );
        }
        for (name, limit) in [("ratedlow", 64), ("ratedone", 112), ("ratedtwo", 224)] {
            let got = receipt.request(&alloc::format!("IGPU NEXT 2 {name}"));
            if cfg!(feature = "native-rated") {
                assert_eq!(got, Ok(limit));
            } else {
                assert!(got.is_err());
            }
        }
        for mode in [
            "mid",
            "rated",
            "rateddirect",
            "ratedcache",
            "ratedllc",
            "ratedhuge",
            "rateddirecthuge",
            "ratedcachehuge",
            "ratedllchuge",
        ] {
            assert_eq!(
                receipt
                    .request(&alloc::format!("IGPU NEXT 2 {mode}"))
                    .is_ok(),
                cfg!(feature = "native-rated")
            );
        }
        for cmd in [
            "IGPU NEXT 2 ratedbase",
            "IGPU NEXT 2 rated0",
            "IGPU NEXT 2 midhuge",
            "IGPU NEXT 2 rated 1250",
            "IGPU NEXT 3 base",
            "IGPU NEXT 1 base",
            "IGPU NEXT 02 base",
            "IGPU NEXT +2 base",
            "IGPU NEXT 2 336",
            "IGPU NEXT 2 base ",
            "IGPU NEXT 2 low extra",
            "IGPU NEXT 2",
            "IGPU HEAD",
        ] {
            assert!(receipt.request(cmd).is_err(), "{cmd}");
        }
        // Cycle through a wrapped status buffer. Context IDs must not wrap.
        for i in 2..=Idle::LIMIT {
            let cmd = std::format!("IGPU NEXT {i} base");
            assert_eq!(receipt.request(&cmd), Ok(336));
            assert_eq!(receipt.descriptor(&im) >> 37, u64::from(i));
            assert_eq!(receipt.descriptor(&im) & 4, 4);
            let pos = (2 * u32::from(i) - 1) % 12;
            receipt = Idle::completed(&complete(receipt, pos * 0x1001), END).unwrap();
            assert!(receipt.request(&cmd).is_err());
        }
        assert!(receipt.request("IGPU NEXT 25 base").is_err());
        assert!(Idle::completed(&complete(receipt, 0x1001), END).is_err());
    }
}
