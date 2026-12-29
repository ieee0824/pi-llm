"""Translate the tiny fixed EU subset to C++ for exhaustive, offline checks.

No GPU timing is modeled. This reads IGA disassembly of the whitelisted kernels
only. All ALU inputs are read before any lane writes the destination.
"""
import argparse
from pathlib import Path
import re
import tempfile
import reuse_asm
import audit

TYPE = {"ud":"U", "d":"D", "uw":"uint16_t", "f":"float"}
MSG = {0x021802ff:32, 0x022803ff:64, 0x024804ff:128}


def check(ok, what):
    if not ok:
        raise ValueError(what)


def index(s, n):
    values = [audit.operand(s, i) for i in range(n)]
    fmt, start = values[0]
    stride = values[-1][1] - start
    check(stride in (0, (n-1)*fmt.size) and start%fmt.size==0, s)
    check(start+stride+fmt.size <= 128*32, "register file overflow")
    for lane, (f, addr) in enumerate(values):
        check(f == fmt and addr == start + (fmt.size*lane if stride else 0), s)
    return str(start//fmt.size) + ("+j" if stride else "")


def operand(s, n):
    m = audit.REG.fullmatch(s)
    if not m:
        value, t = s.split(":")
        if t == "uv":
            check(n == 8, s)
            return f"uint16_t(({int(value,0)}u >> (4*j))&15)"
        if t == "f":
            check(float(value) == 0, s)
            return "0.0f"
        return f"{TYPE[t]}({int(value,0)})"
    key = index(s,n)
    t = m[4]
    if t == "uw":
        return f"uint16_t(r[({key})/2] >> (16*(({key})%2)))"
    return f"std::bit_cast<{TYPE[t]}>(r[{key}])"


def alu(op, dst, src, width, cond):
    a = operand(src[0],width)
    if op == "mov":
        expr = a
    elif op == "dp4a":
        # The three-source instruction keeps 32-bit accumulator bits
        # and selects signedness for each byte vector separately.
        check(src[1].endswith(":d") and src[2].endswith((":d", ":ud")), src)
        unsign = int(src[2].endswith(":ud"))
        expr = f"({a} + dot({operand(src[1],width)}, {operand(src[2],width)}, {unsign}))"
    elif op == "sel":
        check(cond == "lt", dst)
        expr = f"std::min({a},{operand(src[1],width)})"
    else:
        symbol = {"add":"+", "mul":"*", "shl":"<<", "shr":">>", "and":"&"}[op]
        expr = f"({a} {symbol} {operand(src[1],width)})"
    target = index(dst,width)
    t = TYPE[audit.REG.fullmatch(dst)[4]]
    body = [f"{{ {t} tmp[{width}];",
            f"for (U j=0;j<{width};++j) tmp[j]={t}({expr});"]
    if t == "uint16_t":
        # Destination halfwords are written with the original channel order.
        body.append(f"std::memcpy(reinterpret_cast<unsigned char*>(r)+{2*int(target.split('+')[0])},"
                    " tmp, sizeof(tmp));")
    else:
        body.append(f"for (U j=0;j<{width};++j) r[{target}]=std::bit_cast<U>(tmp[j]);")
    if cond == "ne":
        check(width == 1 and op == "add", "predicate")
        body.append("predicate=tmp[0]!=0;")
    body.append("}")
    return " ".join(body)


def translate(lines, name, *, iterations=64):
    check(iterations in (32, 64), "iteration bound")
    branches = [k for k,s in enumerate(lines) if "jmpi" in s]
    check(len(branches)==1,name)
    jump = branches[0]
    start = int(re.search(r"jmpi L(\d+)",lines[jump])[1])//16
    out = [f"static void {name}(Run &run, U group, U local, U slot) {{",
           "U r[128*8]={}; r[1]=group; r[8]=slot; r[9]=local; r[10]=run.panel_mask;",
           "bool predicate=false; U iteration=0;"]
    fenced = cleared = False
    for pc, line in enumerate(lines):
        if pc == start:
            out.append("do { require(++iteration<=" + str(iterations) + ",\"loop overrun\");")
        if pc == jump:
            check(line.startswith("(W&f0.0) jmpi "),line)
            out.append("} while (predicate); require(iteration==" + str(iterations) + ",\"loop count\");")
            continue
        text = line.split(" //")[0].split(" {")[0].strip()
        if text in ("(W) sync.allrd null", "(W) sync.allwr null"):
            # Execution is serial here, so these dependencies are already satisfied.
            continue
        m = audit.INSTR.fullmatch(text)
        check(m,line)
        wide, op, width, args = m.groups()
        width = int(width)
        cond = "ne" if args.startswith("(ne)f0.0 ") else "lt" if args.startswith("(lt)f0.0 ") else ""
        dst,*src = args.removeprefix("(ne)f0.0 ").removeprefix("(lt)f0.0 ").split()
        if op.startswith("send."):
            check(not wide and src[1:3] == ["null", "0x0"],line)
            desc = int(src[-1],16)
            reg = int(src[0][1:])
            if op=="send.dc0" and desc==0x0219e000:
                check(pc>jump and reg==0 and not fenced and dst=="r70",line)
                fenced=True
            elif op=="send.dc0":
                size = MSG[desc]
                dest = int(dst[1:])
                check(start<=pc<jump and width==16 and 0<=reg<128 and
                      0<=dest<=128-size//32 and not fenced,line)
                out.append(f"run.load(r+{dest*8},r+{reg*8},{size});")
            elif op=="send.dc1":
                check(pc>jump and width==16 and desc==0x08025eff and dst=="null"
                      and 0<=reg<=124 and not fenced,line)
                out.append(f"run.store(r+{reg*8});")
            else:
                check(op=="send.ts" and desc==0x02000000 and reg==112 and fenced and
                      cleared and pc==len(lines)-1 and "EOT" in line,line)
        elif dst == "acc0.0<1>:f":
            check(op=="mov" and wide and width==16 and src==["0.0:f"],line)
            cleared=True
        else:
            out.append(alu(op,dst,src,width,cond))
    out.append("}")
    return "\n".join(out)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("iga", type=Path)
    p.add_argument("output", type=Path)
    args = p.parse_args()
    programs=[]
    with tempfile.TemporaryDirectory() as tmp:
        for n in range(1,5):
            for shared in ([False] if n==1 else [True,False]):
                name="solo" if n==1 else ("batch" if shared else "repeat")+str(n)
                _, lines, _ = reuse_asm.build(args.iga.resolve(),Path(tmp),n,shared)
                programs.append(translate(lines,name))
    args.output.write_text("\n".join(programs)+"\n")
