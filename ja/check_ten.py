"""Run against a freshly booted Pi Zero W. Pass --hundred for the 100M image."""
from pathlib import Path
import re
import subprocess
import sys
import time

merged = '--merged' in sys.argv
hundred = '--hundred' in sys.argv or merged
version = 'ja-wm45' if merged else 'ja-wm100' if hundred else 'ja-wm10'
out = Path('build/merged' if merged else 'build/hundred' if hundred else 'build/ten')
out.mkdir(exist_ok=True, parents=True)


def call(*args):
    return subprocess.check_output([sys.executable, 'mac.py', *args], timeout=120 if hundred else 60).decode().splitlines()


def read_story(lines, prompt):
    header, text, stats, done = lines
    assert header == "pi-llm / "+version and done == "[done]"
    assert text.startswith(prompt) and len(text) > len(prompt)
    match = re.fullmatch(r"\[stats tokens=(\d+) us=(\d+)\]", stats)
    assert match
    tokens, us = map(int, match.groups())
    chars = len(text)-len(prompt)
    assert 0 < tokens <= chars <= (2 if hundred else 6)*tokens and us > 0
    print(text)
    print(f"{tokens} tokens, {chars} chars, {us} us, {tokens*1e6/us:.2f} tok/s, {chars*1e6/us:.2f} chars/s")
    return tokens, chars, us


ping = call("--ping")
print(ping)
assert version+" stats-v1" in ping[0]
startup = call("--replay")
read_story(startup, "吾輩は猫である。" if hundred else "ある日、小さなロボットは")
if (out/'kernel.log').exists():
    assert startup[1] == (out/'kernel.log').read_text().splitlines()[1]
    print('Boot text matches QEMU')
total = [0,0,0]
for label,prompt in [
    ('cat','ある日、黒猫は'),
    ('space','昔々、あるところに、宇宙飛行士がいました。ある日、'),
    ('pc','ある日、小さなロボットは新しいコンピューターを組み立てました。'),
    ('new','北海道に住むプログラマーは'),
]:
    start = time.monotonic()
    lines = call(prompt)
    wall = time.monotonic()-start
    result = read_story(lines,prompt)
    total = [a+b for a,b in zip(total,result)]
    assert call("--replay") == lines
    print(f"USB wall {wall:.3f}s, replay identical",flush=True)
    (out/f'{label}.txt').write_text('\n'.join(lines)+'\n')
print(f"Total {total[0]*1e6/total[2]:.2f} tok/s, {total[1]*1e6/total[2]:.2f} chars/s")
