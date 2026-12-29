"""Offline audit for the two firmware builds and the locked confirmation run."""
from hashlib import sha256
import re
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from divide import select
from four_board import SIZE, require
from four_report import line, paired, read, startup, summary
from four_run import STATE, parse_report, prompts, verify
from transcript import verify_transcript

RUNS = HERE / "runs"
IMAGES = {
    23: (14751232, "7cdb88af1c8bba25ec89d4dbcc5d4613f3a417da94e9a64fd83327a924081ba2"),
    24: (14756864, "b5c14182de67989d8f109d5050b27f201efc07feedaf4a9bdc9d0d5480221e4d"),
}
HELD = "2c5c342a4f6a5e135a78acbb91fc9162bc018192f878d1c7937537e95d0606f2"
ORDER = {
    23: ["check23", "check23b", "coding23", "history23"],
    24: ["grid24", "coding24", "history24", "held24",
         "codingCheck24", "historyCheck24", "heldCheck24", "warm24"],
}


def boot(n):
    size, digest = IMAGES[n]
    verify_image = f"Verified in NUC RAM bytes={size} sha256={digest}"
    def lines(name):
        return (RUNS / name).read_text().splitlines()
    switch, boot_vm, cli = (lines(f"{s}{n}.log") for s in ("switch", "sign", "cli"))
    for log in (switch, boot_vm, cli):
        require(verify_image in log, "wrong EFI")
    require("RESET_VM_OK resets=2 images=3 starts=3" in cli and "RESET_CLI_OK" in cli and
            "rejected previous" in cli and "rejected wrong-key" in cli, "reset VM")
    require(boot_vm[-1] == "LANBOOT_OK" and
            "IGPU STOP not-tgl" in lines(f"vm{n}-session.log"), "VM rejected device")
    if n == 24:
        state = lines("pool24.log")
        require(len(state) == 4 and state[0] == state[2] and state[1] == "> POOL OK"
                and state[-1] == "NUC PASS", "VM AP checks")
    setup = lines(f"setup{n}.log")
    require(switch[-1].startswith("Next RAM application ready and detached") and
            switch[1].startswith("RESTARTING cold id="), "startup switch")
    chunk = 4 << 20
    require([int(row.split()[1]) for row in setup if row.startswith("RECEIVED ")] ==
            [min(offset+chunk, SIZE) for offset in range(0, SIZE, chunk)], "RAM transfer")
    require("SEND four 32768" in setup and "FOUR cpu serial=1" in setup, "qualification")
    return startup(RUNS/f"setup{n}.log")


def timings(rows, ratio, stage):
    a, b, changes = paired(rows, ratio)
    require(a["out"] == b["out"] and a["w4"] == b["calls"] == b["w4"], "misrouted")
    local_gain = a["w4"] * (a["cpu_ms"]-b["combined_ms"])/1000
    head_share = a["w4"] * a["cpu_ms"] / 1000/a["seconds"]
    line("budget", dict(head_pct=100*head_share,
                        projected_pct=100*local_gain/(a["seconds"]-local_gain),
                        ideal_zero_cost_pct=100*head_share/(1-head_share),
                        other_s_saved=a["seconds"]-b["seconds"]-local_gain))
    if stage == "held":
        effect = 100*(b["tok_s"]/a["tok_s"] - 1)
        result = "inconclusive"
        if min(changes) > 0 and effect >= 0.5 and b["combined_ms"] < a["cpu_ms"]:
            result = "supported"
        if max(changes) < 0 and effect <= -0.5:
            result = "slower"
        print("confirmation", result)
    return changes


def handoff(serial):
    chat = (RUNS/"chat24.log").read_text()
    for mode in ("gpu", "cpu"):
        require(chat.count(mode+" PASS\n") == 1, "interactive check")
    require(chat.count("fallbacks=0") == 4, "CLI fallback")
    calls = re.findall(r"NUC 4入力 (\d+)回、GPU実行 (\d+)回（残り最大(\d+)回）", chat)
    require(len(calls) == 2, "routing receipts")
    for (width, done, remaining), n in zip(calls, (0, 6), strict=True):
        serial += n
        require(int(width) == int(done) == n and int(remaining) == 2047-serial, "CLI serial")
    idle = (RUNS/"idle24.log").read_text().splitlines()
    require(idle[-8:] == ["> VSTATE", STATE, "> FOUR CPU", f"FOUR cpu serial={serial}",
                           "> IGPU SESSION", "SESSION id=1 max=24 ready=1", "> IGPU DETACH", "DETACHED"],
            "handoff mode")
    require((RUNS/"status24.log").read_text().strip() ==
            "RESTART id=1 idle=1 current=0005 first=0004 next=none", "handoff status")
    print("interactive CLI verified, CPU idle, last serial", serial)


def main():
    require(sha256((HERE / "four_tasks_held.py").read_bytes()).hexdigest() == HELD, "prompt set")
    refs = {}
    chosen = None
    confirmed = None
    for n in (23, 24):
        ratio = boot(n)
        serial = 1
        verified = 0
        print("EFI", n, IMAGES[n][1], f"GPU/TSC={ratio:.9f}")
        for label in ORDER[n]:
            print(label)
            root = RUNS / label
            raw = verify_transcript(root)
            require(raw[0]["serial"] == serial, "broken chain between connections")
            for d in raw:
                rec = parse_report(d["replies"][-1], d["mode"])
                key = ("held" if d["stage"] == "warm" else d["stage"]), d["task"]
                # Across all versions and CHECK passes, including held-out
                # prompts. Grid trials run task 4 without a shared prefix.
                require(refs.setdefault(key, d["wire"]) == d["wire"], "wire differs")
                require(d["serial"] == serial, "serial")
                serial = rec["serial"]
                verified += rec["checked"]
            path = root/"observations.jsonl"
            if label == "check23":
                qs, limit, old = prompts("coding")
                r, _ = verify(raw[0], [], old[1], qs[0][2], limit, 1, "check", raw[0]["hz"])
                require(len(raw) == 1 and r["calls"] == 0, "abandoned probe")
                print("aborted Mac row check, corrected replay passed, not timed")
                continue
            if label == "grid24":
                chosen = select(path)
                continue
            check = "check" in label.lower()
            stage = "coding" if label == "check23b" else label.split("Check")[0].removesuffix(str(n))
            rows = read(path, stage, check)
            require(all(r.get("groups", 1187) == (1187 if n == 23 or r["mode"] == "cpu" else chosen)
                        for r in rows), "not the locked winner")
            if check:
                line("check", summary(rows, ratio))
            elif stage == "warm":
                print("preload, not in measured sample")
                timings([r for r in rows if r["trial"] <= 2], ratio, "warmup")
                print("exploratory, measured after preload")
                warm = timings([r for r in rows if r["trial"] > 2], ratio, "warm")
                spread = max(confirmed)-min(confirmed)
                width = max(warm)-min(warm)
                line("range", dict(primary_pp=spread, warm_pp=width,
                                   spread_ratio=width/spread))
            else:
                changes = timings(rows, ratio, stage)
                if stage == "held":
                    confirmed = changes
        print("final serial", serial, "dynamic scores checked", verified)
    handoff(serial)
    print("PASS", len(refs), "distinct tasks across timed and CPU-oracle passes")


if __name__ == "__main__":
    main()
