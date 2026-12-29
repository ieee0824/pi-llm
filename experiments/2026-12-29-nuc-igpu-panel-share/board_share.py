"""Bounded NUC native-share run. Only a checked sequence may continue."""
import hashlib
from pathlib import Path
import re
import struct
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-29-nuc-igpu-weight-stream"))
import stream
from stream import session, check, records

# First visit in this order, then reverse it, including both controls.
PANELS = {
    "base": "1,1,1,1",
    "rated": "1,1,1,1",
    "ratedcompact": "1,1,1,1",
    "ratedpair": "2,2,2,2",
    "ratedboth": "2,2,2,2",
    "ratedboth112": "2,2,2,2",
    "ratedjoin": "1,1,1,1",
    "ratedjoinx": "1,1,1,1",
    "ratedouter": "4,1,1,4",
    "ratedouterx": "4,1,1,4",
    "ratedinner": "1,4,4,1",
    "ratedinnerx": "1,4,4,1",
}
ORDER = tuple(PANELS) + tuple(reversed(PANELS))


class History(stream.History):
    input_bytes = 131072
    limits = dict.fromkeys(PANELS, 336) | {"ratedboth112": 112}
    rated_base_modes = tuple(PANELS)[2:]

    def available(self):
        return list(PANELS) if "rated" in super().available() else ["base"]

    def verify(self, rows, mode):
        check(self.last == len(self.runs) < len(ORDER) and mode == ORDER[self.last],
              "run out of order or incomplete history")
        share, = records(rows, "SHARE", 1)
        expected = mode if mode in self.rated_base_modes else "original"
        check(share == dict(name=expected, panels=PANELS[mode]), "wrong panel program")
        check(any(s.startswith("IGPU RATE ") for s in rows), "no rate telemetry")
        super().verify(rows, mode)


def programs(blob):
    """Validate the complete machine code, including IGA dependencies."""
    check(b"IGPU SHARE name=" in blob, "no sharing telemetry")
    logs = (HERE/"iga.log").read_text()
    audited = re.findall(r"^IGA 12p1 (\w+) instructions=\d+ bytes=(\d+) sha256=([a-f0-9]{64})$",
                         logs, re.M)
    expected = {f"S{n}P{kind}" for n in range(1,5)
                for kind in ("1T","2","2T","4","4T","1J","1TJ")}
    check(len(audited) == len(expected) and {a for a,_,_ in audited} == expected,
          "incomplete IGA output")
    rust = (session.ROOT/"nuc/src/igpu/ring/eu/head/share_words.rs").read_text()
    for name, size, digest in audited:
        data, = re.findall(r"pub\(super\) const "+name+r": \[u32; \d+\] = \[\n(.*?)\];", rust, re.S)
        raw = b"".join(struct.pack("<I", int(x, 16)) for x in re.findall(r"0x([a-f0-9]{8}),", data))
        check(len(raw) == int(size) and hashlib.sha256(raw).hexdigest()==digest and raw in blob,
              f"compiled panel kernel {name} differs")
    print(f"SHARE_IMAGE_OK kernels={len(expected)}", flush=True)


def checked(serve, path, digest):
    blob, sample = stream.checked(serve, path, digest)
    programs(blob)
    return blob, sample


def main(argv):
    a, modes = stream.parse(argv, History, restart=True)
    if a.check or a.boot:
        check("--efi" in argv and "--sha256" in argv, "specify the exact tested image and digest")
    if modes:
        prior = session.read_logs(a.after, History)
        check(tuple(modes) == ORDER[prior.last:prior.last+len(modes)], "unexpected requested order")
    if a.check or a.boot or a.attach:
        h = session.live(a, modes, history_type=History, check_image=checked, quiet=True)
    else:
        h = session.read_logs(a.logs, History)
    if h is not None:
        h.report()


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except (OSError, ValueError, KeyError) as error:
        sys.exit(f"Share stopped ({error})")
