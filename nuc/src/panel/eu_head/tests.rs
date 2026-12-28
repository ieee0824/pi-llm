use super::*;
use std::fs::File;
use std::io::{Read, Seek, SeekFrom, Write};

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

#[test]
#[ignore = "requires the original QW41 C and saved CPU activations"]
fn full_cpu_reference() {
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
    let p = prepare(&raw, || 0).unwrap();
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
