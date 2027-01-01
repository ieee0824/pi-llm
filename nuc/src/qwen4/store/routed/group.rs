//! One job for up to sixteen positions. A worker can reuse the three
//! matrices for two occurrences of one expert without changing the
//! model's selection order or sharing any output with another worker.
use super::{
    matrices, prepare, quant, silu_up, Expert, Lane, Result, Run, Scratch, Source, View, D,
    MAX_ROW, USED,
};
use crate::qwen4::moe::Selection;

const MAX: usize = crate::qwen4::decoder::prefill::PROMPT * USED;
const LANES: usize = 4;

// Indices into the flattened [position][rank] array. A same-ID pair
// always stays on the same lane and has different input positions.
pub(super) struct Order {
    slot: [usize; MAX],
    pub(super) inverse: [usize; MAX],
    pub(super) pairs: usize,
}

fn expert(ids: &[Selection], i: usize) -> usize {
    ids[i / USED][i % USED].0
}

pub(super) fn schedule(ids: &[Selection]) -> Result<Order> {
    if !matches!(ids.len(), 2 | 4 | 8 | 16) {
        return Err("Q4 expert group size");
    }
    let n = ids.len() * USED;
    let mut pending = [MAX; 256];
    let mut matched = [false; MAX];
    let mut order = Order {
        slot: [MAX; MAX],
        inverse: [MAX; MAX],
        pairs: 0,
    };
    for i in 0..n {
        let id = expert(ids, i);
        if id >= pending.len() || ids[i / USED][..i % USED].iter().any(|v| v.0 == id) {
            return Err("Q4 expert selection");
        }
        let j = pending[id];
        if j == MAX {
            pending[id] = i;
        } else {
            // Round-robin placement avoids concentrating all cheaper pairs
            // on the first lane. Each worker still owns exactly 2*npos slots.
            let at = (order.pairs % LANES) * (n / LANES) + 2 * (order.pairs / LANES);
            order.slot[at] = j;
            order.slot[at + 1] = i;
            order.pairs += 1;
            matched[j] = true;
            matched[i] = true;
            pending[id] = MAX;
        }
    }
    let mut singles = (0..n).filter(|&i| !matched[i]);
    for (owned, index) in order.slot[..n].iter_mut().enumerate() {
        if *index == MAX {
            *index = singles.next().ok_or("Q4 missing single")?;
        }
        order.inverse[*index] = owned;
    }
    Ok(order)
}

impl View<'_> {
    pub(super) fn pair(
        self,
        lane: &Lane,
        q: [&quant::Input; 2],
        crossing: &[u8],
        dst: [&mut [f32]; 2],
    ) -> Result<()> {
        if let Some(word) = self.packed {
            return super::super::stream::expert_pair(lane, q, self.first, self.stride, dst, word);
        }
        let mid = if self.crossed {
            &crossing[..self.stride]
        } else {
            &[]
        };
        let [a, b] = dst;
        if !lane.wide()
            || a.len() != b.len()
            || self.stride == 0
            || a.len().checked_mul(self.stride)
                != Some(self.first.len() + mid.len() + self.last.len())
        {
            return Err("Q4 expert pair extent");
        }
        #[cfg(not(target_arch = "x86_64"))]
        {
            let _ = q;
            Err("Q4 expert pair CPU")
        }
        #[cfg(target_arch = "x86_64")]
        {
            // Charge both inputs in the protection budget even for a shared
            // load. Round down to a complete 4-row tile for all full guards.
            let rows = (super::super::group(self.stride) / 2) & !3;
            if rows == 0 {
                return Err("Q4 expert pair stride");
            }
            let mut start = 0;
            for data in [self.first, mid, self.last] {
                for bytes in data.chunks(rows * self.stride) {
                    let end = start + bytes.len() / self.stride;
                    let mut ok = false;
                    lane.guard(|| {
                        // SAFETY: the checked lane owns both output ranges.
                        // The two inputs have distinct initialized buffers.
                        ok = unsafe {
                            q[0].expert_pair(
                                q[1],
                                bytes,
                                self.stride,
                                [&mut a[start..end], &mut b[start..end]],
                            )
                        };
                    })?;
                    if !ok {
                        return Err("Q4 expert pair tile");
                    }
                    start = end;
                }
            }
            Ok(())
        }
    }
}

