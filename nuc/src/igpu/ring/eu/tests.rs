use super::*;
use std::collections::BTreeSet;

fn image() -> Image {
    let mut im = Image::new(Window(STRIP), 0x3010_0000).unwrap();
    im.enable_eu(None).unwrap();
    im
}
#[test]
fn previous_window_cannot_execute_this_shader() {
    let mut im = Image::new(Window(WINDOWS[1]), 0x1000_0000).unwrap();
    assert_eq!(im.enable_eu(None), Err("eu-window"));
    assert_eq!(image().enable_eu(None), Err("eu-window"));
    for i in 0..8 {
        assert!(scan::next(i, "IGPU SIMD").is_err());
    }
    assert_eq!(scan::next(8, "IGPU SIMD"), Ok(("simd", 0)));
}
#[test]
fn private_translation_walk_exposes_only_working_set() {
    let im = image();
    let entry = |page: usize, n: usize| {
        let k = page * PAGE_WORDS + 2 * n;
        im.words[k] as u64 | (im.words[k + 1] as u64) << 32
    };
    for (level, active, pa) in [
        (80, 0, 0x3015_1000),
        (81, 0, 0x3015_2000),
        (82, 3, 0x3015_3000),
    ] {
        for i in 0..512 {
            assert_eq!(entry(level, i), if i == active { pa | 3 } else { 0 });
        }
    }
    for i in 0..512 {
        let va = 0x600000 + 4096 * i;
        let p = entry(83, i);
        match va {
            0x7d4000 | 0x7d5000 | 0x7d6000 | 0x7d8000 => {
                assert_eq!(p, 0x3010_0001 + (va - 0x780000) as u64)
            }
            0x7dd000 => assert_eq!(p, 0x3015_d003),
            _ => assert_eq!(p, 0),
        }
    }
}
#[test]
fn cpu_panel_decoder_agrees_for_every_row_and_column() {
    let im = image();
    let mut bytes = Vec::new();
    for &v in &im.words[WBASE..WBASE + 64] {
        bytes.extend_from_slice(&v.to_le_bytes());
    }
    for _ in 0..16 {
        bytes.extend_from_slice(&1f32.to_le_bytes());
    }
    let mut unique = BTreeSet::new();
    let mut codes = BTreeSet::new();
    for row in 0..16 {
        let mut decoded = [0f32; 32];
        crate::panel::extract(
            crate::model::Format::QW41Coder3,
            &bytes,
            row,
            &mut decoded,
            16,
        );
        let mut sum = 0;
        for c in 0..32 {
            assert_eq!(decoded[c], code(row, c) as f32 - 8.);
            codes.insert(decoded[c] as i32);
            let pair = im.words[STATE * PAGE_WORDS + CURBE / 4 + c / 2];
            let x = (pair >> (16 * (c % 2))) as i16;
            assert_eq!(x, X[c]);
            sum += decoded[c] as i32 * i32::from(x);
        }
        assert_eq!(sum, im.eu.as_ref().unwrap().0[4][row] as i32);
        assert!(unique.insert(sum));
    }
    assert_eq!(codes.len(), 16);
    println!(
        "SIMD8 pairs=512 rows=16 distinct={} bytes={} tail={}",
        unique.len(),
        words::KERNEL.len() * 4,
        im.tail
    );
}
#[test]
fn walker_and_store_targets_are_disjoint() {
    let im = image();
    let stream =
        &im.words[COMMANDS * PAGE_WORDS + 6528 / 4..COMMANDS * PAGE_WORDS + im.tail as usize / 4];
    let mut p = 0;
    let mut counts = [0; 7];
    while p < stream.len() {
        let packet = &stream[p..];
        p += match packet[0] {
            0 => {
                assert!(packet.iter().all(|&x| x == 0));
                break;
            }
            0x10400002 => {
                let k = counts[0];
                assert_eq!(&packet[1..4], &[0x7dd000 + 4 * k as u32, 0, MARKS[k]]);
                counts[0] += 1;
                4
            }
            0x7a000004 | 0x7a000204 => {
                assert_ne!(packet[1] & (1 << 20), 0);
                assert_eq!(&packet[2..6], &[0; 4]);
                6
            }
            0x69040300 | 0x69040302 => 1,
            0x61010014 => {
                assert_eq!((packet[6], packet[10]), (0x7d4001, 0x7d5001));
                counts[1] += 1;
                22
            }
            0x70000007 => {
                counts[2] += 1;
                9
            }
            0x70010002 => {
                assert_eq!(&packet[1..4], &[0, 64, 128]);
                counts[3] += 1;
                4
            }
            0x70020002 => {
                assert_eq!(&packet[1..4], &[0, 32, 64]);
                counts[4] += 1;
                4
            }
            0x7105000d => {
                assert_eq!(
                    &packet[1..15],
                    &[0, 0, 0, 0, 0, 0, 2, 0, 0, 1, 0, 1, 255, 255]
                );
                counts[5] += 1;
                15
            }
            0x70040000 => {
                counts[6] += 1;
                2
            }
            op => panic!("unexpected packet {op:x}"),
        }
    }
    assert_eq!(counts, [4, 1, 1, 1, 1, 1, 1]);
    assert_eq!(im.words[(CONTEXT + 1) * PAGE_WORDS + 7], im.tail);
    assert!(im.words[OUT..OUT + 80].iter().all(|&x| x == GUARD));
    for &v in &im.eu.as_ref().unwrap().0[4] {
        assert!(!im.words.contains(&v));
    }
    assert_eq!(
        &im.words[CODE * PAGE_WORDS..CODE * PAGE_WORDS + words::KERNEL.len()],
        &words::KERNEL
    );
}

