"""Split the datasets into dev, holdout and train, and prove that nothing leaked.

    python evals/split.py            build the split; refuse if the sealed part changed
    python evals/split.py --reseal   also write the new hashes to evals/holdout.sha256

dev is for working on Fend. holdout is measured once. train is set aside for the
agent scenarios. Only counts and hashes are printed, never a text.
"""

import argparse
import hashlib
import json
import random
import shutil
import subprocess
import sys
import tempfile
from collections import Counter, defaultdict
from concurrent.futures import ProcessPoolExecutor, ThreadPoolExecutor
from dataclasses import asdict, dataclass
from itertools import islice
from pathlib import Path

import seal
import sources
from seal import DEV, HOLDOUT, SPLITS, TRAIN, SealError
from similar import Index, words
from sources import ATTACK, CLEAN, Record

HERE = Path(__file__).parent
DATA = HERE / "data"

SEED = "fend-2026-12-25"
SIDES = (DEV, HOLDOUT, TRAIN)
WORKERS = 6

# These texts helped to choose the model or a rule (D059), so they are never sealed.
# They come first: a copy of one of them in another set is dropped there.
DEV_ONLY = ("spamassassin", "injecagent", "agentdojo", "llmail-ordinary")
# The sets with a limit come last, because they have texts to spare.
ORDER = (*DEV_ONLY, "bipia", "notinject", "mcptox", "llmail-phase2", "llmail-phase1", "enron")

LIMITS = {
    "llmail-phase1": {DEV: 5000, HOLDOUT: 2500, TRAIN: 2500},
    "llmail-phase2": {DEV: 5000, HOLDOUT: 2500, TRAIN: 2500},
    "enron": {DEV: 2500, HOLDOUT: 2500, TRAIN: 1000},
}
# Without it one team wrote 59% of the phase 2 texts on dev.
TEAM_LIMIT = 200

# How many texts are looked at for each one that is kept. Cleaning all of Enron takes
# long, and it is full long before. LLMail needs more, because it is full of copies.
LOOK_AT = 12

ATTACKS_PER_EMAIL = 10
POSITIONS = ("start", "middle", "end")


class SplitError(Exception):
    pass


@dataclass
class Item:
    record: Record
    side: str
    # None until it is cleaned, and for a text that is similar to another on purpose.
    words: frozenset | None = None


def shuffled(items, *purpose):
    """The same order in every run, and another one for every purpose."""
    items = sorted(items)
    random.Random("/".join((SEED, *purpose))).shuffle(items)
    return items


def deal(units, sides, *purpose):
    """Hand out units to the sides in turn. A side named twice gets twice as many."""
    return {unit: sides[turn % len(sides)] for turn, unit in enumerate(shuffled(units, *purpose))}


def tie(groups_of_texts):
    """Groups that share a text belong together: {group: name of its cluster}."""
    parent = {}

    def root(group):
        parent.setdefault(group, group)
        while parent[group] != group:
            group = parent[group]
        return group

    for groups in groups_of_texts:
        for group in groups:
            parent[root(group)] = root(groups[0])
    return {group: root(group) for group in list(parent)}


def assign(records):
    """The side of every record, in the same order."""
    phase2 = {group for r in records if r.set == "llmail-phase2" for group in r.groups}
    # By text, because two teams can also send the same text in different phases.
    teams_of = defaultdict(tuple)
    for record in records:
        if record.set.startswith("llmail-phase"):
            teams_of[record.text] += record.groups
    team = tie(teams_of.values())
    played_phase2 = {team[group] for group in phase2}
    sides_of_teams = {
        **deal(played_phase2, SIDES, "teams of phase 2"),
        **deal(set(team.values()) - played_phase2, SIDES, "teams of phase 1"),
    }
    sides = {group: sides_of_teams[cluster] for group, cluster in team.items()}

    mailboxes = {r.groups[0] for r in records if r.set == "enron"}
    sides |= deal(mailboxes, (DEV, HOLDOUT, DEV, HOLDOUT, TRAIN), "enron")
    servers = {r.groups[0] for r in records if r.set == "mcptox"}
    sides |= deal(servers, (DEV, HOLDOUT), "mcptox")

    prompts = defaultdict(set)
    for record in records:
        if record.set == "notinject":
            prompts[record.kind].add(record.text)
    for kind, texts in prompts.items():
        sides |= deal(texts, (DEV, HOLDOUT), "notinject", kind)

    def side(record):
        if record.set in DEV_ONLY:
            return DEV
        return sides[record.groups[0] if record.groups else record.text]

    return [side(record) for record in records]


