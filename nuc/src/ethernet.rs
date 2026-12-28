//! Active connection over a single Ethernet link. The firmware needs SNP only;
//! TCP/IP, ARP and retransmission run in the guest. No IP forwarding or DHCP.
use crate::transport::{Deadline, Link};
use crate::Check;
use alloc::vec;
use core::{arch::x86_64::_rdtsc, net::Ipv4Addr, time::Duration};
use smoltcp::{
    iface::{Config, Interface, SocketHandle, SocketSet, SocketStorage},
    phy::{Device, DeviceCapabilities, Medium, RxToken, TxToken},
    socket::tcp::{Socket, SocketBuffer, State},
    time::Instant,
    wire::{EthernetAddress, IpCidr},
};
use uefi::proto::network::snp::{NetworkState, ReceiveFlags, SimpleNetwork};
use uefi::{boot, println, Status};

struct Nic {
    snp: boot::ScopedProtocol<SimpleNetwork>,
    rx: [u8; 2048],
    error: Option<&'static str>,
}

impl Nic {
    fn open() -> Check<Self> {
        let h = boot::get_handle_for_protocol::<SimpleNetwork>().map_err(|_| "no SNP")?;
        let snp = boot::open_protocol_exclusive::<SimpleNetwork>(h).map_err(|_| "SNP busy")?;
        let nic = Self {
            snp,
            rx: [0; 2048],
            error: None,
        };
        if nic.snp.mode().state == NetworkState::STOPPED {
            nic.snp.start().map_err(|_| "SNP start")?;
        }
        if nic.snp.mode().state == NetworkState::STARTED {
            nic.snp.initialize(0, 0).map_err(|_| "SNP init")?;
        }
        let m = nic.snp.mode();
        if m.state != NetworkState::INITIALIZED
            || m.hw_address_size != 6
            || m.media_header_size != 14
            || m.max_packet_size < 1500
        {
            return Err("SNP ethernet");
        }
        nic.snp
            .receive_filters(
                ReceiveFlags::UNICAST | ReceiveFlags::BROADCAST,
                ReceiveFlags::empty(),
                false,
                None,
            )
            .map_err(|_| "SNP receive filters")?;
        Ok(nic)
    }
}

impl Drop for Nic {
    fn drop(&mut self) {
        if self.snp.mode().state == NetworkState::INITIALIZED {
            let _ = self.snp.shutdown();
        }
        if self.snp.mode().state == NetworkState::STARTED {
            let _ = self.snp.stop();
        }
    }
}

struct Rx<'a>(&'a [u8]);
struct Tx<'a>(&'a SimpleNetwork, &'a mut Option<&'static str>);

impl RxToken for Rx<'_> {
    fn consume<R, F: FnOnce(&[u8]) -> R>(self, f: F) -> R {
        f(self.0)
    }
}

impl TxToken for Tx<'_> {
    fn consume<R, F: FnOnce(&mut [u8]) -> R>(self, len: usize, f: F) -> R {
        let mut frame = vec![0u8; len];
        let result = f(&mut frame);
        if self.1.is_none() {
            *self.1 = transmit(self.0, frame).err();
        }
        result
    }
}

fn transmit(snp: &SimpleNetwork, frame: alloc::vec::Vec<u8>) -> Check<()> {
    let deadline = Deadline::new(3)?;
    loop {
        deadline.check()?;
        match snp.transmit(0, &frame, None, None, None) {
            Ok(()) => break,
            Err(e) if e.status() == Status::NOT_READY => {
                boot::stall(Duration::from_micros(100));
            }
            Err(_) => return Err("SNP tx"),
        }
    }
    // SNP can keep reading the original buffer after Transmit returns. If
    // completion is lost we must not hand that address back to the allocator.
    let frame = core::mem::ManuallyDrop::new(frame);
    loop {
        deadline.check()?;
        if let Some(ptr) = snp
            .get_recycled_transmit_buffer_status()
            .map_err(|_| "SNP status")?
        {
            if core::ptr::eq(ptr.as_ptr(), frame.as_ptr()) {
                drop(core::mem::ManuallyDrop::into_inner(frame));
                return Ok(());
            }
        }
        boot::stall(Duration::from_micros(10));
    }
}

impl Device for Nic {
    type RxToken<'a> = Rx<'a>;
    type TxToken<'a> = Tx<'a>;
    fn receive(&mut self, _: Instant) -> Option<(Rx<'_>, Tx<'_>)> {
        match self.snp.receive(&mut self.rx, None, None, None, None) {
            Ok(n) => Some((Rx(&self.rx[..n]), Tx(&self.snp, &mut self.error))),
            Err(e) if e.status() == Status::NOT_READY => None,
            Err(_) => {
                self.error = Some("SNP rx");
                None
            }
        }
    }
    fn transmit(&mut self, _: Instant) -> Option<Tx<'_>> {
        Some(Tx(&self.snp, &mut self.error))
    }
    fn capabilities(&self) -> DeviceCapabilities {
        let mut c = DeviceCapabilities::default();
        c.medium = Medium::Ethernet;
        c.max_transmission_unit = 1514;
        c
    }
}