struct Readback(Vec<u32>);
impl Buffer for Readback {
    fn word(&self, i: usize) -> u32 {
        self.0[i]
    }
}
#[test]
fn command_progress_alone_does_not_pass() {
    let im = image();
    let mut buf = Readback(im.words.clone());
    let expect = im.eu.as_ref().unwrap();
    for g in 0..3 {
        let i = image::at(g);
        buf.0[i] = im.expected[g] as u32;
        buf.0[i + 1] = (im.expected[g] >> 32) as u32;
        buf.0[i + 2] = stream::TAG;
    }
    assert!(!reached_end(&buf));
    buf.0[MARKER..MARKER + 4].copy_from_slice(&MARKS);
    assert!(reached_end(&buf));
    assert!(im.check(&buf, true).is_err());
    for b in 0..5 {
        buf.0[OUT + b * 16..OUT + (b + 1) * 16].copy_from_slice(&expect.0[b]);
    }
    let ev = Evidence::capture(&buf, expect);
    assert_eq!(ev.matches, [16; 5]);
    assert_eq!(ev.values[0], -331299);
    im.check(&buf, true).unwrap();
    for n in [
        MARKER,
        MARKER + 3,
        OUT - 1,
        OUT,
        OUT + 79,
        OUT + 80,
        CODE * PAGE_WORDS,
        STATE * PAGE_WORDS + 5,
        PML4 * PAGE_WORDS,
        WBASE,
    ] {
        buf.0[n] ^= 1;
        assert!(im.check(&buf, true).is_err());
        buf.0[n] ^= 1;
    }
}

#[test]
fn project_requires_screen_setup_and_exact_sample() {
    for stage in 0..8 {
        assert!(scan::next(stage, "IGPU PROJECT").is_err());
    }
    assert_eq!(scan::next(8, "IGPU PROJECT"), Ok(("project", 0)));
    let mut im = Image::new(Window(STRIP), 0x3010_0000).unwrap();
    let old = im.words.clone();
    assert_eq!(im.enable_eu(Some(&[1])), Err("tile-integrity"));
    assert_eq!(im.words, old);
    assert!(im.eu.is_none());
}

#[test]
fn project_layout_and_walker_domains() {
    let mut im = Image::new(Window(STRIP), 0x3010_0000).unwrap();
    tables(&mut im, true);
    let leaves = &im.words[(PML4 + 3) * PAGE_WORDS..STATE * PAGE_WORDS];
    for (n, pair) in leaves.chunks_exact(2).enumerate() {
        let va = 0x600000 + n * PAGE;
        let page = va.wrapping_sub(STRIP as usize) / PAGE;
        let flags = match page {
            69 | 70 | 93 => 3,
            71 | 84..=92 | 94 => 1,
            _ => 0,
        };
        let want = if flags != 0 {
            0x3010_0000 + (page * PAGE) as u32 + flags
        } else {
            0
        };
        assert_eq!(pair, &[want, 0]);
    }
    let packets = packets(true);
    let mut walkers = Vec::new();
    for (n, &cmd) in packets.iter().enumerate() {
        if cmd == 0x7105_000d {
            let w = &packets[n..n + 23];
            assert_eq!(&w[8..15], &[0, 0, 1, 0, 1, 255, 255]);
            assert_eq!(&w[15..18], &[0x7004_0000, 128 | w[1], 0x7a00_0204]);
            assert_eq!(w[18] & 0x100020, 0x100020);
            walkers.push((w[1], w[7]));
        }
    }
    assert_eq!(walkers, [(0, 2), (1, 128), (2, 2)]);
    assert!(packets.windows(4).any(|w| w == [0x7002_0002, 0, 96, 256]));
    // Model-data accesses consume every packed dword exactly once per
    // output row. Each store address maps to one unique term and dot.
    let mut used = BTreeSet::new();
    for id in 0..128 {
        for lane in 0..8 {
            let g = id >> 1;
            let row = 8 * (id & 1) + lane;
            assert_eq!((id << 5) + 4 * lane, 4 * (16 * g + row));
            for octet in 0..4 {
                let word = g * 64 + octet * 16 + row;
                assert!(word < 4096 && used.insert(word));
            }
        }
    }
    assert_eq!(used.len(), 4096);
}

