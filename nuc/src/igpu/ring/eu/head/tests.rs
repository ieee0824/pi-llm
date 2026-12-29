use super::*;
const CONTROL: u64 = 0x30100000;
fn bases() -> Vec<u64> {
    // Deliberately separated and reverse ordered. Device address != CPU VA.
    (0..CHUNKS)
        .rev()
        .map(|k| 0x40_0000_0000 + ((k as u64) << 22))
        .collect()
}
fn image() -> Image {
    Image::new(Window(STRIP), CONTROL).unwrap()
}

#[test]
fn only_separate_aligned_dma_intervals() {
    let mut b = bases();
    assert!(Layout::new(CONTROL, &b[..AUX]).is_err());
    for bad in [
        0,
        16385,
        CONTROL,
        CONTROL + BYTES as u64 - 4096,
        b[1],
        b[1] + 4096,
        1 << 39,
    ] {
        b[0] = bad;
        assert!(Layout::new(CONTROL, &b).is_err());
    }
    for n in 0..8 {
        assert!(scan::next(n, "IGPU HEAD").is_err());
    }
    assert_eq!(scan::next(8, "IGPU HEAD"), Ok(("head", 0)));
}

#[test]
fn mapping_has_only_declared_range_and_permissions() {
    let b = bases();
    let map = Layout::new(CONTROL, &b).unwrap();
    let mut im = image();
    im.enable_head(&map).unwrap();
    let entry = |v: &[u32], i: usize| v[i * 2] as u64 | ((v[2 * i + 1] as u64) << 32);
    let mut seen = [0; 3];
    for i in 0..512 {
        let p = entry(&im.words, (PML4 + 2) * 512 + i);
        if i == 3 {
            assert_eq!(p, (CONTROL + ((PML4 + 3) * PAGE) as u64) | 3);
            continue;
        }
        let Some(k) = (0..CHUNKS).find(|&j| pde(j) == i) else {
            assert_eq!(p, 0);
            continue;
        };
        assert_eq!(p, (b[AUX] + (k * PAGE) as u64) | 3);
        for j in 0..512 {
            let address = i * CHUNK + j * PAGE;
            let actual = entry(&map.pages, k * 512 + j);
            let wanted = if (!cfg!(feature = "native-footprint")
                && (0x0400_0000..0x0400_0000 + PACKED).contains(&address))
                || (cfg!(feature = "native-stripe")
                    && (0x1800_0000..0x1800_0000 + PACKED).contains(&address))
            {
                seen[0] += 1;
                (b[k] + (j * PAGE) as u64) | 1
            } else if ((!cfg!(feature = "native-reuse")
                && (0x1000_0000..0x1080_0000).contains(&address))
                || (0x10a0_0000..if cfg!(feature = "native-reuse") {
                    0x10a0_0000 + SLOTS as usize * 0x10_0000
                } else {
                    BOUND as usize
                })
                    .contains(&address))
                && address % 0x10_0000 < ROWS * 4
            {
                seen[1] += 1;
                (b[k] + (j * PAGE) as u64) | 3
            } else if (0x1080_0000..0x1080_0000 + INPUT_BYTES).contains(&address) {
                seen[2] += 1;
                (b[AUX] + ((CHUNKS + j) * PAGE) as u64) | 1
            } else {
                0
            };
            assert_eq!(actual, wanted);
        }
    }
    assert_eq!(
        seen,
        [47480 * COPIES, SLOTS as usize * 149, INPUT_BYTES / PAGE]
    );
    assert_eq!(CHUNKS, WEIGHT_CHUNKS * COPIES + SLOTS as usize / 2 + 1);
    assert_eq!(im.enable_head(&map), Err("head-window"));
    assert_eq!(im.enable_eu(None), Err("eu-window"));
    assert_eq!(image().words.len(), im.words.len());
}

