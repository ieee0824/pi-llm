//! Per-request challenge for the LAN loader and opt-in cold reset.
use crate::Check;
use uefi::{boot, proto::rng::Rng};

pub fn nonce() -> Check<[u8; 32]> {
    let mut n = [0u8; 32];
    if let Ok(h) = boot::get_handle_for_protocol::<Rng>() {
        if let Ok(mut rng) = boot::open_protocol_exclusive::<Rng>(h) {
            if rng.get_rng(None, &mut n).is_ok() && n != [0; 32] {
                return Ok(n);
            }
        }
    }
    // Some firmware omits EFI_RNG_PROTOCOL on the same x64 hardware.
    // Never substitute a counter, an IP address or the time as the nonce.
    use core::arch::x86_64::{__cpuid, _rdrand64_step};
    if __cpuid(1).ecx & (1 << 30) == 0 {
        return Err("no RNG");
    }
    for slot in n.chunks_exact_mut(8) {
        let mut value = 0u64;
        // SAFETY: CPUID above checked hardware RDRAND support.
        if !(0..10).any(|_| unsafe { _rdrand64_step(&mut value) == 1 }) {
            return Err("RDRAND");
        }
        slot.copy_from_slice(&value.to_le_bytes());
    }
    if n == [0; 32] {
        return Err("no nonce");
    }
    Ok(n)
}
