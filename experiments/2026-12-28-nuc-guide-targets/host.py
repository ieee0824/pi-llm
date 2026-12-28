"""Reuse the same host runner for eight fixed-cost single-step heads."""
from pathlib import Path
import sys

from train import HISTORY, NAMES, WORK, verify, sub

sys.path.insert(0, str(HISTORY))
import replay


def probe():
    text = (HISTORY/"replay.rs").read_text()
    a = text.index("    for seed in")
    b = text.index("    let mut first",a)
    heads = """    for name in %s {
        let bytes = fs::read(dir.join(format!("{name}.bin"))).unwrap();
        heads.push(Head::new(&bytes, 0).unwrap());
    }
""" % str(NAMES).replace("'",'"')
    text = text[:a]+heads+text[b:]
    # Lag-zero heads are valid from the first token. Do not skip the first
    # two positions as in the experiment with two additional history IDs.
    for line in ("    let mut past = [usize::MAX; 2];\n", "        past = [current, past[0]];\n"):
        text = sub(text,line,"")
    assert text.count("            past.fill(usize::MAX);\n")==2
    text = text.replace("            past.fill(usize::MAX);\n","")
    a = text.index("        if j >= 2 {")
    b = text.index("        println!();",a)
    return text[:a]+"""        for head in &mut heads {
            print!(" {}", fields(head.predict(&last, embed, current, &[])));
        }
"""+text[b:]


if __name__=="__main__":
    if not __debug__:
        raise SystemExit("enable assertions")
    folder = Path(sys.argv[1]).resolve()
    verify(folder)
    file = WORK/"replay.rs"
    file.write_text(probe())
    replay.run_host(folder,WORK,file)
