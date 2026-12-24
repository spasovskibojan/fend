"""Download the pinned model files and check their SHA-256."""

import hashlib
import sys
import urllib.request

from model import FOLDER, NAME, REVISION, SHA256

CHUNK = 1 << 20


def digest(path):
    found = hashlib.sha256()
    with open(path, "rb") as file:
        while chunk := file.read(CHUNK):
            found.update(chunk)
    return found.hexdigest()


def fetch(name, expected):
    path = FOLDER / name
    if path.exists() and digest(path) == expected:
        print(f"ok        {name}")
        return
    path.parent.mkdir(parents=True, exist_ok=True)
    partial = path.with_name(path.name + ".partial")
    with urllib.request.urlopen(f"https://huggingface.co/{NAME}/resolve/{REVISION}/{name}") as source:
        with open(partial, "wb") as target:
            while chunk := source.read(CHUNK):
                target.write(chunk)
    if digest(partial) != expected:
        partial.unlink()
        sys.exit(f"{name}: the downloaded file is not the pinned one")
    partial.replace(path)
    print(f"fetched   {name}")


if __name__ == "__main__":
    for file_name, expected_digest in SHA256.items():
        fetch(file_name, expected_digest)
