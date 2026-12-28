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
    scan::inspect(bus, Some(SCREEN_PTE - 1), &mut report).unwrap();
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
