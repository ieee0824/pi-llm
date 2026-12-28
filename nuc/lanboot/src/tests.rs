extern crate std;
use super::*;
use ed25519_dalek::{Signer, SigningKey};
use std::vec;

const NONCE: [u8; 32] = [2; 32];

fn test_application() -> std::vec::Vec<u8> {
    let mut buf = vec![0; MIN];
    buf[..2].copy_from_slice(b"MZ");
    buf[60..64].copy_from_slice(&128u32.to_le_bytes());
    buf[128..134].copy_from_slice(b"PE\0\0\x64\x86");
    buf[152..154].copy_from_slice(&[11, 2]);
    buf[220..222].copy_from_slice(&[10, 0]);
    let marker = b"READY pillm-nuc/1\0NUC RAM waiting for model";
    buf[512..512 + marker.len()].copy_from_slice(marker);
    buf
}

fn signed(data: &[u8]) -> ([u8; 32], [u8; HEADER]) {
    let key = SigningKey::from_bytes(&[1; 32]);
    let mut header = [0; HEADER];
    header[..4].copy_from_slice(&(data.len() as u32).to_le_bytes());
    header[4..36].copy_from_slice(&Sha256::digest(data));
    let s = key.sign(&message(&NONCE, &header));
    header[36..].copy_from_slice(&s.to_bytes());
    (key.verifying_key().to_bytes(), header)
}

#[test]
fn valid_and_damaged_images() {
    let mut data = test_application();
    let (key, h) = signed(&data);
    let verified = || Manifest::verify(&key, &NONCE, &h).unwrap();
    assert_eq!(verified().size(), MIN);
    assert_eq!(verified().check(&data).unwrap()[..], h[4..36]);
    assert_eq!(verified().check(&data[1..]), Err("digest"));
    data[MIN - 1] ^= 1;
    assert_eq!(verified().check(&data), Err("digest"));
}

#[test]
fn rejects_wrong_key_replay_and_empty_nonce() {
    let (key, h) = signed(&test_application());
    let other = SigningKey::from_bytes(&[42; 32]).verifying_key().to_bytes();
    assert_eq!(
        Manifest::verify(&other, &NONCE, &h).err(),
        Some("signature")
    );
    assert_eq!(
        Manifest::verify(&key, &[5; 32], &h).err(),
        Some("signature")
    );
    assert_eq!(Manifest::verify(&key, &[0; 32], &h).err(), Some("nonce"));
}

#[test]
fn authenticates_every_field_before_allocating() {
    let (key, h) = signed(&test_application());
    for i in [0, 4, 35, 36, HEADER - 1] {
        let mut altered = h;
        altered[i] ^= 1;
        assert_eq!(
            Manifest::verify(&key, &NONCE, &altered).err(),
            Some("signature")
        );
    }
    for size in [0, MIN - 1, MAX + 1, u32::MAX as usize] {
        let mut altered = h;
        altered[..4].copy_from_slice(&(size as u32).to_le_bytes());
        assert_eq!(Manifest::verify(&key, &NONCE, &altered).err(), Some("size"));
    }
}

#[test]
fn checks_machine_subsystem_and_markers_even_if_signed() {
    let data = test_application();
    for i in [0, 60, 63, 128, 132, 152, 220, 512, 534] {
        let mut bad = data.clone();
        bad[i] ^= 1;
        let (key, h) = signed(&bad);
        assert_eq!(
            Manifest::verify(&key, &NONCE, &h).unwrap().check(&bad),
            Err("application")
        );
    }
    assert!(!application(&data[..1]));
}
