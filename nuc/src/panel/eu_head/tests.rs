use super::*;
use std::fs::File;
use std::io::{Read, Seek, SeekFrom, Write};

#[cfg(feature = "native-generate")]
#[test]
fn dense_only_refreshes_all_four_columns_without_losing_a_bit() {
    let mut data = vec![0u8; INPUT_BYTES];
    let mut staged = vec![0u8; INPUT_BYTES];
    for seed in [17, 511, 0] {
        data.fill(0);
        let mut groups = Vec::new();
        for i in 0..256 {
            let x = core::array::from_fn::<_, 32, _>(|j| {
                ((i * 37 + j * 19 + 5) as i32 * seed) as i16 as f32
            });
            let group = Input::new(&x);
            let a = (2 * (i / 64) + 1) * 8192 + (i % 64) * 96;
            activation(&group, true, &mut data[a..a + 96]);
            groups.push(group);
        }
        mirror_inputs(&mut data);
        dense(&groups, &mut staged).unwrap();
        assert_eq!(&data[DENSE..], &staged[DENSE..]);
        assert!(staged[..DENSE].iter().all(|&v| v == 0));
        assert!(dense(&groups[..255], &mut staged).is_err());
        assert!(dense(&groups, &mut staged[1..]).is_err());
        groups[102].factor = f32::NAN;
        assert!(dense(&groups, &mut staged).is_err());
    }
}

#[test]
fn input_split_is_signed_and_lossless() {
    let mut x = [0f32; 32];
    for j in 0..2048 {
        for (i, v) in x.iter_mut().enumerate() {
            *v = (32 * j + i) as i32 as i16 as f32;
        }
        let a = Input::new(&x);
        let mut data = [0u8; 96];
        activation(&a, true, &mut data);
        for c in 0..32 {
            let index = (c / 8) * 8 + (c % 4 / 2) * 4 + c % 2 * 2 + (c % 8 / 4);
            let v = i32::from(data[index]) + i32::from(data[32 + index] as i8) * 256;
            assert_eq!(v, (a.pairs[c / 2] >> (16 * (c % 2))) as i16 as i32);
        }
    }
    assert!(matches!(prepare(&[], || 0), Err("head-integrity")));
}

pub(crate) fn projection_fixture() -> Vec<u8> {
    let read_path = |name| std::env::var_os(name).unwrap();
    let mut f = File::open(read_path("NUC_CODER3")).unwrap();
    f.seek(SeekFrom::Start(64)).unwrap();
    let mut raw = vec![0; PACKED];
    f.read_exact(&mut raw).unwrap();
    let hidden = std::fs::read(read_path("NUC_DEV_FEATURES")).unwrap();
    for (q, n) in [(7u32, 14u32), (4, 6), (5, 11), (2, 3)] {
        let entry = hidden
            .chunks_exact(8200)
            .find(|r| r[..4] == q.to_le_bytes() && r[4..8] == n.to_le_bytes())
            .unwrap();
        raw.extend_from_slice(&entry[8..]);
    }
    raw
}

#[test]
#[ignore = "requires the original QW41 C and saved CPU activations"]
fn full_cpu_reference() {
    let p = prepare(&projection_fixture(), || 0).unwrap();
    assert_eq!(p.active, [0; 4]);
    assert_eq!(p.parallel, [0; 4]);
    assert_eq!(p.restored, 0);
    for (k, reference) in p.reference.chunks_exact(ROWS).enumerate() {
        let (a, b, u, v) = top(reference);
        let bytes: Vec<_> = reference.iter().flat_map(|v| v.to_le_bytes()).collect();
        println!(
            "pos={k} rows={ROWS} crc={:08x} top={a} second={b} bits={u:08x},{v:08x}",
            crate::model::crc32(0, &bytes)
        );
    }
    // Only the original development vector and boundary panels are
    // exported. All other activations are reserved for the real device.
    if let Some(path) = std::env::var_os("NUC_HEAD_AUDIT") {
        let mut f = File::create_new(path).unwrap();
        f.write_all(&p.inputs[..2 * 8192]).unwrap();
        for row in [0, 16, 33792, ROWS - 32, ROWS - 16] {
            f.write_all(&p.packed[row * 1280..(row + 16) * 1280])
                .unwrap();
            for v in &p.reference[row..row + 16] {
                f.write_all(&v.to_le_bytes()).unwrap();
            }
        }
    }
}

#[cfg(feature = "native-stripe")]
#[test]
fn stripe_preserves_all_lines_at_dma_chunk_edges() {
    // Thirteen groups of eight panels straddle the 2 MiB allocation boundary.
    let mut src = vec![0; 13 * 8 * 20480];
    for (index, line) in src.chunks_exact_mut(64).enumerate() {
        for (i, w) in line.chunks_exact_mut(4).enumerate() {
            w.copy_from_slice(&((index * 16 + i) as u32).to_le_bytes());
        }
    }
    let mut dst = vec![0; src.len()];
    const CHUNK: usize = 2 << 20;
    for (i, part) in dst.chunks_mut(CHUNK).enumerate() {
        stripe_chunk(&src, i * CHUNK, part);
    }
    let mut cursor = 0;
    for tile in src.chunks_exact(8 * 20480) {
        for g in 0..64 {
            for (start, bytes) in [(0, 128), (128, 128), (256, 64)] {
                for panel in tile.chunks_exact(20480) {
                    let offset = g * 320 + start;
                    assert_eq!(&dst[cursor..cursor + bytes], &panel[offset..offset + bytes]);
                    cursor += bytes;
                }
            }
        }
    }
    assert_eq!(cursor, src.len());
}

