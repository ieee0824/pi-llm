//! Load MODEL.SFM on SDHC FAT32. Only the opt-in record build can write
//! a tagged log. All FAT, directory and model access is read-only.
//! Maintain a one-sector cache of FAT links and require both copies to agree.
use crate::{
    sd_extent::{self, BYTES, MAX},
    sfm::u32at,
    usb,
};
use core::ptr::{read_volatile, write_volatile};

type Result<T> = core::result::Result<T, &'static str>;
const HOST: usize = 0x2030_0000;
const EOC: u32 = 0x0fff_fff8;
#[cfg(feature = "record")]
#[path = "journal.rs"]
pub(crate) mod journal;

#[repr(C, align(4))]
struct Sector([u8; 512]);

extern "C" {
    fn hal_sd_start() -> i32;
    fn hal_sd_rca() -> u32;
    fn hal_sd_error() -> u32;
    fn hal_sd_command(cmd: u32, arg: u32, flags: u32) -> i32;
    fn hal_sd_interrupt(mask: u32) -> i32;
    fn hal_sd_end() -> i32;
    fn hal_sd_read(lba: u32, dst: *mut Sector) -> i32;
}

pub fn error() -> u32 {
    unsafe { hal_sd_error() }
}

fn read(lba: u32, dst: &mut Sector) -> Result<()> {
    usb::service();
    if unsafe { hal_sd_read(lba, dst) } == 0 {
        return Err("sector");
    }
    Ok(())
}

fn start(wide: bool) -> Result<()> {
    if unsafe { hal_sd_start() } == 0 {
        return Err("init");
    }
    if wide {
        // ACMD6 changes the card and the corresponding SDHCI bit changes
        // the host. Keep the existing board clock divider and voltage.
        unsafe {
            let rsp = (HOST + 16) as *const u32;
            if hal_sd_command(55, hal_sd_rca(), 0) == 0
                || read_volatile(rsp) & (1 << 5) == 0
                || hal_sd_command(6, 2, 0) == 0
                || read_volatile(rsp) & 0xfdff_e008 != 0
            {
                return Err("width");
            }
            let ctl = (HOST + 0x28) as *mut u32;
            write_volatile(ctl, read_volatile(ctl) | 2);
        }
    }
    Ok(())
}

fn multi(lba: u32, dst: &mut [u8]) -> Result<()> {
    // A bounded, verified run of 8 KiB clusters. Auto CMD12 at the end.
    assert!(!dst.is_empty() && dst.len() <= MAX * BYTES && dst.len() % BYTES == 0);
    assert_eq!(dst.as_ptr() as usize & 3, 0);
    let sectors = (dst.len() / 512) as u32;
    unsafe {
        write_volatile((HOST + 4) as *mut u32, (sectors << 16) | 512);
        if hal_sd_command(18, lba, (1 << 21) | 0x36) == 0 {
            return Err("cmd18");
        }
        let mut ptr = dst.as_mut_ptr().cast::<u32>();
        for _ in 0..sectors {
            if hal_sd_interrupt(32) == 0 {
                return Err("data");
            }
            for _ in 0..128 {
                ptr.write(read_volatile((HOST + 32) as *const u32));
                ptr = ptr.add(1);
            }
        }
        if hal_sd_interrupt(2) == 0 || hal_sd_end() == 0 {
            return Err("stop");
        }
    }
    Ok(())
}

fn le16(b: &[u8], n: usize) -> u32 {
    u32::from(u16::from_le_bytes([b[n], b[n + 1]]))
}

struct Fat {
    first: u32,
    fat: u32,
    length: u32,
    clusters: u32,
    root: u32,
    cached: u32,
    links: Sector,
}

