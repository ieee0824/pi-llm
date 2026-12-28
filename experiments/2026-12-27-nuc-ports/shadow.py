"""Cross-check every row in a disposable QEMU image. Default is offline replay."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory

import audit_ports as a
import ports_board as b
import check_runs

ROOT = b.samples.ROOT
BUILD = b.CLI.parent
PROMPT = "Write Python function inc(x) that returns x+1. Code only."
GUIDE_HASH = "d4223daedebaf5a5303bfc8ad2f65e2d1216d015344c0b2beb2b82b7bc4d2a03"


def patch(code, pool=False):
    port = "Mix" if pool else "Split"
    # Preserve the whole stock path. Callers now run the comparison wrapper.
    for needle, replacement in [
        ("unsafe fn batch<const N:", "unsafe fn original<const N:"),
        ("job.trial.filter(|t| t.port != Port::Stock)",
         f"job.trial.filter(|t| t.port != Port::Stock && t.port != Port::{port})"),
        ("if let Some(trial) = job.trial {", f"if let Some(trial) = job.trial.filter(|t| t.port != Port::{port}) {{"),
    ]:
        assert code.count(needle) == 1, needle
        code = code.replace(needle, replacement)
    return code + "\n" + (a.HERE/("shadow_pool.rs" if pool else "shadow.rs")).read_text()


def instrument_all(folder, pool=False):
    avx = folder/"nuc/src/panel/avx.rs"
    assert not avx.is_symlink() and avx.resolve().is_relative_to(folder.resolve())
    avx.write_text(patch(avx.read_text(),pool))


def build(folder, instrument=instrument_all):
    for name in ["ja", "experiments"]:
        (folder/name).symlink_to(ROOT/name, target_is_directory=True)
    shutil.copytree(ROOT/"nuc", folder/"nuc", ignore=shutil.ignore_patterns("build", "target"))
    instrument(folder)
    guide = Path(os.environ["NUC_GUIDE3"]).resolve()
    assert hashlib.sha256(guide.read_bytes()).hexdigest() == GUIDE_HASH
    target = ROOT/"build/nuc/x64-sse2.json"
    assert target.is_file(), "first make build/nuc/x64-sse2.json"
    cmd = [
        "cargo", "+nightly-2026-02-12", "build", "--locked", "--offline", "-j", "1",
        "-Zjson-target-spec", "-Zbuild-std=core,alloc", "-Zbuild-std-features=compiler-builtins-mem",
        "--target", str(target), "--manifest-path", "nuc/Cargo.toml", "--release", "--target-dir", "out",
    ]
    env = dict(os.environ, NUC_GUIDE3=str(guide), SARA_ASSETS=str(ROOT/"build/qwen/assets"))
    subprocess.run(cmd, cwd=folder, env=env, check=True)
    esp = folder/"esp"
    dest = esp/"EFI/BOOT/BOOTX64.EFI"
    dest.parent.mkdir(parents=True)
    shutil.copyfile(folder/"out/x64-sse2/release/pillm-nuc.efi", dest)
    print("VM-only EFI", hashlib.sha256(dest.read_bytes()).hexdigest(), flush=True)
    return esp


def run(path, pool=False):
    kernel, port = (a.KERNEL["C"], "mix") if pool else (a.GUIDE, "split")
    prompt = b.prompts("confirm")[3][1] if pool else PROMPT
    args = [
        str(b.CLI), "nuc", "sim", "--usb", "--memory", "9216", "--ram", "--model", b.WEIGHTS,
        "--kernel", kernel, "--port", port, "--draft", "1:80", "--reuse", "--timing",
        "--trace", "--length", "192" if pool else "32", "--timeout", "65m",
    ]
    commands = ["/status", "/ask " + json.dumps(prompt,ensure_ascii=False), "/stats", "/avx", "/pool", "/ports", "/quit"]
    if pool:
        args.append("--code")
        commands.insert(1, "/vstate")
        commands.insert(-1, "/vstate")
    trace = path.with_suffix(".trace")
    if path.exists() or trace.exists():
        raise FileExistsError(path)
    with TemporaryDirectory(dir=BUILD, prefix="shadow-") as tmp:
        esp = build(Path(tmp), lambda folder: instrument_all(folder,pool))
        with trace.open("xb") as f:
            subprocess.run(args, cwd=ROOT, env=dict(os.environ, NUC_ESP=str(esp)),
                           check=True, stderr=f, stdout=subprocess.DEVNULL,
                           input=("\n".join(commands)+"\n").encode())
    with path.open("xb") as f:
        for line in trace.read_bytes().splitlines(keepends=True):
            if not line.startswith(b"PROGRESS "):
                f.write(line)


def check(text, pool=False):
    assert text.count("NUC MP total=4 enabled=4") == 1 and text.splitlines().count("NUC PASS") == 1
    assert text.splitlines().count("LOADED "+a.MODEL) == 1
    if pool:
        path = a.HERE/f"board/confirm-1-{a.UNFUSED}-plain.log"
        baseline = list(a.frames(path.read_text()))[3]
        assert b.context(text, 2) == b.context((a.HERE/"revb/statevm.log").read_text(), 3)
        kernel, port = a.KERNEL["C"], "mix"
    else:
        baseline = list(a.frames((a.PREV/"host3.log").read_text()))[1]
        kernel, port = a.GUIDE, "split"
    assert list(a.frames(text)) == [baseline]
    ids = list(map(int, baseline[0].split()[1:]))
    it = iter(a.events(text))
    assert next(it) == "REUSE 1" and next(it) == "KERNEL "+kernel
    assert next(it) == "PORT "+port and next(it) == "DRAFT 1 80"
    for _ in range(2):
        assert next(it) == f"MODEL {a.MODEL} {kernel}"
    if pool:
        r = a.read_answer(it,"C",4,ids,[],192)
        assert (r["inputs"], r["n"], r["proposed"], r["hits"], r["eos"]) == (155,26,12,9,True)
        assert r["jobs"] == 3761 and r["lanes"][3] > 0
    else:
        r = a.read_answer(it, "A", 1, ids, [], 32)
        assert (r["inputs"], r["n"], r["proposed"], r["hits"], r["eos"]) == (44,16,6,5,True)
    header, mode, *counts = next(it).split()
    assert (header, mode) == ("PORTS", port)
    assert next(it) == "BYE" and not list(it)
    variants = 1 if pool else len(a.PORTS)-1
    assert len(a.PORTS) == 9
    total = r["n"] + r["proposed"] - r["hits"]
    body = check_runs.BODY * (r["inputs"] + total - 1)
    head = total * 151936
    expected = [str(variants*body), str(variants*head), "0"]
    assert counts == expected, (counts, expected)
    report = dict(variants=variants, body=body, head=head, compared=variants*(body+head),
                  mismatches=0, restored=r["entered"], predictions=r["n"])
    if pool:
        report.update(bsp_rows=r["lanes"][3],jobs=r["jobs"],overlap=r["overlap"])
    return report


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("log", type=Path)
    parser.add_argument("--vm", action="store_true", help="build and run one disposable x86 UEFI guest")
    parser.add_argument("--pool4", action="store_true", help="pool4 + mix as model output, measured 155-ID example")
    args = parser.parse_args()
    if args.vm:
        run(args.log, args.pool4)
    print(json.dumps(check(args.log.read_text(), args.pool4), sort_keys=True))
