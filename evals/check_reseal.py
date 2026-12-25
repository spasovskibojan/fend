"""Fail when a commit changed evals/holdout.sha256 without saying [reseal].

It reads the whole history, so it needs a full clone and also covers force pushes.
"""

import subprocess
import sys
from pathlib import Path

SEAL = "evals/holdout.sha256"
MARK = "[reseal]"


def git(folder, *arguments):
    run = subprocess.run(["git", *arguments], cwd=folder, capture_output=True, text=True, encoding="utf-8", check=True)
    return run.stdout


def unmarked(folder):
    """The commits that touched the seal without the mark in their message."""
    if git(folder, "rev-parse", "--is-shallow-repository").strip() != "false":
        raise SystemExit("error: this is a shallow clone, the history can't be checked")
    # -c lists a file of a merge only when it differs from every parent, so a merge
    # that brings in a marked commit is fine and one that edits the seal is not.
    log = git(folder, "log", "-c", "--root", "--no-renames", "--name-only", "--format=%x00%H%x01%B%x02")
    commits = []
    for entry in log.split("\0")[1:]:
        commit, rest = entry.split("\1", 1)
        message, files = rest.split("\2", 1)
        if SEAL in files.splitlines() and MARK not in message:
            commits.append(commit)
    return commits


def main():
    commits = unmarked(Path(__file__).parent.parent)
    for commit in commits:
        print(f"error: {commit[:12]} changes {SEAL} without {MARK} in its message", file=sys.stderr)
    return 1 if commits else 0


if __name__ == "__main__":
    sys.exit(main())
