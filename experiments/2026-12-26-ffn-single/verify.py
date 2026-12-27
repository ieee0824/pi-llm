"""Check the isolated image and its CPU traces. Never opens the serial port."""
from pathlib import Path
import hashlib
import struct
import subprocess
import sys
import zlib

root = Path(__file__).resolve().parents[2]
tree = Path(sys.argv[1]).resolve()
image = (tree/'base/boot/kernel.img').read_bytes()
crc = f"{zlib.crc32(image):08x}"
print('image',crc,hashlib.sha256(image).hexdigest())
assert len(image) <= 8388608
study = root/'experiments'
arm = study/'2026-12-26-ffn-arm'
for label, p in [('span1',Path(__file__).with_name('gemv4qwenleadbranch.inc')),
                 ('span2',study/'2026-12-26-ffn-issue/gemv4qwenshortback.inc')]:
    code = b''.join(struct.pack('<I', int(x.rstrip(','),0)) for x in p.read_text().split())
    assert image.count(code) == 1 and image.index(code)%8 == 0
    print(label, 'offset', image.index(code), 'bytes',len(code))
src = subprocess.check_output([sys.executable,arm/'make.py'],cwd=arm,text=True)
part = src[src.index('    .global paired\n'):src.index('paired_end:')]
asm = tree/'paired.S'
asm.write_text('.syntax unified\n.arm\n.fpu vfp\n.text\n'+part)
subprocess.run(['clang','--target=arm-none-eabi','-mcpu=arm1176jzf-s','-mfpu=vfp','-mfloat-abi=hard','-c',asm,'-o',tree/'paired.o'],check=True)
subprocess.run(['llvm-objcopy','-O','binary','-j','.text',tree/'paired.o',tree/'paired.bin'],check=True)
code = (tree/'paired.bin').read_bytes()
assert len(code)==416 and image.count(code)==1
print('paired offset',image.index(code),'bytes',len(code))
if sys.argv[2:] == ['--image-only']:
    sys.exit()
control = (tree/'control/boot/kernel.img').read_bytes()
control_crc = f"{zlib.crc32(control):08x}"
print('control',control_crc,hashlib.sha256(control).hexdigest())
assert control_crc != crc
assert (tree/'control/features.txt').read_bytes()==(tree/'base/features.txt').read_bytes()
def files(sub):
    root = tree/'ja'/sub
    return {f.relative_to(root).as_posix():f.read_bytes() for f in root.rglob('*') if f.is_file()}
a,b = files('control'),files('sarashina')
assert a.keys() == b.keys()
assert {k for k in a if a[k]!=b[k]} == {'gemv4qwenspan1.inc','gemv4qwenspan2.inc','src/qwen/accel.rs'}
def trace(log, check):
    lines = log.read_bytes().splitlines()
    if check:
        assert any(b'QEMU ready ' in l and f'image={check} model=be34a60c layout=qw41'.encode() in l for l in lines)
    assert not any(l.startswith((b'ERROR ',b'FAULT ')) for l in lines)
    data = [l for l in lines if l.startswith((b'INPUT ',b'PIECE ',b'TEXT '))]
    tokens = [l.split()[:6] for l in lines if l.startswith(b'TOKEN ')]
    assert len(tokens)==7 and len(data)==9 and all(len(t)==6 for t in tokens)
    stats, = [dict(x.split(b'=',1) for x in l.split()[1:]) for l in lines if l.startswith(b'STATS ')]
    result, = [l.split(b' text=',1)[1] for l in lines if l.startswith(b'RESULT ')]
    return (tokens,data,stats[b'eos'],stats[b'tokens'],result)
for k in ['1.00','1.20']:
    name = f'ones-{k}.log'
    log, = list((tree/'base').glob('qemu.*/'+name))
    ref = study/'2026-12-25-qwen-trio-penalty/sim'/name
    other, = list((tree/'control').glob('qemu.*/'+name))
    assert trace(log,crc)==trace(other,control_crc)==trace(ref,False)
    print(k,'PASS input, 7 top-two IDs and scores, pieces, text, EOS and length')
