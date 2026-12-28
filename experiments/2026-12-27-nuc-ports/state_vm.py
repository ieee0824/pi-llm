"""Exercise extra XCR0 state and the single-AP route in a disposable guest only."""
import argparse
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

import ports_board as b
import shadow

SAMPLES = ("stock 1 hot", "fold 2 mid", "split1 4 hot")
COMMANDS = ["/vstate", "/microcheck", *("/micro "+s for s in SAMPLES),
            "/vstate", "/poolcheck", "/vstate", "/quit"]


def instrument(folder):
    # The production driver's build is left alone. Only temporarily enable
    # component 9 in a QEMU guest advertising it. Do not touch CR4.PKE or PKRU.
    def replace(name, before, after):
        path = folder/"nuc/src/panel"/name
        assert not path.is_symlink() and path.resolve().is_relative_to(folder.resolve())
        text = path.read_text()
        assert text.count(before) == 1
        path.write_text(text.replace(before, after))
    replace("avx/state.rs", """        let old = xcr0();
        let result = run(old);
        let mut ok = xcr0() == old;""",
            """        let native = xcr0();
        let old = native | u64::from(__cpuid_count(0xd, 0).eax & 0x200);
        if old != native {
            set_xcr0(old);
        }
        let entered = xcr0() == old && old & 0x200 != 0;
        let result = run(old);
        let mut ok = xcr0() == old && entered;
        if old != native {
            set_xcr0(native);
        }
        ok &= xcr0() == native;""")
    replace("micro.rs", "if use_ap()? {", "if use_ap()? || reps != 0 {")


def run(log, cli):
    if log.exists():
        raise FileExistsError(log)
    args = [str(cli.resolve()), "nuc", "sim", "--usb", "--memory", "1536",
            "--ram", "--trace", "--timeout", "4m"]
    with TemporaryDirectory(dir=shadow.BUILD, prefix="state-check-") as tmp:
        esp = shadow.build(Path(tmp), instrument)
        with log.open("xb") as stream:
            subprocess.run(args, cwd=shadow.ROOT, env=dict(os.environ, NUC_ESP=str(esp)),
                           check=True, stderr=stream, stdout=subprocess.DEVNULL,
                           input=("\n".join(COMMANDS)+"\n").encode())


def audit(text):
    rows = [s.removeprefix("> ") for s in text.splitlines()]
    assert not any(s.startswith("ERROR") for s in rows)
    assert rows.count("NUC PASS") == rows.count("POOL OK") == rows.count(b.CHECK) == 1
    xcr, cap, mask, size = b.context(text, 3)
    assert xcr == 0x201 and cap & 0x207 == 0x207 and (mask, size) == (4, 832)
    samples = [s for s in rows if s.startswith("MICRO ")]
    for key, row in zip(SAMPLES, samples, strict=True):
        prefix = "MICRO "+key+" "
        assert row.startswith(prefix)
        ticks, panels, restores = map(int, row.removeprefix(prefix).split())
        assert ticks > 0 and (panels, restores) == b.micro.SETS[key.split()[-1]]
        assert rows.count(f"NUC micro {key} ticks={ticks} panels={panels} restores={restores}") == 1
    return xcr, cap, mask, size


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("log", type=Path)
    parser.add_argument("--vm", action="store_true", help="build and run a one-off firmware under QEMU")
    parser.add_argument("--cli", type=Path, default=b.CLI)
    args = parser.parse_args()
    if args.vm:
        run(args.log, args.cli)
    print("guest entry", audit(args.log.read_text()), "microcheck, 3 AP cases and poolcheck OK")