#[test]
#[ignore = "needs the pinned 3B projection sample from tile.py"]
fn real_projection_raw_cpu_and_readback() {
    let sample = std::fs::read(std::env::var_os("NUC_PROJECT_SAMPLE").unwrap()).unwrap();
    let mut im = Image::new(Window(STRIP), 0x3010_0000).unwrap();
    im.enable_eu(Some(&sample)).unwrap();
    // Optional scratch input for the offline IGA address/ALU checker.
    // Contains weight data, so keep it in the ignored local build directory.
    if let Some(path) = std::env::var_os("NUC_PROJECT_IMAGE") {
        use std::io::Write;
        let mut f = std::fs::File::create_new(path).unwrap();
        let bytes: Vec<u8> = im.words.iter().flat_map(|v| v.to_le_bytes()).collect();
        f.write_all(&bytes).unwrap();
    }
    let expected = im.eu.as_ref().unwrap();
    let mut buf = Readback(im.words.clone());
    im.check(&buf, false).unwrap();
    let start = STATE * PAGE_WORDS + 256 / 4;
    for k in 0..3 {
        assert_eq!(im.words[start + 8 * k], (k * PAGE) as u32);
    }
    assert_eq!(
        &im.words[86 * PAGE_WORDS..86 * PAGE_WORDS + words::TILE.len()],
        &words::TILE
    );
    assert_eq!(
        &im.words[87 * PAGE_WORDS..87 * PAGE_WORDS + words::SUM.len()],
        &words::SUM
    );
    for g in 0..3 {
        let i = image::at(g);
        buf.0[i] = im.expected[g] as u32;
        buf.0[i + 1] = (im.expected[g] >> 32) as u32;
        buf.0[i + 2] = stream::TAG;
    }
    for i in 0..buf.0.len() {
        if let Some(v) = expected.value(i) {
            assert_eq!(buf.0[i], GUARD);
            buf.0[i] = v;
        }
    }
    im.check(&buf, true).unwrap();
    let proof = Evidence::capture(&buf, expected).tile.unwrap();
    assert_eq!(proof.matched, [1024, 1024, 16]);
    assert_eq!(proof.first, None);
    // Obtained independently by tile.py from the original file layout.
    assert_eq!(proof.crc, [0xc23e8893, 0xa82c4f13]);
    assert_eq!(
        proof.scores,
        [
            0xc099439b, 0xc13616e1, 0xc0d58770, 0xc0b9e174, 0xc08703a3, 0xc0df66d6, 0x401ca55c,
            0xc08b0368, 0xc0c9a2f0, 0xc09c0121, 0xc016dee4, 0xc1317da5, 0xc10fa591, 0xc10e8ac8,
            0xbfb60582, 0xc124ba64
        ]
    );
    println!(
        "projection tail={} dots={:08x} terms={:08x} scores=16",
        im.tail, proof.crc[0], proof.crc[1]
    );
    for i in [
        69 * PAGE_WORDS,
        71 * PAGE_WORDS - 1,
        71 * PAGE_WORDS,
        86 * PAGE_WORDS,
        87 * PAGE_WORDS,
        89 * PAGE_WORDS,
        MARKER + 127,
        MARKER + 128,
        MARKER + 143,
        MARKER + 144,
        94 * PAGE_WORDS,
    ] {
        buf.0[i] ^= 1;
        assert!(im.check(&buf, true).is_err());
        buf.0[i] ^= 1;
    }
}