#[cfg(not(feature = "native-speed"))]
#[test]
fn walker_order_constants_stamps_and_addresses() {
    let map = Layout::new(CONTROL, &bases()).unwrap();
    let mut im = image();
    let start = COMMANDS * PAGE_WORDS + im.tail as usize / 4;
    im.enable_head(&map).unwrap();
    let end = COMMANDS * PAGE_WORDS + im.tail as usize / 4;
    assert_eq!(im.words[(CONTEXT + 1) * PAGE_WORDS + 7], im.tail);
    assert!(start / PAGE_WORDS == (end - 1) / PAGE_WORDS && im.tail % 64 == 0);
    let ring = &im.words[start..end];
    let mut slots = Vec::new();
    let mut times = Vec::new();
    for (i, &v) in ring.iter().enumerate() {
        if v == 0x7105_000d {
            let slot = ring[i + 1] as usize;
            slots.push(slot);
            assert_eq!(
                &ring[i + 2..i + 15],
                &[0, 0, 0, 0, 0, 18992, 0, 0, 1, 0, 1, 255, 255]
            );
            assert_eq!(ring[i + 16], 128 | slot as u32);
            let idd = STATE * PAGE_WORDS + DESCRIPTORS / 4 + 8 * slot;
            assert_eq!(im.words[idd], ((slot % 2) * PAGE) as u32);
            assert_eq!(im.words[idd + 5], 65536 + slot as u32);
            assert_eq!(
                im.words[STATE * PAGE_WORDS + CURBE / 4 + 8 * slot],
                slot as u32
            );
        }
        if v == 0x7a00_0004 && ring[i + 1] & 0xc000 == 0xc000 {
            assert_eq!(
                ring[i + 2] as usize,
                STRIP as usize + 4 * TIME + 8 * times.len()
            );
            times.push(ring[i + 2]);
        }
    }
    assert_eq!(times.len(), 9);
    assert_eq!(slots, ORDER);
    for group in 0..18992 {
        for lane in 0..8 {
            let row = group * 8 + lane;
            let pos = group / 2 * 20480 + (group % 2) * 32 + lane * 4;
            assert_eq!(pos, (row / 16) * 20480 + (row % 16) * 4);
            assert!(pos + 63 * 320 + 256 + 4 <= PACKED);
            assert!(row < ROWS);
        }
    }
    println!(
        "head ring tail={} slots={:?} stamps={}",
        im.tail,
        slots,
        times.len()
    );
}

