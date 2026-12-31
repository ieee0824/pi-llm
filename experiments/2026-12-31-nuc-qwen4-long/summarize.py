"""Compare saved board and reference data without connecting to the NUC."""
import json
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from long import bench, make_input
from layout import require


def summary(directory):
    def read(name):
        return json.loads((directory/name).read_text())

    trials = {key: read(f"board/{key}.json") for key in ("before", "batch", "single", "edge", "after")}
    bench.match(trials["before"], bench.originals()["twice"])
    bench.match(trials["before"], trials["after"])
    bench.match(trials["batch"], trials["single"])
    for key in ("batch", "single", "edge"):
        r = trials[key]
        n = 4096 if key == "edge" else 3073
        require((r["input"], r["limit"]) == make_input(n, 4097-n), "unexpected input")
        require(len(r["tokens"]) == r["limit"], "incomplete generation")
        require(r["stats"]["entered"] == r["stats"]["restored"], "unbalanced state")
    ref = read("ref-edge/result.json")
    edge = trials["edge"]
    require(edge["input"] == ref["input"], "different reference prompt")
    keep = ("first_s", "tps", "visible", "total_s", "eog", "sha256", "prefix", "prefill")
    rows = {name: {**{k: r[k] for k in keep}, "positions": len(r["input"])+len(r["tokens"])-1,
                   "logits": r["stats"]["logits"], "routes": r["stats"]["routes"]}
            for name, r in trials.items()}
    return dict(trials=rows, reference=dict(seconds=ref["process_s"], sha256=ref["sha256"],
                                           same_top_id=edge["tokens"][0][0] == ref["tokens"][0][0],
                                           same_top_two=edge["tokens"] == ref["tokens"],
                                           same_scores=edge["sha256"] == ref["sha256"]))


if __name__ == "__main__":
    print(json.dumps(summary(Path(sys.argv[1])), indent=2))
