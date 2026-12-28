"""Smoke-test the Mac launcher against a disposable CLI, with no actual network."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

import cross


HERE = Path(__file__).resolve().parent
MODEL = "build/nuc/qwen-3b/boot/model.sfm"
CACHED = "QW41 1929527360 1ef377ed pi-block-guide-avx2-pool4"
SUPPORTED = ("pi-block-guide-avx2-pool4 zwordpf prefer zswap 3:P:dep-A-B-C "
             "ref|sse|zmm|soft|check-sse|check-zmm|check-soft "
             "ref|sse|wide|check-sse|check-wide")


class Launcher(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="NUC offline test ")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        path = self.root / "nuc"
        path.mkdir()
        self.launcher = Path(shutil.copy(HERE.parents[1] / "nuc/NUC-3B-Fast.command", path))
        self.model = self.root / MODEL
        self.model.parent.mkdir(parents=True)
        self.model.write_text("sample")
        self.client = self.root / "build/pillm"
        self.client.write_text("""#!/bin/bash
echo "$*" >>calls
case " $* " in
  *" --help "*) echo "$OPTIONS" >&2; exit 2 ;;
  *" --ping "*) echo "NUC MODEL $CACHED" >&2; exit "${FAIL:-0}" ;;
  *) echo "ready" ;;
esac
""")
        self.client.chmod(0o755)
        sha = self.root / "shasum"
        sha.write_text("""#!/bin/bash
cat >checked
exit "${BAD:-0}"
""")
        sha.chmod(0o755)

    def invoke(self, *args, cached=CACHED, status=0, options=SUPPORTED, **extra):
        checked = self.root / "checked"
        checked.unlink(missing_ok=True)
        calls = self.root / "calls"
        calls.write_text("")
        environment = dict(PATH=str(self.root) + os.pathsep + "/usr/bin:/bin",
                           OPTIONS=options, CACHED=cached, **extra)
        result = subprocess.run(["/bin/bash", str(self.launcher), *args], cwd="/",
                                env=environment, capture_output=True, timeout=10)
        self.assertEqual(result.returncode, status, result)
        lines = calls.read_text().splitlines()
        if status or args in (("--check",), ("--help",)):
            self.assertFalse(any("--port" in line for line in lines))
        else:
            hint = extra.get("PILLM_LAN_STATUS") == "MODEL " + CACHED
            can_reuse = "-resident-crc" in options
            skip_ping = hint and can_reuse
            self.assertEqual(len(lines), 2 if skip_ping else 3)
            if not skip_ping:
                self.assertIn("--ping", lines[1])
            flags = lines[-1].split()
            self.assertNotIn("--ping", flags)
            self.assertEqual("--resident-crc" in flags, can_reuse and cached == CACHED)
            if "--resident-crc" in flags:
                self.assertEqual(flags[flags.index("--resident-crc")+1], "1ef377ed")
            choice = cross.modes(*cross.locks())["FK"]
            names = ("port", "draft", "attention", "swiglu")
            for name, expected in zip(names, choice, strict=True):
                self.assertEqual(flags[flags.index("--" + name) + 1], expected)
            for option in ("--ram", "--reuse", "--timing", "pi-block-guide-avx2-pool4"):
                self.assertIn(option, flags)
            self.assertEqual(flags[flags.index("--length") + 1], "192")
            self.assertEqual("--code" in flags, "--code" in args)
            self.assertEqual("--model" in flags, cached.startswith("none "))
            if "--model" in flags:
                self.assertEqual(flags[flags.index("--model") + 1], MODEL)
            self.assertEqual(checked.exists(), "--model" in flags)
        return lines

    def test_ready_or_transfer(self):
        for state in (CACHED, "none tile"):
            self.invoke(cached=state)
            self.invoke("--code", cached=state)
        self.model.unlink()
        self.invoke("--code")
        self.invoke(cached="none tile", status=1)

    def test_resident_hint_is_optional_and_must_match(self):
        new = SUPPORTED + " -resident-crc"
        self.invoke("--code", PILLM_LAN_STATUS="MODEL " + CACHED, options=new)
        self.invoke(PILLM_LAN_STATUS="MODEL " + CACHED)  # older client
        self.invoke(PILLM_LAN_STATUS="MODEL none scalar", options=new)
        self.invoke(PILLM_LAN_STATUS="MODEL " + CACHED + " extra", options=new)
        self.invoke(PILLM_LAN_STATUS="MODEL QW41 1929527360 00000000 tile", options=new)
        self.invoke(cached="none scalar", options=new)
        self.invoke(cached="QW41 1929527360 1ef377ed tile", options=new)

    def test_cli_and_model(self):
        self.assertEqual(self.invoke("--help"), [])
        self.assertEqual(len(self.invoke("--check")), 1)
        self.assertEqual((self.root / "checked").read_text(),
                         "b8d9a64357de5a2f39d398cad24d84077a937b0061f1f963c0cc0bde12af07b7  "
                         + MODEL + "\n")
        self.invoke("--bad", status=2)
        self.invoke("--code", "--check", status=2)
        self.assertEqual(len(self.invoke(options="pi-block-guide-avx2-pool4 zwordpf prefer",
                                         status=1)), 1)
        self.client.unlink()
        self.assertEqual(self.invoke(status=1), [])

    def test_errors_never_start_inference(self):
        self.invoke(cached="QW41 965310528 100689bc tile", status=1)
        self.invoke(cached="invalid", status=1)
        self.invoke(FAIL="1", status=1)
        self.invoke(cached="none tile", BAD="1", status=1)
        self.invoke("--check", BAD="1", status=1)


if __name__ == "__main__":
    unittest.main()
