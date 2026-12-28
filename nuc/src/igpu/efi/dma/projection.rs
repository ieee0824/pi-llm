//! CPU preparation, private DMA buffers and full readback. None of the
//! large buffers are visible through the global display page table.
use super::*;
use crate::igpu::ring::head::{self, AUX, CHUNKS, SCORE_WORDS, WEIGHT_CHUNKS};
use crate::panel::eu_head::{self as cpu, Prepared, ROWS};
use alloc::{vec, vec::Vec};

const EMPTY: u32 = 0x7fc0_9753;

pub(super) struct Session {
    cpu: Prepared,
    regions: Vec<Common>,
    layout: Option<head::Layout>,
}

// Calibrate the render timestamp against the same TSC as individual CPU
// trials. Called while GT and render are awake, before changing the GGTT.
pub(super) fn calibrate(hw: &mut Pci, r: &mut Trial) -> Result<()> {
    for sample in &mut r.calibration {
        let begin = clock();
        let gpu0 = Device::read(hw, 0x2358)?;
        boot::stall(Duration::from_micros(5000));
        let gpu1 = Device::read(hw, 0x2358)?;
        let dt = clock().wrapping_sub(begin);
        let dg = gpu1.wrapping_sub(gpu0);
        if dt == 0 || dg == 0 || dg > 10_000_000 {
            return Err("head-calibration");
        }
        *sample = (dt, dg);
    }
    Ok(())
}

impl Common {
    // Construction only, before publishing a single pointer to this buffer.
    fn initialize(&mut self, offset: usize, bytes: &[u8]) {
        assert!(offset <= self.bytes && bytes.len() <= self.bytes - offset);
        // SAFETY: checked live UEFI allocation, CPU-owned, disjoint source.
        unsafe {
            ptr::copy_nonoverlapping(
                bytes.as_ptr(),
                self.host.as_ptr().cast::<u8>().add(offset),
                bytes.len(),
            );
        }
    }
    fn guard(&mut self) {
        // SAFETY: full pages, aligned, before first GPU use.
        let region = unsafe { core::slice::from_raw_parts_mut(self.host.as_ptr(), self.bytes / 4) };
        region.fill(EMPTY);
    }
    fn same(&self, offset: usize, data: &[u8]) -> bool {
        assert!(
            offset <= self.bytes
                && data.len() <= self.bytes - offset
                && offset % 4 == 0
                && data.len() % 4 == 0
        );
        data.chunks_exact(4)
            .enumerate()
            .all(|(i, b)| self.word(offset / 4 + i) == u32::from_le_bytes(b.try_into().unwrap()))
    }
}

impl Session {
    pub(super) fn prepare(data: &[u8], out: &mut String) -> Result<Self> {
        let mut ticks = [0u64; 3];
        for t in &mut ticks {
            let start = clock();
            boot::stall(Duration::from_micros(20_000));
            *t = clock().wrapping_sub(start);
        }
        writeln!(
            out,
            "IGPU CLOCK us=20000 tsc={},{},{}",
            ticks[0], ticks[1], ticks[2]
        )
        .unwrap();
        let cpu = cpu::prepare(data, clock)?;
        writeln!(
            out,
            "IGPU CPU restored={} rows={},{},{},{} verified={}",
            cpu.restored,
            cpu.active[0],
            cpu.active[1],
            cpu.active[2],
            cpu.active[3],
            cpu.reference.len()
        )
        .unwrap();
        for (i, scores) in cpu.reference.chunks_exact(ROWS).enumerate() {
            let (a, b, u, v) = cpu::top(scores);
            writeln!(
                out,
                "IGPU BASE pos={i} single={} pool4={} top={a} second={b} bits={u:08x},{v:08x}",
                cpu.single[i], cpu.parallel[i]
            )
            .unwrap();
        }
        Ok(Self {
            cpu,
            regions: Vec::with_capacity(CHUNKS),
            layout: None,
        })
    }

