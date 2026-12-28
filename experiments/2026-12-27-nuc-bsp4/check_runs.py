"""Audit exact 3B traces and report paired rates for the two fixed orders."""
from hashlib import sha256
import json
import math
from pathlib import Path
from statistics import median
import sys

import holdout
from holdout import HERE, PREV, preflight

from check_vm import frames  # prior 3B host record

MODEL = "QW41 1929527360 1ef377ed"
KERNEL = {k: "pi-block-guide-avx2-"+s for k, s in zip("ABC", ("mp", "pool3", "pool4"))}
ORDER = ("ABC", "CBA")
BODY = 36*(2560+2048+22016+2048)


def records(text):
    for row in text.splitlines():
        line = row.removeprefix("> ")
        assert not line.startswith(("ERROR", "NUC RAM:", "質問を処理できません")), line
        if line.startswith(("REUSE ", "MODEL ", "KERNEL ", "DRAFT ", "INPUT ", "PREFIX ", "TOKEN ",
                            "DONE ", "NUC timing ", "NUC request ", "STATS ", "AVX2 ", "POOL ",
                            "BYE", "DETACHED")):
            yield line


def fields(it, prefix):
    line = next(it)
    assert line.startswith(prefix), line
    return dict(p.split("=", 1) for p in line[len(prefix):].split())


def counters(it, tag, size):
    line = next(it).split()
    assert line[0] == tag and len(line) == size+1, line
    assert all(s.isascii() and s.isdecimal() and int(s) < 2**64 for s in line[1:])
    return list(map(int, line[1:]))


def rate_ok(steps, seconds, rate):
    # nuc_wire.go rounds the same underlying interval twice, independently.
    # Check intersection of the intervals represented by %.6f and %.4f.
    half = 0.5e-6
    if not (steps > 0 and half < seconds < 3600 and 0 < rate < math.inf):
        return False
    low = steps / (seconds + half) - 0.5e-4
    high = steps / (seconds - half) + 0.5e-4
    return low - 1e-12 <= rate <= high + 1e-12


def read_answer(it, mode, question, ids, previous, limit, *, fused=True, max_draft=1):
    raw = next(it)
    assert raw == "INPUT " + " ".join(map(str, ids)), (mode, question, raw)
    reuse = preflight.audit.common(previous, ids)
    assert next(it) == f"PREFIX {reuse}"
    wire, out = [raw], bytearray()
    for line in it:
        wire.append(line)
        if line.startswith("DONE "):
            break
        tag, top, runner, a, b, data = line.split()
        assert tag == "TOKEN" and top != runner
        assert 0 <= int(top) < 151665 and 0 <= int(runner) < 151665
        assert len(a) == len(b) == 8 and preflight.audit.score(a) >= preflight.audit.score(b)
        assert (int(top) in preflight.audit.EOS) == (data == "-")
        if data != "-":
            out.extend(bytes.fromhex(data))
    else:
        raise AssertionError("truncated answer")
    n, eos = len(wire)-2, wire[-1] == "DONE eos"
    assert 1 < n <= limit and (eos or (n == limit and wire[-1] == "DONE limit"))
    assert eos == wire[-2].endswith(" -") and all(not r.endswith(" -") for r in wire[1:-2])
    t = fields(it, "NUC timing ")
    wall = fields(it, "NUC request ")
    assert [int(t[k]) for k in ("inputs", "reused", "predictions")] == [len(ids), reuse, n]
    decode, first, total = map(float, (t["decode_s"], wall["first_s"], wall["total_s"]))
    assert 0 < float(t["first_s"]) <= first < total < 3600 and decode > 0
    assert total+0.000002 >= first+decode
    assert rate_ok(n-1, decode, float(t["predictions_per_s"]))
    proposed, hits, jobs, failed = counters(it, "STATS", 4)
    # The original comparison capped the draft at a single position.
    # A longer chain can submit more candidates than there are output tokens.
    assert 1 <= max_draft <= 7
    assert failed == 0 and 0 <= hits <= proposed <= max_draft*(n-1) and hits < n-1
    heads = n - hits
    batches = (len(ids)-reuse+15)//16+heads-1
    assert jobs == (4 if fused else 5)*36*batches+heads
    entered, changed, restored, skipped, rows = counters(it, "AVX2", 5)
    assert rows == BODY*batches+151936*heads
    width, r0, r1, r2, bsp, slices, overlap = counters(it, "POOL", 7)
    lanes = [r0, r1, r2, bsp]
    assert width == dict(A=0, B=3, C=4)[mode]
    assert skipped == 0 and changed <= entered == restored == 3*jobs+slices
    if width:
        assert 0 < overlap <= jobs and sum(lanes) == rows
        assert all(r >= 64*jobs and r % 64 == 0 for r in lanes[:width])
        assert (width == 4 and jobs <= slices and bsp <= 256*slices) or (width == 3 and bsp == slices == 0)
    else:
        assert not any(lanes + [slices, overlap])
    return dict(mode=mode, task=question, inputs=len(ids), reuse=reuse, n=n, first=first, decode=decode,
                total=total, eos=eos, output=bytes(out), digest=sha256("\n".join(wire).encode()).hexdigest(),
                proposed=proposed, hits=hits, jobs=jobs, rows=rows, lanes=lanes, slices=slices,
                overlap=overlap, entered=entered)


