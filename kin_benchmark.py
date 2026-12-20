"""Measure Pi-LLM kin-v1 over one persistent USB CDC connection."""
import csv,json,os,select,termios,time,tty,statistics,math
from pathlib import Path
from mac import find_port,write_all
from kin_usb import frame,encode

dest=Path('build/kinpi')/time.strftime('usb-%Y%m%d-%H%M%S')
dest.mkdir(parents=True,exist_ok=False)
rows=[json.loads(line) for line in Path('ja/kin/test.jsonl').read_text().splitlines()]
assert len(rows)==1728
def exchange(request,marker=b'\r\n[done]\r\n'):
    response=b''
    start=time.perf_counter_ns()
    write_all(fd,request)
    while marker not in response:
        if not select.select([fd],[],[],10)[0]:raise TimeoutError(response)
        chunk=os.read(fd,4096)
        if not chunk:raise IOError('USB disconnected')
        response+=chunk
    ms=(time.perf_counter_ns()-start)/1e6
    return response.decode().splitlines(),ms
def ask(data):
    lines,ms=exchange(data)
    if len(lines)!=3 or lines[0]!='pi-llm / ja-wm4k kin-v1' or lines[2]!='[done]':
        raise ValueError(lines)
    return lines[1],ms
def stats(values):
    return dict(n=len(values),mean_ms=statistics.mean(values),median_ms=statistics.median(values),
        p95_ms=sorted(values)[math.ceil(.95*len(values))-1],max_ms=max(values),qps=1000/statistics.mean(values))

def bench():
    ping,ms=exchange(b'!',b'\n')
    print(dest,ping,flush=True)
    assert ping==['Pi-LLM ready kin-v1 ja-wm4k seed42']
    with (dest/'measurements.csv').open('w') as f:
        w=csv.writer(f)
        w.writerow(['phase','index','task','hops','bytes_out','expected','answer','ms'])
        def measure(phase,i,task,hops,data,expected):
            answer,elapsed=ask(data)
            w.writerow([phase,i,task,hops,len(data),expected,answer,elapsed])
            return elapsed,answer==expected
        results=dict(device=ping[0])
        times=[]
        for i in range(50):
            response,elapsed=exchange(b'!',b'\n')
            assert response==ping
            times.append(elapsed)
            w.writerow(['ping',i,'',0,1,ping[0],response[0],elapsed])
        results['ping']=stats(times)
        # This question shares no facts with the boot demo.
        sample=encode(['鍵:持ち主:花子','鍵:持ち主:翔','翔:親:太郎','太郎:場所:台所','花子:親:葵','葵:場所:玄関'],'鍵:持ち主:親:場所')
        vals=[]
        for i in range(101):
            t,ok=measure('short',i,'鍵の持ち主の親の場所',3,sample,'台所')
            assert ok
            vals.append(t)
        results['first_short_ms']=vals[0]
        results['repeat_short']=stats(vals[1:])
        print(results,flush=True)
        for phase in ['first','repeat']:
            times=[]; correct=0; per={}
            for i,r in enumerate(rows):
                t,ok=measure(phase,i,r['task'],len(r['question'])-1,frame(r['facts'],r['question']),r['answer'])
                times.append(t);correct+=ok
                per.setdefault(r['task'],[]).append(t)
                if i%144==143:
                    f.flush()
                    print(phase,i+1,correct,r['task'],round(statistics.mean(times[-144:]),3),flush=True)
            results[phase]=dict(**stats(times),correct=correct,per_task={k:stats(v) for k,v in per.items()})
            (dest/'summary.json').write_text(json.dumps(results,ensure_ascii=False,indent=2))
            print(phase,stats(times),correct,flush=True)
if __name__=='__main__':
    port=find_port()
    fd=os.open(port,os.O_RDWR|os.O_NOCTTY|os.O_NONBLOCK)
    old=termios.tcgetattr(fd)
    try:
        tty.setraw(fd)
        bench()
    finally:
        termios.tcsetattr(fd,termios.TCSANOW,old)
        os.close(fd)