    pub(super) fn bind(
        &mut self,
        hw: &mut Pci,
        control: &Common,
        im: &mut Image,
        out: &mut String,
    ) -> Result<()> {
        let mut devices = Vec::with_capacity(CHUNKS);
        for i in 0..CHUNKS {
            let part = Common::allocate_bytes(hw, head::bytes(i))?;
            devices.push(part.device);
            self.regions.push(part);
        }
        let layout = head::Layout::new(control.device, &devices)?;
        im.enable_head(&layout)?;
        for (i, bytes) in self.cpu.packed.chunks(head::CHUNK).enumerate() {
            self.regions[i].initialize(0, bytes);
        }
        for part in &mut self.regions[WEIGHT_CHUNKS..AUX] {
            part.guard();
        }
        let aux = &mut self.regions[AUX];
        // SAFETY: x64 little-endian u32s, all bytes initialized. No aliases
        // to the UEFI allocation. The tables are not accessible to the EU.
        let bytes = unsafe {
            core::slice::from_raw_parts(layout.pages.as_ptr().cast::<u8>(), CHUNKS * PAGE)
        };
        aux.initialize(0, bytes);
        aux.initialize(CHUNKS * PAGE, &self.cpu.inputs);
        self.layout = Some(layout);
        fence(Ordering::SeqCst);
        hw.drain()?;
        writeln!(
            out,
            "IGPU PRIVATE chunks={CHUNKS} bytes={} weights={} inputs={} slots=8",
            self.regions.iter().map(|m| m.bytes).sum::<usize>(),
            self.cpu.packed.len(),
            self.cpu.inputs.len()
        )
        .unwrap();
        Ok(())
    }

    fn verify(&self, out: &mut String, r: &Trial) -> Result<()> {
        for (i, (tsc, gpu)) in r.calibration.into_iter().enumerate() {
            writeln!(out, "IGPU CAL sample={i} tsc={tsc} gpu={gpu}").unwrap();
        }
        writeln!(
            out,
            "IGPU QUEUE ticks={} start={:016x} end={:016x}",
            r.elapsed, r.times[0], r.times[8]
        )
        .unwrap();
        let mut ok = true;
        let mut guard = true;
        let mut score = vec![0f32; ROWS];
        for (index, slot) in head::ORDER.into_iter().enumerate() {
            let pos = slot / 2;
            let variant = if slot % 2 == 0 { "word" } else { "byte" };
            let buf = &self.regions[WEIGHT_CHUNKS + slot / 2];
            let start = (slot % 2) * SCORE_WORDS;
            let reference = &self.cpu.reference[pos * ROWS..(pos + 1) * ROWS];
            let mut matched = 0;
            let mut crc = 0;
            let mut first = None;
            for (row, (v, want)) in score.iter_mut().zip(reference).enumerate() {
                let bits = buf.word(start + row);
                *v = f32::from_bits(bits);
                crc = crate::model::crc32(crc, &bits.to_le_bytes());
                if bits == want.to_bits() {
                    matched += 1;
                } else if first.is_none() {
                    first = Some((row, want.to_bits(), bits));
                }
            }
            guard &= (ROWS..SCORE_WORDS).all(|i| buf.word(start + i) == EMPTY);
            let (a, b, u, v) = cpu::top(&score);
            writeln!(out,"IGPU HEAD step={index} pos={pos} shader={variant} rows={matched} crc={crc:08x} top={a} second={b} bits={u:08x},{v:08x} stamp={:016x}",
                r.times[index+1]).unwrap();
            if let Some((row, cpu, gpu)) = first {
                writeln!(
                    out,
                    "IGPU MISMATCH step={index} row={row} cpu={cpu:08x} gpu={gpu:08x}"
                )
                .unwrap();
                ok = false;
            }
        }
        let map = self.layout.as_ref().ok_or("head-layout")?;
        let aux = &self.regions[AUX];
        guard &= map.pages.iter().enumerate().all(|(j, v)| aux.word(j) == *v);
        guard &= aux.same(CHUNKS * PAGE, &self.cpu.inputs);
        for (part, bytes) in self.regions.iter().zip(self.cpu.packed.chunks(head::CHUNK)) {
            guard &= part.same(0, bytes);
            guard &= (bytes.len() / 4..part.bytes / 4).all(|j| part.word(j) == 0);
        }
        writeln!(
            out,
            "IGPU PRIVATE unchanged={} reserved={} until=poweroff",
            u8::from(guard),
            CHUNKS
        )
        .unwrap();
        if !guard {
            return Err("head-guard");
        }
        if !ok {
            return Err("head-mismatch");
        }
        if r.times.windows(2).any(|p| p[0] == p[1]) {
            return Err("head-clock");
        }
        Ok(())
    }

    pub(super) fn finish(
        mut self,
        hw: &mut Pci,
        out: &mut String,
        r: &Trial,
        hold: bool,
    ) -> Result<()> {
        if r.pinned || (r.submitted && !r.drained) {
            // Never inspect, free or overwrite data that may still be live.
            return Ok(());
        }
        if r.submitted {
            // Common has no Drop. Retain all DMA allocations to power-off
            // after a submission, including when comparisons fail.
            return self.verify(out, r);
        }
        if !hold {
            while let Some(region) = self.regions.pop() {
                region.release(hw)?;
            }
        }
        Ok(())
    }
}
