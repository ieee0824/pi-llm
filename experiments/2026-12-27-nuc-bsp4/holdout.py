"""Unseen board inputs. No generated code is executed by the checker."""
import hashlib
from itertools import product
import json
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
PREV = HERE.parent / "2026-12-27-nuc-coder-3b"
sys.path.insert(0, str(PREV))
import preflight
from check_functions import verify

TASKS = [
    ("drainbox_713(n, r, t)", "タンクには最初 n リットル入っており、毎分 r リットルずつ減る。空になれば止まる。t 分後に残っている量を返す。n, r, t は0以上。"),
    ("padblock_643(n)", "A file of n bytes must be padded to a multiple of 48 bytes. Return the fewest padding bytes needed, including zero if already aligned. n is nonnegative."),
    ("sensortrip_416(a, b, c)", "3つのセンサーの測定値のうち、ちょうど2つが80以上なら整数1を、それ以外なら整数0を返す。真偽値は返さない。"),
    ("stripfit_528(w, p, g)", "Return the maximum number of tiles of width p that fit along a strip of width w. Adjacent tiles require a gap of width g, but there is no end margin. w and g are nonnegative and p is positive."),
    ("liftmeter_952(a, b)", "1階以上の階から階へ移動する。a 階から b 階へ上がるときは1階分につき7秒、下りるときは1階分につき4秒かかる。移動した場合だけドアの開閉に合計9秒を加え、所要秒数を返す。"),
    ("mirrorpin_364(n)", "Return the integer obtained by reversing exactly three decimal digits of n, including leading zeros. For example 7 becomes 700 and 120 becomes 21. The input is between 0 and 999. Do not use strings."),
]


def questions():
    source = preflight.tasks.functions
    for (sig, text), (old, request), q in zip(TASKS, source.TASKS[:6], list(source.questions())[:6], strict=True):
        assert q.count(old) == q.count(request) == 1
        yield q.replace(old, sig).replace(request, text)


def tests(i):
    if i == 1:
        for n, r, t in product(range(24), range(8), range(9)):
            left = n
            for _ in range(t):
                left -= min(left, r)
            yield (n, r, t), left
    elif i == 2:
        for n in [*range(300), 47000009]:
            yield (n,), next(k for k in range(48) if (n+k) % 48 == 0)
    elif i == 3:
        for row in product((-4, 0, 78, 79, 80, 81, 100), repeat=3):
            yield row, int(sum(x >= 80 for x in row) == 2)
    elif i == 4:
        for w, p, gap in product(range(52), range(1, 10), range(8)):
            yield (w, p, gap), sum(j*p + (j-1)*gap <= w for j in range(1, w+1))
    elif i == 5:
        for a, b in product(range(1, 36), repeat=2):
            yield (a, b), 9*int(a != b) + 7*len(range(a, b)) + 4*len(range(b, a))
    elif i == 6:
        for n in range(1000):
            yield (n,), int(f"{n:03}"[::-1])
    else:
        raise ValueError(i)


def check(train):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    refs = ("max(0,n-r*t)", "(-n)%48", "int((a>=80)+(b>=80)+(c>=80)==2)",
            "(w+g)//(p+g)", "0 if a==b else 9+max(7*(b-a),4*(a-b))", "n%10*100+n//10%10*10+n//100")
    dataset = sys.modules[__name__]
    for i, ((sig, _), ref) in enumerate(zip(TASKS, refs, strict=True), 1):
        result = verify(i, f"def {sig}: return {ref}", True, dataset)
        assert result[0] == "pass", (sig, result)
        assert verify(i, f"def {sig}: return 0", True, dataset)[0] == "wrong"
        print(sig, result[1])
    raw = (train/"questions.json").read_bytes()
    assert hashlib.sha256(raw).hexdigest() == "c57e0a285e6c1d79b108df6a01db1dd9810204a3e50df8c4cf9b6546ed39ad85"
    old = json.loads(raw) + preflight.questions("dev") + preflight.questions("confirm")
    old += preflight.audit.prompts("confirm") + list(preflight.tasks.functions.questions())
    prior = "\n".join(old) + (ROOT/"cmd/qwenpack/data.go").read_text()
    qs = list(questions())
    assert len(qs) == len(set(qs)) == 6
    for (sig, _), q in zip(TASKS, qs, strict=True):
        assert sig.split("(")[0] not in prior and q not in prior
    payload = json.dumps([preflight.audit.PREFIX+q for q in qs], ensure_ascii=False).encode()
    command = ["go", "run", "-p", "1", "-buildvcs=false", str(preflight.audit.LEGACY/"tokens.go")]
    ids = json.loads(subprocess.check_output(command, cwd=ROOT, input=payload))
    used = json.loads((train/"inputs.json").read_text())
    # The teacher prepends a two-token arithmetic sanity check to its 320
    # training prompts. Retain all 321 entries for the disjointness check.
    assert len(used) == 321
    assert used[0] == json.loads((PREV/"dense.jsonl").read_text().splitlines()[0])["InputIDs"]
    assert used[1:] == json.loads(subprocess.check_output(command, cwd=ROOT, input=raw))
    for folder in (PREV, preflight.PREV):
        for phase in json.loads((folder/"inputs.json").read_text()).values():
            used.extend(phase)
    assert len(ids) == len(set(map(tuple, ids))) == 6
    assert not set(map(tuple, ids)).intersection(map(tuple, used))
    assert all(len(seq)+192 <= 4096 for seq in ids)
    print("6 prompts, unique names and IDs, no match in previous training or evaluation")
    print("inputs", [len(seq) for seq in ids], "prompt_sha256", hashlib.sha256(payload).hexdigest())
    expected = json.dumps(ids, separators=(",", ":"))+"\n"
    dest = HERE/"inputs.json"
    if dest.exists():
        assert dest.read_text() == expected
    else:
        with dest.open("x") as f:
            f.write(expected)


if __name__ == "__main__":
    check(ROOT/"build/nuc/coder3b/train")
