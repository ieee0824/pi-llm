//! Seek within the three independent embedding streams. The SFM2
//! payload and its frequency tables stay untouched. The index contains
//! byte offsets within each stream, never pointers.
use super::*;
use crate::{D, EMB_FRAMES, EMB_SEEK, VOCAB};

const ROWS: usize = VOCAB / EMB_FRAMES;
const STEP: usize = 16;
const POINTS: usize = ROWS / STEP;
type Plane = (u32, [(u32, u32); POINTS]);

fn row(src: &[u8], plane: &Plane, which: usize, out: &mut [u8], table: &mut [u32; PROB]) {
    let data = &src[plane.0 as usize..];
    let count = u16::from_le_bytes([data[0], data[1]]) as usize;
    let (off, mut state) = plane.1[which / STEP];
    let skip = (which % STEP) * out.len();
    let mut at = off as usize;
    if count == 0 {
        assert_eq!(state, 0);
        at += skip;
        out.copy_from_slice(&data[at..at + out.len()]);
        return;
    }
    assert!((LOW..LOW << 8).contains(&state));
    let _ = fill_table(&data[2..], count, table);
    // At most 15 rows are discarded. Only the requested row is written.
    for i in 0..skip + out.len() {
        let u = table[(state as usize) & (PROB - 1)];
        if i >= skip {
            out[i - skip] = u as u8;
        }
        state = ((u >> 20) + 1) * (state >> 12) + ((u >> 8) & 4095);
        while state < LOW {
            state = (state << 8) | u32::from(data[at]);
            at += 1;
        }
    }
}

impl Decoder {
    // As for a full frame, the leading bytes of each array are live.
    // The caller consumes the single row before the next call.
    pub(crate) fn embedding_row(&mut self, file: &[u8], id: usize) -> &'static Frame {
        assert!(id < VOCAB);
        let tile = id / ROWS;
        let f = &FRAMES[tile];
        let relative = id % ROWS;
        let buf = f.bytes(file);
        let planes = &EMB_SEEK.values[tile];
        let stride = f.stride();
        crate::service();
        self.pitched = false;
        row(
            buf,
            &planes[0],
            relative,
            &mut self.codes[..D],
            &mut self.table,
        );
        row(
            buf,
            &planes[1],
            relative,
            &mut self.lo[..stride],
            &mut self.table,
        );
        row(
            buf,
            &planes[2],
            relative,
            &mut self.hi[..stride],
            &mut self.table,
        );
        f
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn raw_offsets_and_last_row() {
        let mut data = vec![0u8; 4 + ROWS * 3];
        for (i, v) in data[4..].iter_mut().enumerate() {
            *v = (i * 7 + 9) as u8;
        }
        let offsets = core::array::from_fn(|i| ((2 + i * 3 * STEP) as u32, 0));
        let p = (2, offsets);
        let mut table = [0u32; PROB];
        let mut out = [0; 3];
        for i in [0, 1, STEP - 1, STEP, ROWS - 1] {
            row(&data, &p, i, &mut out, &mut table);
            assert_eq!(&out, &data[4 + i * 3..4 + i * 3 + 3]);
        }
    }
    #[test]
    #[ignore]
    fn all_embedding_rows() {
        let file =
            std::fs::read(std::path::Path::new(env!("SARA_ASSETS")).join("../boot/model.sfm"))
                .unwrap();
        validate(&file).unwrap();
        let mut complete = unsafe { Box::<Decoder>::new_zeroed().assume_init() };
        let mut single = unsafe { Box::<Decoder>::new_zeroed().assume_init() };
        let mut values = 0;
        let mut peaks = 0;
        for (i, f) in FRAMES[..EMB_FRAMES].iter().enumerate() {
            assert_eq!((f.row, f.m, f.k), (i * ROWS, ROWS, D));
            assert!(complete.audit(&file, f));
            let s = f.stride();
            for r in 0..ROWS {
                let id = i * ROWS + r;
                let got = single.embedding_row(&file, id);
                assert!(core::ptr::eq(f, got));
                let coeff = &complete.codes[r * D..r * D + D];
                assert_eq!(&single.codes[..D], coeff, "code row {id}");
                assert_eq!(&single.lo[..s], &complete.lo[r * s..(r + 1) * s], "lo {id}");
                assert_eq!(&single.hi[..s], &complete.hi[r * s..(r + 1) * s], "hi {id}");
                for (j, chunk) in coeff.chunks(f.group()).enumerate() {
                    let factor = complete.scale(r * s + j);
                    let actual = single.scale(j);
                    assert_eq!(factor.to_bits(), actual.to_bits(), "scale {id}/{j}");
                    for (c, &v) in chunk.iter().enumerate() {
                        let expected = (i32::from(v) - 8) as f32 * factor;
                        let actual =
                            (i32::from(single.codes[j * f.group() + c]) - 8) as f32 * actual;
                        assert_eq!(actual.to_bits(), expected.to_bits(), "row {id}");
                    }
                    peaks += 1;
                    values += chunk.len();
                }
            }
        }
        assert_eq!(values, VOCAB * D);
        println!(
            "PASS {VOCAB} rows, {values} values, {peaks} scales, {} index bytes",
            core::mem::size_of_val(&EMB_SEEK.values)
        );
    }
}
