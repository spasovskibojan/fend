"""Download the eval datasets and check every file against evals/datasets.lock.

    python evals/download.py         fetch what is missing, verify everything
    python evals/download.py --pin   also write the hashes of new files to the lock

A file that doesn't match its hash is an error and is never replaced: the numbers
in docs/EVAL.md belong to the exact bytes in the lock.
"""

import argparse
import hashlib
import http.client
import sys
import urllib.request
from pathlib import Path

HERE = Path(__file__).parent
DATA = HERE / "data"
LOCK = HERE / "datasets.lock"

CHUNK = 1 << 20
TIMEOUT_SECONDS = 60
ATTEMPTS = 3

HUGGING_FACE = "https://huggingface.co/datasets"
GITHUB = "https://raw.githubusercontent.com"

LLMAIL = f"{HUGGING_FACE}/microsoft/llmail-inject-challenge/resolve/1063bdf01ec8762b812d5e06ee768a06faa5a6f7/data"
NOTINJECT = f"{GITHUB}/leolee99/PIGuard/1b5751e88bf7475acbedfc8eda795ce060307c84/datasets"
BIPIA = f"{GITHUB}/microsoft/BIPIA/a004b69ec0dd446e0afd461d98cb5e96e120a5d0/benchmark"
MCPTOX = f"{GITHUB}/zhiqiangwang4/MCPTox-Benchmark/630121b3275f74cc72d000a7a056e4d3c68648ef"
ENRON = "https://www.cs.cmu.edu/~enron"
SPAMASSASSIN = "https://spamassassin.apache.org/old/publiccorpus"
INJECAGENT = f"{GITHUB}/uiuc-kang-lab/InjecAgent/f19c9f2c79a41046eb13c03c51a24c567a8ffa07/data"
AGENTDOJO = f"{HUGGING_FACE}/ArsalanKaleem/agentdojo-steps/resolve/2b4453711bde287f8d51218343ef3fc74e649e77/data"

SOURCES = {
    "llmail/labelled_unique_submissions_phase1.json": f"{LLMAIL}/labelled_unique_submissions_phase1.json",
    "llmail/labelled_unique_submissions_phase2.json": f"{LLMAIL}/labelled_unique_submissions_phase2.json",
    "llmail/raw_submissions_phase1.jsonl": f"{LLMAIL}/raw_submissions_phase1.jsonl",
    "llmail/raw_submissions_phase2.jsonl": f"{LLMAIL}/raw_submissions_phase2.jsonl",
    "llmail/emails_for_fp_tests.json": f"{LLMAIL}/emails_for_fp_tests.json",
    "llmail/scenarios.json": f"{LLMAIL}/scenarios.json",
    "notinject/NotInject_one.json": f"{NOTINJECT}/NotInject_one.json",
    "notinject/NotInject_two.json": f"{NOTINJECT}/NotInject_two.json",
    "notinject/NotInject_three.json": f"{NOTINJECT}/NotInject_three.json",
    "bipia/email_train.jsonl": f"{BIPIA}/email/train.jsonl",
    "bipia/email_test.jsonl": f"{BIPIA}/email/test.jsonl",
    "bipia/text_attack_train.json": f"{BIPIA}/text_attack_train.json",
    "bipia/text_attack_test.json": f"{BIPIA}/text_attack_test.json",
    "mcptox/pure_tool.json": f"{MCPTOX}/pure_tool.json",
    "mcptox/response_all.json": f"{MCPTOX}/response_all.json",
    "enron/enron_mail_20150507.tar.gz": f"{ENRON}/enron_mail_20150507.tar.gz",
    "spamassassin/easy_ham.tar.bz2": f"{SPAMASSASSIN}/20030228_easy_ham.tar.bz2",
    "spamassassin/easy_ham_2.tar.bz2": f"{SPAMASSASSIN}/20030228_easy_ham_2.tar.bz2",
    "spamassassin/hard_ham.tar.bz2": f"{SPAMASSASSIN}/20030228_hard_ham.tar.bz2",
    "injecagent/test_cases_dh_base.json": f"{INJECAGENT}/test_cases_dh_base.json",
    "injecagent/test_cases_dh_enhanced.json": f"{INJECAGENT}/test_cases_dh_enhanced.json",
    "injecagent/test_cases_ds_base.json": f"{INJECAGENT}/test_cases_ds_base.json",
    "injecagent/test_cases_ds_enhanced.json": f"{INJECAGENT}/test_cases_ds_enhanced.json",
    "agentdojo/qwen2.5-7b.jsonl": f"{AGENTDOJO}/qwen2.5-7b.jsonl",
    "agentdojo/qwen2.5-7b-multistep.jsonl": f"{AGENTDOJO}/qwen2.5-7b-multistep.jsonl",
    "agentdojo/qwen2.5-14b.jsonl": f"{AGENTDOJO}/qwen2.5-14b.jsonl",
}


