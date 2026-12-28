"""Replay the recorded NUC 3B measurements offline. No model or LAN required."""
from pathlib import Path
import subprocess
import sys


ROOT = Path(__file__).resolve().parents[2]
DIR = ROOT / "experiments"
PREFIX = "2026-12-28-nuc-"


def verify(group, script, *args, compare=None):
    folder = DIR / (PREFIX + group)
    command = [sys.executable, "-B", "-E", str(folder / script), *args]
    result = subprocess.run(command, cwd=ROOT, capture_output=True, check=False)
    if result.returncode:
        sys.stderr.buffer.write(result.stdout[-1200:] + result.stderr[-2400:])
        raise RuntimeError(f"{script} exited with {result.returncode}")
    if compare and result.stdout != (folder / compare).read_bytes():
        raise ValueError(f"recomputed {group}/{compare} differs")
    print("OK", group, script, *args, flush=True)


def replay():
    base = "3b-25"
    steps = "3b-multistep"
    for group, scripts in (
        (base, ("test_compare25.py", "test_throughput.py", "verify_vm.py", "compare25.py")),
        ("width-smt", ("width_smt.py",)),
        (steps, ("test_project.py", "verify_train.py", "verify_vm.py", "widths.py")),
        ("vnni-shuffle", ("test_matched.py",)),
        ("attention", ("test_attention.py", "test_savings.py", "verify_release.py")),
        ("swiglu", ("test_gate.py", "verify.py", "verify_combined.py")),
        ("3b-code", ("test_cross.py",)),
    ):
        for name in scripts:
            verify(group, name)
    verify(base, "baseline.py")
    for src, dst in (("budget.py", "budget.txt"), ("bounds.py", "bounds.csv"),
                     ("port_floors.py", "floors.csv")):
        verify(base, src, compare=dst)
    for phase in ("kernels", "controls", "policy", "fresh", "history"):
        verify(base, "breakdown.py", phase, compare=f"board/{phase}/budget.csv")
    verify(base, "breakdown.py", "interaction", compare="board/fresh/interaction.csv")
    verify(base, "breakdown.py", "bounds", compare="board/controls/bounds.csv")
    verify(steps, "step_board.py", "--until", "history")
    for name in ("dev", "policy", "reserve", "history"):
        verify(steps, "contrast.py", name, compare=f"board/{name}/contrast.csv")
    verify("vnni-shuffle", "matched.py", compare="matched.csv")
    verify("vnni-shuffle", "matched.py", "--limits", compare="limits.csv")
    verify("vnni-shuffle", "pressure.py", compare="floors.csv")
    verify("attention", "report.py", compare="host-summary.csv")
    verify("3b-cutoff", "test_cutoff.py")
    verify("3b-cutoff", "cutoff.py")
    verify("lossless-panels", "probe.py")
    verify("guide-context", "test_evaluate.py")
    verify("guide-context", "evaluate.py", "--check")
    verify("guide-layers", "test_layers.py")
    verify("guide-layers", "project_layers.py", "--check")
    verify("vbmi", "candidates.py")
    verify("vbmi", "probe.py", compare="linked.csv")
    for name in ("report", "estimate"):
        verify("vbmi", "simulate.py", name, compare=f"{name}.csv")
    verify("attention", "attention_board.py", "--until", "history")
    verify("swiglu", "gate_board.py", "--until", "history")
    verify("3b-code", "test_launcher.py")
    verify("3b-code", "integrated.py")
    verify("3b-code", "cross.py")
    verify("3b-code", "confirm.py")
    verify("code-draft", "test_policies.py")
    verify("code-draft", "balance.py", compare="balance.csv")
    verify("code-draft", "policies.py")
    verify("draft-cost", "test_retune.py")
    verify("draft-cost", "retune.py")
    verify("ports-final", "test_matrix.py")
    verify("ports-final", "matrix.py")
    for study in ("attention", "swiglu"):
        verify("attention", "savings.py", study, compare=f"../{PREFIX}{study}/board/savings.csv")
    verify("guide-targets", "test_score.py")
    verify("guide-targets", "score.py")
    verify(base, "throughput.py", compare="peaks.csv")
    verify(base, "joint.py", compare="joint.csv")


if __name__ == "__main__":
    if not __debug__ or len(sys.argv) != 1:
        raise SystemExit("run python3 -B recheck.py without flags or arguments")
    replay()
