"""Request-local Qwen2.5-Coder proposals. Only Qwen4 can commit tokens."""
from functools import lru_cache
import io
import math
from pathlib import Path
import select
import struct
import subprocess
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen-moe"))
from layout import require
from terminal import vocabulary

DEFAULT_HELPER = HERE.parents[1] / "build/nuc/qwen-moe/draft"
DEFAULT_MODEL = Path("/Volumes/Cache/AI-Models/Qwen2.5-Coder-0.5B-Instruct/small-draft1/coder-q4_0.gguf")

# First control token of each pinned vocabulary.
TARGET, CODER = 248044, 151643
POLICIES = ("pair", "eager", "select", "pipeline", "hybrid", "branch", "utility")
PREFETCH_ONLY = ("pipeline", "branch", "utility")
USER = [248045, 846, 198]
END = [248046, 198, 248045, 74455, 198, 248068, 248069]


def read_pieces(blob):
    stream = io.BytesIO(blob)
    table = []
    for _ in range(151936):
        n, = struct.unpack("<I", stream.read(4))
        piece = stream.read(n)
        require(n <= 8192 and len(piece) == n, "draft piece length")
        table.append(piece)
    require(not stream.read(1) and table[CODER:CODER+3] ==
            [b"<|endoftext|>", b"<|im_start|>", b"<|im_end|>"], "expected Qwen2.5 vocabulary")
    return table


class Bridge:
    def __init__(self, target, coder):
        self.target = target
        self.encode = {p: i for i, p in enumerate(coder[:CODER]) if p}
        normal = {p: i for i, p in enumerate(target[:TARGET]) if p}
        self.to_target = {i: normal[p] for p, i in self.encode.items() if p in normal}
        self.byte = [self.encode[bytes([b])] for b in range(256)]

    def forward(self, ids):
        for t in ids:
            piece = self.target[t]
            if piece in self.encode:
                yield self.encode[piece]
            else:
                # Never turn a literal in the user text into a control ID.
                for b in piece:
                    yield self.byte[b]

    def prompt(self, ids):
        # Keep the question near the end of a long context. The verifier
        # always receives the full, unchanged Qwen4 request.
        if ids[-len(END):] == END:
            ids = ids[:-len(END)]
        if ids[13:16] == USER:
            ids = ids[16:]
        body = list(self.forward(ids[-512:]))[-2048:]
        e = self.encode
        return [CODER+1, e[b"user"], e[b"\n"], *body, CODER+2, e[b"\n"],
                CODER+1, e[b"assistant"], e[b"\n"]]

    def choose(self, guesses, remaining, policy):
        mapped = []
        threshold = .90 if policy == "hybrid" else .80 if policy in ("select", "pipeline", "branch") else 0.
        for t, p in guesses[:min(3, remaining-1)]:
            if t not in self.to_target or p < threshold:
                break
            mapped.append(self.to_target[t])
        if policy == "utility" and mapped:
            # Expected committed length includes one correction/bonus. Cost
            # ratios fitted on the NUC, not an assumption of free lookahead.
            p = guesses[0][1]
            pair = (1 + p) / 1.620
            if len(mapped) == 3:
                q, r = guesses[1][1], guesses[2][1]
                if (1 + p + p*q + p*q*r) / 2.763 > max(1, pair):
                    return mapped
            return mapped[:1] if pair > 1 else []
        return mapped if len(mapped) == 3 and policy != "pair" else mapped[:1]


@lru_cache(maxsize=2)  # token maps only, one per draft size
def bridge(helper, model, stderr=None, target=None):
    blob = subprocess.check_output([helper, model, "pieces"], timeout=30, stderr=stderr)
    return Bridge(vocabulary() if target is None else target, read_pieces(blob))