#[cfg(feature = "native-reuse")]
#[test]
#[ignore = "requires the pinned model, activation records and CPU trace"]
fn export_reuse_fixture() {
    // Offline only. This deliberately has no effect on the one fixture
    // and checksum accepted by the actual firmware.
    let path = |name| std::env::var_os(name).unwrap();
    let mut f = File::open(path("NUC_CODER3")).unwrap();
    f.seek(SeekFrom::Start(64)).unwrap();
    let mut raw = vec![0; PACKED];
    f.read_exact(&mut raw).unwrap();
    let mut packed = vec![0; PACKED];
    pack_rows::<16>(Format::QW41Coder3, &raw, ROWS, COLS, &mut packed);
    drop(raw);
    let plan = std::fs::read(path("NUC_REUSE_IN")).unwrap();
    const RECORD: usize = 24 + COLS * 4;
    assert_ne!(plan.len(), 0);
    // Corpus replay ends in a short group. Its fourth position is never read.
    assert_eq!(plan.len() % RECORD, 0);
    assert!(
        plan.len() % (4 * RECORD) == 0
            || (cfg!(feature = "native-stripe") && plan.len() == 719 * RECORD)
    );
    let mut file = std::io::BufWriter::new(File::create_new(path("NUC_REUSE_OUT")).unwrap());
    file.write_all(&packed).unwrap();
    #[cfg(feature = "native-stripe")]
    {
        const CHUNK: usize = 2 << 20;
        let mut buf = vec![0; CHUNK];
        for (k, src) in packed.chunks(CHUNK).enumerate() {
            stripe_chunk(&packed, k * CHUNK, &mut buf[..src.len()]);
            file.write_all(&buf[..src.len()]).unwrap();
        }
    }
    let u32_at = |a: &[u8]| u32::from_le_bytes(a[..4].try_into().unwrap());
    let mut unique = std::collections::BTreeSet::new();
    for (id, batch) in plan.chunks(4 * RECORD).enumerate() {
        let mut scores = vec![0f32; 4 * ROWS];
        let mut inputs = vec![0u8; INPUT_BYTES];
        for (i, record) in batch.chunks_exact(RECORD).enumerate() {
            let w: Vec<u32> = record[..24].chunks_exact(4).map(u32_at).collect();
            assert!(unique.insert((w[0], w[1])));
            let x: Vec<f32> = record[24..]
                .chunks_exact(4)
                .map(|p| f32::from_bits(u32_at(p)))
                .collect();
            assert!(x.iter().all(|v| v.is_finite()));
            let groups: Vec<_> = x.chunks_exact(32).map(Input::new).collect();
            for (g, a) in groups.iter().enumerate() {
                let pos = (2 * i + 1) * 8192 + g * 96;
                activation(a, true, &mut inputs[pos..pos + 96]);
            }
            let dst = &mut scores[i * ROWS..(i + 1) * ROWS];
            cpu(&packed, &groups, dst);
            assert!(dst.iter().all(|v| v.is_finite()));
            assert_eq!(top(dst), (w[2] as usize, w[3] as usize, w[4], w[5]));
            let bytes: Vec<_> = dst.iter().flat_map(|v| v.to_le_bytes()).collect();
            println!(
                "set={id} pos={i} key={}/{} crc={:08x} top={} second={} bits={:08x},{:08x}",
                w[0],
                w[1],
                crate::model::crc32(0, &bytes),
                w[2],
                w[3],
                w[4],
                w[5]
            );
        }
        mirror_inputs(&mut inputs);
        file.write_all(&inputs).unwrap();
        for v in scores {
            file.write_all(&v.to_le_bytes()).unwrap();
        }
    }
    #[cfg(feature = "native-share")]
    if std::env::var_os("NUC_SHARE_SYNTHETIC").is_some() {
        // Separate, never accepted by the live firmware. This input has not
        // appeared in the pinned generation trace.
        let mut rng = 0x2912_1717u32;
        let mut inputs = vec![0; INPUT_BYTES];
        let mut scores = vec![0f32; 4 * ROWS];
        for (i, dst) in scores.chunks_exact_mut(ROWS).enumerate() {
            let values: Vec<_> = (0..COLS)
                .map(|_| {
                    rng = rng.wrapping_mul(1664525).wrapping_add(1013904223);
                    (rng >> 16) as i16 as f32 / 4096.
                })
                .collect();
            let groups: Vec<_> = values.chunks_exact(32).map(Input::new).collect();
            for (g, a) in groups.iter().enumerate() {
                let pos = (2 * i + 1) * 8192 + g * 96;
                activation(a, true, &mut inputs[pos..pos + 96]);
            }
            cpu(&packed, &groups, dst);
            assert!(dst.iter().all(|v| v.is_finite()));
            let bytes: Vec<_> = dst.iter().flat_map(|v| v.to_le_bytes()).collect();
            println!(
                "synthetic pos={i} crc={:08x} top={:?}",
                crate::model::crc32(0, &bytes),
                top(dst)
            );
        }
        mirror_inputs(&mut inputs);
        file.write_all(&inputs).unwrap();
        for v in scores {
            file.write_all(&v.to_le_bytes()).unwrap();
        }
    }
    file.flush().unwrap();
}