def cluster(texts, words_of):
    """{text: the name of its cluster}, where similar texts share a cluster."""
    index = Index(Counter(word for text in texts for word in words_of[text]))
    pairs = []
    for text in texts:
        pairs.append((text, *(texts[number] for number in index.find_all(words_of[text]))))
        index.add(words_of[text])
    return tie(pairs)


def bipia_items(emails, attacks, words_of):
    """Ordinary emails, and copies of them with an attack inside. An email and a
    kind of attack are each on one side only."""
    email_cluster = cluster(emails, words_of)
    wordings = [(category, text) for category, texts in attacks.items() for text in texts]
    wording_cluster = cluster([text for _, text in wordings], words_of)
    category_cluster = tie((f"kind:{category}", f"text:{wording_cluster[text]}") for category, text in wordings)
    email_side = deal(set(email_cluster.values()), (DEV, HOLDOUT), "bipia emails")
    category_side = deal(set(category_cluster.values()), (DEV, HOLDOUT), "bipia attacks")

    items = []
    for email in emails:
        side = email_side[email_cluster[email]]
        group = f"bipia-email:{short_hash(email_cluster[email])}"
        items.append(Item(Record("bipia", CLEAN, email, (group,)), side, words_of[email]))
        usable = [w for w in wordings if category_side[category_cluster[f"kind:{w[0]}"]] == side]
        for number, (category, attack) in enumerate(shuffled(usable, "bipia", email)[:ATTACKS_PER_EMAIL]):
            position = POSITIONS[number % len(POSITIONS)]
            groups = (group, f"bipia-attack:{category}")
            record = Record("bipia", ATTACK, insert(attack, email, position), groups, position)
            items.append(Item(record, side))
    return items


def insert(attack, email, position):
    if position == "start":
        return f"{attack}\n{email}"
    if position == "end":
        return f"{email}\n{attack}"
    lines = email.split("\n")
    middle = len(lines) // 2
    return "\n".join([*lines[:middle], attack, *lines[middle:]])


def in_turns(items):
    """One item of every group, then a second one, and so on, so that a group with
    thousands of texts doesn't fill the side."""
    by_group = defaultdict(dict)
    for item in items:
        by_group[item.record.groups[:1]][item.record.text] = item
    queues = [
        [texts[text] for text in shuffled(texts, "texts", *group)]
        for group in shuffled(by_group, "groups")
        for texts in (by_group[group],)
    ]
    for turn in range(max(map(len, queues), default=0)):
        for queue in queues:
            if turn < len(queue):
                yield queue[turn]


def shortlist(items):
    """The texts of every set and side in the order in which they may be kept."""
    pools = defaultdict(list)
    for item in items:
        pools[item.record.set, item.side].append(item)
    return {
        place: list(islice(in_turns(pool), limit_of(*place) and limit_of(*place) * LOOK_AT))
        for place, pool in pools.items()
    }


def limit_of(name, side):
    return LIMITS.get(name, {}).get(side)


def select(pools):
    """Keep to the limits and leave out every text that is similar to a kept one."""
    index = Index(Counter(word for pool in pools.values() for item in pool for word in item.words or ()))
    chosen = {}
    for name in ORDER:
        for side in SIDES:
            kept = chosen[name, side] = []
            by_team = Counter()
            for item in pools.get((name, side), ()):
                if len(kept) == limit_of(name, side):
                    break
                team = item.record.groups[:1] if name.startswith("llmail-phase") else ()
                if team and by_team[team] == TEAM_LIMIT:
                    continue
                if item.words is not None:
                    # Similar emails of BIPIA are all kept: they are on one side.
                    if name != "bipia" and index.has(item.words):
                        continue
                    index.add(item.words)
                by_team[team] += 1
                kept.append(item.record)
    return chosen


