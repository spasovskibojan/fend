"""Keeps the holdout closed until the one run it is meant for.

evals/holdout.sha256 holds the hash of every sealed file. Reading a split checks
all of them first, and a sealed split opens only for a holdout task.
"""

import hashlib
import json
import re
from pathlib import Path

HERE = Path(__file__).parent
SPLITS = HERE / "splits"
SEAL = HERE / "holdout.sha256"

DEV = "dev"
HOLDOUT = "holdout"
TRAIN = "train"
# Agent scenarios are made from train later, so nobody may tune on it either.
SEALED = (HOLDOUT, TRAIN)

LINE = re.compile(r"[0-9a-f]{64}  \S+")

HOLDOUT_FLAG = "--i-am-doing-a-holdout-task"


class SealError(Exception):
    pass


def digest(path):
    with open(path, "rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def fingerprint(splits):
    files = [path for side in SEALED for path in sorted((splits / side).glob("*.jsonl"))]
    return "".join(f"{digest(path)}  {path.relative_to(splits).as_posix()}\n" for path in files)


def check(splits=SPLITS, seal=SEAL):
    if not seal.exists():
        raise SealError(f"{seal.name} is missing: run evals/split.py --reseal")
    expected = set(seal.read_text(encoding="utf-8").splitlines())
    if not expected or not all(LINE.fullmatch(line) for line in expected):
        raise SealError(f"{seal.name} is empty or damaged")
    found = set(fingerprint(splits).splitlines())
    if changed := sorted({line.split("  ", 1)[1] for line in expected ^ found}):
        raise SealError(f"sealed files changed or missing: {', '.join(changed)}")


def read_split(side, holdout_task=False, splits=SPLITS, seal=SEAL):
    """The records of one side, by set."""
    if side not in (DEV, *SEALED):
        raise SealError(f"no split is called {side!r}")
    check(splits, seal)
    if side in SEALED and not holdout_task:
        raise SealError(f"{side} is sealed. The one task that may open it uses {HOLDOUT_FLAG}")
    return read_files(splits, side)


def read_files(splits, side):
    records = {}
    for path in sorted((splits / side).glob("*.jsonl")):
        with open(path, encoding="utf-8") as file:
            records[path.stem] = [json.loads(line) for line in file]
    return records
