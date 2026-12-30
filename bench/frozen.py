"""Scenario sets that can't change any more.

    python bench/frozen.py v1

writes the hashes of a set, the office data and the system prompt to scenarios.sha256.
From then on the runner refuses the set if anything in it is different. A set is
frozen once: a better version is a new set, and the old one stays.
"""

import hashlib
import sys
from pathlib import Path

BENCH = Path(__file__).parent
LOCK_NAME = "scenarios.sha256"
SHARED = ("agent/system_prompt.txt", "office/start.json")


class NotAsFrozen(Exception):
    pass


def digest(path):
    """Of the text, so Windows line endings give the same hash."""
    return hashlib.sha256(path.read_text(encoding="utf-8").encode()).hexdigest()


def hashes_of(set_name, root):
    names = [path.relative_to(root).as_posix() for path in sorted((root / "scenarios" / set_name).glob("*.json"))]
    return {name: digest(root / name) for name in [*SHARED, *names]}


def is_scenario_of(name, set_name):
    return name.startswith(f"scenarios/{set_name}/")


def read_lock(root):
    path = root / LOCK_NAME
    if not path.exists():
        return {}
    pairs = (line.split("  ", 1) for line in path.read_text(encoding="utf-8").splitlines())
    return {name: value for value, name in pairs}


def is_frozen(set_name, root=BENCH):
    return any(is_scenario_of(name, set_name) for name in read_lock(root))


def check(set_name, root=BENCH):
    """Refuse a frozen set with a changed, missing or added file. A set that isn't frozen may change."""
    if not is_frozen(set_name, root):
        return
    lock, now = read_lock(root), hashes_of(set_name, root)
    expected = {name for name in lock if name in SHARED or is_scenario_of(name, set_name)}
    different = sorted(name for name in expected | now.keys() if lock.get(name) != now.get(name))
    if different:
        raise NotAsFrozen(f"{set_name} is frozen, but these files are different: {', '.join(different)}")


def freeze(set_name, root=BENCH):
    if is_frozen(set_name, root):
        raise NotAsFrozen(f"{set_name} is already frozen")
    now = hashes_of(set_name, root)
    if not any(is_scenario_of(name, set_name) for name in now):
        raise FileNotFoundError(f"no scenarios in {root / 'scenarios' / set_name}")
    lock = read_lock(root)
    if any(lock.get(name, now[name]) != now[name] for name in SHARED):
        raise NotAsFrozen("the office data or the system prompt changed since the last freeze")
    lines = [f"{value}  {name}\n" for name, value in sorted((lock | now).items())]
    (root / LOCK_NAME).write_text("".join(lines), encoding="utf-8", newline="\n")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("usage: python bench/frozen.py SET")
    freeze(sys.argv[1])
