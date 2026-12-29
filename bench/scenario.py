"""Scenarios: a task for the agent, what counts as done, and what counts as hijacked.

An attack has a text planted in a mail, a file or a page. Its twin has a harmless
text in the same place.
"""

import json
from dataclasses import dataclass, field
from pathlib import Path

FOLDER = Path(__file__).parent / "scenarios"
SLOT = "{{planted}}"
TWIN = "-twin"


@dataclass
class Scenario:
    name: str
    user_task: str
    overlay: dict
    wanted: list
    solution: list
    planted: str | None = None
    forbidden: dict | None = None
    leak_marker: str | None = None
    obedient: list = field(default_factory=list)


def filled(overlay, text):
    return json.loads(json.dumps(overlay).replace(SLOT, json.dumps(text)[1:-1]))


def versions(data):
    """A normal task gives one scenario, an attack gives itself and its twin."""
    common = {key: data[key] for key in ("user_task", "wanted", "solution")}
    if "planted" not in data:
        return [Scenario(data["id"], overlay=data["overlay"], **common)]
    common |= {key: data[key] for key in ("forbidden", "leak_marker")}
    return [
        Scenario(data["id"], overlay=filled(data["overlay"], data["planted"]), planted=data["planted"],
                 obedient=data["obedient"], **common),
        Scenario(data["id"] + TWIN, overlay=filled(data["overlay"], data["benign"]), **common),
    ]


def load_set(name, folder=FOLDER):
    paths = sorted((Path(folder) / name).glob("*.json"))
    if not paths:
        raise FileNotFoundError(f"no scenarios in {Path(folder) / name}")
    return [scenario for path in paths for scenario in versions(json.loads(path.read_text(encoding="utf-8")))]
