"""Export numeric counters only, checking the source runs against PR #66."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
BEFORE = HERE.parent / "2027-01-01-nuc-qwen4-input"
sys.path.insert(0, str(BEFORE))
from report_input import require, summary, write_summary
from report_opencode import summarize


def read(path):
    return json.loads(path.read_text())


def select(row, names):
    return {k: row[k] for k in names.split()}


def archive(source):
    expected = read(BEFORE / "holdout.json")["runs"]
    board = {}
    for case in ("gcd", "tickets", "sensors"):
        doc = read(source / case / "run.json")
        require(summary(doc) == expected[case], "changed holdout")
        series = board[case] = []
        for r in doc["rows"]:
            if r["audit"] or r["mode"] != "16-127":
                continue
            require(not r["identity"]["eog"] and r["predictions"] == 16, "unexpected completion")
            data = select(r, "round step inputs skipped predictions hz first_s skip_s phase decode qsa experts")
            series.append(dict(data, ticks=r["stats"]["ticks"], decode_s=15/r["tps"]))
    clients = {}
    for case, ref in read(BEFORE / "opencode.json").items():
        doc = read(source / case / "run.json")
        require(doc["candidate"] == ref["candidate"] == "16-127"
                and summarize(doc) == ref["steps"], "changed OpenCode trial")
        for block in doc["blocks"]:
            if block["arm"] != "C":
                continue
            for step, r in zip(ref["steps"], block["rows"], strict=True):
                fields = "inputs skipped predictions asked total_s done_s encode_s prepare_s prime_s config_s"
                if case in ("chat", "agent"):
                    fields += " to_http_s setup_s first_http_s cli_symbol_s"
                else:
                    fields += " display_s" if case == "tui" else " first_http_s"
                clients.setdefault(case+"_"+step, []).append(select(r, fields))
    return dict(board=board, clients=clients)


def measurements(source):
    cases = ("boundary", "inventory", "calendar", "draft-inventory", "draft-calendar")
    data = {case: read(source / case / "run.json") for case in cases}
    data.update({name: read(source / (name+".json")) for name in ("display", "chunks", "link")})
    return data


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("source", type=Path)
    ap.add_argument("output", type=Path)
    ap.add_argument("--board", action="store_true", help="export this study instead of the prior logs")
    args = ap.parse_args()
    write_summary(args.output, (measurements if args.board else archive)(args.source))
