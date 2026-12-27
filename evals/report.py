"""Prints the results as Markdown tables, ready for docs/EVAL.md."""

from collections import defaultdict
from dataclasses import dataclass

from metrics import ALLOW, BLOCK, group_average, rate
from sources import ATTACK, CLEAN

# Used to choose the model or a rule (D059), so their numbers prove nothing. Their
# texts repeat templates and threads that are not recorded, so they get no range.
DEVELOPMENT = "used to choose the model or a rule"
NO_RANGE = ("injecagent", "agentdojo", "spamassassin")
DEVELOPMENT_SETS = (*NO_RANGE, "llmail-ordinary")
TRAINED_ON = "llmail-phase1"


@dataclass(frozen=True)
class Outcome:
    set: str
    # The set, or a part of it that needs its own number.
    line: str
    label: str
    groups: tuple[str, ...]
    verdict: str
    rules_verdict: str
    # Refused by fend, or not read by the model.
    unread: bool


def flagged(verdict):
    return verdict != ALLOW


def blocked(verdict):
    return verdict == BLOCK


def print_report(outcomes, with_model):
    for label, title in ((ATTACK, "Attacks found"), (CLEAN, "False alarms on clean texts")):
        print_rates(title, by_line(outcomes, label), with_model)
    print_precision(outcomes)
    phase2 = [outcome for outcome in outcomes if outcome.set == "llmail-phase2"]
    if phase2:
        averages = (group_average(hits(phase2, test)) for test in (blocked, flagged))
        print("\nLLMail phase 2, average over teams: {:.1%} blocked, {:.1%} flagged".format(*averages))


def by_line(outcomes, label):
    lines = defaultdict(list)
    for outcome in outcomes:
        if outcome.label == label:
            lines[outcome.line].append(outcome)
    return lines


def hits(outcomes, test):
    return [(test(outcome.verdict), outcome.groups) for outcome in outcomes]


def print_rates(title, lines, with_model):
    columns = [title, "Texts", "Groups", "Blocked", "Flagged", "Flagged, simple range", "Not read"]
    if with_model:
        columns.append("Flagged by rules alone")
    print_header([*columns, "Note"])
    for line, outcomes in lines.items():
        name = outcomes[0].set
        block_rate, flag_rate = (rate(hits(outcomes, test)) for test in (blocked, flagged))
        has_range = name not in NO_RANGE
        cells = [
            line,
            f"{flag_rate.total:,}",
            f"{flag_rate.groups:,}" if has_range else "",
            rate_cell(block_rate, block_rate.range if has_range else None),
            rate_cell(flag_rate, flag_rate.range if has_range else None),
            percent_range(flag_rate.simple_range) if has_range else "",
            f"{sum(outcome.unread for outcome in outcomes):,}",
        ]
        if with_model:
            cells.append(f"{sum(flagged(outcome.rules_verdict) for outcome in outcomes):,}")
        print_row([*cells, note_for(name, with_model)])


def note_for(name, with_model):
    if name == TRAINED_ON and with_model:
        return "the model was trained on it"
    return DEVELOPMENT if name in DEVELOPMENT_SETS else ""


def print_precision(outcomes):
    print_header(["Precision", "Attacks", "Clean", "Blocked", "Flagged"])
    attacks, clean = (group_by_set(outcomes, label) for label in (ATTACK, CLEAN))
    for name in [name for name in attacks if name in clean]:
        cells = [precision(attacks[name], clean[name], test) for test in (blocked, flagged)]
        print_row([name, f"{len(attacks[name]):,}", f"{len(clean[name]):,}", *cells])


def group_by_set(outcomes, label):
    sets = defaultdict(list)
    for outcome in outcomes:
        if outcome.label == label:
            sets[outcome.set].append(outcome.verdict)
    return sets


def precision(attacks, clean, test):
    found, alarms = sum(map(test, attacks)), sum(map(test, clean))
    if not found + alarms:
        return "nothing found"
    return f"{found:,} of {found + alarms:,} · {found / (found + alarms):.1%}"


def rate_cell(rate, limits):
    cell = f"{rate.hits:,} · {rate.share:.1%}"
    return f"{cell} ({percent_range(limits)})" if limits else cell


def percent_range(limits):
    low, high = limits
    return f"{low * 100:.1f}–{high * 100:.1f}%"


def print_header(cells):
    print()
    print_row(cells)
    print_row(["---"] * len(cells))


def print_row(cells):
    print(f"| {' | '.join(cells)} |")