// These also pin command boundaries. A legal walker on its own is not
// enough if a later reload crosses a page or reuses that walker's output.
#[cfg(all(feature = "native-speed", not(feature = "native-reuse")))]
#[test]
fn speed_ring_emits_only_the_planned_work() {
    let map = Layout::new(CONTROL, &bases()).unwrap();
    let mut im = image();
    let old = im.tail as usize / 4;
    im.enable_head(&map).unwrap();
    let t = im.tail as usize / 4;
    let ring = &im.words[COMMANDS * PAGE_WORDS..COMMANDS * PAGE_WORDS + t];
    assert_eq!(im.words[(CONTEXT + 1) * PAGE_WORDS + 7], im.tail);
    assert!(t * 4 <= 16384 - 128 && t % 16 == 0);
    let mut i = old.next_multiple_of(PAGE_WORDS);
    assert!(ring[old..i].iter().all(|v| *v == 0));
    let mut slots = [false; SLOTS as usize];
    let mut stamps = 0;
    let mut step = 0;
    let mut threads = 0;
    let mut seen_sba = false;
    let mut commands = 0;
    while i < ring.len() {
        let n = match ring[i] {
            0 | 0x6904_0300 | 0x6904_0302 => 1,
            0x1040_0002 => {
                let m = ((ring[i + 1] - gpu(RESULTS)) / 4) as usize;
                assert_eq!(ring[i + 3], MARKS[m]);
                4
            }
            0x6101_0014 => {
                assert_eq!(ring[i + 10], gpu(87) | 1);
                assert_eq!(&ring[i + 12..i + 16], &[0x12a00001, 0x3001, 0x1001, 0x5001]);
                seen_sba = true;
                22
            }
            0x7a00_0004 | 0x7a00_0204 => {
                assert_ne!(ring[i + 1] & (1 << 20), 0);
                if ring[i + 1] & 0xc000 != 0 {
                    assert_eq!(ring[i + 1], (1 << 20) | 0xc000);
                    assert_eq!(ring[i + 2], gpu(RESULTS) + 128 + stamps * 8);
                    assert_eq!(&ring[i + 3..i + 6], &[0; 3]);
                    stamps += 1;
                }
                6
            }
            0x7000_0007 => {
                assert_eq!(ring[i - 6], 0x7a00_0204);
                assert_eq!(ring[i + 3] & 65535, 256);
                threads = 1 + (ring[i + 3] >> 16);
                assert_eq!(ring[i + 5], (2 << 16) + 256);
                9
            }
            0x7001_0002 => {
                assert_eq!(&ring[i + 1..i + 4], &[0, 8192, CURBE as u32]);
                4
            }
            0x7002_0002 => {
                assert_eq!(&ring[i + 1..i + 4], &[0, 1280, DESCRIPTORS as u32]);
                4
            }
            0x7105_000d => {
                let slot = ring[i + 1] as usize;
                assert!(!slots[slot] && seen_sba);
                slots[slot] = true;
                assert_eq!(slot, ORDER[step]);
                assert_eq!(slot % 4, step / 10);
                assert_eq!(threads, if slot < 4 { 64 } else { 336 });
                let (width, n, groups) = match slot {
                    0..=7 => (8, 1, 18992),
                    8..=19 => (8, 8, 2374),
                    20..=35 => (16, 8, 1187),
                    _ => (16, 4, 1187),
                };
                let mask = (1 << width) - 1;
                assert_eq!(ring[i + 4], ((width / 8 - 1) << 30) | (n - 1));
                assert_eq!(
                    &ring[i + 5..i + 15],
                    &[0, 0, groups, 0, 0, 1, 0, 1, mask, mask]
                );
                let id = STATE * PAGE_WORDS + DESCRIPTORS / 4 + slot * 8;
                let offset = [0, 0, 2048, 2048, 4096, 6144, 8192, 8192, 12288, 16384][slot / 4];
                assert_eq!(im.words[id], offset);
                assert_eq!(im.words[id + 6], n);
                let u = im.words[id + 5] - 65536;
                assert!(u + n <= 256);
                for local in 0..n {
                    let a = STATE * PAGE_WORDS + CURBE / 4 + (u + local) as usize * 8;
                    assert_eq!(
                        im.words[a],
                        slot.saturating_sub(if slot < 8 { 0 } else { 8 }) as u32
                    );
                    assert_eq!(im.words[a + 1], local);
                    assert_eq!(
                        im.words[a + 2],
                        if matches!(slot / 4, 3 | 7) {
                            15
                        } else {
                            u32::MAX
                        }
                    );
                }
                assert_eq!(stamps as usize, 2 * step + 1);
                assert_eq!(
                    &ring[i + 15..i + 18],
                    &[0x70040000, 128 + slot as u32, 0x7a000204]
                );
                step += 1;
                15
            }
            0x7004_0000 => 2,
            op => panic!("unexpected command {op:08x}"),
        };
        assert_eq!(i / PAGE_WORDS, (i + n - 1) / PAGE_WORDS);
        commands += usize::from(ring[i] != 0);
        i += n;
    }
    assert_eq!(i, t);
    assert_eq!(step, 40);
    assert_eq!(stamps, 80);
    assert!(slots.into_iter().all(|v| v));
    for p in 0..PAGES {
        let j = (gpu(p) >> 12) as usize & 511;
        let at = (PML4 + 3) * PAGE_WORDS + 2 * j;
        let pte = im.words[at] as u64 | ((im.words[at + 1] as u64) << 32);
        let want = match p {
            84..=91 => CONTROL + (p * PAGE) as u64 + 1,
            93 => CONTROL + (p * PAGE) as u64 + 3,
            _ => 0,
        };
        assert_eq!(pte, want);
    }
    for r in [0x9134, 0x9138, 0x913c, 0xb020, 0x1381b4] {
        assert!(allowed_read(r) && !allowed_write(r));
    }
    println!(
        "speed tail={} commands={commands} slots={step} timestamps={stamps}",
        im.tail
    );
}

