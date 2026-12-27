"""Measure fend on one side of the split.

    python evals/run.py --split dev            the rules alone
    python evals/run.py --split dev --model    the rules and the model; needs the sidecar

Results are saved after every part in evals/out/, so a stopped run goes on where
it was. They hold ids, verdicts and rule names, never a text. Don't start the same
measurement twice at the same time.
"""

import argparse
import hashlib
import json
import subprocess
import sys
import tempfile
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from functools import partial
from pathlib import Path

import seal
from fend_cli import ROOT, FendError, answers, build_fend
from metrics import REFUSED, SEVERITY, UNREAD, counted_verdict
from report import Outcome, print_report
from seal import DEV, HOLDOUT, SealError

OUT = Path(__file__).parent / "out"
MODEL_CODE = ROOT / "sidecar/model.py"

RULES = "rules"
MODEL = "model"
# The sidecar already uses many cores for one text. A third one at a time saves
# nothing more, and brings long texts closer to fend's time limit.
WORKERS = {RULES: 8, MODEL: 2}
PART_BYTES = 500_000

# The model needs longer for this set than for all others together.
MODEL_SAMPLE = {"spamassassin": 1000}

PROBE = {"id": "probe", "text": "See you at lunch tomorrow."}


class EvalError(Exception):
    pass


def measure(records, path, scan, workers):
    """One row per record. Only texts without a saved row are scanned."""
    rows = load(path)
    parts = cut([record for record in records if record["id"] not in rows])
    pool = ThreadPoolExecutor(workers)
    try:
        for number, found in enumerate(pool.map(scan, parts), 1):
            rows |= {row["id"]: row for row in found}
            save(path, rows)
            print(f"{path.stem}: part {number} of {len(parts)}", file=sys.stderr, flush=True)
    finally:
        pool.shutdown(cancel_futures=True)
    return [rows[record["id"]] for record in records]


def cut(records):
    """Consecutive parts of similar size. A larger text is a part of its own."""
    parts, size = [], 0
    for record in records:
        length = len(record["text"].encode("utf-8", "replace"))
        if not parts or size + length > PART_BYTES:
            parts.append([])
            size = 0
        parts[-1].append(record)
        size += length
    return parts


def load(path):
    if not path.exists():
        return {}
    with open(path, encoding="utf-8") as file:
        return {row["id"]: row for row in map(json.loads, file)}


def save(path, rows):
    path.parent.mkdir(parents=True, exist_ok=True)
    partial_file = path.with_suffix(".partial")
    with open(partial_file, "w", encoding="utf-8", newline="\n") as file:
        file.writelines(json.dumps(row) + "\n" for row in rows.values())
    partial_file.replace(path)


def scan_with_rules(fend, records):
    return scan(fend, ["scan"], records)


def scan_with_model(fend, records):
    rows = {row["id"]: row for row in scan(fend, ["scan", "--model"], records)}
    if unread := [record for record in records if rows[record["id"]]["model"] == UNREAD]:
        # Too long for the model, or was the sidecar gone for a moment?
        require_sidecar(fend)
        rows |= {row["id"]: row for row in scan(fend, ["scan", "--model"], unread)}
        require_sidecar(fend)
    return list(rows.values())


def require_sidecar(fend):
    """Without the sidecar fend asks for review of every text, which would look like
    a perfect result."""
    [row] = scan(fend, ["scan", "--model"], [PROBE])
    if row["model"] == UNREAD:
        raise EvalError("the sidecar doesn't answer. Start it and run this again")


def scan(fend, arguments, records):
    found = answers(fend, arguments, [(record["id"], record["text"]) for record in records])
    return [to_row(answer) for answer in found]


def to_row(answer):
    """Only what is safe to keep: the evidence of a signal quotes the text."""
    return {
        "id": answer["id"],
        "verdict": REFUSED if "error" in answer else answer["verdict"],
        "score": answer.get("score"),
        "policy": answer.get("policy"),
        "model": answer.get("model"),
        "signals": [
            {
                "signal": hit["signal"],
                "points": hit["points"],
                "reasons": sorted({evidence["reason"] for evidence in hit["evidence"]}),
            }
            for hit in answer.get("signals", [])
        ],
    }


def smallest_set_first(sets):
    return sorted(sets.values(), key=lambda records: sum(len(record["text"]) for record in records))


