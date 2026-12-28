"""Recheck teacher boundaries, training counts and optional local head binaries."""
from collections import Counter
from hashlib import sha256
import json
from pathlib import Path
import re
import struct
import sys

HERE = Path(__file__).resolve().parent
D = 2048
INPUT = "d72fb14ed8b28908b23e34b023b25164530c7fa349d52e71a4e1cc24ccf82ac3"


def check(folder, heads=None):
    raw = (folder/"train.ids.json").read_bytes()
    ids = json.loads(raw)
    assert len(ids) == 320
    for seq in ids:
        assert 1 <= len(seq) <= 112 and all(0 <= x < 151643 for x in seq[:-1])
        assert 0 <= seq[-1] < 151665 and (seq[-1] in (151643,151645) or len(seq) == 112)
    teacher = (folder/"teacher.log").read_text().splitlines()
    assert teacher[0] == f"sanity [17, 151645] prompts 320 input_sha256 {INPUT}"
    assert teacher[-2] == f"ids_sha256={sha256(raw).hexdigest()}"
    assert re.fullmatch("teacher_sha256=[a-f0-9]{64}",teacher[-1])
    counts = [tuple(map(int,re.match(r"done=(\d+) examples=(\d+) ",line).groups()))
              for line in teacher[1:-2]]
    assert [v for v, _ in counts] == list(range(32,321,32))
    total = sum(len(seq)-1 for seq in ids)
    assert counts[-1][1] == total
    print("requests",len(ids),"teacher rows",total,"bytes",12*len(ids)+(2*D+2)*4*total)
    for name in ("ind2","ind3","dep2","dep3"):
        step = int(name[-1])
        cols = D*(step+1 if name.startswith("dep") else 2)
        tokens = Counter(t for seq in ids for t in seq[step:])
        n = sum(tokens.values())
        log = (folder/f"fit-{name}.log").read_text().splitlines()
        assert log[0] == f"head={name} features={cols} hidden=256 rows={n} epochs=16 seed=42,15"
        assert len(log) == 18
        for epoch, line in enumerate(log[1:-1],1):
            match = re.fullmatch(fr"epoch={epoch} training_token_hits=(\d+)/{n}",line)
            assert match and 0 <= int(match[1]) <= n
        size = (cols+1024)*256*5//8+4096
        result = re.fullmatch(fr"head={name} bytes={size} sha256=([a-f0-9]{{64}}) elapsed=\S+",log[-1])
        assert result
        if heads:
            binary = (heads/f"{name}.bin").read_bytes()
            assert len(binary) == size and sha256(binary).hexdigest() == result[1]
            # Ties in train.go are broken by ascending id, including unused labels.
            classes = sorted(range(151665),key=lambda x: (-tokens[x],x))[:1023]+[0xffffffff]
            assert list(struct.unpack("<1024I",binary[-4096:])) == classes
        print(name,"rows",n,"bytes",size,"sha256",result[1])


if __name__ == "__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    check(HERE, Path(sys.argv[1]) if len(sys.argv)>1 else None)
