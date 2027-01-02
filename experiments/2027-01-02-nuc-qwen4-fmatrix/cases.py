"""Pinned code tasks. Only 'merge' participates in selecting a kernel."""
from functools import cache
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
sys.path.insert(0, str(HERE.parent / "2027-01-02-nuc-qwen4-index-reuse"))
from bench_index import digest, require, terminal, valid_question
from probe import SUFFIX

from plan import DEV, FRESH, INPUTS
SHORT = {
    DEV: ("Implement merge_intervals(pairs) in Python. Return sorted disjoint closed "
          "intervals, merging overlaps and shared endpoints. Do not mutate the input. "
          "Include tests for nested intervals. Code only."),
    "go": ("Write a Go function shortestPath(grid []string, from, to [2]int) [][2]int "
           "using BFS to return a shortest four-neighbor path including both endpoints. "
           "A '#' cell is blocked. Return nil if unreachable. Include a test. Code only."),
    "rust": ("Rustで、昇順の整数スライスの中で指定した値と一致する範囲を、二分探索を2回使って"
             "半開区間で返す関数を実装してください。該当しない場合は挿入位置の空区間を返し、"
             "空配列と重複のテストも付けてください。コードのみ。"),
}


def routes(count):
    edges = []
    for i in range(count):
        a = (37*i + 11) % 97
        b = (a + 1 + (19*i) % 95) % 97
        minutes = 1 + (i*53 + i//13) % 89
        edges.append(f'    ("S{a:02}", "S{b:02}", {minutes}),')
    return ("Complete the Python module below. Implement earliest_arrival with a "
            "priority queue and predecessor map. Each directed link has an integer "
            "travel time in minutes. Ignore all links incident on a closed station. "
            "Return the total and a shortest itinerary, or None if unreachable. "
            "Provide the function and two tests only, without copying the table. Use only the standard library.\n\n"
            "LINKS = [\n" + "\n".join(edges) + "\n]\n\n"
            "def earliest_arrival(start: str, end: str, closed: set[str]):\n")


@cache
def case(name):
    limit = 64 if name == DEV else 96
    if name == "routes":
        ids = terminal.encode_question(routes(250), limit)
        require(len(ids) == 4096, "unexpected long fixture")
    else:
        ids = terminal.encode_question(SHORT[name], limit)
    valid_question(ids, limit)
    require(ids[-len(SUFFIX):] == SUFFIX, "changed template")
    require((len(ids), limit, digest(ids)) == INPUTS[name], "unpinned input")
    return ids, limit


if __name__ == "__main__":
    for name in (DEV, *FRESH):
        ids, limit = case(name)
        print(name, len(ids), limit, digest(ids))