impl Fat {
    fn open() -> Result<Self> {
        let mut sec = Sector([0; 512]);
        read(0, &mut sec)?;
        let b = &sec.0;
        let base = u32at(b, 454);
        let size = u32at(b, 458);
        if le16(b, 510) != 0xaa55
            || !matches!(b[450], 11 | 12)
            || base != 2048
            || !(1 << 20..=1 << 26).contains(&size)
        {
            return Err("mbr");
        }
        read(base, &mut sec)?;
        let b = &sec.0;
        let total = u32at(b, 32);
        let length = u32at(b, 36);
        let root = u32at(b, 44);
        let reserved = le16(b, 14);
        if le16(b, 510) != 0xaa55
            || le16(b, 11) != 512
            || b[13] != 16
            || reserved == 0
            || b[16] != 2
            || le16(b, 17) != 0
            || le16(b, 22) != 0
            || le16(b, 40) & 128 != 0
            || total > size
            || length == 0
            || length > size / 3
            || total <= reserved + 2 * length
        {
            return Err("bpb");
        }
        let fat = base + reserved;
        let first = fat + 2 * length;
        let clusters = (base + total - first) / 16;
        if clusters < 65525 || clusters + 2 > length * 128 {
            return Err("size");
        }
        Ok(Self {
            first,
            fat,
            length,
            clusters,
            root,
            cached: u32::MAX,
            links: sec,
        })
    }
    fn sector(&self, c: u32) -> Result<u32> {
        if c < 2 || c - 2 >= self.clusters {
            return Err("cluster");
        }
        Ok(self.first + (c - 2) * 16)
    }
    fn run(&mut self, c: u32, remaining: usize) -> Result<usize> {
        sd_extent::count(c, self.clusters, remaining, MAX, |p| self.next(p))
    }
    fn next(&mut self, c: u32) -> Result<u32> {
        self.sector(c)?;
        let offset = c / 128;
        if offset != self.cached {
            let mut other = Sector([0; 512]);
            read(self.fat + offset, &mut self.links)?;
            read(self.fat + self.length + offset, &mut other)?;
            if self.links.0 != other.0 {
                return Err("fat");
            }
            self.cached = offset;
        }
        Ok(u32at(&self.links.0, (c % 128) as usize * 4) & 0x0fff_ffff)
    }
    fn find(&mut self, name: &[u8; 11], size: usize) -> Result<u32> {
        let mut c = self.root;
        let mut sec = Sector([0; 512]);
        for _ in 0..32 {
            let start = self.sector(c)?;
            for j in 0..16 {
                read(start + j, &mut sec)?;
                for e in sec.0.as_chunks::<32>().0 {
                    if e[0] == 0 {
                        return Err("missing");
                    }
                    if e[11] & 0x1e != 0 || &e[..11] != name {
                        continue;
                    }
                    if e[11] & 1 != 0 && name != b"MODEL   SFM" {
                        return Err("readonly");
                    }
                    if u32at(e, 28) as usize != size {
                        return Err("length");
                    }
                    return Ok(le16(e, 26) | (le16(e, 20) << 16));
                }
            }
            c = self.next(c)?;
            if c >= EOC {
                break;
            }
        }
        Err("missing")
    }
}

pub fn load(file: &mut [u8], wide: bool, burst: bool) -> Result<()> {
    start(wide)?;
    let mut fs = Fat::open()?;
    let mut c = fs.find(b"MODEL   SFM", file.len())?;
    let mut sec = Sector([0; 512]);
    let mut pos = 0;
    while pos < file.len() {
        let lba = fs.sector(c)?;
        let remaining = file.len() - pos;
        if burst && remaining >= BYTES {
            // Preserve the original single-cluster narrow-bus fallback.
            let count = if wide { fs.run(c, remaining)? } else { 1 };
            let end = pos + count * BYTES;
            multi(lba, &mut file[pos..end])?;
            c += count as u32 - 1;
            pos = end;
        } else {
            let part = &mut file[pos..pos + remaining.min(BYTES)];
            for (i, chunk) in part.chunks_mut(512).enumerate() {
                read(lba + i as u32, &mut sec)?;
                chunk.copy_from_slice(&sec.0[..chunk.len()]);
            }
            pos += part.len();
        }
        usb::loaded(pos);
        c = fs.next(c)?;
    }
    if c < EOC {
        return Err("tail");
    }
    Ok(())
}

// Streaming source for RAM updates. The only file the host can reference
// is the fixed SD model. The cursor follows FAT links (including fragments)
// and reads only the requested clusters. No card writes are provided.
#[cfg(feature = "pitch")]
pub(super) struct Original {
    fs: Fat,
    cluster: u32,
    index: usize,
}

#[cfg(feature = "pitch")]
impl Original {
    pub(super) const SIZE: usize = 290_107_570;

    pub(super) fn open() -> Result<Self> {
        start(true)?;
        let mut fs = Fat::open()?;
        let cluster = fs.find(b"MODEL   SFM", Self::SIZE)?;
        Ok(Self {
            fs,
            cluster,
            index: 0,
        })
    }

    pub(super) fn read_at(&mut self, mut off: usize, mut dst: &mut [u8]) -> Result<()> {
        if off > Self::SIZE || dst.len() > Self::SIZE - off || off / BYTES < self.index {
            return Err("seed-range");
        }
        #[repr(C, align(4))]
        struct Block([u8; BYTES * MAX]);
        let mut scratch = Block([0; BYTES * MAX]);
        while !dst.is_empty() {
            while self.index < off / BYTES {
                self.cluster = self.fs.next(self.cluster)?;
                self.index += 1;
                if self.index % 128 == 0 {
                    usb::service();
                    if usb::cancelled() {
                        return Err("link");
                    }
                }
            }
            usb::service();
            if usb::cancelled() {
                return Err("link");
            }
            let lba = self.fs.sector(self.cluster)?;
            let skip = off % BYTES;
            let count = if skip == 0 && dst.len() >= BYTES {
                self.fs.run(self.cluster, dst.len())?
            } else {
                1
            };
            let span = count * BYTES;
            let n = dst.len().min(span - skip);
            let (out, rest) = dst.split_at_mut(n);
            if n == span && (out.as_ptr() as usize & 3) == 0 {
                multi(lba, out)?;
            } else {
                multi(lba, &mut scratch.0[..span])?;
                out.copy_from_slice(&scratch.0[skip..skip + n]);
            }
            // Leave the cursor on the last cluster actually consumed.
            // The next request may continue in the middle of that cluster.
            self.cluster += count as u32 - 1;
            self.index += count - 1;
            off += n;
            dst = rest;
        }
        Ok(())
    }
}
