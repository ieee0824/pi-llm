"""Run the actual EFI under Bochs including TGL and an unsupported CPU."""
from pathlib import Path
import argparse
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-3b-25"))
from bochs_check import TGL, exercise


def pair(ask, cpu, *, ffn=False, aux=False, depth=False, gqa=False):
    if gqa:
        ask("GQASTATS","GQASTATS"+" 0"*8)
        ask("GQACHECK inline","GQACHECK inline 53248" if cpu==TGL else "ERROR gqa unavailable")
    if aux:
        isa=ask("ISA")
        assert isa.startswith("ISA max=") and " 07.0.abcd=" in isa and " 0d.0.ad=" in isa
        ask("AUX head","ERROR aux")
        ask("AUXSTATS","AUXSTATS"+" 0"*13)
        ask("INPUTCHECK","INPUTCHECK 24" if cpu==TGL else "ERROR input unavailable")
        heads="HEADCHECK 5 6400 25" if depth else "HEADCHECK 4 5120 20"
        ask("HEADCHECK",heads if cpu==TGL else "ERROR head unavailable")
        if depth:
            ask("TXSTATS", "TXSTATS 0 0 0 0")
    ask("PAIRSTATS", "PAIRTIME" + " 0"*27)
    ask("PAIRTIME on", "ERROR pair time")
    if cpu == TGL:
        ask("PAIRCHECK", "PAIRCHECK 27 23184")
        ports=("zvbmi", "zlocal", "zpair")
        if ffn:
            ask("FFNCHECK", "FFNCHECK 30 15792")
            ports+=("zgrain","znext","ztable")
        for port in ports:
            for width in range(1,5):
                command = f"MICRO {port} {width} hot"
                reply = ask(command).split()
                assert reply[:4] == command.split() and len(reply) == 7
                assert int(reply[4]) > 0 and reply[5:] == ["4096", "33"]
    else:
        ask("PAIRCHECK", "ERROR vbmi unavailable")
        if ffn:
            ask("FFNCHECK","ERROR vbmi unavailable")
        ask("MICRO zpair 2 hot", "ERROR micro vector")


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    p.add_argument("--ffn",action="store_true")
    p.add_argument("--aux",action="store_true")
    p.add_argument("--depth", action="store_true")
    p.add_argument("--gqa",action="store_true")
    args = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(args.bochs, args.efi, args.out/cpu, cpu, swap=True, extra=lambda ask,c:pair(ask,c,ffn=args.ffn,aux=args.aux,depth=args.depth,gqa=args.gqa), timeout=240)
