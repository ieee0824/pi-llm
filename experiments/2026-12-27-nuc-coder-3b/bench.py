"""Run one isolated NUC client at a time. The default mode only audits saved traces."""
import argparse
from datetime import datetime
import json
from pathlib import Path
import subprocess
from statistics import median

from preflight import HERE, ROOT, audit, questions
import tasks
from check_functions import verify

MODEL3 = "QW41 1929527360 1ef377ed"
CONFIG = {
    "A": (audit.A, ""),
    "B": ("pi-block-avx2-mp", ""),
    "G65": ("pi-block-guide-avx2-mp", "1:65"),
    "G80": ("pi-block-guide-avx2-mp", "1:80"),
}
CLIENT = ["./build/pillm", "nuc", "listen", "--ram", "--addr", "10.0.2.100:24041",
          "--peer", "10.0.2.15", "--trace", "--timeout", "10m"]


def capture(log, args, commands):
    # Only fixed commands from this script and JSON-quoted test inputs are sent.
    # Keep the original trace even on a partial run. Do not overwrite evidence.
    raw = log.with_suffix(".trace")
    print(datetime.now().isoformat(timespec="seconds"), "start", log.stem, flush=True)
    with raw.open("xb") as trace:
        subprocess.run(CLIENT + args, cwd=ROOT, input=("\n".join(commands)+"\n").encode(),
                       stdout=subprocess.DEVNULL, stderr=trace, check=True)
    with log.open("xb") as dst:
        for line in raw.read_bytes().splitlines(keepends=True):
            if not line.startswith(b"PROGRESS "):
                dst.write(line)


def transition(folder, tag, command, before, after, live):
    log = folder / (tag+".log")
    if live and not log.exists():
        capture(log, [], [command, "/detach"])
    states = list(audit.records(log))
    assert len(states) == 3 and states[-1] == "DETACHED", (tag, states)
    assert states[0].startswith("MODEL " + before + " ")
    assert states[1].startswith("MODEL " + after + " ")
    print(tag, states[0], "->", states[1], flush=True)


def measure(folder, tag, phase, route, live, small=False, reverse=False):
    log = folder / (tag+".log")
    kernel, draft = CONFIG[route]
    if live and not log.exists():
        commands = ["/status"]
        prompts = questions(phase)
        for q in (prompts[::-1] if reverse else prompts):
            commands += ["/ask " + json.dumps(q, ensure_ascii=False), "/stats", "/avx"]
        args = ["--reuse", "--code", "--timing", "--length", str(audit.LIMITS[phase]),
                "--kernel", kernel]
        if draft:
            args += ["--draft", draft]
        capture(log, args, [*commands, "/detach"])
    ids = json.loads((HERE/"inputs.json").read_text())[phase]
    shape = {} if small else dict(model=MODEL3, layers=36, body=36*(2560+2048+22016+2048))
    answers = {}
    rows = list(audit.parse(log, phase, kernel, draft, reverse, expected_ids=ids,
                            answers=answers, **shape))
    assert sorted(answers) == list(range(1, len(ids)+1))
    assert all(r["reused"] >= 2 for r in rows[1:]) and rows[0]["reused"] == 0
    audit.display(tag, rows)
    print("first_request_s=%.4f median_total_s=%.4f" %
          (rows[0]["first"], median(r["first"]+r["decode"] for r in rows)), flush=True)
    return rows, answers


def develop(folder, live):
    trials = {}
    for k in CONFIG:
        rows, _ = measure(folder, k, "dev", k, live)
        if trials:
            audit.check(trials["A"], rows)
        trials[k] = rows
    winner = max(trials, key=lambda k: audit.metrics(trials[k])["pps"])
    print("selected", winner, *CONFIG[winner], flush=True)
    return winner


