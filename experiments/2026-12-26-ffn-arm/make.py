"""Emit four independent callable ARM kernels. Symbols delimit paths for counts."""
from pathlib import Path

old = Path("original.S").read_text()
head, rest = old.split("2:\n")
loop, tail = rest.split("3:\n")
prefetch, block = loop.split("    ldmia",1)
block = "    ldmia" + block.split("    subs r2")[0] + "    vstmia r1!,{s16-s23}\n"
print(".syntax unified\n.arm\n.fpu vfp\n.text")
for name in ("base", "four", "move", "paired"):
    def mark(tag):
        return f"{name}_{tag}:\n"
    if name == "base":
        code = head + mark("loop") + "2:\n" + loop + mark("out") + "3:\n" + tail
    else:
        step = block
        if name == "move":
            step = step.replace("ldmia r0,", "ldmia r0!,").replace(
                "    vldmia r0!,{s8-s15}",
                "".join(f"    vmov d{4+i},r{3+2*i},r{4+2*i}\n" for i in range(4)))
        code = head + """    tst r2,#31
    bne 4f
""" + mark("loop") + """2:
    cmp r2,#32
    bls 5f
"""
        # Next four cache lines are inside the remaining interval.
        for n in (128,160,192,224):
            code += prefetch.replace("#96",f"#{n}")
        code += mark("body") + "5:\n"
        for i in range(4):
            body = step.replace("bls 3f",f"bls {5+i}f" if i else "bls 3f")
            if name == "paired":
                body = body.replace("vldmia r1,", "vldmia r11!,")
                body = body.replace("    vstmia r1!,{s16-s23}\n", "")
                if i & 1:
                    body = body.replace("s16", "s24").replace("s23", "s31")
                    body += "    vstmia r1!,{s16-s31}\n"
            code += body
        code += """    subs r2,r2,#32
    bne 2b
""" + mark("out") + "3:\n" + tail.split("    .size")[0]
        code += mark("ret")
        # A failure must return the number of words including the failed group.
        for i in range(1,4):
            code += f"{5+i}:\n"
            if name == "paired" and i & 1:
                code += "    vstmia r1,{s16-s23}\n"
            code += f"    sub r2,r2,#{8*i}\n    b 3b\n"
        code += "4:\n" + step.replace("bls 3f","bls 3b")
        code += """    subs r2,r2,#8
    bne 4b
    b 3b
    .size qw_mul_checked,.-qw_mul_checked
"""
    if name == "paired":
        code = code.replace("d8-d11","d8-d15")
        code = code.replace("r4-r10,","r4-r12,").replace("    tst r2,#31","    mov r11,r1\n    tst r2,#31")
    print(".balign 32")
    print(code.replace("qw_mul_checked",name) + mark("end"))
print("    nop")  # Make trailing size label visible to objdump.
