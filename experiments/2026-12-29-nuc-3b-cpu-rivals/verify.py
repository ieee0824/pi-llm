"""Recheck every archived run without contacting the NUC or the network."""
import contextlib
import io
import json
from pathlib import Path
import sys
import tempfile

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import importlib.util
from rivals import require


def local(name):
    # Earlier studies also have modules named report or archive.
    spec=importlib.util.spec_from_file_location("cpu_"+name,HERE/(name+".py"))
    module=importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


archive,report,isa=map(local,("archive","report","isa"))


def series(base):
    stable={}
    answers=0
    comparisons=0
    for receipt in sorted(base.glob("*/control.json")):
        path=receipt.parent
        config=json.loads(receipt.read_text())
        stage,modes=config["stage"],config["modes"]
        archive.archive(path,stage,modes)
        rows,times=report.gather(path,stage,modes)
        with contextlib.redirect_stdout(io.StringIO()) as f:
            report.describe(rows,modes[0])
        require((path/"report.txt").read_text()==f.getvalue(),("report",path))
        with tempfile.TemporaryDirectory() as out:
            for file,records in (("passes.csv",rows),("projections.csv",times)):
                dst=Path(out)/file
                report.table(dst,records)
                require(dst.read_bytes()==(path/file).read_bytes(),("timing table",path,file))
        with (path/"observations.jsonl").open() as observations:
            for line in observations:
                d=json.loads(line)
                answers+=1
                data=d["wire"]
                if stage in ("shadow","gqacheck"):
                    continue
                prompt=data[0]
                if prompt in stable:
                    comparisons+=1
                require(stable.setdefault(prompt,data)==data,("cross-run prediction differs",path))
    print("Checked",answers,"answers,",comparisons,"repeated full responses,",len(stable),"prompts")
    require(comparisons>0,"no comparisons")


def main():
    runs=HERE/"runs"
    for log in sorted(runs.glob("isa*.log")):
        with contextlib.redirect_stdout(io.StringIO()) as f:
            isa.audit(log,depth=log.stem!="isa27",gqa="> GQACHECK " in log.read_text())
        require(f.getvalue()==log.with_suffix(".txt").read_text(),("ISA",log))
    for receipt in sorted(runs.glob("*/control.json")):
        path=receipt.parent
        with (path/"observations.jsonl").open() as f:
            sample=json.loads(next(f))
        if "gqa" in sample:
            # The host run name ends in the EFI number, e.g. cores30.
            raw=(runs/("isa"+path.name[-2:]+".log")).read_text().splitlines()
            expected=isa.topology(next(line for line in raw if line.startswith("TOPO ")))
            actual=tuple(map(int,sample["gqa"].split()[1:4]))
            require(actual==expected,("processor IDs",path))
    series(runs)


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    main()
