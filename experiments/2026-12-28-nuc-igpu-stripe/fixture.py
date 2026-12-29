"""A third set of positions, disjoint from the previous two fixtures."""
from pathlib import Path
import sys
import argparse

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-28-nuc-igpu-reuse"))
import fixture

if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    mode = p.add_mutually_exclusive_group()
    mode.add_argument("--reserve", action="store_true")
    mode.add_argument("--corpus", action="store_true")
    args = p.parse_args()
    new_inputs = (fixture.four(1, 16), fixture.four(7, 31))
    fixture.prepare(args.out, args.reserve, additional=new_inputs, corpus=args.corpus)
