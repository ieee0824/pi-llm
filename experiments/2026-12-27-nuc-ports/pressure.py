"""Sensitivity to dispatch width and register dependencies in an L1 model."""
import csv
from pathlib import Path
import subprocess
import json
import sys


def simulate(path):
    cmd=["llvm-mca","-mtriple=x86_64","-mcpu=tigerlake","-iterations=100",
         "-bottleneck-analysis","-json",str(path)]
    region, = json.loads(subprocess.check_output(cmd))["CodeRegions"]
    return region["BottleneckAnalysis"]


def analyze(folder):
    yield ("name","cycle_est","p015_avg_pct","p6_pct","p23_avg_pct","dispatch6_pct",
           "reg_pressure_pct","mem_dep_pct","resource_pressure_pct","wid5_delta_pct",
           "opcodes","broadcast_mem","broadcast_reg","vmovd","maddwd","maddubsw","stack_bytes")
    for r in csv.DictReader((folder/"summary.csv").open()):
        name=r["name"]
        b=simulate(folder/(name+".s"))
        cycle=float(r["cycles"])
        assert b["TotalCycles"]==round(100*cycle)
        data=list(csv.DictReader((folder/(name+".csv")).open()))
        body=[row["instruction"] for row in data]
        def port(ports):
            return 100*sum(float(r["p"+p]) for p in ports)/len(ports)/cycle
        def freq(key):
            return 100*b[key]/b["TotalCycles"]
        def count(instruction):
            return sum(s.split()[0]==instruction for s in body)
        def bcast(mem):
            return sum(s.startswith(("vbroadcastss","vpbroadcastd")) and ("[" in s)==mem for s in body)
        yield (name,cycle,*(round(v,2) for v in (
               port("015"),port("6"),port("23"),100*float(r["uops"])/6/cycle,
               freq("RegisterDependencyCycles"),freq("MemoryDependencyCycles"),freq("ResourcePressureCycles"),
               100*(float(r["dispatch5_cycles"])/cycle-1))),
               len(set(s.split()[0] for s in body)),bcast(True),bcast(False),count("vmovd"),
               count("vpmaddwd"),count("vpmaddubsw"),32*(int(r["spills"])+int(r["reloads"])))


def normalized(folder):
    """Per-port demand/estimated cycle, separately for each scheduler model."""
    def read(name):
        with (folder/(name+".csv")).open() as f:
            return {r["name"]:r for r in csv.DictReader(f)}

    mca = read("summary")
    uica = read("uica")
    sim = read("uica_ports")
    assert len(mca) == 23 and mca.keys() == uica.keys() == sim.keys()
    labels = [f"p{i}" for i in range(10)]
    yield ("name","model","cycles",*(p+"_pct" for p in labels))
    for name in mca:
        for model, cycles, counts in (("MCA", mca[name]["cycles"], mca[name]),
                                      ("uiCA", uica[name]["predicted"], sim[name])):
            capacity = float(cycles)
            values = [float(counts[p]) for p in labels]
            assert capacity > 0 and min(values) >= 0
            if model == "uiCA":
                assert abs(sum(values) - float(counts["executed"])) <= 0.06
            # Simulated throughput and port frequencies may refer to
            # different windows. Preserve values slightly over 100%.
            yield (name, model, capacity, *(round(100*v/capacity,2) for v in values))


if __name__=="__main__":
    import argparse
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path)
    parser.add_argument("--normalized", action="store_true", help="use only saved MCA and uiCA CSVs")
    args = parser.parse_args()
    generate = normalized if args.normalized else analyze
    csv.writer(sys.stdout,lineterminator="\n").writerows(generate(args.folder))
