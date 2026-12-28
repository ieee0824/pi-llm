"""VBMI variants are confined to disposable VM worktrees."""
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
WORK = ROOT / "build/nuc/vbmi"
BASE = HERE.parent / "2026-12-28-nuc-3b-25"
SWAP = HERE.parent / "2026-12-28-nuc-vnni-shuffle"
CHAINS = (4, 2, 1)
CONTROLS = tuple(bytes(j*16 + k*4 if not lane else 0
                       for j in range(4) for lane in range(2)) for k in range(1,4))
MASK = 0x000f000f000f000f


def exhaustive():
    count = 0
    for index in range(4):
        for fill in (0, (1 << 64)-1):
            around = fill & ~(65535 << (index*16))
            for word in range(65536):
                w = around | (word << (index*16))
                outputs = [(w & MASK) >> (16*index) & 65535]
                for ctrl in CONTROLS:
                    # Each output byte uses its own six-bit selector.
                    x = ((w << 64) | w) >> ctrl[2*index] & 255
                    y = ((w << 64) | w) >> ctrl[2*index+1] & 255
                    outputs.append((x | (y << 8)) & 15)
                assert outputs == [(word >> (k*4)) & 15 for k in range(4)]
                count += 1
    assert count == 524288
    print("passed", count, "packed word cases", count*4, "fields")


def replace(src, old, new):
    assert src.count(old) == 1, old
    return src.replace(old, new)


def rewrite(src, chains):
    assert chains in CHAINS
    a = src.index("    if swap {\n        // The last four")
    b = src.index("    e(\".p2align 5", a)
    src = src[:a]+"""    if swap {
        for (i, reg) in [21, 22, 31].into_iter().enumerate() {
            e(format!("vpbroadcastq zmm{reg}, qword ptr [{{masks}} + {}]", 32+8*i));
        }
    }
"""+src[b:]
    src = replace(src, "    let byte = layout",
                  f"    let chains = if layout == Layout::Swap {{ {chains} }} else {{ 4 }};\n    let byte = layout")
    src = replace(src, "else if swap {\n        2", "else if swap {\n        1")
    src = replace(src, "    for i in 4..4 + 4 * n {", "    for i in 4..4 + chains * n {")
    src = replace(src, ".chain(4..4 + 4 * n)", ".chain(4..4 + chains * n)")
    a = src.index("                // [a + 16*b")
    b = src.index("            } else {",a)
    # zmm23..26 hold the four words. Once zmm28..30 have the fields at
    # 4,8,12 we can overwrite the original with the field at 0.
    src = src[:a]+"""                for (reg, control) in [(28,21), (29,22), (30,31)] {
                    e(format!("vpmultishiftqb zmm{reg}, zmm{control}, zmm{w}"));
                }
                for reg in [w,28,29,30] {
                    e(format!("vpandd zmm{reg}, zmm{reg}, zmm20"));
                }
"""+src[b:]
    src = replace(src, "4 + 4 * p + j,\n                        28 + j,",
                  """4 + chains * p + j % chains,
                        if swap { [w,28,29,30][j] } else { 28+j },""")
    src = replace(src, "        let a = 4 + 4 * p;", "        let a = 4 + chains * p;")
    a = src.index("            // At most 16")
    b = src.index("        } else if byte {",a)
    src = src[:a]+"""            if chains == 4 {
                e(format!("vpaddd zmm{b}, zmm{b}, zmm{d}"));
                e(format!("vpaddd zmm{a}, zmm{a}, zmm{c}"));
            }
"""+src[b:]
    src = replace(src,'        e(format!("vpaddd {v}{a}, {v}{a}, {v}{b}"));',
                  '        if chains > 1 { e(format!("vpaddd {v}{a}, {v}{a}, {v}{b}")); }')
    return src


def vary(src):
    packed = b"".join(CONTROLS)
    data = ", ".join(hex(int.from_bytes(packed[j:j+4], "little")) for j in range(0,24,4))
    src = replace(src, "const MASKS: [u32; 8]", "const MASKS: [u32; 14]")
    src = replace(src, "0x0e0f0c0d,", "0x0e0f0c0d,\n    "+data+",")
    return replace(src, "ecx & (1 << 11) != 0", "ecx & 0x802 == 0x802")


def instrument(folder, chains):
    import wide_state
    wide_state.instrument(folder)
    for path, fn in [(folder/"nuc/src/panel/avx/vnni.rs", vary),
                     (folder/"nuc/build_vnni.rs", lambda s:rewrite(s,chains))]:
        assert not path.is_symlink() and path.resolve().is_relative_to(folder.resolve())
        path.write_text(fn(path.read_text()))


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    for k in CHAINS:
        rewrite((ROOT/"nuc/build_vnni.rs").read_text(),k)
    vary((ROOT/"nuc/src/panel/avx/vnni.rs").read_text())
    exhaustive()
