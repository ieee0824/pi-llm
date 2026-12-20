"""Compare QEMU elapsed time, not simulated ARM cycles or real Pi throughput."""
from pathlib import Path
import re, sys, subprocess, statistics
results={'hundred':[], 'merged':[]}
for i in range(4):
    for name in (list(results) if i%2==0 else list(results)[::-1]):
        folder=Path('build')/name
        subprocess.run([sys.executable,'test.py',str(folder/'fixed.img'),'吾輩は猫である。'],
                       check=True,stdout=subprocess.DEVNULL)
        text=(folder/'fixed.log').read_text()
        if i:
            assert text.splitlines()[1]==(folder/'fixed0.log').read_text().splitlines()[1]
        (folder/f'fixed{i}.log').write_text(text)
        us=int(re.search(r'\[stats tokens=16 us=(\d+)\]', text)[1])
        results[name].append(16e6/us)
        print(name,i+1,us,round(16e6/us,3))
a,b=map(statistics.median,results.values())
print(f'QEMU median (tok/s) 100M {a:.3f}, 45M {b:.3f}, ratio {b/a:.3f}')