#[cfg(all(feature = "native-speed", not(feature = "native-reuse")))]
#[test]
fn byte_copies_and_checksum_controls_are_independent() {
    let mut input = vec![0; INPUT_BYTES];
    for (i, chunk) in input.chunks_exact_mut(8192).enumerate() {
        chunk.fill(i as u8);
        chunk[i * 4] = 0x80 + i as u8;
    }
    speed::mirror_inputs(&mut input);
    assert_ne!(speed::OUTPUTS[0].name, speed::OUTPUTS[1].name);
    for (i, output) in speed::OUTPUTS.iter().enumerate() {
        assert_eq!(output.step, i);
        assert_eq!(output.pos, i / 10);
        let folded = matches!(output.name, "hot8" | "hot16");
        assert_eq!(output.panel_mask, if folded { 15 } else { u32::MAX });
    }
    let mut panel = vec![0; 20480];
    panel[4 * 15..4 * 16].copy_from_slice(&0x1234abcd_u32.to_le_bytes());
    panel[20476..].copy_from_slice(&0xabcd1234_u32.to_le_bytes());
    let x = speed::checksums(&panel, &input);
    assert_eq!(x[0][15], 0xb9f9b9f9);
    for i in 0..8 {
        let j = 2 * (i % 4) + 1;
        assert_eq!(input[8192 * i + 100], j as u8);
        assert_eq!(x[i % 4 + 1][j], 128);
    }
}

#[cfg(feature = "native-reuse")]
#[test]
fn reuse_stages_the_same_columns_for_each_width() {
    let mut x = vec![0; INPUT_BYTES];
    for (i, b) in x.iter_mut().enumerate() {
        *b = ((i * 71 + i / 509 + i / 8192) % 251) as u8;
    }
    let original = x.clone();
    speed::mirror_inputs(&mut x);
    for j in 0..4 {
        for g in 0..64 {
            let input = &original[(2 * j + 1) * 8192 + 96 * g..][..96];
            assert_eq!(&x[j * 8192 + 96 * g..][..96], input);
            assert_eq!(&x[32768 + 384 * g + 96 * j..][..96], input);
            #[cfg(feature = "native-share")]
            {
                let one = &x[65536 + j * 8192 + g * 128..][..128];
                assert_eq!(&one[..72], &input[..72]);
                assert!(one[72..].iter().all(|b| *b == 0));
                let many = &x[98304 + g * 512..][..512];
                assert_eq!(&many[64 * j..][..64], &input[..64]);
                assert_eq!(&many[256 + 8 * j..][..8], &input[64..72]);
                assert!(many[288..].iter().all(|b| *b == 0));
            }
        }
    }
    assert!(x[32768 + 64 * 384..65536].iter().all(|v| *v == 0));
}

