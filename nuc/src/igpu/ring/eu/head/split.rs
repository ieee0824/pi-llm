//! One reduction dimension per lane: a row is never split between devices.
//! A plan can only shorten the fixed X extent of the one trusted walker.
//! The first workgroup, code, descriptors and address ranges stay fixed.
use super::*;

const GROUPS: [u32; 6] = [1187, 1024, 896, 768, 640, 512];
const _: () = assert!(GROUPS[0] as usize * 128 == ROWS);

#[derive(Clone, Copy, Default, Debug, PartialEq, Eq)]
pub(in crate::igpu) struct Division(usize);

impl Division {
    pub(in crate::igpu) fn parse(s: &str) -> Option<Self> {
        let index = match s {
            "" | "1187" => 0,
            "1024" => 1,
            "896" => 2,
            "768" => 3,
            "640" => 4,
            "512" => 5,
            _ => return None,
        };
        Some(Self(index))
    }
    pub(in crate::igpu) fn rows(self) -> usize {
        GROUPS[self.0] as usize * 128
    }
    pub(in crate::igpu) fn bit(self) -> u8 {
        1 << self.0
    }

    pub(in crate::igpu) fn install(self, previous: Self, im: &mut Image) -> Result<()> {
        if !im.full || im.sharing.name() != "ratedouterx" || im.tail != 0x2240 {
            return Err("four-image");
        }
        let ring = &mut im.words[COMMANDS * PAGE_WORDS..][..im.tail as usize / 4];
        let mut offsets = ring.iter().enumerate().filter(|&(_, v)| *v == 0x7105_000d);
        let Some((i, _)) = offsets.next() else {
            return Err("four-walker");
        };
        if offsets.next().is_some()
            || ring.get(i + 1..i + 15)
                != Some(&[
                    0,
                    0,
                    0,
                    0x4000_0001,
                    0,
                    0,
                    GROUPS[previous.0],
                    0,
                    0,
                    1,
                    0,
                    1,
                    65535,
                    65535,
                ])
        {
            return Err("four-grid");
        }
        ring[i + 7] = GROUPS[self.0];
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn only_the_walker_extent_can_change_and_the_tail_stays_aligned() {
        let control = 0x30100000;
        let devices: Vec<_> = (0..CHUNKS)
            .map(|k| 0x40_0000_0000 + ((k as u64) << 22))
            .collect();
        let map = Layout::placed(control, &devices).unwrap();
        let mut image = Image::new(Window(STRIP), control).unwrap();
        let full = Division::default();
        assert!(full.install(full, &mut image).is_err());
        image.sharing = share::Mode::named("ratedouterx").unwrap();
        image.session_limit(336).unwrap();
        image.enable_head(&map).unwrap();
        let original = image.words.clone();
        let mut prev = full;
        let mut seen = 0;
        for n in GROUPS {
            let mode = Division::parse(&n.to_string()).unwrap();
            assert_eq!(mode.rows(), 128 * n as usize);
            assert_eq!((ROWS - mode.rows()) % 128, 0);
            assert_eq!(seen & mode.bit(), 0);
            seen |= mode.bit();
            mode.install(prev, &mut image).unwrap();
            let changes: Vec<_> = original
                .iter()
                .zip(&image.words)
                .filter(|(x, y)| x != y)
                .collect();
            if mode != full {
                assert_eq!(changes, vec![(&1187, &n)]);
                assert!(full.install(full, &mut image).is_err());
            } else {
                assert!(changes.is_empty());
            }
            prev = mode;
        }
        full.install(prev, &mut image).unwrap();
        assert_eq!(image.words, original);
        for bad in ["0", "128", "0600", "+768", "768 ", "512 640", "1188"] {
            assert!(Division::parse(bad).is_none());
        }
    }
}
