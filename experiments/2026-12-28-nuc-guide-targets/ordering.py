"""Diagnostic only. Restore the old *initial permutation*, then run the original Adam updates."""
from hashlib import sha256
import json
from pathlib import Path
import struct
import subprocess
import sys
from tempfile import TemporaryDirectory

from train import BASE, HERE, ROOT, WORK, sub

SOURCE = ROOT / "build/nuc/coder3b/train"
ORIGINAL = "d4223daedebaf5a5303bfc8ad2f65e2d1216d015344c0b2beb2b82b7bc4d2a03"


def interleave(counts, batch=32):
    # rows for training start at the second prediction, never the first one.
    indexes = []
    offset = 0
    for length in counts:
        indexes.append(range(offset, offset+length))
        offset += length
    result = []
    for i in range(0, len(counts), batch):
        group = indexes[i:i+batch]
        for t in range(max(map(len,group))):
            result.extend(row[t] for row in group if t < len(row))
    assert sorted(result) == list(range(offset))
    return result


def initial(folder):
    requests = (SOURCE/"inputs.json").read_bytes()
    assert sha256(requests).hexdigest() == "d72fb14ed8b28908b23e34b023b25164530c7fa349d52e71a4e1cc24ccf82ac3"
    prompts = json.loads(requests)[1:]
    ids = json.loads((BASE/"train.ids.json").read_bytes())
    assert len(prompts) == len(ids) == 320
    counts = []
    digest = sha256()
    with (folder/"records.bin").open("rb") as f:
        for i in sorted(range(320),key=lambda j:len(prompts[j])):
            prefix = f.read(12)
            j,n,y = struct.unpack("<III",prefix)
            assert i == j and len(ids[i]) == n+1 and y == ids[i][0]
            counts.append(n)
            digest.update(prefix)
            digest.update(f.read(n*4*(4096+2)))
        assert not f.read(1)
    assert digest.hexdigest()=="f8e997886aba7b56751c4426ca3d1b59b64b64b3005abe51a12a7581329b5364"
    order = interleave(counts)
    assert len(order)==25882
    return order


def main(folder):
    order = initial(folder)
    print("legacy permutation", len(order), "moved", sum(i!=j for i,j in enumerate(order)), flush=True)
    with TemporaryDirectory(dir=WORK) as tmp:
        root=Path(tmp).resolve()
        ops=sub((WORK/"ops.go").read_text(), "order[j] = j", "order[j] = legacy[j]")
        (root/"ops.go").write_text(ops+"\nvar legacy = [...]int{"+",".join(map(str,order))+"}\n")
        for name in ("product_darwin.go","reader.go","targets.go"):
            (root/name).write_bytes((WORK/name).read_bytes())
        subprocess.run(["go","build","-p","1","-buildvcs=false","-o","fit","reader.go",
                        "ops.go","targets.go","product_darwin.go"],cwd=root,check=True)
        log=subprocess.check_output([root/"fit",folder,root,"TN","42"],text=True)
        print(log,end="")
        baseline=(HERE.parent/"2026-12-27-nuc-coder-3b/fit.log").read_text()
        data=(root/"TN-42.bin").read_bytes()
        original=(SOURCE/"guide.bin").read_bytes()
        assert sha256(original).hexdigest()==ORIGINAL and len(original)==len(data)==823296
        epochs=[k for k in baseline.splitlines() if k.startswith("epoch=")]
        got=[k for k in log.splitlines() if k.startswith("epoch=")]
        assert len(epochs)==len(got)==16
        epochs_equal=sum(s==t for s,t in zip(got,epochs,strict=True))
        different=sum(x!=y for x,y in zip(original,data,strict=True))
        print("epochs_equal",epochs_equal,"bytes_different",different)
        assert epochs_equal==16 and different==0


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    assert interleave([2,3,1,0,1],2)==[0,2,1,3,4,5,6]
    main(Path(sys.argv[1]).resolve())