#[cfg(all(
    feature = "native-reuse",
    not(any(feature = "native-footprint", feature = "native-generate"))
))]
#[test]
fn reuse_checks_each_destination_and_times_once_per_walker() {
    let map = Layout::new(CONTROL, &bases()).unwrap();
    let mut im = image();
    let start = (im.tail as usize / 4).next_multiple_of(PAGE_WORDS);
    im.enable_head(&map).unwrap();
    let tail = im.tail as usize / 4;
    assert!(tail * 4 + 128 <= 4 * PAGE && im.tail % 64 == 0);
    let ring = &im.words[COMMANDS * PAGE_WORDS..][start..tail];
    let mut output = 0;
    let count = if cfg!(feature = "native-stripe") {
        8
    } else {
        7
    };
    let sba = ring.iter().position(|&v| v == 0x6101_0014).unwrap();
    let bound = if cfg!(feature = "native-stripe") {
        0x23a00001
    } else {
        0x13e00001
    };
    assert_eq!(&ring[sba + 12..sba + 16], &[bound, 0x3001, 0x1001, 0x5001]);
    let load = ring.iter().position(|&v| v == 0x7002_0002).unwrap();
    assert_eq!(ring[load + 2] as usize, count * 4 * 32);
    let mut seen = [false; SLOTS as usize];
    let mut step = 0;
    let mut stamps = 0;
    for (i, &v) in ring.iter().enumerate() {
        if v == 0x7a00_0004 && ring[i + 1] & 0xc000 != 0 {
            assert_eq!(ring[i + 2], gpu(RESULTS) + 128 + 8 * stamps);
            stamps += 1;
        }
        if v != 0x7105_000d {
            continue;
        }
        let round = step / count;
        let j = if round % 2 == 0 {
            step % count
        } else {
            count - 1 - step % count
        };
        let id = count * round + j;
        assert_eq!(ring[i + 1] as usize, id);
        assert_eq!(ring[i + 4], 0x40000007);
        assert_eq!(&ring[i + 7..i + 15], &[1187, 0, 0, 1, 0, 1, 65535, 65535]);
        assert_eq!((i - 6) / PAGE_WORDS, (i + 28) / PAGE_WORDS);
        assert_eq!(stamps, 2 * step as u32 + 1);
        let descriptor = STATE * PAGE_WORDS + DESCRIPTORS / 4 + id * 8;
        let width = [1, 1, 1, 1, 2, 3, 4, 1][j];
        let kernel = if j == 7 { 4 } else { width - 1 };
        assert_eq!(im.words[descriptor] as usize, kernel * PAGE);
        assert_eq!(im.words[descriptor + 2], 1 << 18);
        assert_eq!(im.words[descriptor + 6], 8);
        assert_eq!(im.words[descriptor + 5] as usize, 65536 + 8 * id);
        let a = STATE * PAGE_WORDS + CURBE / 4 + 64 * id;
        let first = im.words[a] as usize;
        for local in 0..8 {
            assert_eq!(im.words[a + 8 * local] as usize, first);
            assert_eq!(im.words[a + 8 * local + 1] as usize, local);
            assert_eq!(im.words[a + 8 * local + 2], u32::MAX);
        }
        for col in 0..width {
            let s = speed::OUTPUTS[output];
            assert_eq!(s.panel_mask, u32::MAX);
            let pos = match j {
                0..=3 => j,
                7 => round,
                _ => col,
            };
            assert_eq!((s.step, s.pos, s.slot), (step, pos, first + col));
            assert_eq!(
                s.name,
                ["solo", "batch2", "batch3", "batch4", "stripe"][kernel]
            );
            assert_eq!(ORDER[output], s.slot);
            assert!(!seen[s.slot]);
            seen[s.slot] = true;
            if j == 7 {
                assert_eq!(first, 52 + round);
            } else if width == 1 {
                assert!(first < 32 && first % 4 == pos);
            } else {
                assert!(first + width <= 52);
            }
            let va = pde(OUTPUT_START + s.slot / 2) * CHUNK + (s.slot % 2) * (CHUNK / 2);
            assert_eq!(va, 0x10a00000 + (s.slot << 20));
            assert!(va + ROWS * 4 <= BOUND as usize);
            output += 1;
        }
        step += 1;
    }
    assert_eq!(
        (output, step, stamps),
        if cfg!(feature = "native-stripe") {
            (56, 32, 64)
        } else {
            (52, 28, 56)
        }
    );
    assert!(seen.into_iter().all(|x| x));
    println!(
        "reuse tail={} slots={output} dispatches={step} timestamps={stamps}",
        im.tail
    );
}

