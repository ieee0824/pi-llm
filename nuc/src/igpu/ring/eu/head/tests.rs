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
            let wanted = if (0x0400_0000..0x0400_0000 + PACKED).contains(&address) {
                seen[0] += 1;
                (b[k] + (j * PAGE) as u64) | 1
            } else if (0x1000_0000..0x1080_0000).contains(&address)
                && address % 0x10_0000 < ROWS * 4
            {
                seen[1] += 1;
                (b[k] + (j * PAGE) as u64) | 3
            } else if (0x1080_0000..0x1081_0000).contains(&address) {
                seen[2] += 1;
                (b[AUX] + ((CHUNKS + j) * PAGE) as u64) | 1
            } else {
                0
            };
            assert_eq!(actual, wanted);
        }
    }
    assert_eq!(seen, [47480, 8 * 149, 16]);
    assert_eq!(im.enable_head(&map), Err("head-window"));
    assert_eq!(im.enable_eu(None), Err("eu-window"));
    assert_eq!(image().words.len(), im.words.len());
}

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
