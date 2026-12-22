//! Twenty preallocated clusters in SARAQPU.LOG. One record per cluster.
//! Verify every byte of each unused sector before the run and immediately
//! before the single-sector write. Publish the header last, never rewrite.
use super::{read, u32at, Fat, Result, Sector, EOC};
use crate::{sfm::crc32, MODEL_CRC};
use core::fmt::{self, Write};

pub const SLOTS: usize = 20;
const SIZE: usize = 8192;
const HEADER: usize = 24;
const ARM: &[u8; 8] = b"SQARM001";
const DONE: &[u8; 8] = b"SQDONE01";
const FAIL: &[u8; 8] = b"SQFAIL01";

extern "C" {
    fn hal_log_sector(lba: u32, data: *const Sector) -> i32;
}

fn blank(b: &[u8], sector: usize) -> bool {
    b.len() == 512
        && &b[..8] == ARM
        && u32at(b, 8) == sector as u32
        && u32at(b, 12) == MODEL_CRC
        && b[16..].iter().all(|&v| v == 0)
}

pub struct Record {
    bytes: [u8; SIZE],
    n: usize,
}

impl Record {
    pub fn new() -> Self {
        Self {
            bytes: [0; SIZE],
            n: HEADER,
        }
    }
    pub fn byte(&mut self, b: u8) {
        if self.n < SIZE {
            self.bytes[self.n] = b;
        }
        self.n += 1;
    }
    fn finish(&mut self, index: usize, good: bool) -> Result<()> {
        if self.n <= HEADER || self.n > SIZE {
            return Err("record-size");
        }
        let b = &mut self.bytes;
        b[..8].copy_from_slice(if good { DONE } else { FAIL });
        b[8..12].copy_from_slice(&(index as u32).to_le_bytes());
        b[12..16].copy_from_slice(&MODEL_CRC.to_le_bytes());
        b[16..20].copy_from_slice(&((self.n - HEADER) as u32).to_le_bytes());
        let sum = crc32(crc32(0, &b[..20]), &b[HEADER..]);
        b[20..24].copy_from_slice(&sum.to_le_bytes());
        Ok(())
    }
    fn state(&self, index: usize) -> Result<bool> {
        let b = &self.bytes;
        if b.chunks_exact(512)
            .enumerate()
            .all(|(s, p)| blank(p, index * 16 + s))
        {
            return Ok(false);
        }
        let len = u32at(b, 16) as usize;
        if &b[..8] != DONE
            || u32at(b, 8) != index as u32
            || u32at(b, 12) != MODEL_CRC
            || !(1..=SIZE - HEADER).contains(&len)
            || u32at(b, 20) != crc32(crc32(0, &b[..20]), &b[HEADER..])
            || b[HEADER + len..].iter().any(|&v| v != 0)
        {
            return Err("record-invalid");
        }
        Ok(true)
    }
}

impl Write for Record {
    fn write_str(&mut self, s: &str) -> fmt::Result {
        for b in s.bytes() {
            self.byte(b)
        }
        Ok(())
    }
}

pub struct Journal {
    lba: [u32; SLOTS],
    pub next: usize,
}

impl Journal {
    pub fn open() -> Result<Self> {
        let mut fs = Fat::open()?;
        let mut c = fs.find(b"SARAQPU LOG", SLOTS * SIZE)?;
        let mut log = Self {
            lba: [0; SLOTS],
            next: 0,
        };
        let mut sector = Sector([0; 512]);
        let mut data = Record::new();
        for i in 0..SLOTS {
            let start = fs.sector(c)?;
            if c == fs.root || log.lba[..i].contains(&start) {
                return Err("record-chain");
            }
            log.lba[i] = start;
            c = fs.next(c)?;
            for (j, part) in data.bytes.chunks_exact_mut(512).enumerate() {
                read(start + j as u32, &mut sector)?;
                part.copy_from_slice(&sector.0);
            }
            if data.state(i)? {
                if i != log.next {
                    return Err("record-gap");
                }
                log.next += 1;
            }
        }
        if c < EOC {
            return Err("record-tail");
        }
        Ok(log)
    }
    pub fn commit(&mut self, data: &mut Record, good: bool) -> Result<()> {
        if self.next >= SLOTS {
            return Err("record-full");
        }
        data.finish(self.next, good)?;
        let mut scratch = Sector([0; 512]);
        for (j, part) in data.bytes.chunks_exact(512).enumerate().rev() {
            let lba = self.lba[self.next] + j as u32;
            read(lba, &mut scratch)?;
            if !blank(&scratch.0, self.next * 16 + j) {
                return Err("record-used");
            }
            scratch.0.copy_from_slice(part);
            if unsafe { hal_log_sector(lba, &scratch) } == 0 {
                return Err("record-write");
            }
            read(lba, &mut scratch)?;
            if scratch.0 != part {
                return Err("record-readback");
            }
        }
        self.next += 1;
        Ok(())
    }
}
