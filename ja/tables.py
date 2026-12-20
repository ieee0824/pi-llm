import math, sys
from pathlib import Path
from codec import DEFAULT, VOCAB, WM_VOCAB, encode

merged = "--merged" in sys.argv
hundred = "--hundred" in sys.argv or merged
ten = "--ten" in sys.argv or hundred
wm = "--wm" in sys.argv or ten
head = 32 if ten else 16
if ten:
    if hundred:
        import hundred_codec as ten_codec
        print("#define PERIOD_ID",ten_codec.ids()['。'])
    else:
        import ten_codec
    VOCAB = list(ten_codec.ids())
    assert len(VOCAB) == (8189 if hundred else 4093)
    assert all(len(t.encode())<=18 and '"' not in t for t in VOCAB)

if wm:
    if not ten: VOCAB = WM_VOCAB
    DEFAULT = "吾輩は猫である。" if hundred else "ある日、小さなロボットは"
    print("#define WM_END",len(VOCAB)+3)
    folder = "merged" if merged else "hundred" if hundred else "ten" if ten else "wm"
    print("#define WM_BYTES",Path(f"ja/{folder}/weights.bin").stat().st_size)

print("static const int prompt[] = {" + ",".join(map(str,[1]+(ten_codec.encode(DEFAULT) if ten else encode(DEFAULT,wm=wm))))+"};")
print("static const char piece[%d][%d] = {" % (8192 if hundred else 4096 if ten else 576 if wm else 256,9 if hundred else 19 if ten else 4))
for i,c in enumerate(VOCAB,3):
    print(f'[{i}]="{c}",')
print("};\nstatic const float rope[112][%d] = {" % head)
for pos in range(112):
    vals = [fn(pos/(10000**(2*j/head))) for j in range(head//2) for fn in (math.cos,math.sin)]
    print("{"+",".join(map(str,vals))+"},")
print("};")
