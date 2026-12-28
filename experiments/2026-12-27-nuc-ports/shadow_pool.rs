// Temporary four-worker verification image only. The worker owns the
// complete rows until both versions have finished. Always propagate Mix.
#[target_feature(enable = "avx2")]
unsafe fn batch<const N: usize, const BLOCK: bool>(
    job: &Job<'_>,
    m: MatrixJob<'_>,
    row: usize,
    pos: usize,
    panels: &[u8],
) {
    // SAFETY: in this image original() takes the stock path on a Mix trial.
    unsafe { original::<N, BLOCK>(job, m, row, pos, panels) };
    let Some(trial) = job.trial else { return };
    if !BLOCK || trial.port != Port::Mix || trial.timed {
        return;
    }
    let input = &job.inputs[pos * job.groups..(pos + N) * job.groups];
    // SAFETY: same slice lengths, pointers and AVX guard as production.
    let result = unsafe { ports::compute::<N>(Port::Mix, panels, input, job.groups) };
    let mut mismatches = 0;
    for (k, values) in result.iter().enumerate() {
        let begin = (pos + k) * job.rows + row;
        for (target, &value) in m.output[begin..begin + 8].iter().zip(values) {
            let bits = value.to_bits();
            mismatches += usize::from(target.load(Ordering::Relaxed) != bits);
            target.store(bits, Ordering::Relaxed);
        }
    }
    let head = usize::from(job.rows == 151_936);
    trial.blocks[head].fetch_add(N * 8, Ordering::Relaxed);
    trial.blocks[2].fetch_add(mismatches, Ordering::Relaxed);
}
