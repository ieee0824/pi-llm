const fn make_crc_table() -> [u32; 256] {
    let mut table = [0; 256];
    let mut i = 0;
    while i < 256 {
        let mut x = i as u32;
        let mut j = 0;
        while j < 8 {
            x = (x >> 1) ^ if x & 1 != 0 { 0xedb8_8320 } else { 0 };
            j += 1;
        }
        table[i] = x;
        i += 1;
    }
    table
}
static CRC: [u32; 256] = make_crc_table();

#[cfg(any(not(feature = "dev-fast"), feature = "verify-arm", test))]
pub(crate) fn crc_byte(seed: u32, b: &[u8]) -> u32 {
    let mut x = !seed;
    for &v in b {
        x = CRC[((x as u8) ^ v) as usize] ^ (x >> 8);
    }
    !x
}

#[cfg(not(feature = "dev-fast"))]
pub(crate) use crc_byte as crc32;

// Keep the original CRC and chaining convention. For each aligned word,
// the tables account for 0, 1, 2 or 3 zero bytes after the indexed byte.
#[cfg(feature = "dev-fast")]
const fn shifted_crc(mut t: [u32; 256]) -> [u32; 256] {
    let base = make_crc_table();
    let mut i = 0;
    while i < 256 {
        t[i] = base[t[i] as u8 as usize] ^ (t[i] >> 8);
        i += 1;
    }
    t
}
#[cfg(feature = "dev-fast")]
#[inline(always)]
fn crc_words(mut x: u32, words: &[u32]) -> u32 {
    const T1: [u32; 256] = shifted_crc(make_crc_table());
    const T2: [u32; 256] = shifted_crc(T1);
    const T3: [u32; 256] = shifted_crc(T2);
    #[cfg(feature = "verify-8")]
    let words = {
        const T4: [u32; 256] = shifted_crc(T3);
        const T5: [u32; 256] = shifted_crc(T4);
        const T6: [u32; 256] = shifted_crc(T5);
        const T7: [u32; 256] = shifted_crc(T6);
        let (pairs, rest) = words.as_chunks::<2>();
        for &[a, b] in pairs {
            let v = x ^ u32::from_le(a);
            let w = u32::from_le(b);
            x = T7[v as u8 as usize]
                ^ T6[(v >> 8) as u8 as usize]
                ^ T5[(v >> 16) as u8 as usize]
                ^ T4[(v >> 24) as usize]
                ^ T3[w as u8 as usize]
                ^ T2[(w >> 8) as u8 as usize]
                ^ T1[(w >> 16) as u8 as usize]
                ^ CRC[(w >> 24) as usize];
        }
        rest
    };
    for &word in words {
        let v = x ^ u32::from_le(word);
        x = T3[v as u8 as usize]
            ^ T2[(v >> 8) as u8 as usize]
            ^ T1[(v >> 16) as u8 as usize]
            ^ CRC[(v >> 24) as usize];
    }
    x
}

#[cfg(all(feature = "verify-arm", target_os = "none"))]
fn crc_lines(state: u32, words: &[u32]) -> u32 {
    extern "C" {
        fn sara_crc_lines(state: u32, data: *const u32, n: usize, tables: *const u32) -> u32;
    }
    const T0: [u32; 256] = make_crc_table();
    const T1: [u32; 256] = shifted_crc(T0);
    const T2: [u32; 256] = shifted_crc(T1);
    static TABLES: [[u32; 256]; 4] = [T0, T1, T2, shifted_crc(T2)];
    assert!(!words.is_empty() && words.len().is_multiple_of(8));
    // rans.S handles little-endian, aligned blocks only. Both tables
    // and input stay borrowed for this synchronous call.
    unsafe { sara_crc_lines(state, words.as_ptr(), words.len(), TABLES.as_ptr().cast()) }
}

#[cfg(feature = "verify-arm")]
pub fn check_crc_lines() -> bool {
    // Also exercise real ARM code in the QEMU audit. Include lengths
    // around the first prefetch, multiple lines and unaligned splits.
    let data: [u8; 1093] = core::array::from_fn(|i| ((i * 71) ^ (i >> 2) ^ (i >> 7)) as u8);
    for start in 0..8 {
        for n in [
            0, 1, 3, 4, 31, 32, 127, 128, 159, 160, 161, 163, 191, 192, 193, 256, 511, 1024, 1085,
        ] {
            let s = &data[start..start + n];
            let seed = 0x9187_0203 ^ (n as u32);
            let reference = crc_byte(seed, s);
            let mid = n / 3;
            if reference != crc32(seed, s) || reference != crc32(crc32(seed, &s[..mid]), &s[mid..])
            {
                return false;
            }
        }
    }
    true
}

#[cfg(feature = "dev-fast")]
pub(crate) fn crc32(seed: u32, b: &[u8]) -> u32 {
    // Every bit pattern is a valid u32. align_to avoids unaligned ARM loads.
    let (head, words, tail) = unsafe { b.align_to::<u32>() };
    let mut x = !seed;
    for &v in head {
        x = CRC[((x as u8) ^ v) as usize] ^ (x >> 8);
    }
    #[cfg(feature = "verify-pld")]
    let words = {
        // One hint per 32 bytes. Do not address past this slice, including
        // at boundaries between the two mapped RAM banks.
        let len = words.len().saturating_sub(32) / 8 * 8;
        let (lines, rest) = words.split_at(len);
        #[cfg(all(feature = "verify-arm", target_os = "none"))]
        if !lines.is_empty() {
            x = crc_lines(x, lines);
        }
        #[cfg(not(all(feature = "verify-arm", target_os = "none")))]
        for line in lines.as_chunks::<8>().0 {
            #[cfg(target_arch = "arm")]
            unsafe {
                core::arch::asm!("pld [{p}, #128]", p=in(reg) line.as_ptr(),
                                 options(readonly, nostack, preserves_flags));
            }
            x = crc_words(x, line);
        }
        rest
    };
    x = crc_words(x, words);
    for &v in tail {
        x = CRC[((x as u8) ^ v) as usize] ^ (x >> 8);
    }
    !x
}
