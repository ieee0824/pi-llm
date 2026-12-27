//! ARM1176 control-flow test for the real Twin, Route, Guide and penalty.
//! Matrix products and the target logits are fixtures; no GPU is emulated.
#![no_std]
#![no_main]
#![allow(dead_code)]
mod text {
    pub const PIECES: usize = 151665;
}
mod sfm {
    pub fn u32at(b: &[u8], p: usize) -> u32 {
        u32::from_le_bytes(b[p..p + 4].try_into().unwrap())
    }
}
mod accel {
    pub fn active() -> bool {
        unsafe { super::GPU }
    }
}
mod net {
    pub const D: usize = 896;
    pub const CTX: usize = 4096;
    pub const VOCAB: usize = 151936;
    #[path = "penalty.rs"]
    pub mod penalty;
    #[path = "twin.rs"]
    pub mod twin;
    include!("net/eos.rs");
    pub fn interrupted() -> bool {
        unsafe { super::STOP }
    }
    pub fn exp(a: f32) -> f32 {
        if a == 0. {
            1.
        } else {
            0.
        }
    }
    pub fn sqrt(_: f64) -> f64 {
        1.
    }
    pub fn vector<'a>(_: &mut &'a [u8], _: usize) -> &'a [f32] {
        &[]
    }
    pub fn norm(x: &[f32], _: &[f32], y: &mut [f32]) {
        y.copy_from_slice(x)
    }
    #[derive(Clone, Copy)]
    pub struct Matrix<'a>(core::marker::PhantomData<&'a [u8]>);
    impl<'a> Matrix<'a> {
        pub fn read(raw: &mut &'a [u8], m: usize, n: usize) -> Self {
            if m != VOCAB {
                *raw = &raw[m * n * 5 / 8..]
            }
            Self(core::marker::PhantomData)
        }
        pub fn extract(&self, _id: usize, dst: &mut [f32]) {
            dst.fill(0.)
        }
        // The real guide and route see an unambiguous first class.
        pub fn apply(&self, _input: &[f32], output: &mut [f32]) {
            output.fill(0.);
            output[0] = 100.;
        }
    }
    pub struct Prediction {
        pub best: usize,
        pub second: usize,
    }
    fn pred(i: usize) -> Prediction {
        Prediction {
            best: i,
            second: 77,
        }
    }
    pub struct Index {
        pub penalty: [penalty::Mask; 2],
        pub answer: [usize; 2],
        pub joints: usize,
    }
    impl Index {
        fn joint(
            &mut self,
            _: Matrix,
            choice: usize,
            _: &[f32],
            _: &mut [f32],
            #[cfg(feature = "qwen-mask-overlap")] repeat: (penalty::Rule, &[usize]),
        ) -> Option<[Prediction; 2]> {
            #[cfg(feature = "qwen-mask-overlap")]
            self.penalty[1].prepare(repeat.0, repeat.1, Some(choice));
            assert_eq!(choice, draft());
            self.joints += 1;
            Some([pred(self.answer[0]), pred(self.answer[1])])
        }
    }
    struct Clock;
    impl Clock {
        fn mark(&self, _: usize) {}
    }
    pub struct Network {
        pub a: [f32; 2 * D],
        pub x: [f32; 2 * D],
        pub index: Index,
        clock: Clock,
        logits: [f32; 2],
        pub kv: [usize; CTX],
        pub writes: usize,
        pub calls: usize,
    }
    impl Network {
        fn advance(
            &mut self,
            _: &[u8],
            pos: usize,
            ids: &[usize],
            last: bool,
            mut progress: impl FnMut(usize),
        ) -> Option<Prediction> {
            assert!(pos + ids.len() <= CTX);
            self.kv[pos..pos + ids.len()].copy_from_slice(ids);
            self.writes += ids.len();
            self.calls += 1;
            for l in [6, 12, 18, 24] {
                progress(l);
                if interrupted() {
                    return None;
                }
            }
            if last {
                Some(pred(self.index.answer[0]))
            } else {
                None
            }
        }
        fn predict(&self, _: Matrix, _: &[f32], i: usize) -> Option<Prediction> {
            Some(pred(self.index.answer[i]))
        }
    }
    fn draft() -> usize {
        let data = include_bytes!(concat!(env!("SARA_ASSETS"), "/draft.bin"));
        super::sfm::u32at(data, data.len() - 4096) as usize
    }
    pub fn exercise(rule: penalty::Rule) {
        let choice = draft();
        assert!(!is_eos(choice));
        let other = (choice + 1) % 1000;
        let mut ids = [other; CTX];
        let mut net: Network = unsafe { core::mem::zeroed() };
        let file = [0u8; 64];
        let run =
            |t: &mut twin::Twin, n: &mut Network, input: &[usize], more: bool, cancel: bool| {
                let seq = &input[input.len() - 1..];
                n.index.penalty[0].prepare(rule, seq, None);
                t.next(n, &file, input, more, (rule, seq), |layer| {
                    if layer == 12 && cancel {
                        unsafe { super::STOP = true }
                    }
                })
                .map(|p| p.best)
            };
        // At the context boundary no proposal is legal. Likewise if only
        // one output position is left, even with room in the KV array.
        for (len, more) in [(CTX, true), (CTX - 1, false), (24, false)] {
            let mut t = twin::Twin::default();
            let w = net.writes;
            net.index.answer = [5, 7];
            assert_eq!(run(&mut t, &mut net, &ids[..len], more, false), Some(5));
            assert_eq!((net.writes - w, t.tries, t.hits), (1, 0, 0));
        }
        // The two last physical rows fit exactly. Returning the accepted
        // second ID must not perform any extra call, even at len==CTX.
        for stop in [false, true] {
            let mut t = twin::Twin::default();
            net.index.answer = [choice, 151645];
            let w = net.writes;
            assert_eq!(
                run(&mut t, &mut net, &ids[..CTX - 1], true, false),
                Some(choice)
            );
            assert_eq!(net.kv[CTX - 1], choice);
            ids[CTX - 1] = choice;
            let v = run(&mut t, &mut net, &ids, false, stop);
            if stop {
                assert!(v.is_none() && interrupted());
                unsafe {
                    super::STOP = false;
                }
                assert_eq!(t.hits, 0)
            } else {
                assert!(is_eos(v.unwrap()) && t.hits == 1);
            }
            assert_eq!((net.writes - w, t.tries), (2, 1));
            ids[CTX - 1] = other;
        }
        // A rejected slot must be overwritten by the committed token.
        let mut t = twin::Twin::default();
        net.index.answer = [other, 151643];
        let w = net.writes;
        assert_eq!(
            run(&mut t, &mut net, &ids[..CTX - 1], true, false),
            Some(other)
        );
        assert_eq!(net.kv[CTX - 1], choice);
        net.index.answer = [13, 14];
        assert_eq!(run(&mut t, &mut net, &ids, false, false), Some(13));
        assert_eq!(net.kv[CTX - 1], other);
        assert_eq!((net.writes - w, t.tries, t.hits), (3, 1, 0));
        let mut t = twin::Twin::default();
        net.index.answer = [151643, choice];
        assert!(is_eos(
            run(&mut t, &mut net, &ids[..5], true, false).unwrap()
        ));
        assert_eq!((t.tries, t.hits), (1, 0));
        let mut t = twin::Twin::default();
        let before = net.index.joints;
        assert!(run(&mut t, &mut net, &ids[..5], true, true).is_none() && interrupted());
        assert_eq!(net.index.joints, before);
        unsafe {
            super::STOP = false;
        }
        // Fresh request after a cancellation must have no queued token.
        let mut t = twin::Twin::default();
        net.index.answer = [other, choice];
        assert_eq!(run(&mut t, &mut net, &ids[..5], false, false), Some(other));
        assert_eq!((t.hits, t.tries), (0, 0));
    }
}
static mut GPU: bool = false;
static mut STOP: bool = false;
fn exit(status: u32) -> ! {
    let args = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456",in("r0") 0x20u32,in("r1") args.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(p: &core::panic::PanicInfo) -> ! {
    exit(p.location().map_or(252, |l| l.line() % 249))
}
#[no_mangle]
pub extern "C" fn generate() -> ! {
    for g in [false, true] {
        unsafe {
            GPU = g;
        }
        for r in [
            net::penalty::Rule::OFF,
            net::penalty::Rule {
                order: 4,
                hundredths: 120,
            },
        ] {
            net::exercise(r)
        }
    }
    exit(250)
}
