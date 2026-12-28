"""uops.info and uiCA/TGL on the 12 loops from the private VBMI guests."""
from pathlib import Path
import csv
import re
import sys

from candidates import HERE, SWAP, WORK, CHAINS, BASE
sys.path.insert(0,str(HERE.parent / "2026-12-27-nuc-ports"))
import xsim


def forms(xml):
    sys.path.insert(0, str(BASE))
    import forms as instr
    assert xsim.digest(xml.read_bytes())==xsim.SOURCE
    instr.forms = lambda: ("VPMULTISHIFTQB (ZMM, ZMM, ZMM)", "VPMULTISHIFTQB (ZMM, K, ZMM, ZMM)",
                           "VPDPWSSD (ZMM, ZMM, M32_1to16)", "VPANDD (ZMM, ZMM, ZMM)")
    instr.get(xml)


def simulate(tool, folder):
    xsim.DATA = folder
    names = {f"c{k}w{w}" for k in CHAINS for w in range(1,5)}
    for row in xsim.run_sim(tool, folder, expected_names=names):
        if row[0]=="name":
            yield (*row, "lsd")
        else:
            details = (folder/(row[0]+".txt")).read_text()
            match = re.search(r"^  - LSD: ([0-9.]+)$", details, re.M)
            assert bool(row[10]) != bool(match)
            yield (*row, match[1] if match else "")


def run(tool, folder):
    for filename, items in (("schedule", simulate(tool, folder)), ("schedule-ports", xsim.port_usage(folder))):
        with (folder/(filename+".csv")).open("w", newline="") as stream:
            w = csv.writer(stream, lineterminator="\n")
            for row in items:
                w.writerow(row)
                stream.flush()
                print(*row,flush=True)


def report(folder):
    def table(name, root):
        return {r["name"]:r for r in xsim.read(root/(name+".csv"))}
    linked = table("linked",folder)
    prev = table("schedule",SWAP)
    src = table("schedule-code",SWAP)
    old_ports = table("schedule-ports",SWAP)
    sim = table("schedule",folder)
    slots = table("schedule-ports",folder)
    assert len(linked)==len(sim)==len(slots)==12
    assert linked.keys()==sim.keys()==slots.keys()
    for width in range(1,5):
        old = "zswappf"+str(width)
        ref = float(prev[old]["predicted"])
        for chain in (0, *CHAINS):
            name = f"c{chain}w{width}" if chain else old
            s = sim[name] if chain else prev[name]
            p = slots[name] if chain else old_ports[name]
            code = linked[name] if chain else src[name]
            cycles = float(s["predicted"])
            placements = [float(prev[old]["at"+offset])/float(s["at"+offset])
                          for offset in ("0","16","32","48")]
            assert float(s["port_limit"]) > 0 and float(p["p4"])==float(p["p9"])==0
            yield dict(name=name, width=width, chains=chain or 4,
                       vector_registers=12+width*(1+(chain or 4)),
                       instructions=code["instructions"], size=code["bytes"],
                       executed=p["executed"], p0=p["p0"], p5=p["p5"], predicted=cycles,
                       simple=s["simple_front_end"], dependency=s["dependency_limit"],
                       bottleneck=s["bottleneck"], ratio=round(ref/cycles,6),
                       placement_min=round(min(placements),6), placement_max=round(max(placements),6))


def estimate(folder):
    # Extreme opportunity bound, pretending that the *entire* burst scales
    # with the simulated dot loop. Never substitute for on-board throughput.
    events = xsim.read(HERE.parent/"2026-12-28-nuc-3b-multistep/board/dev/bursts.csv")
    work = {w:[int(e["elapsed_ns"]) for e in events if e["port"]=="zswap"
               and e["draft"]=="2:50:dep-90-70" and int(e["width"])==w] for w in range(1,5)}
    assert [len(v) for v in work.values()]==[132,212,38,0]
    ms = [sum(values)/1e6 for values in work.values()]
    rates = {r["name"]:float(r["ratio"]) for r in report(folder)}
    for chain in CHAINS:
        for start in (1,2,3):
            after = sum(t/rates[f"c{chain}w{w}"] if w>=start else t for w,t in enumerate(ms,1))
            yield dict(chains=chain, from_width=start, measured_ms=round(sum(ms),6),
                       estimated_ms=round(after,6), relative=round(sum(ms)/after,6))


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    action,*args=sys.argv[1:]
    if action=="forms":
        forms(Path(args[0]))
    elif action=="simulate":
        run(Path(args[0]).resolve(),WORK)
    elif action in ("report", "estimate"):
        data=list((report if action=="report" else estimate)(Path(args[0]) if args else HERE))
        out=csv.DictWriter(sys.stdout,fieldnames=data[0],lineterminator="\n")
        out.writeheader()
        out.writerows(data)
    else:
        raise ValueError(action)
