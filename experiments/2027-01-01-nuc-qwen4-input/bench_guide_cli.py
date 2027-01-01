"""Different OpenCode launches may reuse only the one verified tool header."""
import argparse
from pathlib import Path
import sys
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parent))
from bench_opencode import STATE, bridge, client, oc, observe, ready, require, save, terminal, trial
from verify_cli import CASES

TASKS = (
    ("count_odd", "count odd integers in values"),
    ("square_all", "return a list of the squares of all numbers in values"),
    ("count_zero", "count zeros in values"),
    ("sum_abs", "return the sum of absolute values of the numbers in values"),
)


def run(folder):
    require(terminal.INPUT_DEFAULT and oc.PUBLIC_GUIDE, "expected validated plan and guide")
    folder.mkdir(mode=0o700,parents=True)
    doc = dict(plan=terminal.INPUT_DEFAULT,rows=[])
    references = {}
    # Each pair cold->warm is two DIFFERENT questions in independent
    # sessions. Reverse the questions on the second pass for fair comparisons.
    for n,k in enumerate((0,1,2,3,3,2,1,0)):
        name, goal = TASKS[k]
        text = (f"Do not use tools. Return only Python code for a function {name}(values) to {goal}. "
                "No markdown, import, examples, tests or explanation.")
        public = bool(n % 2)
        with client(timeout=30) as q:
            ready(q)
            require(terminal.input_plan(q) in ((4,0),terminal.INPUT_DEFAULT), "custom plan")
            if not public:
                terminal.header_state(q,"CLEAR")
                terminal.header_state(q,"ON")
            require(q.guide_state() == public, "wrong starting header")
        row = dict(task=name,public=public)
        print("CLI",n,name,"reuse" if public else "cold",flush=True)
        bridge.cache_clear()
        obs = []
        with patch.dict(CASES,agent=(text,name.encode(),(True,False))), observe(obs):
            trial("agent",True,row,None)
        require(len(obs) == 1, "unexpected number of questions")
        row.update(obs[0])
        require(row["receipt"] == ("guide" if public else "cold") and
                row["skipped"] == (256 if public else 0) and not row["fixed"], "wrong input reuse")
        require(references.setdefault(name,row["identity"]) == row["identity"], "outputs or input changed")
        with client(timeout=30) as q:
            ready(q)
            require(terminal.input_plan(q) == terminal.INPUT_DEFAULT and q.guide_state(), "missing header")
            q.state(STATE)
        print("first token %.3f s, content %.3f s" % (row["asked"],row["first_http_s"]),flush=True)
        doc["rows"].append(row)
        save(folder/"run.partial",doc)
    (folder/"run.partial").replace(folder/"run.json")
    print("INPUT_GUIDE_CLI_OK")


if __name__ == "__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    run(p.parse_args().out)
