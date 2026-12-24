"""Post-hoc replay with lookup restricted to the immutable input."""
from collections import Counter
from contextlib import redirect_stdout
from io import StringIO
from hashlib import sha256
from pathlib import Path
import replay


def propose(h, text, m, d):
    # Scan newest first. Keep the best length, then prefer the first hit.
    seen, best, draft = 0, m - 1, ()
    for end in range(len(text) - d, m - 1, -1):
        seen += 1
        if h[-1] != text[end - 1]:
            continue
        k = 1
        while k < min(end, len(h), replay.CAP) and h[-1-k] == text[end-1-k]:
            k += 1
        if k > best:
            best, draft = k, text[end:end+d]
            if best == replay.CAP:
                break
    return draft, seen


def run(r, body, m, d):
    assert r.x[0] == 9 and r.x[-2:] == (2, 8)
    text = r.x[1:-2] if body else r.x
    history = list(r.x + r.y[:1])
    now, tries, scans, saved = 1, 0, 0, 0
    while now < len(r.y):
        draft = ()
        if now + d + 1 <= len(r.y):
            draft, n = propose(history, text, m, d)
            # Independently search by decreasing k and find the rightmost hit.
            brute = next((text[e:e+d] for k in range(min(replay.CAP, len(history)), m-1, -1)
                          for e in range(len(text)-d, k-1, -1)
                          if text[e-k:e] == tuple(history[-k:])), ())
            assert brute == draft
            scans += n
        if draft:
            tries += 1
        good = 0
        for token in draft:
            if token != r.y[now+good]:
                break
            good += 1
        saved += good
        history.extend(draft[:good])
        history.append(r.y[now+good])
        now += good + 1
    assert history == list(r.x + r.y)
    return Counter(tries=tries, saved=saved, scans=scans, extra=tries*d-saved)


if __name__ == "__main__":
    print("script", sha256(Path(__file__).read_bytes()).hexdigest())
    with redirect_stdout(StringIO()):
        records = replay.requests()
    n = sum(len(r.y)-1 for r in records)
    print(f"requests={len(records)} positions={n}")
    for body in (False, True):
        for m in (1, 2, 4):
            for d in (1, 3):
                rows = [run(r, body, m, d) for r in records]
                t = sum(rows, Counter())
                print(f"{'body' if body else 'input'} m={m} d={d} tries={t['tries']} saved={t['saved']}"
                      f" extra={t['extra']} saved_pct={100*t['saved']/n:.3f} scans={t['scans']}"
                      f" max_per_request={max(row['scans'] for row in rows)}"
                      f" breakeven={1+t['saved']/t['tries']:.4f}")
