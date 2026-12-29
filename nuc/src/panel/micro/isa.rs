//! BSP capabilities only. The suffix lists the registers in wire order
//! (a = EAX, b = EBX, c = ECX, d = EDX). Unavailable fields are zero.
//! Omit 01.EBX and 06.EDX, which can identify the logical processor.
use alloc::{format, string::String};
use core::arch::x86_64::__cpuid_count;

pub(crate) fn report() -> String {
    let max = __cpuid_count(0, 0).eax;
    let read = |leaf, subleaf| {
        if leaf > max {
            return [0; 4];
        }
        let r = __cpuid_count(leaf, subleaf);
        [r.eax, r.ebx, r.ecx, r.edx]
    };
    let [a1, _, c1, d1] = read(1, 0);
    let [a6, _, c6, _] = read(6, 0);
    let [a7, b7, c7, d7] = read(7, 0);
    let [a71, _, _, d71] = if a7 >= 1 { read(7, 1) } else { [0; 4] };
    let [aa, ba, _, da] = read(0xa, 0);
    // Supported XCR0 bits and XSAVE features, not the active XCR0 value.
    let ([ad, _, _, dd], [ad1, _, _, _]) = if c1 & (1 << 26) != 0 {
        (read(0xd, 0), read(0xd, 1))
    } else {
        ([0; 4], [0; 4])
    };
    format!(
        "ISA max={max:08x} 01.acd={a1:08x},{c1:08x},{d1:08x} 06.ac={a6:08x},{c6:08x} \
         07.0.abcd={a7:08x},{b7:08x},{c7:08x},{d7:08x} 07.1.ad={a71:08x},{d71:08x} \
         0a.abd={aa:08x},{ba:08x},{da:08x} 0d.0.ad={ad:08x},{dd:08x} 0d.1.a={ad1:08x}"
    )
}
