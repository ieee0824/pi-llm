"""Same OpenCode launcher and inputs, with or without automatic input acceleration."""
import argparse
from contextlib import contextmanager, nullcontext
from io import StringIO
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
from time import monotonic
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from bench_input import CONTROL, COUNT, PLAN, STATE, client, counts, digest, ready
from bench_input import require, save, select, terminal
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-opencode-ttft"))
from verify_cli import oc, trial
from verify_tui import run as tui
from followup import post
from small import bridge

CASES = ("chat", "agent", "sse", "tui")


@contextmanager
def observe(results):
    generate, encode = terminal.generate, oc.encode_request
    api = oc.opencode_draft
    helper = api._Starting if api.OVERLAP_DEFAULT else api.OpenCodeDraft
    prime = helper.prime
    timing = {}

    def timed_encode(*args, **kw):
        start = monotonic()
        value = encode(*args, **kw)
        timing["encode_s"] = monotonic()-start
        timing["encoded"] = monotonic()
        return value

    def timed_prime(*args, **kw):
        start = monotonic()
        value = prime(*args, **kw)
        timing["prime_s"] = monotonic()-start
        return value

    def timed_generate(*args, **kw):
        start = monotonic()
        result, header = generate(*args, **kw)
        require("draft" in result and "prime_s" in timing, "draft not active")
        elapsed = result["ask_s"]-start
        # Only keep digests, counts and timings. Local server keys, conversation
        # identifiers, prompt text and generated answers are not logged here.
        identity = digest([result[k] for k in ("input", "limit", "tokens", "eog")])
        results.append(dict(identity=identity, encode_s=timing["encode_s"],
                            prepare_s=start-timing["encoded"], prime_s=timing["prime_s"],
                            config_s=elapsed-timing["prime_s"], fixed=header[2],
                            asked=result["received_s"][0], total_s=result["total_s"],
                            done_s=result["done_s"]-timing["encoded"]+timing["encode_s"],
                            proposed=result["draft"][2], accepted=result["draft"][3],
                            predictions=len(result["tokens"]), inputs=len(result["input"]),
                            receipt=result.get("session", {}).get("reason"),
                            skipped=result.get("session", {}).get("skipped",0)))
        timing.clear()
        return result, header

    with patch.object(terminal, "generate", timed_generate), patch.object(oc, "encode_request", timed_encode), \
            patch.object(helper, "prime", timed_prime):
        yield


def session():
    seed = [dict(role="user", content="次の識別子は無視してください。" + " plum"*128
                 + "\n1から順に奇数を10個、数字だけで答えてください。")]
    with TemporaryDirectory() as tmp, patch.dict(oc.os.environ):
        for name in ("NUC_DRAFT", "NUC_SESSION_CACHE"):
            oc.os.environ.pop(name, None)
        tracker = oc.session_cache.configured(Path(tmp), automatic=True)
        with oc.opencode_server(tracker, oc.opencode_draft.configured(), fast=True) as (server, key):
            rows = []
            messages = seed
            for step in ("seed", "follow", "new"):
                row = {"step":step}
                answer = post(server,key,"ses_inputOther" if step == "new" else "ses_inputFirst",
                              messages,row)
                row["answer"] = digest(answer)
                rows.append(row)
                if step == "seed":
                    messages = seed + [dict(role="assistant",content=answer),
                                       dict(role="user",content="続いて偶数を10個。")]
        require(not (Path(tmp)/"session-stats.jsonl").exists(), "metrics log")
    return rows


def execute(case, results):
    with observe(results):
        if case == "sse":
            rows = session()
        elif case == "tui":
            target = StringIO()
            tui(True, target)
            rows = [json.loads(s) for s in target.getvalue().splitlines()]
            require(len(rows) == 2 and all(r["ok"] for r in rows), "interactive client")
        else:
            row = {}
            trial(case, True, row, None)
            rows = [row]
    require(len(results) == len(rows), "ambiguous response")
    for i, (r, row) in enumerate(zip(results,rows,strict=True)):
        require(not r["fixed"] and bool(r["skipped"]) == (i == 1), "unexpected reuse")
        require(all(r[k] == row[k] for k in r.keys() & row.keys() if row[k] is not None),
                "measurement mismatch")
        row.update(r)
    if case == "sse":
        require(rows[1]["identity"] == rows[2]["identity"] and rows[1]["answer"] == rows[2]["answer"],
                "different replay")
    return rows


def sequence(arms, r):
    names = list(arms)
    # Cyclic rotations, alternating forwards/backwards within each pair.
    offset = ((r-1)//2) % len(names) if len(names)>2 else 0
    names = names[offset:] + names[:offset]
    return names if r % 2 else names[::-1]


def run(case, output, rounds, arms):
    require(oc.terminal is terminal and terminal.INPUT_DEFAULT, "activate a validated plan first")
    plan = "%d-%d" % terminal.INPUT_DEFAULT
    require(not output.exists(), "fresh output required")
    require(len(arms) == len(set(arms)) and "C" in arms and set(arms) <= set("ABC")
            and len(arms) > 1, "arms")
    output.mkdir(mode=0o700, parents=True)
    doc = dict(case=case, rounds=rounds, candidate=plan, arms=arms, blocks=[])
    previous = None
    for r in range(1,rounds+1):
        for arm in sequence(arms, r):
            mode = CONTROL if arm == "A" else plan
            overlap = arm == "C"
            with client(timeout=30) as q:
                ready(q)
                require(terminal.input_plan(q) in ((4,0),terminal.INPUT_DEFAULT), "unexpected plan")
                select(q,CONTROL)
                terminal.header_state(q,"CLEAR")
                terminal.header_state(q,"ON")
                q.state(STATE)
            print(case,r,arm,mode,"starting",flush=True)
            # Mimic a fresh launcher, including its one-time token mapping.
            bridge.cache_clear()
            shim = patch.object(terminal,"INPUT_DEFAULT",None) if mode == CONTROL else nullcontext()
            with shim, patch.object(oc.opencode_draft, "OVERLAP_DEFAULT", overlap):
                rows = execute(case, [])
            now = [(row["identity"],row["skipped"],row.get("answer"))
                   for row in rows]
            require(previous is None or now == previous, "IDs, scores, stops or reuse differ")
            previous = now
            with client(timeout=30) as q:
                ready(q)
                require(terminal.input_plan(q) == tuple(map(int,mode.split("-"))), "not applied")
                require(q.status() == (COUNT,1,1), "runtime")
                groups = terminal.prompt_groups(q)
                observed = terminal.input_counts(q,groups,terminal.input_plan(q))
                last = rows[-1]
                g, writes = counts(last["inputs"],last["skipped"],mode)
                require(observed and observed[:3] == (g[8],g[16],writes), "unexpected schedule")
                terminal.batch_status(q,PLAN,groups,terminal.spec_counts(q),observed)
                q.state(STATE)
            doc["blocks"].append(dict(round=r, arm=arm, mode=mode, overlap=overlap, last=observed, rows=rows))
            save(output/"run.partial", doc)
            print(case,r,arm,mode,[(round(x["asked"],3),round(x.get("first_http_s",x.get("display_s")),3))
                               for x in rows],flush=True)
    (output/"run.partial").replace(output/"run.json")
    print("INPUT_CLIENT_OK",case,flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("case", choices=CASES)
    p.add_argument("output", type=Path)
    p.add_argument("--arms", default="ABC", choices=("ABC","BC","AC"))
    p.add_argument("--rounds", type=int, choices=(2,4,6), default=2)
    args = p.parse_args()
    run(args.case,args.output,args.rounds,args.arms)
