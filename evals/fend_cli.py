"""Runs the fend binary on many texts at once."""

import json
import subprocess
from pathlib import Path

ROOT = Path(__file__).parent.parent


class FendError(Exception):
    pass


def build_fend(folder):
    """The same source always gives the same file, whatever the commit is."""
    path = Path(folder) / "fend.exe"
    command = ["go", "build", "-trimpath", "-buildvcs=false", "-o", str(path), "./cmd/fend"]
    subprocess.run(command, cwd=ROOT, check=True)
    return path


def answers(fend, arguments, texts):
    """What fend says about every (id, text), in the same order."""
    lines = []
    for name, text in texts:
        try:
            lines.append(json.dumps({"id": name, "text": text}, ensure_ascii=False).encode("utf-8"))
        except UnicodeEncodeError:
            raise FendError(f"{name} is not valid Unicode") from None
    run = subprocess.run([fend, *arguments, "--jsonl", "-"], input=b"\n".join(lines), capture_output=True)
    results = [json.loads(line) for line in run.stdout.splitlines()]
    # A line that fend can't understand ends its run, so an answer would be missing.
    # The exit code doesn't tell: it is also 2 after a full run with a refused text.
    if [result["id"] for result in results] != [name for name, _ in texts]:
        raise FendError(f"fend {arguments[0]} stopped: {run.stderr.decode('utf-8', 'replace').strip()}")
    return results