fn pair(
    lane: &Lane,
    q: [&quant::Input; 2],
    views: [View<'_>; 3],
    a: &mut Expert,
    b: &mut Expert,
    vector: bool,
) -> Result<()> {
    let [gate, up, down] = views;
    // Only one of two identical crossing buffers is needed per matrix.
    let (g, rest) = a.crossing.split_at(MAX_ROW);
    let (u, d) = rest.split_at(MAX_ROW);
    gate.pair(lane, q, g, [&mut a.gate, &mut b.gate])?;
    up.pair(lane, q, u, [&mut a.up, &mut b.up])?;
    silu_up(Some(lane), &mut a.gate, &a.up)?;
    silu_up(Some(lane), &mut b.gate, &b.up)?;
    prepare(lane, vector, &mut a.hidden, &a.gate)?;
    prepare(lane, vector, &mut b.hidden, &b.gate)?;
    down.pair(lane, [&a.hidden, &b.hidden], d, [&mut a.down, &mut b.down])
}

pub(in crate::qwen4::store) fn grouped(
    s: &mut Scratch,
    src: &impl Source,
    run: &Run,
    layer: usize,
    ids: &[Selection],
    x: &[f32],
    out: &mut [f32],
) -> Result<()> {
    let order = schedule(ids)?;
    let options = run.expert_plan;
    let n = ids.len() * USED;
    if !options.group
        || ids.len() > run.prompt.width()
        || x.len() != ids.len() * D
        || out.len() != x.len()
    {
        return Err("Q4 grouped expert dimensions");
    }
    // Only the BSP can grow the scratch. No user of it is live here.
    if s.slots.len() < n {
        s.slots.resize_with(n, Expert::new);
    }
    if s.grouped_inputs.len() < ids.len() {
        s.grouped_inputs.resize_with(ids.len(), quant::Input::new);
    }
    for (v, input) in x.chunks_exact(D).zip(&mut s.grouped_inputs) {
        prepare(run.local(), options.vector, input, v)?;
    }
    let inputs = &s.grouped_inputs;
    // Keep the large array off the firmware stack. These borrows end
    // before the source or any of the pinned pages can be released.
    let mut views = alloc::vec::Vec::new();
    views.try_reserve_exact(n).map_err(|_| "Q4 expert views")?;
    views.resize(n, [View::default(); 3]);
    let weights = matrices(layer)?;
    let packed = run.stream_q4().filter(|_| run.prompt.packed());
    let mut packed_count = 0;
    for (i, (slot, (v, &ix))) in s.slots[..n]
        .iter_mut()
        .zip(views.iter_mut().zip(&order.slot))
        .enumerate()
    {
        // Paired and single kernels are independently selectable. Leave
        // the original row-major pair path available in the same image.
        let streams = if options.paired && expert(ids, ix) == expert(ids, order.slot[i ^ 1]) {
            run.prompt
                .packed_pair()
                .filter(|_| run.stream_q4().is_some())
        } else {
            packed
        };
        if let Some(word) = streams {
            let panels = s.packed.as_ref().ok_or("Q4 packed experts missing")?;
            for (which, (view, t)) in v.iter_mut().zip(weights).enumerate() {
                *view = View {
                    first: panels.matrix(layer, which, expert(ids, ix))?,
                    stride: quant::stream::stride(t.cols)?,
                    packed: Some(word),
                    ..View::default()
                };
            }
            packed_count += 1;
            continue;
        }
        for ((view, t), row) in v
            .iter_mut()
            .zip(weights)
            .zip(slot.crossing.chunks_exact_mut(MAX_ROW))
        {
            *view = View::bind(src, t, expert(ids, ix), row)?;
        }
    }

    let fast = run.fast_quant();
    let silu = run.silu();
    run.split(&mut s.slots[..n], 1, |lane, start, slots| {
        if start % 2 != 0 || slots.len() % 2 != 0 {
            return Err("Q4 expert assignment");
        }
        for (k, chunk) in slots.chunks_exact_mut(2).enumerate() {
            let [a, b] = chunk else {
                return Err("Q4 expert pair");
            };
            let i = start + 2 * k;
            let l = order.slot[i];
            let r = order.slot[i + 1];
            let q = [&inputs[l / USED], &inputs[r / USED]];
            if options.paired && expert(ids, l) == expert(ids, r) {
                pair(lane, q, views[i], a, b, options.vector)?;
            } else {
                a.single(lane, q[0], views[i], fast, silu, options.vector)?;
                b.single(lane, q[1], views[i + 1], fast, silu, options.vector)?;
            }
        }
        Ok(())
    })?;

    // Restore original rank order before the first FP32 multiplication.
    // No partial output is exposed when a worker or a split view fails.
    for (p, (y, selected)) in out.chunks_exact_mut(D).zip(ids).enumerate() {
        y.fill(0.);
        for (rank, &(_, probability)) in selected.iter().enumerate() {
            let slot = &s.slots[order.inverse[p * USED + rank]];
            for (v, &a) in y.iter_mut().zip(&slot.down) {
                *v += probability * a;
            }
        }
    }
    run.record_input(1, packed_count);
    run.record_experts(ids.len(), order.pairs);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn order_is_invertible_maximal_and_balanced() {
        for n in [2, 4, 8, 16] {
            for shift in [0, 1, 3, 7, 8, 43] {
                let choices: [Selection; 16] = core::array::from_fn(|p| {
                    core::array::from_fn(|r| ((p * shift + r + 251) % 256, (r + 1) as f32))
                });
                let ids = &choices[..n];
                let plan = schedule(ids).unwrap();
                let mut count = [0; 256];
                for i in 0..n * USED {
                    count[expert(ids, i)] += 1;
                    assert_eq!(plan.slot[plan.inverse[i]], i);
                }
                let pairs: usize = count.iter().map(|k| k / 2).sum();
                let per_lane: [usize; 4] = core::array::from_fn(|i| {
                    plan.slot[2 * n * i..][..2 * n]
                        .chunks_exact(2)
                        .filter(|pair| expert(ids, pair[0]) == expert(ids, pair[1]))
                        .count()
                });
                assert_eq!(plan.pairs, pairs);
                assert_eq!(per_lane.iter().sum::<usize>(), pairs);
                assert!(per_lane.iter().max().unwrap() - per_lane.iter().min().unwrap() <= 1);
            }
        }
    }

    #[test]
    fn rejects_bad_sizes_duplicate_and_invalid_ids() {
        let mut ids: [Selection; 4] =
            core::array::from_fn(|_| core::array::from_fn(|i| (i, 0.125)));
        for n in [0, 1, 3] {
            assert!(schedule(&ids[..n]).is_err());
        }
        ids[3][7].0 = 0;
        assert!(schedule(&ids).is_err());
        ids[3][7].0 = 256;
        assert!(schedule(&ids).is_err());
    }

    #[test]
    fn no_nesting_or_wrong_lane_count() {
        for name in ["k-tvfast", "g-tvfast", "p-tvfast", "kg-tvfast", "kp-tvfast"] {
            assert!(Run::valid(name, 4) && Run::packed_name(name) && Run::expert_name(name));
            assert!(!Run::valid(name, 1));
            assert!(!Run::valid(name, 2));
            assert!(Run::new(name, 4, false).is_err());
        }
        for name in [
            "r-g-tvfast",
            "j-p-tvfast",
            "g-j-tvfast",
            "kp-pfast",
            "k-vfast",
            "k-k-tvfast",
        ] {
            assert!(!Run::valid(name, 4));
        }
    }
}