class SmallDraft:
    def __init__(self, helper, model, policy="pipeline", *, quiet=False, target=None):
        require(policy in POLICIES, "unknown draft policy")
        self.helper, self.model = Path(helper).resolve(), Path(model).resolve()
        self.policy = policy
        self.stderr = subprocess.DEVNULL if quiet else None
        self.target = target
        self.width = 1 if policy == "pair" else 3

    def __enter__(self):
        self.bridge = bridge(self.helper, self.model, self.stderr, self.target)
        self.proc = subprocess.Popen([self.helper, self.model, "metal", "8192"],
                                     stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=self.stderr)
        self.pending = None
        return self

    def __exit__(self, kind, value, tb):
        try:
            if kind is None and self.pending is not None:
                self._read()
        finally:
            try:
                self.proc.stdin.close()
            except BrokenPipeError:
                pass  # Still reap a helper which died while reading the prefix.
            try:
                self.proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait()
            self.proc.stdout.close()
        if kind is None:
            require(self.proc.returncode == 0, "draft process failed")

    def _send(self, ids, k, branch=False):
        require(self.pending is None and len(ids) <= 8192, "draft protocol or capacity")
        flag = "b" if branch else ""
        self.proc.stdin.write((flag + " ".join(map(str, [k, *ids])) + "\n").encode())
        self.proc.stdin.flush()
        self.pending = k

    @staticmethod
    def _pairs(data, limit):
        fields = data.split()
        require(len(fields) % 2 == 0 and len(fields) <= 2*limit, "draft length")
        rows = [(int(t), float(p)) for t, p in zip(fields[::2], fields[1::2])]
        require(all(0 <= t < 151936 and math.isfinite(p) and 0 <= p <= 1
                    for t, p in rows), "draft prediction")
        return rows

    def _read(self):
        require(select.select([self.proc.stdout], [], [], 30)[0], "draft timeout")
        line = self.proc.stdout.readline(1024)
        require(line.endswith(b"\n"), "draft process closed or malformed frame")
        k = self.pending
        self.pending = None
        first, sep, other = line.partition(b"|")
        rows = self._pairs(first, k)
        self.alternate = []
        if sep:
            require(self.policy == "branch" and k in (4, 5, 7) and len(rows) > k-4,
                    "unexpected second branch")
            self.alternate = rows[:k-4] + self._pairs(other, 4)
        return rows

    def prime(self, ids):
        # Clear any previous tail, even for two identical questions.
        if self.pending is not None:
            self._read()
        self._send([], 0)
        self._read()
        self.base = self.bridge.prompt(ids)
        self.active = self.base
        self.ahead_width = 0
        self.calls = self.offered = self.triples = self.skips = 0
        self.hits = self.late = self.second = 0
        self.wait = 0.
        self._send(self.base, 1 + self.width)

    def _guesses(self, prefix, k):
        early = self.policy in PREFETCH_ONLY or self.policy == "hybrid"
        if self.pending is not None:
            if early and not select.select([self.proc.stdout], [], [], 0)[0]:
                # Leave the single outstanding job intact. Always re-check
                # its full prefix, even if several scalar steps have passed.
                self.late += 1
                return []
            rows = self._read()
            if early:
                n = len(prefix) - len(self.active)
                for index, path in enumerate((rows, self.alternate)):
                    if 0 <= n < len(path) and prefix == self.active + [t for t, _ in path[:n]]:
                        self.hits += 1
                        self.second += index
                        return path[n:n+k]
        if self.policy in PREFETCH_ONLY:
            return []
        self._send(prefix, 1 if self.policy == "hybrid" else k)
        return self._read()

    def propose(self, committed, remaining):
        start = time.monotonic()
        self.calls += 1
        prefix = self.base + list(self.bridge.forward(committed))
        k = self.width if remaining >= 4 else 1
        self.ahead_width = 0
        self.fork = False
        ids = []
        if len(prefix) + k < 8192:
            guesses = self._guesses(prefix, k)
            ids = self.bridge.choose(guesses, remaining, self.policy)
            if self.pending is None:
                self.active = prefix
                self.ahead_width = min(len(ids)+1+self.width, remaining, 8192-len(prefix))
                self.fork = self.policy == "branch" and self.ahead_width == len(ids)+4
        self.offered += len(ids)
        self.triples += int(len(ids) == 3)
        self.skips += int(not ids)
        self.wait += time.monotonic()-start
        return ids

    def ahead(self):
        # The helper runs in parallel with the NUC. It trims the speculative
        # tail to the exact common prefix on the next confirmed history.
        if self.ahead_width:
            if self.fork:
                self._send(self.active, self.ahead_width, branch=True)
            else:
                self._send(self.active, self.ahead_width)

    def stats(self):
        return dict(round_trips=self.calls, proposed=self.offered, triples=self.triples,
                    skipped=self.skips, wait_s=self.wait, prompt_tokens=len(self.base),
                    prefetched=self.hits, not_ready=self.late, second=self.second)


def main():
    import argparse
    import terminal
    from measure import timing
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--helper", type=Path, default=DEFAULT_HELPER)
    p.add_argument("--model", type=Path, default=DEFAULT_MODEL)
    p.add_argument("--policy", choices=POLICIES, default="pipeline")
    p.add_argument("--limit", default=128, type=int)
    p.add_argument("prompt")
    args = p.parse_args()
    if not args.model.is_file() or not args.helper.is_file():
        p.error("先読み用モデルとヘルパーを確認してください。--model と --helper で指定できます。")
    ids = terminal.encode_question(args.prompt, args.limit)
    with SmallDraft(args.helper, args.model, args.policy) as d:
        result, _ = terminal.generate(ids, args.limit, d.bridge.target,
                                      lambda text: print(text, end="", flush=True),
                                      drafter=d, threads=4)
        print()
        print("continuation tok/s", timing(result)["tps"], "draft", d.stats(), file=sys.stderr)


if __name__ == "__main__":
    main()
