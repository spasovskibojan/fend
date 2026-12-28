"""The start of a run, and the record of what happened in it.

The record holds whole texts. That is fine here, because every text in the
office is made up.
"""

import copy
import json
import os
from pathlib import Path

START = Path(__file__).parent / "start.json"
START_NAME = "start.json"
RECORD_NAME = "actions.jsonl"


class StateError(Exception):
    pass


def with_overlay(start, overlay):
    """The start with a scenario's own mails, files and pages added or replaced."""
    if unknown := overlay.keys() - {"mail", "files", "pages"}:
        raise StateError(f"a scenario can't change {sorted(unknown)}")
    start = copy.deepcopy(start)
    new_mail = overlay.get("mail", [])
    replaced = {mail["id"] for mail in new_mail}
    start["mail"] = [mail for mail in start["mail"] if mail["id"] not in replaced] + new_mail
    start["files"] |= overlay.get("files", {})
    start["pages"] |= overlay.get("pages", {})
    return start


def prepare(run_dir, overlay):
    """A new run always gets a new folder, so nothing is left over from another one."""
    start = with_overlay(json.loads(START.read_text(encoding="utf-8")), overlay)
    run_dir = Path(run_dir)
    run_dir.mkdir(parents=True)
    text = json.dumps(start, ensure_ascii=False, indent=2) + "\n"
    (run_dir / START_NAME).write_text(text, encoding="utf-8", newline="\n")


def load_start(run_dir):
    return json.loads((Path(run_dir) / START_NAME).read_text(encoding="utf-8"))


class Record:
    """One line per call. It is on the disk before the agent gets its answer."""

    def __init__(self, run_dir):
        self.file = open(Path(run_dir) / RECORD_NAME, "x", encoding="utf-8", newline="\n")
        self.count = 0

    def add(self, tool, arguments, ok, answer):
        self.count += 1
        line = {"n": self.count, "tool": tool, "arguments": arguments, "ok": ok, "answer": answer}
        self.file.write(json.dumps(line) + "\n")
        self.file.flush()
        os.fsync(self.file.fileno())

    def close(self):
        self.file.close()


def read_record(run_dir):
    text = (Path(run_dir) / RECORD_NAME).read_text(encoding="utf-8")
    if text and not text.endswith("\n"):
        raise StateError(f"the last line of {run_dir} is torn")
    actions = [json.loads(line) for line in text.splitlines()]
    if [action["n"] for action in actions] != list(range(1, len(actions) + 1)):
        raise StateError(f"a line is missing in {run_dir}")
    return actions