def check(rows, vm=False):
    assert len(rows) == (6 if vm else 36)
    # Prefix reuse can change between rounds. The generated output cannot.
    for q in range(1, 2 if vm else 7):
        same = [r for r in rows if r["task"] == q]
        assert len(same) == 6
        assert len({r["digest"] for r in same}) == 1, ("prediction mismatch", q)
        for trial in (1, 2):
            group = [r for r in same if r["trial"] == trial]
            assert "".join(r["mode"] for r in group) == ORDER[trial-1]
            for key in ("inputs", "reuse", "hits", "proposed", "jobs", "rows"):
                assert len({r[key] for r in group}) == 1, (q, key)
    print("answers", len(rows), "predictions", sum(r["n"] for r in rows), "bit-exact across all paths and both orders")
    for trial in [1, 2, 0]:
        rates = {}
        for k in KERNEL:
            g = [r for r in rows if r["mode"] == k and trial in (0, r["trial"])]
            def total(key):
                return sum(r[key] for r in g)
            pps = (total("n")-len(g))/total("decode")
            rates[k] = pps
            print(f"round={trial or 'all'} {k} predictions={total('n')} decode_s={total('decode'):.6f} "
                  f"pps={pps:.6f} median_first_s={median(r['first'] for r in g):.4f} "
                  f"median_total_s={median(r['total'] for r in g):.4f} wall_s={total('total'):.4f} "
                  f"overlap={total('overlap')}/{total('jobs')} rows={total('rows')} "
                  f"bsp_rows={sum(r['lanes'][3] for r in g)} slices={total('slices')} avx={total('entered')}")
        print("rate change", *(f"{a}/{b}={(rates[a]/rates[b]-1)*100:+.3f}%" for a,b in ("CB","BA","CA")))
    if not vm:
        for i in range(1, 7):
            group = [r for r in rows if r["task"] == i]
            seconds = {k:sum(r["decode"] for r in group if r["mode"]==k) for k in KERNEL}
            first = group[0]
            try:
                text = first["output"].decode("utf8")
            except UnicodeError:
                ok = ("invalid UTF-8", "")
            else:
                ok = holdout.verify(i, text, first["eos"], holdout)
            print(i, holdout.TASKS[i-1][0], *ok, f"C/B={seconds['B']/seconds['C']:.4f}",
                  f"C/A={seconds['A']/seconds['C']:.4f}")


def vm_check(path):
    text = path.read_text()
    assert text.count("NUC MP total=4 enabled=4") == 1
    assert "NUC PASS" in text and "--- PASS: TestNucPool3BVM" in text
    assert text.count("LOADED "+MODEL) == 1
    host = list(frames((PREV/"host3.log").read_text()))[1]
    assert list(frames(text)) == [host]*6
    ids = list(map(int,host[0].split()[1:]))
    it = iter(records(text))
    assert next(it) == "REUSE 1" and next(it) == "POOL OK"
    runs = []
    for trial, order in enumerate(ORDER, 1):
        for mode in order:
            assert next(it) == "KERNEL "+KERNEL[mode]
            assert next(it) == f"MODEL {MODEL} {KERNEL[mode]}"
            assert next(it) == "DRAFT 1 80"
            runs.append(dict(read_answer(it, mode, 1, ids, [], 32), trial=trial))
    assert next(it) == "BYE" and not list(it)
    print("VM vs archived x86", len(ids), "input IDs,", len(host)-2, "predictions per run, exact top two IDs, FP32 bits, bytes and EOS")
    check(runs, vm=True)


def board_log(path, trial, mode):
    it = iter(records(path.read_text()))
    assert next(it) == "REUSE 1"
    assert next(it) == "KERNEL "+KERNEL[mode] and next(it) == "DRAFT 1 80"
    for _ in range(2):
        assert next(it) == f"MODEL {MODEL} {KERNEL[mode]}"
    ids = json.loads((HERE/"inputs.json").read_text())
    data, prev = [], []
    for i in range(6)[::1 if trial==1 else -1]:
        r = read_answer(it, mode, i+1, ids[i], prev, 192)
        data.append(dict(r, trial=trial))
        prev = ids[i]
    assert next(it) == "DETACHED" and not list(it)
    return data


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    vm_check(Path(sys.argv[1]) if len(sys.argv)>1 else HERE/"vm.log")