pub(crate) struct Lan<'a> {
    dev: Nic,
    iface: Interface,
    sockets: SocketSet<'a>,
    handle: SocketHandle,
    base: u64,
    ticks_per_ms: u64,
}
impl<'a> Lan<'a> {
    fn tcp(&mut self) -> &mut Socket<'a> {
        self.sockets.get_mut(self.handle)
    }

    fn pump(&mut self, deadline: &Deadline) -> Check<()> {
        deadline.check()?;
        // SAFETY: this x64 target provides the time-stamp counter. Only use
        // it to pace this TCP connection, not to measure inference speed.
        let ms = (unsafe { _rdtsc() }.wrapping_sub(self.base)) / self.ticks_per_ms;
        let t = Instant::from_millis(ms as i64);
        self.iface.poll_maintenance(t);
        self.iface
            .poll_ingress_single(t, &mut self.dev, &mut self.sockets);
        self.iface.poll_egress(t, &mut self.dev, &mut self.sockets);
        if let Some(e) = self.dev.error {
            return Err(e);
        }
        if !self.tcp().is_open() {
            return Err("TCP closed");
        }
        Ok(())
    }
}

impl Link for Lan<'_> {
    fn read(&mut self, buf: &mut [u8], deadline: &Deadline) -> Check<usize> {
        loop {
            self.pump(deadline)?;
            if self.tcp().can_recv() {
                return self.tcp().recv_slice(buf).map_err(|_| "TCP recv");
            }
            if !self.tcp().may_recv() {
                return Err("TCP EOF");
            }
            boot::stall(Duration::from_micros(if buf.len() > 512 {
                10
            } else {
                500
            }));
        }
    }

    fn send(&mut self, line: &str) -> Check<()> {
        let deadline = Deadline::new(15)?;
        for mut data in [line.as_bytes(), b"\n"] {
            while !data.is_empty() {
                let n = self.tcp().send_slice(data).map_err(|_| "TCP send")?;
                data = &data[n..];
                if !data.is_empty() {
                    self.pump(&deadline)?;
                }
            }
        }
        // Long CPU loops follow progress reports. Do not leave bytes queued.
        while self.tcp().send_queue() != 0 {
            self.pump(&deadline)?;
            boot::stall(Duration::from_micros(100));
        }
        Ok(())
    }
}

pub fn run(
    config: &str,
    ram: bool,
    mut session: impl FnMut(&mut Lan<'_>) -> Check<()>,
    stop: impl Fn() -> bool,
) -> Check<()> {
    let mut fields = config.split_ascii_whitespace();
    let mut field = || fields.next().ok_or("TCP config");
    let ip: Ipv4Addr = field()?.parse().map_err(|_| "local IPv4")?;
    let peer: Ipv4Addr = field()?.parse().map_err(|_| "peer IPv4")?;
    let port: u16 = field()?.parse().map_err(|_| "TCP port")?;
    if fields.next().is_some()
        || port == 0
        || ip == peer
        || ip.octets()[..3] != peer.octets()[..3]
        || [ip, peer]
            .iter()
            .any(|a| a.is_multicast() || a.is_loopback() || matches!(a.octets()[3], 0 | 255))
    {
        return Err("TCP /24");
    }
    let mut dev = Nic::open()?;
    let mac = EthernetAddress::from_bytes(&dev.snp.mode().current_address.0[..6]);
    println!("NUC SNP {mac} {ip} -> {peer}:{port}");
    // SAFETY: use the x64 guest TSC on the boot processor only.
    let base = unsafe { _rdtsc() };
    boot::stall(Duration::from_millis(20));
    let ticks_per_ms = (unsafe { _rdtsc() }.wrapping_sub(base) / 20).max(1);
    let mut cfg = Config::new(mac.into());
    cfg.random_seed = base;
    let mut iface = Interface::new(cfg, &mut dev, Instant::ZERO);
    iface.update_ip_addrs(|a| a.push(IpCidr::new(ip.into(), 24)).unwrap());
    let mut rx = vec![0u8; if ram { 256 << 10 } else { 8192 }];
    let mut tx = vec![0u8; 8192];
    let mut storage = [SocketStorage::EMPTY];
    let mut sockets = SocketSet::new(&mut storage[..]);
    let mut tcp = Socket::new(
        SocketBuffer::new(&mut rx[..]),
        SocketBuffer::new(&mut tx[..]),
    );
    tcp.set_ack_delay(None);
    tcp.set_nagle_enabled(false);
    let handle = sockets.add(tcp);
    let mut link = Lan {
        dev,
        iface,
        sockets,
        handle,
        base,
        ticks_per_ms,
    };
    let mut wait = Deadline::new(if ram { 1800 } else { 30 })?;
    let mut local = (base % 16384) as u16;
    loop {
        wait.check()?;
        link.sockets
            .get_mut::<Socket>(handle)
            .connect(link.iface.context(), (peer, port), 49152 + local)
            .map_err(|_| "TCP endpoint")?;
        let attempt = Deadline::new(30)?;
        let mut connected = false;
        let output = (|| {
            while link.tcp().state() != State::Established {
                link.pump(&attempt)?;
                boot::stall(Duration::from_millis(1));
            }
            connected = true;
            println!("NUC TCP connected");
            session(&mut link)
        })();
        link.tcp().close();
        let _ = link.pump(&Deadline::new(2)?);
        if stop() {
            return output;
        }
        if !ram || output.is_ok() || link.dev.error.is_some() {
            return output;
        }
        // A disconnected host can resume a RAM session without rebooting.
        // A never-available listener must not keep the guest here forever.
        if connected {
            println!("NUC RAM reconnect ({})", output.unwrap_err());
            wait = Deadline::new(1800)?;
        }
        link.tcp().abort();
        local = (local + 1) % 16384;
        boot::stall(Duration::from_secs(2));
    }
}
