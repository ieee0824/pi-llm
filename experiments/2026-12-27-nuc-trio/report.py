"""Check trial order, host/UEFI bit equivalence and timing for the Pi port."""
from dataclasses import dataclass
from pathlib import Path
from statistics import median
import sys

ROOT = Path(__file__).parent
DEV = ("pi", "pi-twin", "pi-route", "pi-trio", "pi-wide", "pi-trio-wide")


@dataclass
class Trial:
    rep: int
    question: int
    fmt: str
    kernel: str
    ids: tuple
    predictions: list
    reason: str
    elapsed: list
    proposed: int
    accepted: int

    @property
    def steps(self):
        return len(self.predictions) - 1

    @property
    def span(self):
        return self.elapsed[-1] - self.elapsed[0]

    def validate(self, limit):
        assert len(self.elapsed) == len(self.predictions) and self.elapsed[0] > 0
        assert all(x <= y for x, y in zip(self.elapsed, self.elapsed[1:]))
        assert 0 <= self.steps < limit and self.ids
        assert self.reason == "eos" or (self.reason == "limit" and self.steps + 1 == limit)
        for pos, token in enumerate(self.predictions):
            assert len(token) == 5
            assert (token[0] in ("151643", "151645")) == (token[-1] == "-") == (self.reason == "eos" and pos == self.steps)
        assert 0 <= self.accepted <= self.proposed and self.proposed + self.accepted <= self.steps
        assert not self.proposed or self.kernel not in ("pi", "pi-wide", "fast")

    def equal(self, other):
        return (self.ids, self.predictions, self.reason) == (other.ids, other.predictions, other.reason)


def read(path):
    current = None
    for line in path.read_text().splitlines():
        fields = line.split()
        if not fields or fields[0] == "PREPARED":
            continue
        if fields[0] == "TRIAL":
            assert current is None
            current = int(fields[1]), int(fields[2]), fields[3], fields[4]
            ids, elapsed, predictions, reason = None, [], [], None
        elif fields[0] == "COUNTS":
            assert current and reason
            yield Trial(*current, ids, predictions, reason, elapsed, *map(int, fields[1:]))
            current = None
        elif fields[1] == "INPUT":
            assert current and ids is None
            start, ids = float(fields[0]), tuple(fields[2:])
        elif fields[1] == "TOKEN":
            assert current and ids and not reason
            predictions.append(tuple(fields[2:]))
            elapsed.append(float(fields[0]) - start)
        elif fields[1] == "DONE":
            assert current and not reason
            reason = fields[2]
        else:
            raise ValueError(line)
    assert current is None


def report(rows, kernels, questions, rounds, limit, fmt):
    expected = [(r+1, q+1, fmt, kernels[(q+r+j) % len(kernels)]) for r in range(rounds)
                for q in range(questions) for j in range(len(kernels))]
    assert [(t.rep, t.question, t.fmt, t.kernel) for t in rows] == expected
    references = {}
    print("round q format kernel inputs predictions done first_s decode_s pred_s proposed accepted")
    for t in rows:
        t.validate(limit)
        assert t.equal(references.setdefault(t.question, t)), (t.kernel, t.question)
        speed = f"{t.steps / t.span:.5f}" if t.span > 0 else "NA"
        print(t.rep, t.question, fmt, t.kernel, len(t.ids), t.steps+1, t.reason,
              f"{t.elapsed[0]:.6f} {t.span:.6f}", speed, t.proposed, t.accepted)
    rates = {}
    for kernel in kernels:
        group = [t for t in rows if t.kernel == kernel]
        steps = sum(t.steps for t in group)
        accepted = sum(t.accepted for t in group)
        proposed = sum(t.proposed for t in group)
        overall = (steps + len(group)) / sum(t.elapsed[-1] for t in group)
        rate = steps / sum(t.span for t in group)
        rates[kernel] = rate
        speeds = [t.steps / t.span for t in group if t.span > 0]
        checked = "bits_identical" if len(kernels) > 1 or rounds > 1 else "predictions"
        print(kernel, f"{checked}={steps + len(group)} steps={steps} target_calls={steps-accepted}",
              f"accepted={accepted}/{proposed} first_median_s={median(t.elapsed[0] for t in group):.5f}",
              f"speed={rate:.5f} range={min(speeds):.5f}..{max(speeds):.5f} overall={overall:.5f}")
    for kernel in kernels[1:]:
        for base in ("pi", "pi-twin", "pi-route", "pi-trio", "pi-wide", "pi-byte"):
            if base not in rates or base == kernel:
                continue
            if base == "pi-route" and kernel != "pi-trio":
                continue
            if base == "pi-trio" and kernel != "pi-trio-wide":
                continue
            if base == "pi-wide" and kernels[0] != "pi-wide" and kernels[:2] != ("pi", "pi-wide"):
                continue
            if base == "pi-byte" and kernel != "pi-byte-ffn":
                continue
            per_prompt = []
            for q in range(1, questions + 1):
                spans = {k: sum(t.span for t in rows if t.kernel == k and t.question == q)
                         for k in (base, kernel)}
                if spans[kernel]:
                    per_prompt.append(spans[base]/spans[kernel])
            print(kernel, "vs", base, f"pooled={rates[kernel]/rates[base]:.5f}",
                  f"range={min(per_prompt):.5f}..{max(per_prompt):.5f}")
    return rates


if __name__ == "__main__":
    mode = sys.argv[1]
    selected = sys.argv[2] if len(sys.argv) > 2 else None
    file = Path(sys.argv[3]) if len(sys.argv) > 3 else ROOT / (mode + ".log")
    if mode == "dev":
        settings = DEV, 3, 1, 64, "QW41"
    elif mode == "bytes":
        settings = ("pi-wide", "pi-byte", "pi-wide-ffn", "pi-byte-ffn"), 3, 2, 64, "QW41"
    elif mode == "confirm" and selected:
        settings = ("pi", "pi-twin", selected), 6, 2, 96, "QW41"
    elif mode == "packed" and selected:
        settings = ("pi", selected), 4, 1, 48, "QW4B"
    else:
        raise SystemExit("usage: report.py {dev|bytes} | report.py {confirm|packed} KERNEL [LOG]")
    report(list(read(file)), *settings)
