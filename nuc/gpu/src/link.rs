//! Fixed inputs over the isolated cable. No lengths, commands, paths or
//! program text come from the peer. The QEMU path never reads any weights.
use super::{Fixture, Result};
use sha2::{Digest, Sha256};
use std::io::Read;

const FIXTURE: usize = 32840;
const DEV: &str = "9612f909184255e3659b67768c11c340984f7f4e89705d86afdf6dab38157a5c";
const RESERVE: &str = "ba3d0242d7c4dc483b7fcfb57bd7cd614858ca087587f5b3816f8b175d2a3c18";
const MODEL: &str = "b8d9a64357de5a2f39d398cad24d84077a937b0061f1f963c0cc0bde12af07b7";

fn receive(src: &mut impl Read, bytes: usize, digest: &str) -> Result<Vec<u8>> {
    let mut buf = vec![0; bytes];
    let mut hash = Sha256::new();
    for chunk in buf.chunks_mut(1 << 20) {
        src.read_exact(chunk).map_err(|e| format!("payload: {e}"))?;
        hash.update(chunk);
    }
    if format!("{:x}", hash.finalize()) != digest {
        return Err("unexpected data digest".into());
    }
    Ok(buf)
}

fn samples(src: &mut impl Read) -> Result<[Fixture; 2]> {
    let mut read = |sha: &str| Fixture::read(&receive(src, FIXTURE, sha)?);
    Ok([read(DEV)?, read(RESERVE)?])
}

#[cfg(target_os = "linux")]
fn intel() -> Result<()> {
    use std::path::Path;
    let card = Path::new("/sys/bus/pci/devices/0000:00:02.0");
    let render = Path::new("/sys/class/drm/renderD128/device");
    if std::fs::read_to_string(card.join("vendor")).as_deref().ok() != Some("0x8086\n")
        || std::fs::read_to_string(card.join("device")).as_deref().ok() != Some("0x9a78\n")
        || render.canonicalize().map_err(|e| e.to_string())?
            != card.canonicalize().map_err(|e| e.to_string())?
        || !card
            .join("driver")
            .canonicalize()
            .is_ok_and(|p| p.ends_with("i915"))
        || !Path::new("/dev/dri/renderD128").exists()
    {
        return Err("expected Intel 8086:9a78 on i915 renderD128".into());
    }
    println!("PCI 0000:00:02.0 8086:9a78 i915 renderD128");
    Ok(())
}

#[cfg(target_os = "linux")]
pub fn run() -> Result<()> {
    use std::{
        io::Write,
        net::{SocketAddr, TcpStream},
        os::fd::AsRawFd,
        time::{Duration, Instant},
    };
    let vm = std::fs::read_to_string("/sys/class/dmi/id/product_name")
        .is_ok_and(|s| s.trim() == "PILLM-VM");
    let addr = SocketAddr::from(([10, 0, 2, 100], 24042));
    let t = Instant::now();
    let mut stream = loop {
        match TcpStream::connect_timeout(&addr, Duration::from_secs(3)) {
            Ok(x) => break x,
            Err(_) if !vm && t.elapsed().as_secs() < 900 => {
                std::thread::sleep(Duration::from_secs(2))
            }
            Err(e) => return Err(format!("connect: {e}")),
        }
    };
    stream
        .set_read_timeout(Some(Duration::from_secs(45)))
        .map_err(|e| e.to_string())?;
    stream
        .set_write_timeout(Some(Duration::from_secs(20)))
        .map_err(|e| e.to_string())?;
    let hello = if vm { "PILLM-GPU/1 VM" } else { "PILLM-GPU/2 NUC" };
    writeln!(&mut stream, "{hello}").map_err(|e| e.to_string())?;
    if !vm {
        // Single-purpose process: keep stdout and driver diagnostics on the
        // same connection for this process's lifetime. No shell or stdin.
        unsafe extern "C" {
            fn dup2(old: i32, new: i32) -> i32;
        }
        for fd in [1, 2] {
            // SAFETY: stream is a live, owned socket that remains open.
            if unsafe { dup2(stream.as_raw_fd(), fd) } != fd {
                return Err("log redirection".into());
            }
        }
    }
    let [dev, reserve] = samples(&mut stream)?;
    if dev.task != 1 || reserve.task != 8 {
        return Err("wrong sample order".into());
    }
    writeln!(&mut stream, "FIXTURES_OK bytes={}", 2 * FIXTURE).map_err(|e| e.to_string())?;
    if vm {
        println!("PILLM VM received {} bytes", 2 * FIXTURE);
        let count = pillm_nuc::panel::check_host_pool()?;
        if count != 96 {
            return Err("short pool test".into());
        }
        println!("PILLM VM POOL_OK jobs={count}");
        return Ok(());
    }
    intel()?;
    let gpu = super::Compute::new()?;
    super::probe(&gpu)?;
    std::io::stdout().flush().map_err(|e| e.to_string())?;
    let len = pillm_nuc::model::Format::QW41Coder3.size();
    writeln!(&mut stream, "SEND_MODEL bytes={len}").map_err(|e| e.to_string())?;
    let model = receive(&mut stream, len, MODEL)?;
    println!("MODEL_OK bytes={len} sha256={MODEL}");
    super::bench::hardware(&gpu, model, [dev, reserve])?;
    println!("LAB_OK");
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn no_peer_control_over_framing() {
        let data = b"abcNEXT";
        let sha = format!("{:x}", Sha256::digest(b"abc"));
        let mut source = data.as_slice();
        assert_eq!(receive(&mut source, 3, &sha).unwrap(), b"abc");
        assert_eq!(source, b"NEXT");
        assert!(receive(&mut source, 3, &sha).is_err());
        assert!(receive(&mut source, 3, MODEL).is_err());
        assert!(samples(&mut [0u8; FIXTURE].as_slice()).is_err());
        assert!(samples(&mut [].as_slice()).is_err());
    }
}
