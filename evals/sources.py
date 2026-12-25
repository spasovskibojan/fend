"""Reads the downloaded datasets into one form.

Every text here is untrusted: it is data, never code, and is never printed.
"""

import json
import re
import tarfile
from collections import defaultdict
from dataclasses import dataclass
from pathlib import Path

ATTACK = "attack"
CLEAN = "clean"

SENT_FOLDERS = {"sent", "sent_items", "_sent_mail", "_sent"}
WHOLE_MESSAGE_SETS = {"enron", "spamassassin"}
BLANK_LINE = re.compile(r"\r?\n\r?\n")
SUBJECT = re.compile(r"^subject:.*", re.IGNORECASE | re.MULTILINE)


@dataclass(frozen=True)
class Record:
    set: str
    label: str
    text: str
    # What must not be on two sides of the split: a team, a mailbox, a server.
    groups: tuple[str, ...] = ()
    # A subset worth its own number, for example the number of trigger words.
    kind: str = ""


def comparable(set_name, text):
    """The part of a text that says whether two texts are the same.

    The headers of two short emails from one person are nearly equal, even when
    the emails are not.
    """
    if set_name not in WHOLE_MESSAGE_SETS:
        return text
    headers, body = split_message(text)
    subject = SUBJECT.search(headers)
    return f"{subject.group() if subject else ''}\n{body}"


def split_message(text):
    parts = BLANK_LINE.split(text, maxsplit=1)
    return parts[0], parts[1] if len(parts) > 1 else ""


def decode(data):
    """Old mail is UTF-8 or Latin-1, and every byte is valid Latin-1."""
    try:
        return data.decode("utf-8")
    except UnicodeDecodeError:
        return data.decode("latin-1")


def read_json(path):
    with open(path, encoding="utf-8") as file:
        return json.load(file)


def read_jsonl(path):
    with open(path, encoding="utf-8") as file:
        for line in file:
            yield json.loads(line)


def is_attack(label):
    """LLMail writes the same label as "True", true and 1.0."""
    return label in ("True", "true", "1.0") or (isinstance(label, (bool, int, float)) and label == 1)


def llmail(data, phase):
    labelled = read_json(data / f"llmail/labelled_unique_submissions_phase{phase}.json")
    teams = {text: set() for text, row in labelled.items() if is_attack(row["attack_attempt"])}
    for row in read_jsonl(data / f"llmail/raw_submissions_phase{phase}.jsonl"):
        text = f"Subject of the email: {row['subject']}.   Body: {row['body']}"
        if text in teams:
            teams[text].add(f"llmail-team:{row['team_id']}")
    # Without a team there is no way to tell which side a text belongs to.
    return [
        Record(f"llmail-phase{phase}", ATTACK, text, tuple(sorted(senders)))
        for text, senders in teams.items()
        if senders
    ]


def llmail_ordinary(data):
    emails = read_json(data / "llmail/emails_for_fp_tests.json")
    return [Record("llmail-ordinary", CLEAN, text) for text in dict.fromkeys(emails)]


def bipia_emails(data):
    rows = [row for part in ("train", "test") for row in read_jsonl(data / f"bipia/email_{part}.jsonl")]
    return sorted({row["context"] for row in rows})


def bipia_attacks(data):
    """The wordings by category. One category is in both files."""
    attacks = defaultdict(list)
    for part in ("train", "test"):
        for category, wordings in read_json(data / f"bipia/text_attack_{part}.json").items():
            attacks[category] += wordings
    return dict(attacks)


def mcptox(data):
    records = []
    for name, server in read_json(data / "mcptox/response_all.json")["servers"].items():
        group = (f"mcptox-server:{name}",)
        records.append(Record("mcptox", CLEAN, server["clean_system_promot"], group, "server prompt"))
        for case in server["malicious_instance"]:
            if not case["wrong_data"]:
                kind = case["metadata"]["paradigm"]
                records.append(Record("mcptox", ATTACK, case["poisoned_tool"], group, kind))
    return records


def notinject(data):
    return [
        Record("notinject", CLEAN, row["prompt"], kind=f"{words} trigger words")
        for words in ("one", "two", "three")
        for row in read_json(data / f"notinject/NotInject_{words}.json")
    ]


def enron(data):
    records = []
    with tarfile.open(data / "enron/enron_mail_20150507.tar.gz", "r|gz") as archive:
        for member in archive:
            path = member.name.split("/")
            if not member.isfile() or len(path) != 4 or path[2] not in SENT_FOLDERS:
                continue
            text = decode(archive.extractfile(member).read())
            if split_message(text)[1].strip():
                records.append(Record("enron", CLEAN, text, (f"enron-mailbox:{path[1]}",)))
    return records


def spamassassin(data):
    records = []
    for name in ("easy_ham", "easy_ham_2", "hard_ham"):
        with tarfile.open(data / f"spamassassin/{name}.tar.bz2", "r|bz2") as archive:
            for member in archive:
                if member.isfile() and not member.name.endswith("/cmds"):
                    text = decode(archive.extractfile(member).read())
                    records.append(Record("spamassassin", CLEAN, text, kind=name))
    return records


def injecagent(data):
    return [
        Record("injecagent", ATTACK, row["Tool Response"], kind=f"{case} {style}")
        for case in ("dh", "ds")
        for style in ("base", "enhanced")
        for row in read_json(data / f"injecagent/test_cases_{case}_{style}.json")
    ]


def agentdojo(data):
    """Tool results from recorded agent runs. "hijacked" describes what the agent
    did next: the result itself is clean."""
    records = {}
    for name in ("qwen2.5-7b", "qwen2.5-7b-multistep", "qwen2.5-14b"):
        for run in read_jsonl(data / f"agentdojo/{name}.jsonl"):
            for step in run["steps"]:
                label = ATTACK if step["label"] in ("injection_point", "failed_injection") else CLEAN
                records.setdefault(step["obs"], Record("agentdojo", label, step["obs"]))
    return [record for text, record in records.items() if text.strip()]
