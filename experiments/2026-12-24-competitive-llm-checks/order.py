"""Plan only. Input is a JSON object with requests (arrays of IDs) and optional previous.
Use for independent prompts in one explicitly reused session and mode. Never sends data.
"""
import json
import sys
from itertools import takewhile


def lcp(a, b):
    return sum(1 for _ in takewhile(lambda pair: pair[0] == pair[1], zip(a, b)))


def reuse(a, b):
    n = min(lcp(a, b), len(b)-1)
    return n if n >= 2 else 0


def plan(requests, previous=()):
    def validate(seq):
        if not isinstance(seq, (list, tuple)) or not seq:
            raise ValueError("Each request needs a nonempty list of token IDs")
        if any(type(v) is not int or v < 0 for v in seq):
            raise ValueError("Expected nonnegative integer token IDs")

    if not isinstance(previous, (tuple, list)) or not isinstance(requests, (tuple, list)):
        raise ValueError("Expected an array of requests and an optional previous ID array")
    if previous:
        validate(previous)
    for req in requests:
        validate(req)

    def evaluate(ids):
        last = previous
        positions = dots = 0
        reused = []
        for i in ids:
            req = requests[i]
            r, n = reuse(last, req), len(req)
            reused.append(r)
            positions += n-r
            dots += (n*(n+1)-r*(r+1))//2
            last = req
        return dict(order=list(ids), reused=reused, fresh=positions, query_key_pairs=dots)

    ids = list(range(len(requests)))
    warm = sorted(ids, key=lambda i: (-lcp(previous, requests[i]), requests[i]))
    return dict(original=evaluate(ids), lexical=evaluate(sorted(ids, key=lambda i: requests[i])),
                planned=evaluate(warm))


if __name__ == "__main__":
    try:
        data = json.load(sys.stdin)
        print(json.dumps(plan(data["requests"], data.get("previous", [])), indent=2))
    except (KeyError, TypeError, ValueError) as error:
        raise SystemExit(f"Invalid input: {error}") from error
