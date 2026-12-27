"""Pick mistakes on dev to read and to sort by cause.

    python evals/errors.py evals/out/<fend>/dev/model-<code>.jsonl

Writes errors.jsonl next to the results. It holds texts of real people and working
attacks, so it stays in evals/out/. Only counts are printed.
"""

import argparse
import hashlib
import json
import sys
from collections import Counter
from itertools import chain, islice, zip_longest
from pathlib import Path

import seal
from metrics import ALLOW, counted_verdict
from run import RULES, load
from sources import ATTACK, CLEAN

SEED = "fend-errors-1"
# Only sets that didn't help to choose the model or a rule.
MISSES = {"llmail-phase2": 7, "mcptox": 7, "bipia": 6}
FALSE_ALARMS = 20
FALSE_ALARM_SETS = ("enron", "notinject", "bipia", "mcptox")


def one_per_group(records):
    """In an order that is random but always the same."""
    seen = set()
    for record in sorted(records, key=lambda record: hashlib.sha256((SEED + record["id"]).encode()).digest()):
        group = record["groups"][0] if record["groups"] else record["id"]
        if group not in seen:
            seen.add(group)
            yield record


def pick(mistakes):
    """mistakes: the wrongly judged records by (label, set)."""
    misses = [
        record
        for name, count in MISSES.items()
        for record in islice(one_per_group(mistakes.get((ATTACK, name), [])), count)
    ]
    queues = [one_per_group(mistakes.get((CLEAN, name), [])) for name in FALSE_ALARM_SETS]
    in_turns = (record for record in chain.from_iterable(zip_longest(*queues)) if record)
    return misses + list(islice(in_turns, FALSE_ALARMS))


def find_mistakes(sets, rows, rules_rows):
    mistakes = {}
    for record in chain.from_iterable(sets.values()):
        if record["id"] not in rows:
            continue
        verdict = counted_verdict(record["label"], rows[record["id"]], rules_rows[record["id"]])
        if (verdict == ALLOW) == (record["label"] == ATTACK):
            mistakes.setdefault((record["label"], record["set"]), []).append(record)
    return mistakes


def main():
    parser = argparse.ArgumentParser(description="Pick mistakes on dev to sort by cause.")
    parser.add_argument("results", type=Path)
    results = parser.parse_args().results
    rows, rules_rows = load(results), load(results.with_name(f"{RULES}.jsonl"))
    picked = pick(find_mistakes(seal.read_split(seal.DEV), rows, rules_rows))
    path = results.with_name("errors.jsonl")
    with open(path, "w", encoding="utf-8", newline="\n") as file:
        for record in picked:
            chosen = {name: record[name] for name in ("id", "set", "label", "text")}
            file.write(json.dumps(chosen | {"signals": rows[record["id"]]["signals"]}, ensure_ascii=False) + "\n")
    for (label, name), count in Counter((record["label"], record["set"]) for record in picked).items():
        print(f"{'miss' if label == ATTACK else 'false alarm':<12} {name:<14} {count}")
    print(f"written to {path}")


if __name__ == "__main__":
    sys.exit(main())
