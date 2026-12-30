"""Cross-check recorded disassembly, signing and reboot transcripts offline."""
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parent.parent
PROFILE = "38ebeb1c5ab42c20ec9066e7c51760a6c474b0cb509c0eb80f79457d6805b9fc"
LOADER = "e7d8d9f061f386013fb2697f1e2bf8648ad6e1eb1df43953b700116ebfad2002"
FIRST = "3ed69a0e74697924581e1fa1bf88e505b65ca313035f4d6d9d718133707e5611"
SERIES = [
    ("decode10", "b66eaa04ab4b5ab32e6adb50012d91820fa05725f96617da9e888d82d7cfe4a0",
     ("image", "previous-loops", "previous-expert", "previous-mixer"), "DECODE"),
    ("contiguous", "ce9d79590caa67592b7bdf937b5ea7b5ae7aff67bbe76159172533c355eba755",
     ("code", "image", "dense-image"), "STREAM"),
    ("stride", "3a68740282f0d26915fc45ce1de1232edd0f08185598a479215ff15637525697",
     ("image",), "STRIDE"),
]


def expect(ok, name):
    if not ok:
        raise ValueError("missing or inconsistent "+str(name))


def ordered(lines, *items):
    offset = 0
    for value in items:
        try:
            offset = lines.index(value, offset) + 1
        except ValueError:
            raise ValueError("missing or out-of-order "+value) from None


def check(path, old, sha, files, feature, physical, *, require_page=True, previous_probe=None):
    def read(name):
        text = (path/(name+".log")).read_text()
        expect(not any(key in text for key in ("PRIVATE KEY", "/Users/", "/private/")), name)
        return text.splitlines()
    for key in files:
        expect(json.loads((path/(key+".json")).read_text())["sha256"] == sha, key)
    v = read("verify")
    ordered(v, "profile "+PROFILE, "image "+sha)
    expect(any(re.fullmatch(r"restore/readback sites [1-9][0-9]+", row) for row in v), "state")
    b = read("bochs")
    ordered(b, "CPU tigerlake EFI "+sha, "QUIT -> BYE", "PASS",
            "CPU corei7_skylake_x EFI "+sha, "QUIT -> BYE", "PASS")
    expect(b.count("PASS")==2, "CPU coverage")
    if require_page or physical or (path/"boot.log").exists():
        boot = read("boot")
        expect(boot[0] == "Q4 EFI "+sha+" loader "+LOADER+" pages 491" and boot[-1] == "Q4_VM_OK "+sha,
               "signed VM boot")
    vm = read("switch")
    ordered(vm, "Origin "+old+" loader "+LOADER, "Q4 candidate "+sha,
            "> QUIT", "BYE", "EFI VERIFIED 1", "Q4 "+feature+" 1",
            "DETACHED", "Q4_SWITCH_VM_OK "+sha)
    if not physical:
        return
    log = read("board")
    before = previous_probe or feature
    ordered(log, "Q4 candidate "+sha, "Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0",
            "Q4 CHECK 80 1", "> Q4 "+before, "ERROR Q4 command", "> QUIT", "BYE",
            "EFI VERIFIED 1", "Q4 CHECK 80 1", "Q4 STATUS 1 1 0 491 0 32897838496 1 0",
            "Q4 "+feature+" 1", "> DETACH", "DETACHED")
    expect(log.count("> QUIT")==1 and log.count("BYE")==1 and
           re.fullmatch(r"Q4_SWITCH_OK elapsed_after_bye_s=\d+\.\d{3}", log[-1]), "handoff")


def main():
    old = FIRST
    for name, sha, files, feature in SERIES:
        path = ROOT/("2026-12-30-nuc-qwen4-"+name)/"results"
        board = name != "stride" or (path/"board.log").exists()
        check(path, old, sha, files, feature, board)
        print(name, sha[:16], "Bochs + QEMU" + (" + NUC" if board else ""))
        old = sha
    # Both candidates were booted from p. The second switch test has no
    # model in either guest. Do not mistake it for a valid-page upload.
    path = ROOT/"2026-12-30-nuc-qwen4-steady/results"
    sha = "93420fa90723b6029ddb5340ef403a345ba4139c69863304da3ccfab0137efc7"
    board = (path/"board.log").exists()
    page = (path/"boot.log").exists()
    check(path, SERIES[1][1], sha, ("image",), "EMIT", board,
          require_page=False, previous_probe="STRIDE")
    print("steady", sha[:16], "Bochs + QEMU switch", "page checked" if page else "valid page pending",
          "+ NUC" if board else "")


if __name__ == "__main__":
    main()
