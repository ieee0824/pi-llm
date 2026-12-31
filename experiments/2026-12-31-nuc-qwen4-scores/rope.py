"""Relink one private diagnostic library from the existing pinned CMake objects."""
import json
from pathlib import Path
import shlex
import subprocess
import sys

build, out = (Path(arg).resolve() for arg in sys.argv[1:])
unit = next(u for u in json.loads((build/"compile_commands.json").read_text())
            if u["file"].endswith("/ggml-cpu/ops.cpp"))
src = Path(unit["file"])
assert "llama-e7cf044795a45a80a7882f2399a462ab7135e521" in src.parts
work = Path(unit["directory"])
old = """    *cos_theta = cosf(theta) * mscale;
    *sin_theta = sinf(theta) * mscale;"""
new = """    // Same evaluation order as nuc/src/qwen4/math.rs angle()
    {
#pragma clang fp contract(off)
        const int n = int(double(theta) * 0x1.45f306dc9c883p-1 + 0.5);
        const double r = double(theta) - n * 0x1.921fb54442d18p+0;
        const double z = -r * r;
        double s=1, c=1;
        for (int j=7;j>0;--j) {
            const double k = 2*j;
            s = 1 + s*z/(k*(k+1));
            c = 1 + c*z/(k*(k-1));
        }
        const float a=float(s*r), b=float(c);
        const float sn[] = {a,b,-a,-b}, cs[] = {b,-a,-b,a};
        *cos_theta = cs[n&3]*mscale;
        *sin_theta = sn[n&3]*mscale;
    }"""
text = src.read_text()
assert text.count(old) == 1
out.mkdir(exist_ok=False)
if out.name == "split":
    start=text.index("void ggml_compute_forward_lightning_indexer(")
    begin=text.index("                for (int h = 0; h < n_head; ++h)",start)
    end=text.index("                // apply mask",begin)
    scope=text.index("    const int n_embd",start)
    text=text[:scope]+r"""
    static int calls = 0;
    const bool record_pair = calls++ == 2946*10+2;
    if (record_pair) fprintf(stderr,"REPLAY %s\n",dst->name);
"""+text[scope:begin]+Path(__file__).with_name("index.inc").read_text()+text[end:]
if out.name in ("route","split"):
    sort = "std::sort(dst_data, dst_data + ne0, cmp_argsort<GGML_SORT_ORDER_DESC>{src_data});"
    assert text.count(sort)==1
    text = text.replace(sort,sort + r"""
                if (ne0==256 && !strncmp(dst->name,"ffn_moe_argsort-",16)) {
                    static int calls = 0;
                    if (calls==0) fprintf(stderr,"SORT %s\n",dst->name);
                    ++calls;
                    for (int b=0,e=1;b<8;b=e) {
                        e=b+1;
                        while (e<ne0 && src_data[dst_data[b]]==src_data[dst_data[e]]) ++e;
                        if (e==b+1) continue;
                        fprintf(stderr,"TIE %d %s %d %d %a",calls,dst->name,b,e,src_data[dst_data[b]]);
                        for (int j=b;j<e;j++) fprintf(stderr," %d",dst_data[j]);
                        fprintf(stderr,"\n");
                        std::sort(dst_data+b,dst_data+e);
                    }
                }""")
(out/"ops.cpp").write_text(text.replace(old,new))
cmd = shlex.split(unit["command"])
idx = cmd.index("-o")+1
obj = cmd[idx]
cmd[idx] = str(out/"ops.o")
cmd[cmd.index(str(src))] = str(out/"ops.cpp")
cmd.extend(["-I",str(src.parent)])
subprocess.run(cmd,cwd=work,check=True)
link = shlex.split((work/"CMakeFiles/ggml-cpu.dir/link.txt").read_text())
link[link.index(obj)] = str(out/"ops.o")
link[link.index("-o")+1] = str(out/"libggml-cpu.1.dylib")
subprocess.run(link,cwd=work,check=True)
