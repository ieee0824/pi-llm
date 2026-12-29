//! A single authenticated cold reset, separate from the launcher's signing
//! domain. No general runtime-service selector, boot variable or payload.
use ed25519_dalek::{Signature, VerifyingKey};

const DOMAIN: &[u8] = b"pi-llm/uefi/cold-reset/2\0";

/// The BSP reaches stage 9 only after all score, mapping, display and
/// power-state checks passed. A completed lab may be at its submit limit.
pub(crate) fn idle(
    count: u8,
    limit: u8,
    stage: u8,
    held: u8,
    saved: bool,
    initial: bool,
    parked: bool,
) -> bool {
    if parked || count > limit {
        return false;
    }
    if count == 0 {
        stage == 0 && held == 0 && !saved && !initial
    } else {
        stage == 9 && Some(held) == count.checked_add(3) && saved && initial
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Boot {
    pub current: u16,
    pub first: u16,
    pub next: Option<u16>,
}
impl Boot {
    pub fn read(current: &[u8], order: &[u8], next: Option<&[u8]>) -> Option<Self> {
        if order.len() < 2 || order.len() % 2 != 0 {
            return None;
        }
        let number = |b: &[u8]| Some(u16::from_le_bytes(b.try_into().ok()?));
        Some(Self {
            current: number(current)?,
            first: number(&order[..2])?,
            next: match next {
                None => None,
                Some(b) => Some(number(b)?),
            },
        })
    }
    // BootOrder is a list of candidates. A later entry is allowed only
    // when the caller explicitly supplies both observed option numbers.
    pub fn accepts(self, id: u8, command: &str) -> bool {
        if self.next.is_some() {
            return false;
        }
        if self.current == self.first {
            command == alloc::format!("RESTART COLD {id}")
        } else {
            command
                == alloc::format!(
                    "RESTART COLD {id} OBSERVED {:04x}/{:04x}",
                    self.current,
                    self.first
                )
        }
    }
}

pub struct Challenge {
    id: u8,
    boot: Boot,
    nonce: [u8; 32],
}

/// Only a successfully checked one-use request can create this value.
#[must_use]
pub struct Permit(());

impl Challenge {
    pub fn new(id: u8, boot: Boot, nonce: [u8; 32], command: &str) -> Option<Self> {
        (boot.accepts(id, command) && nonce != [0; 32]).then_some(Self { id, boot, nonce })
    }

    fn message(&self) -> [u8; DOMAIN.len() + 37] {
        let mut m = [0; DOMAIN.len() + 37];
        m[..DOMAIN.len()].copy_from_slice(DOMAIN);
        m[DOMAIN.len()..DOMAIN.len() + 32].copy_from_slice(&self.nonce);
        m[DOMAIN.len() + 32] = self.id;
        m[DOMAIN.len() + 33..DOMAIN.len() + 35].copy_from_slice(&self.boot.current.to_le_bytes());
        m[DOMAIN.len() + 35..].copy_from_slice(&self.boot.first.to_le_bytes());
        m
    }

    pub fn verify(self, key: &[u8; 32], signature: &[u8; 64], still: (u8, Boot)) -> Option<Permit> {
        if (self.id, self.boot) != still {
            return None;
        }
        let k = VerifyingKey::from_bytes(key).ok()?;
        k.verify_strict(&self.message(), &Signature::from_bytes(signature))
            .ok()?;
        Some(Permit(()))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use ed25519_dalek::{Signer, SigningKey};

    const BOOT: Boot = Boot {
        current: 0x102,
        first: 0x102,
        next: None,
    };

    #[test]
    fn only_clean_ram_or_completed_lab() {
        for n in 0..=25u8 {
            for stage in 0..=10 {
                for held in 0..=28 {
                    for bits in 0..8 {
                        let ok = idle(
                            n,
                            24,
                            stage,
                            held,
                            bits & 1 != 0,
                            bits & 2 != 0,
                            bits & 4 != 0,
                        );
                        assert_eq!(
                            ok,
                            (n, stage, held, bits) == (0, 0, 0, 0)
                                || (n >= 1 && n <= 24 && (stage, held, bits) == (9, n + 3, 3))
                        );
                    }
                }
            }
        }
    }

    #[test]
    fn read_only_boot_policy_is_fail_closed() {
        let current = &[2, 1];
        let order = &[2, 1, 0, 0];
        assert_eq!(Boot::read(current, order, None), Some(BOOT));
        for bad in [&[][..], &[0], &[1, 2, 3]] {
            assert!(Boot::read(bad, order, None).is_none());
            assert!(Boot::read(current, bad, None).is_none());
            assert!(Boot::read(current, order, Some(bad)).is_none());
        }
        for b in [
            Boot::read(current, &[1, 0, 2, 1], None).unwrap(),
            Boot::read(current, order, Some(&[1, 0])).unwrap(),
            Boot::read(current, order, Some(current)).unwrap(),
        ] {
            assert!(Challenge::new(1, b, [1; 32], "RESTART COLD 1").is_none());
        }
        assert!(Challenge::new(0, BOOT, [0; 32], "RESTART COLD 0").is_none());
    }

    #[test]
    fn observed_auto_boot_binds_both_numbers_and_no_boot_next() {
        let b = Boot {
            current: 5,
            first: 4,
            next: None,
        };
        let cmd = "RESTART COLD 1 OBSERVED 0005/0004";
        for s in [
            "RESTART COLD 1",
            "RESTART COLD 1 OBSERVED 0004/0005",
            "RESTART COLD 1 OBSERVED 0005/0006",
            "RESTART COLD 1 OBSERVED 5/4",
            "RESTART COLD 2 OBSERVED 0005/0004",
        ] {
            assert!(!b.accepts(1, s));
        }
        assert!(!BOOT.accepts(1, "RESTART COLD 1 OBSERVED 0102/0102"));
        assert!(!Boot { next: Some(5), ..b }.accepts(1, cmd));
        let signer = SigningKey::from_bytes(&[2; 32]);
        let key = signer.verifying_key().to_bytes();
        let challenge = || Challenge::new(1, b, [1; 32], cmd).unwrap();
        let sig = signer.sign(&challenge().message()).to_bytes();
        assert!(challenge().verify(&key, &sig, (1, b)).is_some());
        let changed = Boot { first: 6, ..b };
        assert!(challenge().verify(&key, &sig, (1, changed)).is_none());
        let other =
            Challenge::new(1, changed, [1; 32], "RESTART COLD 1 OBSERVED 0005/0006").unwrap();
        assert!(other.verify(&key, &sig, (1, changed)).is_none());
    }

    #[test]
    fn valid_signature_is_single_action_single_nonce_single_session() {
        let signer = SigningKey::from_bytes(&[3; 32]);
        let key = signer.verifying_key().to_bytes();
        let nonce = [7; 32];
        let make = || Challenge::new(24, BOOT, nonce, "RESTART COLD 24").unwrap();
        let sig = signer.sign(&make().message()).to_bytes();
        assert!(make().verify(&key, &sig, (24, BOOT)).is_some());
        assert!(make().verify(&key, &sig, (23, BOOT)).is_none());
        assert!(make()
            .verify(
                &key,
                &sig,
                (
                    24,
                    Boot {
                        next: Some(3),
                        ..BOOT
                    }
                )
            )
            .is_none());
        let other = SigningKey::from_bytes(&[4; 32]).verifying_key().to_bytes();
        assert!(make().verify(&other, &sig, (24, BOOT)).is_none());
        for (id, b, n) in [
            (0, BOOT, nonce),
            (24, BOOT, [9; 32]),
            (
                24,
                Boot {
                    current: 3,
                    first: 3,
                    next: None,
                },
                nonce,
            ),
        ] {
            assert!(
                Challenge::new(id, b, n, &alloc::format!("RESTART COLD {id}"))
                    .unwrap()
                    .verify(&key, &sig, (id, b))
                    .is_none()
            );
        }
        let invalid = signer.sign(b"pi-llm/uefi/lanboot/1\0").to_bytes();
        assert!(make().verify(&key, &invalid, (24, BOOT)).is_none());
        assert!(make().verify(&key, &[0; 64], (24, BOOT)).is_none());
    }
}
