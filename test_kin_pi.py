"""Run actual boot image on raspi0, feed the same frame parser as USB."""
import json,select,subprocess,time,sys
from pathlib import Path
from kin_usb import encode,frame,words
p=subprocess.Popen(['qemu-system-arm','-M','raspi0','-display','none','-serial','stdio','-bios','build/kinpi/kernel.img'],stdin=subprocess.PIPE,stdout=subprocess.PIPE,bufsize=0)
def check(expected,request=None):
    if request:
        p.stdin.write(request)
    d=b''
    deadline=time.monotonic()+12
    while b'[done]\r\n' not in d:
        if time.monotonic()>deadline or p.poll() is not None:raise RuntimeError(d)
        if select.select([p.stdout],[],[],.5)[0]:d+=p.stdout.read(4096)
    assert d.decode().splitlines()==['pi-llm / ja-wm4k kin-v1',expected,'[done]'],d
    print(expected,flush=True)
try:
    check('書斎')
    check('玄関',encode(['本:持ち主:太郎','太郎:親:結衣','結衣:場所:玄関'],'本:持ち主:親:場所'))
    rows=Path('ja/kin/test.jsonl').read_text().splitlines()
    for line in rows[::1 if '--all' in sys.argv else 144]:
        r=json.loads(line)
        check(r['answer'],frame(r['facts'],r['question']))
finally:
    p.terminate()
    p.wait()
