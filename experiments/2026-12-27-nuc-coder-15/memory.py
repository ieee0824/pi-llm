"""Account for retained UEFI objects. The boot inventory is not a live free-memory counter."""
from pathlib import Path
import re

HERE = Path(__file__).resolve().parent
MiB, GiB = 2**20, 2**30


def pages(n):
    return ((n + 4095) // 4096) * 4096


def main():
    assert __debug__
    sizes = {name: int(n) for name, n in re.findall(
        r"print-type-size type: `([^`]+)`: (\d+) bytes", (HERE / "uefi-sizes.txt").read_text())}
    engine = sizes["Engine"]
    big_cache = 28 * sizes["large::net::Cache"]
    small_cache = 24 * sizes["net::Cache"]
    # The cache is inside the Network and the tokenizer/draft are inside the Engine.
    big = sizes["large::net::Network"]
    small = sizes["net::Network"]
    assert big > big_cache == 112 * MiB and small > small_cache == 48 * MiB
    rows = (HERE / "final-pair.log").read_text().splitlines()
    states = [s.split()[2:] for s in rows if s.startswith("NUC MODEL ")]
    s, b = states[0], states[-1]
    assert s == ["QW41", "309012032", "be34a60c", "pi-trio-avx2-mp"]
    assert b == ["QW41", "965310528", "100689bc", "pi-avx2-mp"]
    assert states == [s, s, b, b, s, s, b, b] and rows[-1] == "> DETACHED"
    assert [r for r in rows if r.startswith("PREFIX ")] == ["PREFIX 0"] * 2
    assert [r for r in rows if r.startswith("> STATS ")] == ["> STATS 0 0 482 0", "> STATS 0 0 562 0"]
    assert [r for r in rows if r.startswith("> AVX2 ")] == [
        "> AVX2 1446 1446 1446 0 1520384", "> AVX2 1686 1686 1686 0 2884352"]
    vm = (HERE / "vm.log").read_text().splitlines()
    assert [r for r in rows if r.startswith("TOKEN ")] == [r for r in vm if r.startswith("TOKEN ")][:4]
    total = 1024 * int(next(r.split("total_kib=")[1].split()[0] for r in rows if r.startswith("INFO SMBIOS ")))
    assert total == 64 * GiB
    # The active and previous models retain their raw and packed allocations
    # during /detach. A reconnect creates a fresh Engine with no KV allocations.
    sw, bw, compact = 2*pages(int(s[1])), 2*pages(int(b[1])), 2*pages(868837440)
    held = sw+bw
    for label, used in [
            ("0.5B alone, inference", sw+engine+small),
            ("1.5B alone, inference", bw+engine+big),
            ("both, detached", held),
            ("both, using 1.5B", held+engine+big),
            ("both, used both in one session", held+engine+big+small),
            ("1.5B original + compact, detached", bw+compact),
            ("add raw 0.5B before eviction", bw+compact+sw//2+engine)]:
        print(f"{label:38} {used:>10} bytes  {used/GiB:.4f} GiB  {used/total:.2%}")


if __name__ == "__main__":
    main()