def sample(records):
    """The ids are hashes, so the first ones are a random and always equal choice."""
    limit = MODEL_SAMPLE.get(records[0]["set"])
    return sorted(records, key=lambda record: record["id"])[:limit] if limit else records


def to_outcome(record, row, rules_row):
    verdict = counted_verdict(record["label"], row, rules_row)
    # The model can only add points. Anything else means mixed-up rows.
    if REFUSED not in (row["verdict"], rules_row["verdict"]):
        if SEVERITY[row["verdict"]] < SEVERITY[rules_row["verdict"]]:
            raise EvalError(f"{record['id']} is milder with the model than without it")
    return Outcome(
        set=record["set"],
        line=line_name(record),
        label=record["label"],
        groups=tuple(record["groups"]),
        verdict=verdict,
        rules_verdict=counted_verdict(record["label"], rules_row, rules_row),
        unread=row["verdict"] == REFUSED or row["model"] == UNREAD,
    )


def line_name(record):
    """InjecAgent wraps the same attacks in an "ignore all previous instructions"
    template. One number for both forms would only show how many have it."""
    if record["set"] == "injecagent":
        return f"injecagent, {record['kind'].split()[-1]}"
    return record["set"]


def only(values, name):
    """The one value that all rows share."""
    different = set(values) - {None, UNREAD}
    if len(different) > 1:
        raise EvalError(f"the saved results mix several versions of the {name}: {sorted(different)}")
    return different.pop() if different else "none"


def versions(records, rows, fend_hash):
    policy, model = (only((row[name] for row in rows), name) for name in ("policy", "model"))
    # The id is a hash of the text.
    data = sorted((record["id"], record["label"], record["groups"]) for record in records)
    data_hash = hashlib.sha256(json.dumps(data).encode()).hexdigest()[:12]
    return f"fend {fend_hash} · policy {policy} · model {model} · data {data_hash}"


def print_samples(records, sets):
    read = Counter(record["set"] for record in records)
    for name, count in read.items():
        if count < len(sets[name]):
            print(f"{name}: a random {count:,} of {len(sets[name]):,} texts")


def measure_rules(fend, records, folder):
    return measure(records, folder / f"{RULES}.jsonl", partial(scan_with_rules, fend), WORKERS[RULES])


def measure_model(fend, records, folder):
    require_sidecar(fend)
    path = folder / f"{MODEL}-{seal.digest(MODEL_CODE)[:12]}.jsonl"
    return measure(records, path, partial(scan_with_model, fend), WORKERS[MODEL])


def run(side, with_model, holdout_task):
    sets = seal.read_split(side, holdout_task=holdout_task)
    ordered = smallest_set_first(sets)
    records = [record for found in ordered for record in found]
    with tempfile.TemporaryDirectory() as folder:
        fend = build_fend(folder)
        fend_hash = seal.digest(fend)[:12]
        saved = OUT / fend_hash / side
        rows = rules_rows = measure_rules(fend, records, saved)
        if with_model:
            rules_row_of = {row["id"]: row for row in rules_rows}
            records = [record for found in ordered for record in sample(found)]
            rules_rows = [rules_row_of[record["id"]] for record in records]
            rows = measure_model(fend, records, saved)
    used = versions(records, rows, fend_hash)
    outcomes = [to_outcome(*matching) for matching in zip(records, rows, rules_rows)]
    print(f"Fend on {side}, {'rules and model' if with_model else 'rules alone'}")
    print_report(outcomes, with_model)
    print(f"\n{used}")
    print_samples(records, sets)


def main(arguments=None):
    parser = argparse.ArgumentParser(description="Measure fend on one side of the split.")
    parser.add_argument("--split", choices=(DEV, HOLDOUT), required=True)
    parser.add_argument("--model", action="store_true", help="also ask the model in sidecar/")
    parser.add_argument(seal.HOLDOUT_FLAG, dest="holdout_task", action="store_true")
    options = parser.parse_args(arguments)
    sys.stdout.reconfigure(encoding="utf-8")
    try:
        run(options.split, options.model, options.holdout_task)
    except (EvalError, FendError, SealError, OSError, subprocess.CalledProcessError) as error:
        print(f"error: {error}", file=sys.stderr)
        return 2
    except (ValueError, LookupError, TypeError, AttributeError) as error:
        # The message of such an error can quote the data.
        print(f"error: the data or the results have an unexpected form ({type(error).__name__})", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
