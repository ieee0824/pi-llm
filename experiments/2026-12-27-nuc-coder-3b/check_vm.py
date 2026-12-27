"""Check x86 baseline, UEFI AVX2 (QEMU) and Mac dense reference independently."""
from pathlib import Path
import json
import re
import sys


def frames(text):
    current = None
    for row in re.findall(r"^.*?\b(INPUT .*|TOKEN .*|DONE .*)$", text, re.M):
        if row.startswith("INPUT "):
            assert current is None
            current = []
        current.append(row)
        if row.startswith("DONE "):
            yield current
            current = None
    assert current is None


def text_of(seq):
    return b"".join(bytes.fromhex(r.split()[-1]) for r in seq[1:-1]
                    if not r.endswith(" -")).decode("utf-8")


def host_checks(folder):
    host = (folder/"host3.log").read_text()
    assert "test result: ok. 1 passed;" in host
    math, code, *copies = frames(host)
    assert len(copies) in (1, 2) and all(code == copy for copy in copies)
    assert text_of(math) == "2" and math[-1] == code[-1] == "DONE eos"
    assert "def inc(x)" in text_of(code) and "returnx+1" in text_of(code).replace(" ", "")
    print("x86 code", repr(text_of(code)), "copies", len(copies))
    dense = (folder/"dense.jsonl").read_text().splitlines()
    for name, seq, raw in zip(("addition", "code"), (math, code), dense, strict=True):
        row = json.loads(raw)
        assert list(map(int,seq[0].split()[1:])) == row["InputIDs"]
        actual = [int(tok.split()[1]) for tok in seq[1:-1]]
        expected = [tok["ID"] for tok in row["Tokens"]]
        # The dense FP32 reference uses different rounding. Its scores need
        # not be bit-exact, so report its greedy IDs apart from the UEFI test.
        print(name, "dense IDs", expected, "panel IDs", actual,
              "same text", row["Text"] == text_of(seq), "EOS", row["EOS"])
        assert row["Text"] == text_of(seq) and row["EOS"] and actual == expected, name
    return math, code


def check(folder):
    math, code = host_checks(folder)
    vm = (folder/"vm.log").read_text()
    assert "NUC PASS" in vm and "--- PASS: TestNucCoder3VM" in vm
    assert "3B guide exact predictions=" in vm or "3B plain exact predictions=" in vm
    cases = list(frames(vm))
    assert len(cases) == 5 and cases[:2] == [code, code]
    assert cases[2] == [*code[:5], "DONE limit"]
    assert text_of(cases[3]) == "2" and cases[3][-1] == "DONE eos"
    assert cases[4] == math
    assert re.findall(r"^PREFIX (\d+)$", vm, re.M) == ["0", "0", str(len(code[0].split())-2), "0", "0"]
    counts = [tuple(map(int, row)) for row in re.findall(r"^STATS (\d+) (\d+) (\d+) (\d+)$", vm, re.M)]
    assert len(counts) == 5 and all(c > 0 and f == 0 for p, h, c, f in counts)
    if "3B guide exact predictions=" in vm:
        assert counts[1][0] >= counts[1][1] > 0
    print("3B code", len(code)-2, "positions, exact input IDs, top two IDs, FP32 bits, bytes and stop")
    print("prefix limit, 1.5B and 3B swap, AVX2 rows and AP restoration validated", counts)


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    (host_checks if "--host" in sys.argv else check)(
        Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).resolve().parent)