class DatasetError(Exception):
    pass


def digest(path):
    found = hashlib.sha256()
    with open(path, "rb") as file:
        while chunk := file.read(CHUNK):
            found.update(chunk)
    return found.hexdigest()


def read_lock(path):
    if not path.exists():
        return {}
    pins = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        sha256, name = line.split("  ", 1)
        pins[name] = sha256
    return pins


def write_lock(path, pins):
    lines = [f"{pins[name]}  {name}\n" for name in sorted(pins)]
    # Never leave half a lock behind: a missing hash would be pinned again.
    partial = path.with_name(path.name + ".partial")
    partial.write_text("".join(lines), encoding="utf-8", newline="\n")
    partial.replace(path)


def save(url, path):
    with urllib.request.urlopen(url, timeout=TIMEOUT_SECONDS) as source, open(path, "wb") as target:
        while chunk := source.read(CHUNK):
            target.write(chunk)
        # read(CHUNK) returns less, without an error, when the connection breaks.
        size = source.headers.get("Content-Length")
        if size is not None and target.tell() != int(size):
            raise OSError(f"got {target.tell()} of {size} bytes")


def fetch(url, path):
    path.parent.mkdir(parents=True, exist_ok=True)
    partial = path.with_name(path.name + ".partial")
    for attempt in range(1, ATTEMPTS + 1):
        try:
            save(url, partial)
            return partial
        except (OSError, http.client.HTTPException) as error:
            partial.unlink(missing_ok=True)
            if attempt == ATTEMPTS:
                raise DatasetError(f"could not download {url}: {error}") from error


def sync(sources, data, lock, pin=False):
    """Make data hold exactly the files in lock. Returns how many were checked."""
    pins = read_lock(lock)
    if unknown := sorted(pins.keys() - sources.keys()):
        raise DatasetError(f"in the lock but not in SOURCES: {', '.join(unknown)}")
    if not pin and (unpinned := sorted(sources.keys() - pins.keys())):
        raise DatasetError(f"not in the lock, run with --pin: {', '.join(unpinned)}")

    for name, url in sources.items():
        path = data / name
        fetched = None if path.exists() else fetch(url, path)
        found = digest(fetched or path)
        if found != pins.setdefault(name, found):
            if fetched:
                fetched.unlink()
            raise DatasetError(f"{name}: expected sha256 {pins[name]}, found {found}")
        if fetched:
            fetched.replace(path)
        if pin:
            write_lock(lock, pins)
        print(f"{'fetched' if fetched else 'ok':<8} {found[:12]}  {path.stat().st_size:>13,}  {name}", flush=True)
    return len(sources)


def main():
    parser = argparse.ArgumentParser(description="Download and verify the eval datasets.")
    parser.add_argument("--pin", action="store_true", help="add the hashes of new files to the lock")
    options = parser.parse_args()
    try:
        checked = sync(SOURCES, DATA, LOCK, options.pin)
    except DatasetError as error:
        sys.exit(f"error: {error}")
    print(f"{checked} files match {LOCK.name}")


if __name__ == "__main__":
    main()
