//! CPU preparation, private DMA buffers and full readback. None of the
//! large buffers are visible through the global display page table.
use super::*;
use crate::igpu::ring::head::{self, AUX, CHUNKS, OUTPUT_START, SCORE_WORDS};
use crate::panel::eu_head::{self as cpu, Prepared, ROWS};
use alloc::{vec, vec::Vec};

const EMPTY: u32 = 0x7fc0_9753;

fn layout(control: u64, devices: &[u64]) -> Result<head::Layout> {
    #[cfg(feature = "native-stream")]
    return head::Layout::placed(control, devices);
    #[cfg(not(feature = "native-stream"))]
    head::Layout::new(control, devices)
}

pub(super) struct Session {
    cpu: Prepared,
    #[cfg(feature = "native-session")]
    pub(super) baseline: String,
    regions: Vec<Common>,
    layout: Option<head::Layout>,
}

// Calibrate the render timestamp against the same TSC as individual CPU
// trials. Called while GT and render are awake, before changing the GGTT.
pub(super) fn calibrate(hw: &mut Pci, r: &mut Trial) -> Result<()> {
    #[cfg(feature = "native-speed")]
    for (x, reg) in r.topology.iter_mut().zip([0x9134, 0x9138, 0x913c, 0xb020]) {
        *x = Bus::reg(hw, reg)?;
    }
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
    // At construction or while every GGTT control page is detached and
    // the previous submission is confirmed drained.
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
    #[cfg(feature = "native-stream")]
    pub(super) fn can_promote(&self) -> bool {
        self.layout.as_ref().is_some_and(|map| map.eligible() > 0)
    }

    pub(super) fn prepare(data: &[u8], out: &mut String) -> Result<Self> {
        #[cfg(feature = "native-session")]
        let start_record = out.len();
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
        #[cfg(feature = "native-speed")]
        let cpu = {
            let mut p = cpu;
            head::speed::mirror_inputs(&mut p.inputs);
            p
        };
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
        #[cfg(feature = "native-reuse")]
        for (round, row) in cpu.batch.iter().enumerate() {
            writeln!(
                out,
                "IGPU BATCH round={round} cpu4={},{},{},{} verified={}",
                row[0],
                row[1],
                row[2],
                row[3],
                10 * ROWS
            )
            .unwrap();
        }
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
            #[cfg(feature = "native-session")]
            baseline: String::from(&out[start_record..]),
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
        #[cfg(feature = "native-session")]
        if let Some(saved) = &self.layout {
            // Only called after the previous completion, PCI device, window and
            // register snapshot have been checked. No writes to weights, page
            // tables, inputs, previous contexts or previous command streams.
            let devices: Vec<_> = self.regions.iter().map(|r| r.device).collect();
            let map = layout(control.device, &devices)?;
            #[cfg(feature = "native-stream")]
            if map.spans != saved.spans {
                return Err("session-placement");
            }
            if map.pages != saved.pages || !self.read_only_ok()? {
                return Err("session-guard");
            }
            im.enable_head(&map)?;
            for part in &mut self.regions[OUTPUT_START..AUX] {
                part.guard();
            }
        } else {
            self.initialize(hw, control, im, out)?;
        }
        #[cfg(not(feature = "native-session"))]
        self.initialize(hw, control, im, out)?;
        #[cfg(feature = "native-stream")]
        {
            #[cfg(feature = "native-share")]
            {
                let [a, b, c, d] = im.sharing.panels();
                writeln!(
                    out,
                    "IGPU SHARE name={} panels={a},{b},{c},{d}",
                    im.sharing.name()
                )
                .unwrap();
            }
            let eligible = self.layout.as_ref().ok_or("head-layout")?.eligible();
            let promoted = if im.policy.large() { eligible } else { 0 };
            writeln!(
                out,
                "IGPU STREAM name={} fd={} index={} eligible={eligible} large={promoted} small={}",
                im.policy.name(),
                u8::from(im.policy.direct()),
                im.policy.index(),
                self.cpu.packed.len() / PAGE - promoted * (head::CHUNK / PAGE)
            )
            .unwrap();
        }
        fence(Ordering::SeqCst);
        hw.drain()?;
        writeln!(
            out,
            "IGPU PRIVATE chunks={CHUNKS} bytes={} weights={} inputs={} slots={}",
            self.regions.iter().map(|m| m.bytes).sum::<usize>(),
            self.cpu.packed.len() * head::COPIES,
            self.cpu.inputs.len(),
            head::SLOTS
        )
        .unwrap();
        Ok(())
    }

    fn initialize(
        &mut self,
        hw: &mut Pci,
        control: &Common,
        im: &mut Image,
        out: &mut String,
    ) -> Result<()> {
        let mut devices = Vec::with_capacity(CHUNKS);
        for i in 0..CHUNKS {
            let part = Common::allocate_bytes(hw, head::bytes(i)).map_err(|e| {
                writeln!(
                    out,
                    "IGPU ALLOCATION index={i} held={} request={} error={e}",
                    self.regions.iter().map(|r| r.bytes).sum::<usize>(),
                    head::bytes(i)
                )
                .unwrap();
                e
            })?;
            devices.push(part.device);
            self.regions.push(part);
        }
        let layout = layout(control.device, &devices)?;
        im.enable_head(&layout)?;
        #[cfg(feature = "native-stream")]
        for span in &layout.spans {
            self.regions[span.owner].initialize(span.offset, span.data(&self.cpu.packed));
        }
        #[cfg(not(feature = "native-stream"))]
        for (region, bytes) in self.regions[..head::STRIPE_START]
            .iter_mut()
            .zip(self.cpu.packed.chunks(head::CHUNK))
        {
            region.initialize(0, bytes);
        }
        #[cfg(feature = "native-stripe")]
        {
            // Repack in small chunks before the GPU can see any mapping.
            let mut scratch = vec![0; head::CHUNK];
            for (i, src) in self.cpu.packed.chunks(head::CHUNK).enumerate() {
                let tile = &mut scratch[..src.len()];
                cpu::stripe_chunk(&self.cpu.packed, i * head::CHUNK, tile);
                self.regions[head::STRIPE_START + i].initialize(0, tile);
            }
        }
        for part in &mut self.regions[OUTPUT_START..AUX] {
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
        Ok(())
    }

    fn read_only_ok(&self) -> Result<bool> {
        let mut guard = true;
        let map = self.layout.as_ref().ok_or("head-layout")?;
        let aux = &self.regions[AUX];
        guard &= map.pages.iter().enumerate().all(|(j, v)| aux.word(j) == *v);
        guard &= aux.same(CHUNKS * PAGE, &self.cpu.inputs);
        #[cfg(feature = "native-stripe")]
        let mut scratch = vec![0; head::CHUNK];
        #[cfg(feature = "native-stream")]
        for span in &map.spans {
            let part = &self.regions[span.owner];
            let bytes = span.data(&self.cpu.packed);
            guard &= part.same(span.offset, bytes);
            guard &= ((span.offset + bytes.len()) / 4..(span.offset + span.len) / 4)
                .all(|j| part.word(j) == 0);
        }
        #[cfg(not(feature = "native-stream"))]
        for (i, part) in self.regions[..OUTPUT_START].iter().enumerate() {
            let offset = i % head::WEIGHT_CHUNKS * head::CHUNK;
            let bytes = &self.cpu.packed[offset..self.cpu.packed.len().min(offset + head::CHUNK)];
            #[cfg(feature = "native-stripe")]
            let bytes = if i >= head::STRIPE_START {
                let tile = &mut scratch[..bytes.len()];
                cpu::stripe_chunk(&self.cpu.packed, offset, tile);
                &*tile
            } else {
                bytes
            };
            guard &= part.same(0, bytes);
            guard &= (bytes.len() / 4..part.bytes / 4).all(|j| part.word(j) == 0);
        }
        Ok(guard)
    }

    #[cfg(feature = "native-generate")]
    pub(super) fn reference_mut(&mut self) -> &mut [f32] {
        &mut self.cpu.reference
    }

    #[cfg(feature = "native-generate")]
    pub(super) fn enable(&self, im: &mut Image) -> Result<()> {
        im.enable_head(self.layout.as_ref().ok_or("four-layout")?)
    }

    #[cfg(feature = "native-generate")]
    pub(super) fn validate(&self, packed: &[u8]) -> Result<()> {
        if packed != self.cpu.packed || !self.read_only_ok()? {
            return Err("four-resident");
        }
        for slot in 0..4 {
            let output = &self.regions[OUTPUT_START + slot / 2];
            let start = slot % 2 * SCORE_WORDS;
            if (ROWS..SCORE_WORDS).any(|r| output.word(start + r) != EMPTY) {
                return Err("four-guard");
            }
        }
        Ok(())
    }

    #[cfg(feature = "native-generate")]
    pub(super) fn stage(&mut self, inputs: &[crate::panel::Input]) -> Result<()> {
        cpu::dense(inputs, &mut self.cpu.inputs)?;
        let aux = &mut self.regions[AUX];
        let map = self.layout.as_ref().ok_or("four-layout")?;
        if !map.pages.iter().enumerate().all(|(j, &v)| aux.word(j) == v) {
            return Err("four-pages");
        }
        let dense = &self.cpu.inputs[cpu::DENSE..];
        let offset = CHUNKS * PAGE + cpu::DENSE;
        aux.initialize(offset, dense);
        if !aux.same(offset, dense) {
            return Err("four-input-copy");
        }
        // Poison all destinations before each new input, including the
        // positions the verifier might reject. Partial writes cannot reuse
        // scores from a previous request.
        for slot in 0..4 {
            let output = &mut self.regions[OUTPUT_START + slot / 2];
            let start = slot % 2 * SCORE_WORDS;
            // SAFETY: no live mapping, bounded CPU write to this allocation.
            unsafe {
                core::slice::from_raw_parts_mut(output.host.as_ptr().add(start), ROWS).fill(EMPTY);
            }
        }
        fence(Ordering::SeqCst);
        Ok(())
    }

    #[cfg(feature = "native-generate")]
    pub(super) fn untouched(&self, prefix: usize) -> Result<()> {
        for slot in 0..4 {
            let output = &self.regions[OUTPUT_START + slot / 2];
            let start = slot % 2 * SCORE_WORDS;
            if (prefix..ROWS).any(|i| output.word(start + i) != EMPTY) {
                return Err("four-crossed-boundary");
            }
        }
        Ok(())
    }

    #[cfg(feature = "native-generate")]
    pub(super) fn collect(&self, scores: &mut [f32], prefix: usize) -> Result<()> {
        if scores.len() != ROWS * 4 || prefix > ROWS || prefix == 0 {
            return Err("four-output");
        }
        for (slot, dst) in scores.chunks_exact_mut(ROWS).enumerate() {
            let output = &self.regions[OUTPUT_START + slot / 2];
            let start = slot % 2 * SCORE_WORDS;
            if output.word(start + prefix) != EMPTY
                || output.word(start + ROWS) != EMPTY
                || output.word(start + SCORE_WORDS - 1) != EMPTY
            {
                return Err("four-overrun");
            }
            // SAFETY: the command has drained, the pages are detached,
            // every f32 bit pattern is valid, and the CPU destination is
            // independent of all GPU buffers. Reject poison/nonfinite words.
            unsafe {
                ptr::copy_nonoverlapping(
                    output.host.as_ptr().add(start).cast::<f32>(),
                    dst.as_mut_ptr(),
                    prefix,
                );
            }
            if dst.iter().any(|v| !v.is_finite()) {
                return Err("four-unwritten");
            }
        }
        Ok(())
    }

    fn verify(&self, out: &mut String, r: &Trial) -> Result<()> {
        let times = r.times.as_ref().ok_or("head-stamps")?;
        #[cfg(feature = "native-speed")]
        {
            #[cfg(feature = "native-stream")]
            {
                let [cap, info, request, ctl] = r.rps;
                writeln!(out, "IGPU RPS cap={cap:08x} info={info:08x} request={request:08x} control={ctl:08x}").unwrap();
                let [g0, g2, g5, l0, l2, l5, pat] = r.cache.0;
                writeln!(out, "IGPU CACHE glob={g0:08x},{g2:08x},{g5:08x} lncf={l0:08x},{l2:08x},{l5:08x} pat={pat:08x}").unwrap();
            }
            let [eu, slice, dss, mocs] = r.topology;
            let [low, high, sum, count, missing] = r.frequency;
            writeln!(
                out,
                "IGPU FREQ low={low} high={high} sum={sum} count={count} missing={missing}"
            )
            .unwrap();
            writeln!(
                out,
                "IGPU TOPO eu_disable={eu:08x} slice={slice:08x} dss={dss:08x} l3mocs={mocs:08x}"
            )
            .unwrap();
        }
        for (i, (tsc, gpu)) in r.calibration.into_iter().enumerate() {
            writeln!(out, "IGPU CAL sample={i} tsc={tsc} gpu={gpu}").unwrap();
        }
        writeln!(
            out,
            "IGPU QUEUE ticks={} start={:016x} end={:016x}",
            r.elapsed,
            times[0],
            times[head::STAMPS - 1]
        )
        .unwrap();
        let mut ok = true;
        let mut guard = true;
        let mut score = vec![0f32; ROWS];
        #[cfg(all(feature = "native-speed", not(feature = "native-reuse")))]
        let xor = head::speed::checksums(&self.cpu.packed, &self.cpu.inputs);
        for (index, slot) in head::ORDER.into_iter().enumerate() {
            #[cfg(not(feature = "native-speed"))]
            let (pos, variant) = (slot / 2, if slot % 2 == 0 { "word" } else { "byte" });
            #[cfg(feature = "native-speed")]
            let head::speed::Output {
                pos,
                name: variant,
                step,
                panel_mask,
                ..
            } = head::speed::OUTPUTS[index];
            let buf = &self.regions[OUTPUT_START + slot / 2];
            let start = (slot % 2) * SCORE_WORDS;
            let reference = &self.cpu.reference[pos * ROWS..(pos + 1) * ROWS];
            let mut matched = 0;
            let mut crc = 0;
            let mut first = None;
            for (row, (v, want)) in score.iter_mut().zip(reference).enumerate() {
                let bits = buf.word(start + row);
                #[cfg(feature = "native-speed")]
                let want = if panel_mask == u32::MAX {
                    want
                } else {
                    &reference[((row / 16) & panel_mask as usize) * 16 + row % 16]
                };
                #[cfg(all(feature = "native-speed", not(feature = "native-reuse")))]
                let want = &f32::from_bits(match variant {
                    "xor8" => xor[0][row] ^ xor[pos + 1][row % 8],
                    _ => want.to_bits(),
                });
                *v = f32::from_bits(bits);
                crc = crate::model::crc32(crc, &bits.to_le_bytes());
                if bits == want.to_bits() {
                    matched += 1;
                } else if first.is_none() {
                    first = Some((row, want.to_bits(), bits));
                }
            }
            guard &= (ROWS..SCORE_WORDS).all(|i| buf.word(start + i) == EMPTY);
            let (a, b, u, v) = if variant == "xor8" {
                (0, 1, score[0].to_bits(), score[1].to_bits())
            } else {
                cpu::top(&score)
            };
            #[cfg(not(feature = "native-speed"))]
            writeln!(out,"IGPU HEAD step={index} pos={pos} shader={variant} rows={matched} crc={crc:08x} top={a} second={b} bits={u:08x},{v:08x} stamp={:016x}",
                times[index+1]).unwrap();
            #[cfg(feature = "native-speed")]
            writeln!(out, "IGPU HEAD step={index} pos={pos} shader={variant} rows={matched} crc={crc:08x} top={a} second={b} bits={u:08x},{v:08x} begin={:016x} stamp={:016x}",
                times[2*step], times[2*step+1]).unwrap();
            if let Some((row, cpu, gpu)) = first {
                writeln!(
                    out,
                    "IGPU MISMATCH step={index} row={row} cpu={cpu:08x} gpu={gpu:08x}"
                )
                .unwrap();
                ok = false;
            }
        }
        guard &= self.read_only_ok()?;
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
        let stride = if cfg!(feature = "native-speed") { 2 } else { 1 };
        if times.windows(2).step_by(stride).any(|p| p[0] == p[1]) {
            return Err("head-clock");
        }
        Ok(())
    }

    pub(super) fn finish(
        &mut self,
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
