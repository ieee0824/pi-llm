"""Reuse the exact same host compilation and source-extraction path as run.py."""
import run

original = run.generate


def with_mirror(tmp):
    original(tmp)
    (tmp / "mirror.rs").write_text(run.read(run.HERE / "mirror.rs"))
    path = tmp / "check.rs"
    src = run.replace_once(path.read_text(), "fn main() {", "fn previous_main() {")
    path.write_text(src + '\ninclude!("mirror.rs");\n')


if __name__ == "__main__":
    run.read(run.HERE / "mirror.py")
    run.generate = with_mirror
    run.run()