#[cfg(feature = "native-footprint")]
#[test]
fn sweep_only_folds_reads_and_keeps_one_full_size_result_per_input() {
    let map = Layout::new(CONTROL, &bases()).unwrap();
    let mut im = image();
    let start = (im.tail as usize / 4).next_multiple_of(PAGE_WORDS);
    im.enable_head(&map).unwrap();
    assert_eq!((CHUNKS, SLOTS, STAMPS), (110, 32, 64));
    assert_eq!(pde(0), 0x18000000 / CHUNK);
    assert_eq!(pde(WEIGHT_CHUNKS - 1) + 1, BOUND as usize / CHUNK);
    let end = im.tail as usize / 4;
    assert!(end * 4 + 128 <= 4 * PAGE && im.tail % 64 == 0);
    let ring = &im.words[COMMANDS * PAGE_WORDS..][start..end];
    let mut seen = [false; 32];
    let mut step = 0;
    let mut stamps = 0;
    let sba = ring.iter().position(|&v| v == 0x6101_0014).unwrap();
    assert_eq!(ring[sba + 12], 0x23a00001);
    for (i, &v) in ring.iter().enumerate() {
        if v == 0x7a00_0004 && ring[i + 1] & 0xc000 != 0 {
            assert_eq!(ring[i + 2], gpu(RESULTS) + 128 + 8 * stamps);
            stamps += 1;
        }
        if v != 0x7105_000d {
            continue;
        }
        let pos = step / 8;
        let k = if pos % 2 == 0 { step % 8 } else { 7 - step % 8 };
        let slot = 4 * k + pos;
        let mask = [15, 63, 127, 255, 511, 1023, 4095, u32::MAX][k];
        let out = speed::OUTPUTS[step];
        assert_eq!(
            (out.slot, out.pos, out.step, out.panel_mask),
            (slot, pos, step, mask)
        );
        assert_eq!(out.name == "stripe", k == 7);
        assert_eq!(ring[i + 1] as usize, slot);
        assert_eq!(ring[i + 4], 0x40000007);
        assert_eq!(&ring[i + 7..i + 15], &[1187, 0, 0, 1, 0, 1, 65535, 65535]);
        assert_eq!((i - 6) / PAGE_WORDS, (i + 28) / PAGE_WORDS);
        assert_eq!(stamps, 2 * step as u32 + 1);
        let desc = STATE * PAGE_WORDS + DESCRIPTORS / 4 + slot * 8;
        assert_eq!(im.words[desc], 0);
        assert_eq!(im.words[desc + 5] as usize, 65536 + slot * 8);
        assert_eq!(im.words[desc + 6], 8);
        for lane in 0..8 {
            let a = STATE * PAGE_WORDS + CURBE / 4 + slot * 64 + lane * 8;
            assert_eq!(&im.words[a..a + 3], &[slot as u32, lane as u32, mask]);
        }
        assert_eq!(
            pde(OUTPUT_START + slot / 2) * CHUNK + (slot % 2) * (CHUNK / 2),
            0x10a00000 + (slot << 20)
        );
        assert!(!seen[slot]);
        seen[slot] = true;
        step += 1;
    }
    assert_eq!((step, stamps), (32, 64));
    assert!(seen.into_iter().all(|x| x));
}

#[cfg(feature = "native-session")]
#[test]
fn session_limits_change_only_a_single_fixed_vfe_field() {
    let map = Layout::new(CONTROL, &bases()).unwrap();
    for limit in [0, 63, 64, 112, 224, 336, 337, u32::MAX] {
        let mut im = image();
        let mut control = image();
        control.enable_head(&map).unwrap();
        let before = control.words;
        let outcome = im.session_limit(limit);
        im.enable_head(&map).unwrap();
        assert!(im.session_limit(limit).is_err());
        let diffs: Vec<_> = before
            .iter()
            .zip(&im.words)
            .enumerate()
            .filter_map(|(i, (a, b))| (a != b).then_some(i))
            .collect();
        if matches!(limit, 64 | 112 | 224) {
            outcome.unwrap();
            assert_eq!(diffs.len(), 1);
            let i = diffs[0];
            assert_eq!(im.words[i - 3], 0x70000007);
            assert_eq!(im.words[i], (limit - 1) << 16 | 256);
            assert_eq!(before[i], 335 << 16 | 256);
        } else {
            assert_eq!(outcome.is_ok(), limit == 336);
            assert!(diffs.is_empty());
        }
    }
}

