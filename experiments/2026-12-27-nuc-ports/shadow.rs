// VM-only instrumentation appended to a temporary copy of avx.rs.
// original() writes the stock value. The extra calls never feed the model.
#[target_feature(enable = "avx2")]
unsafe fn batch<const N: usize, const BLOCK: bool>(
    job: &Job<'_>,
    m: MatrixJob<'_>,
    row: usize,
    pos: usize,
    panels: &[u8],
) {
    // SAFETY: same CPU guard, disjoint row ownership and validated ranges as batch().
    unsafe { original::<N, BLOCK>(job, m, row, pos, panels) };
    let Some(trial) = job.trial else { return };
    if !BLOCK || trial.port != Port::Split || trial.timed {
        return;
    }
    let range = pos * job.groups..(pos + N) * job.groups;
    let mut checked = 0;
    let mut bad = 0;
    for port in Port::ALL {
        match port {
            Port::Stock | Port::Expanded => continue,
            _ => (),
        }
        let separated = port == Port::Split || (port == Port::SplitOne && N == 1);
        let source = if separated { job.split } else { job.inputs };
        let result =
            unsafe { ports::compute::<N>(port, panels, &source[range.clone()], job.groups) };
        for (k, values) in result.iter().enumerate() {
            let offset = (pos + k) * job.rows + row;
            for (d, x) in m.output[offset..offset + 8].iter().zip(values) {
                bad += usize::from(d.load(Ordering::Relaxed) != x.to_bits());
                checked += 1;
            }
        }
    }
    // PORTS in this disposable image carries counts of body outputs,
    // classifier outputs (including padding) and bitwise mismatches.
    let head = usize::from(job.rows == 151_936);
    trial.blocks[head].fetch_add(checked, Ordering::Relaxed);
    trial.blocks[2].fetch_add(bad, Ordering::Relaxed);
}