def grade(rows, answers, size):
    passed = []
    for r in sorted(rows, key=lambda x: x["task"]):
        i = r["task"]
        try:
            text = answers[i].decode("utf-8")
        except UnicodeDecodeError:
            result, detail = "encoding", "invalid UTF-8"
        else:
            result, detail = verify(i, text, r["eos"], tasks)
        print(size, i, tasks.TASKS[i-1][0], result, detail)
        if result == "pass":
            passed.append(i)
    print(size, "passed", len(passed), "of", len(rows), passed)
    return passed


def response_times(label, rows):
    """Report observed latency and visible throughput, including prompt processing."""
    elapsed = [r["first"] + r["decode"] for r in rows]
    visible = sum(r["n"] - int(r["eos"]) for r in rows)
    print(f"{label} responses={len(rows)} median_s={median(elapsed):.4f} "
          f"range_s={min(elapsed):.4f},{max(elapsed):.4f} "
          f"output_tokens={visible} output_tokens_per_wall_s={visible/sum(elapsed):.4f}")


def by_question(small, base, best):
    # Repetitions in opposite order are paired with the same question.
    groups = []
    for rows in (small, base, best):
        groups.append([[r for r in rows if r["task"] == i] for i in range(1, 13)])
    print("task predictions_15 predictions_3 median_s_15 median_s_3 pps_15 pps_A pps_W hits_W proposals_W")
    for i, (s, a, w) in enumerate(zip(*groups, strict=True), 1):
        assert len(s) == len(a) == len(w) == 2
        x, y, z = map(audit.metrics, (s, a, w))
        print(i, s[0]["n"], w[0]["n"], f'{x["seconds"]/2:.3f}', f'{z["seconds"]/2:.3f}',
              f'{x["pps"]:.3f}', f'{y["pps"]:.3f}', f'{z["pps"]:.3f}', z["hits"], z["proposed"])


def confirm(folder, winner, live):
    # Start with 3B active. Keep both slots from the first load onwards.
    one = audit.MODEL
    transition(folder, "load15", "/load build/nuc/qwen-1.5b/boot/model.sfm", MODEL3, one, live)
    def trial(tag, route, small=False):
        return measure(folder, tag, "confirm", route, live, small, tag.endswith("2"))

    s1, out15 = trial("S1", "G65", True)
    transition(folder, "swap3", "/swap", one, MODEL3, live)
    a1, out3 = trial("A1", "A")
    if winner == "A":
        w1 = a1
    else:
        w1, _ = trial("W1", winner)
        audit.check(a1, w1)
        w2, _ = trial("W2", winner)
        audit.check(a1, w2)
    a2, _ = trial("A2", "A")
    audit.check(a1, a2)
    if winner == "A":
        w2 = a2
    transition(folder, "swap15", "/swap", MODEL3, one, live)
    s2, _ = trial("S2", "G65", True)
    audit.check(s1, s2)
    transition(folder, "restore3", "/swap", one, MODEL3, live)
    for label, rows in [("1.5B", s1+s2), ("3B A", a1+a2), ("3B "+winner, w1+w2)]:
        audit.display(label, rows)
        response_times(label, rows)
    by_question(s1+s2, a1+a2, w1+w2)
    for tag, small, base, best in [("forward", s1, a1, w1), ("reverse", s2, a2, w2),
                                    ("combined", s1+s2, a1+a2, w1+w2)]:
        def pps(rows):
            return audit.metrics(rows)["pps"]
        print(f"{tag} 3B/1.5B={pps(best)/pps(small):.5f} W/A={pps(best)/pps(base):.5f}")
    old = grade(s1, out15, "1.5B")
    new = grade(a1, out3, "3B")
    print("gained", sorted(set(new)-set(old)), "lost", sorted(set(old)-set(new)))


def main():
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder", type=Path)
    p.add_argument("--live", action="store_true", help="run missing stages over the isolated cable")
    p.add_argument("--dev-only", action="store_true")
    args = p.parse_args()
    if args.live:
        args.folder.mkdir(exist_ok=True, parents=True)
    winner = develop(args.folder, args.live)
    if not args.dev_only:
        confirm(args.folder, winner, args.live)


if __name__ == "__main__":
    main()