#[cfg(feature = "native-generate")]
#[test]
fn exactly_one_four_column_walker_clears_and_times_four_disjoint_slots() {
    assert_eq!(SLOTS, 4);
    assert_eq!(ORDER, [0, 1, 2, 3]);
    assert_eq!(STAMPS, 2);
    assert_eq!(BOUND, 0x10e0_0000);
    let mut im = image();
    im.sharing = share::Mode::named("ratedouterx").unwrap();
    im.session_limit(336).unwrap();
    im.enable_head(&Layout::placed(CONTROL, &bases()).unwrap())
        .unwrap();
    let ring = &im.words[COMMANDS * PAGE_WORDS..][..im.tail as usize / 4];
    let mut walkers = ring.iter().enumerate().filter(|&(_, v)| *v == 0x7105_000d);
    let (i, _) = walkers.next().unwrap();
    assert!(walkers.next().is_none());
    assert_eq!(&ring[i + 1..i + 5], &[0, 0, 0, (1 << 30) | 1]);
    assert_eq!(&ring[i + 15..i + 18], &[0x7004_0000, 128, 0x7a00_0204]);
    assert_ne!(ring[i + 18] & (1 << 16), 0);
    assert_eq!(ring[i - 6], 0x7a00_0004);
    assert_eq!(ring[i - 4], gpu(RESULTS) + 128);
    assert_eq!(ring[i + 23], 0x7a00_0004);
    assert_eq!(ring[i + 25], gpu(RESULTS) + 136);
    for t in 0..2 {
        let a = STATE * PAGE_WORDS + CURBE / 4 + 8 * t;
        assert_eq!(&im.words[a..a + 3], &[0, t as u32, u32::MAX]);
    }
    for (i, slot) in speed::OUTPUTS.iter().enumerate() {
        assert_eq!(slot.panel_mask, u32::MAX);
        assert_eq!(
            (slot.slot, slot.pos, slot.step, slot.name),
            (i, i, 0, "batch4")
        );
    }
}

#[cfg(feature = "native-share")]
#[test]
fn shared_programs_match_every_local_id_and_result_range() {
    use super::share::Mode;
    use crate::igpu::ring::rated::Level;
    let map = Layout::new(CONTROL, &bases()).unwrap();
    for (name, panels) in [
        ("ratedcompact", [1; 4]),
        ("ratedpair", [2; 4]),
        ("ratedboth", [2; 4]),
        ("ratedjoin", [1; 4]),
        ("ratedjoinx", [1; 4]),
        ("ratedouter", [4, 1, 1, 4]),
        ("ratedouterx", [4, 1, 1, 4]),
        ("ratedinner", [1, 4, 4, 1]),
        ("ratedinnerx", [1, 4, 4, 1]),
        ("ratedboth112", [2; 4]),
    ] {
        let mode = Mode::named(name).unwrap();
        assert_eq!(mode.name(), name);
        assert_eq!(mode.panels(), panels);
        assert_eq!(
            Level::select(name),
            Some((Level::Rated, weights::Policy::Base))
        );
        let mut im = image();
        im.sharing = mode;
        let start = (im.tail as usize / 4).next_multiple_of(PAGE_WORDS);
        im.enable_head(&map).unwrap();
        let ring = &im.words[COMMANDS * PAGE_WORDS..][start..im.tail as usize / 4];
        let mut checked = [false; speed::DISPATCHES];
        for (i, &v) in ring.iter().enumerate() {
            if v != 0x7105_000d {
                continue;
            }
            let slot = ring[i + 1] as usize;
            assert!(!checked[slot]);
            checked[slot] = true;
            let k = if cfg!(feature = "native-generate") {
                3
            } else {
                (slot % 7).saturating_sub(3)
            };
            let threads = 8 / panels[k];
            let id = STATE * PAGE_WORDS + DESCRIPTORS / 4 + 8 * slot;
            assert_eq!(ring[i + 4], (1 << 30) | (threads - 1));
            assert_eq!(&ring[i + 7..i + 15], &[1187, 0, 0, 1, 0, 1, 65535, 65535]);
            assert_eq!(im.words[id + 6], threads);
            assert_eq!(im.words[id + 5] as usize, 65536 + slot * 8);
            assert_eq!(threads * panels[k] * 16 * 1187, ROWS as u32);
            let offset = im.words[id] as usize;
            assert_eq!(offset, mode.offsets()[k]);
            let base = (STATE + 3) * PAGE_WORDS + offset / 4;
            let code = mode.code()[k];
            assert_eq!(&im.words[base..base + code.len()], code);
            assert!(im.words[base + code.len()..][..32].iter().all(|x| *x == 0));
            for t in 0..threads {
                let a = STATE * PAGE_WORDS + CURBE / 4 + 64 * slot + 8 * t as usize;
                assert_eq!(im.words[a + 1], t);
            }
        }
        assert!(checked.into_iter().all(|v| v));
    }
    for name in [
        "",
        "original",
        "rated",
        "pair",
        "ratedp",
        "ratedpair ",
        "ratedboth113",
    ] {
        assert!(Mode::named(name).is_none());
    }
}
