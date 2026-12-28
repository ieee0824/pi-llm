//! One resident gate per layer. Only 16-position prefill batches enter here.
//! All attention, up, SwiGLU, down, decode and vocabulary scoring stay on CPU.
use super::{
    bench::execute,
    compare,
    opencl::{Compute, Projection},
    Result,
};
#[cfg(target_os = "macos")]
use pillm_nuc::panel::projection;
use pillm_nuc::{
    panel::projection::{Prefill, Request, FFN, GATE_BYTES, INPUT_BYTES, LAYERS},
    Engine,
};
use std::{
    cell::{Cell, RefCell},
    rc::Rc,
    time::Instant,
};

const POSITIONS: usize = 16;
const OUTPUT: usize = POSITIONS * FFN;
const DATA: &str = include_str!("prefill.tsv");

pub(crate) struct Gates {
    layers: Vec<(usize, RefCell<Projection>)>,
    reference: RefCell<Vec<f32>>,
    audit: Cell<bool>,
    calls: Cell<usize>,
    checked: Cell<usize>,
}

impl Prefill for Gates {
    fn gate(
        &self,
        packed: &[u8],
        inputs: &[u8],
        out: &mut [f32],
        up: &mut dyn FnMut(),
        reference: &mut dyn FnMut(&mut [f32]),
    ) -> Result<()> {
        let (addr, device) = &self.layers[self.calls.get() % LAYERS];
        if packed.as_ptr() as usize != *addr
            || packed.len() != GATE_BYTES
            || inputs.len() != POSITIONS * INPUT_BYTES
            || out.len() != OUTPUT
        {
            return Err("gate order, identity or shape".into());
        }
        let mut gpu = device.borrow_mut();
        let pending = gpu.start(inputs, 0, FFN)?;
        up();
        pending.finish(out)?;
        if self.audit.get() {
            let mut expected = self.reference.borrow_mut();
            expected.fill(f32::NAN);
            reference(&mut expected);
            compare(&expected, out)?;
            self.checked.set(self.checked.get() + out.len());
        }
        self.calls.set(self.calls.get() + 1);
        Ok(())
    }
}

impl Gates {
    pub(crate) fn new(
        gpu: &Rc<Compute>,
        image: &[u8],
        offsets: &[usize],
        #[cfg(target_os = "macos")] raw: &[u8],
    ) -> Result<Rc<Self>> {
        if offsets.len() != LAYERS {
            return Err("layer count".into());
        }
        let begin = Instant::now();
        let mut layers = Vec::with_capacity(LAYERS);
        #[cfg(target_os = "macos")]
        let mut scratch = vec![0; GATE_BYTES];
        for &at in offsets {
            let head = &image[at..at + GATE_BYTES];
            #[cfg(target_os = "macos")]
            let w = {
                projection::gate_panel(&raw[at..at + GATE_BYTES], &mut scratch);
                &scratch[..]
            };
            #[cfg(target_os = "linux")]
            let w = head;
            layers.push((head.as_ptr() as usize, RefCell::new(gpu.upload(w)?)));
        }
        println!(
            "GATES_RESIDENT layers={LAYERS} bytes={} setup_us={}",
            LAYERS * GATE_BYTES,
            begin.elapsed().as_micros()
        );
        Ok(Rc::new(Self {
            layers,
            reference: RefCell::new(vec![0.; OUTPUT]),
            audit: Cell::new(true),
            calls: Cell::new(0),
            checked: Cell::new(0),
        }))
    }

    pub(crate) fn begin(&self, trial: usize) {
        self.calls.set(0);
        self.checked.set(0);
        self.audit.set(trial == 0);
    }

    pub(crate) fn counts(&self, inputs: usize, on: bool) -> Result<(usize, usize)> {
        let expected = if on { inputs / POSITIONS * LAYERS } else { 0 };
        let calls = self.calls.get();
        let checked = self.checked.get();
        if inputs < POSITIONS
            || calls != expected
            || checked
                != if self.audit.get() {
                    expected * OUTPUT
                } else {
                    0
                }
        {
            return Err(format!(
                "gate accounting: inputs={inputs} calls={calls} checked={checked}"
            ));
        }
        Ok((calls, checked))
    }

    fn test(
        self: &Rc<Self>,
        engine: &mut Engine,
        image: &[u8],
        case: &str,
        trial: usize,
        on: bool,
    ) -> Result<String> {
        self.begin(trial);
        let mode = Request {
            gates: on.then(|| self.clone() as Rc<dyn Prefill>),
            ..Request::default()
        };
        let record = execute(engine, image, case, 1, mode)?;
        let inputs = record.inputs()?;
        let (calls, checked) = self.counts(inputs, on)?;
        if record.next != 0 || engine.stats.proposed != 0 || engine.stats.accepted != 0 {
            return Err(format!(
                "gate accounting: inputs={inputs} calls={calls} checked={checked}"
            ));
        }
        println!("PREFILL task={} trial={trial} gpu={} inputs={inputs} calls={calls} checked={checked} ttft_ns={} sha256={}",
            record.task,u8::from(on),record.ttft,record.signature);
        Ok(record.transcript)
    }
}

#[cfg(target_os = "linux")]
pub fn hardware(engine: &mut Engine, image: &[u8], offsets: &[usize]) -> Result<Option<Rc<Gates>>> {
    let gpu = match Compute::gates() {
        Ok(gpu) => gpu,
        Err(e) if e.starts_with("build:") => {
            let reason: String = e
                .chars()
                .filter(|c| c.is_ascii_graphic() || *c == ' ')
                .take(512)
                .collect();
            println!("GATES_UNAVAILABLE {reason}");
            return Ok(None);
        }
        Err(e) => return Err(e),
    };
    let gates = Gates::new(&gpu, image, offsets)?;
    if DATA.lines().count() != 3 {
        return Err("prefill case count".into());
    }
    for case in DATA.lines().skip(1) {
        for trial in 0..=3 {
            let reverse = trial == 2;
            let a = gates.test(engine, image, case, trial, reverse)?;
            let b = gates.test(engine, image, case, trial, !reverse)?;
            if a != b {
                return Err("CPU versus gate output".into());
            }
        }
    }
    println!("PREFILL_OK");
    Ok(Some(gates))
}

#[cfg(target_os = "macos")]
pub fn mac(model: Vec<u8>) -> Result<()> {
    use pillm_nuc::{model, panel};
    if model::crc32(0, &model) != 0x1ef377ed {
        return Err("wrong model".into());
    }
    let offsets = projection::gate_offsets(&model)?;
    let mut image = vec![0; model.len()];
    panel::prepare_layout(model::Format::QW41Coder3, &model, &mut image, 4)?;
    let gates = Gates::new(&Compute::gates()?, &image, &offsets, &model)?;
    drop(model);
    let mut engine = Engine::new().ok_or("memory")?;
    gates.test(
        &mut engine,
        &image,
        DATA.lines().next().ok_or("missing case")?,
        0,
        true,
    )?;
    println!("PREFILL_OK");
    Ok(())
}