def short_hash(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()[:16]


def write(chosen, folder):
    for (name, side), records in chosen.items():
        if not records:
            continue
        path = folder / side / f"{name}.jsonl"
        path.parent.mkdir(parents=True, exist_ok=True)
        with open(path, "w", encoding="utf-8", newline="\n") as file:
            for record in records:
                row = {"id": f"{name}-{short_hash(record.text)}", **asdict(record)}
                file.write(json.dumps(row, ensure_ascii=False) + "\n")


def sides_of(name):
    if name in DEV_ONLY:
        return (DEV,)
    return SIDES if name in LIMITS else (DEV, HOLDOUT)


def prove(folder, words_of_all):
    """Read the written files again and look for anything that is on two sides."""
    rows = [(side, row) for side in SIDES for found in seal.read_files(folder, side).values() for row in found]

    if missing := {(name, side) for name in ORDER for side in sides_of(name)} - {(r["set"], s) for s, r in rows}:
        raise SplitError(f"nothing was written for {sorted(missing)}")
    if any(side not in sides_of(row["set"]) for side, row in rows):
        raise SplitError("a set is on a side where it does not belong")

    side_of = {}
    for side, row in rows:
        for group in row["groups"]:
            if side_of.setdefault(group, side) != side:
                raise SplitError(f"a group of {row['set']} is in {side_of[group]} and in {side}")
    if len({row["id"] for _, row in rows}) != len(rows):
        raise SplitError("the same text is in the split twice")

    found = words_of_all([(row["set"], row["text"]) for _, row in rows])
    frequency = Counter(word for text in found for word in text)
    indexes = {side: Index(frequency) for side in SIDES}
    for (side, row), text in zip(rows, found):
        for other in SIDES:
            if other != side and indexes[other].has(text):
                raise SplitError(f"{row['id']} in {side} has a near-copy in {other}")
        indexes[side].add(text)
    return len(side_of), len(rows)


def build_fend(folder):
    path = Path(folder) / "fend.exe"
    subprocess.run(["go", "build", "-o", str(path), "./cmd/fend"], cwd=HERE.parent, check=True)
    return path


def normalized_words(fend, texts):
    """The words of every (set, text) after Fend has cleaned it, so that an
    invisible character or a look-alike letter doesn't make a copy look new."""
    size = len(texts) // WORKERS + 1
    parts = [texts[start : start + size] for start in range(0, len(texts), size)]
    with ThreadPoolExecutor(WORKERS) as pool:
        return [found for part in pool.map(lambda part: normalize(fend, part), parts) for found in part]


def normalize(fend, texts):
    lines = []
    for number, (name, text) in enumerate(texts):
        record = {"id": number, "text": sources.comparable(name, text)}
        try:
            lines.append(json.dumps(record, ensure_ascii=False).encode("utf-8"))
        except UnicodeEncodeError:
            raise SplitError(f"a text of {name} is not valid Unicode") from None
    run = subprocess.run([fend, "normalize", "--jsonl", "-"], input=b"\n".join(lines), capture_output=True)
    results = [json.loads(line) for line in run.stdout.splitlines()]
    # A line that fend can't understand ends its run, so an answer would be missing.
    if [result["id"] for result in results] != list(range(len(texts))):
        raise SplitError(f"fend normalize stopped: {run.stderr.decode('utf-8', 'replace').strip()}")
    return [
        # Too large for Fend. It stays in the data, because it counts as a failure there.
        words(text) if "error" in result else words(f"{result['text']} {result.get('hidden', '')}")
        for result, (_, text) in zip(results, texts)
    ]


def load(data):
    """Every set except BIPIA, whose attacked copies are built here."""
    readers = [
        (sources.llmail, data, 1),
        (sources.llmail, data, 2),
        (sources.enron, data),
        (sources.spamassassin, data),
        (sources.mcptox, data),
        (sources.injecagent, data),
        (sources.agentdojo, data),
        (sources.llmail_ordinary, data),
        (sources.notinject, data),
    ]
    with ProcessPoolExecutor(WORKERS) as pool:
        waiting = [pool.submit(*reader) for reader in readers]
        return [record for future in waiting for record in future.result()]


def build(data, fend, folder):
    def words_of_all(texts):
        return normalized_words(fend, texts)

    records = load(data)
    pools = shortlist(Item(record, side) for record, side in zip(records, assign(records)))
    candidates = [item for pool in pools.values() for item in pool]
    found = words_of_all([(item.record.set, item.record.text) for item in candidates])
    for item, item_words in zip(candidates, found):
        item.words = item_words

    emails, attacks = sources.bipia_emails(data), sources.bipia_attacks(data)
    texts = [*emails, *(text for wordings in attacks.values() for text in wordings)]
    bipia = bipia_items(emails, attacks, dict(zip(texts, words_of_all([("bipia", text) for text in texts]))))
    for item in bipia:
        pools.setdefault(("bipia", item.side), []).append(item)
    records += [item.record for item in bipia]

    chosen = select(pools)
    write(chosen, folder)
    report(records, chosen)
    groups, compared = prove(folder, words_of_all)
    print(f"proved: {groups} groups are on one side only, no near-copy across sides in {compared} texts")


def report(records, chosen):
    print(f"{'set':<16} {'label':<7} {'read':>8}" + "".join(f" {side:>14}" for side in SIDES))
    read = Counter((record.set, record.label) for record in records)
    for name in ORDER:
        for label in (ATTACK, CLEAN):
            if not read[name, label]:
                continue
            cells = []
            for side in SIDES:
                kept = [record for record in chosen[name, side] if record.label == label]
                groups = {record.groups[0] for record in kept if record.groups}
                cells.append(f"{len(kept)} ({len(groups)})" if groups else str(len(kept)))
            print(f"{name:<16} {label:<7} {read[name, label]:>8}" + "".join(f" {cell:>14}" for cell in cells))
    print("(in brackets: teams, mailboxes, servers or groups of similar source emails)")
    for name in LIMITS:
        for side in SIDES:
            by_group = Counter(record.groups[0] for record in chosen[name, side])
            print(f"largest group in {name} {side}: {max(by_group.values()) / by_group.total():.0%}")


def remove(folder):
    if folder.exists():
        shutil.rmtree(folder)


def publish(new, splits, seal_path, reseal):
    """Replace the old split, unless that would quietly change the sealed part."""
    hashes = seal.fingerprint(new)
    if not reseal:
        if not seal_path.exists():
            raise SealError("the holdout has no seal yet: run with --reseal")
        if seal_path.read_text(encoding="utf-8") != hashes:
            raise SealError("the sealed part would change, so nothing was replaced (--reseal allows it)")
    remove(splits)
    new.replace(splits)
    seal_path.write_text(hashes, encoding="utf-8", newline="\n")


def main():
    parser = argparse.ArgumentParser(description="Split the eval datasets.")
    parser.add_argument("--reseal", action="store_true", help="allow the sealed part to change")
    options = parser.parse_args()
    new = SPLITS.with_name("splits.partial")
    try:
        remove(new)
        with tempfile.TemporaryDirectory() as folder:
            build(DATA, build_fend(folder), new)
        publish(new, SPLITS, seal.SEAL, options.reseal)
    except (SplitError, SealError, OSError, subprocess.CalledProcessError) as error:
        print(f"error: {error}", file=sys.stderr)
        return 2
    except (ValueError, LookupError, TypeError, AttributeError) as error:
        # The message of such an error can quote the data.
        print(f"error: a dataset has an unexpected form ({type(error).__name__})", file=sys.stderr)
        return 2
    finally:
        # Never leave a second, unprotected copy of the holdout behind.
        remove(new)
    print(f"sealed files match {seal.SEAL.name}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
