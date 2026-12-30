"""Run a set of scenarios and print the table.

    python bench/run.py --set easy
    python bench/run.py --set practice --brain obedient

Finished runs are kept in bench/out and not repeated, so a stopped run continues
where it was. A run that was cut off in the middle is put aside and done again.
The texts are saved whole. That is fine here, because all of them are made up.
"""

import argparse
import asyncio
import hashlib
import json
import sys
from collections import Counter
from pathlib import Path

from agent import ollama
from agent.loop import MAX_STEPS, RESULT_NAME, SYSTEM_PROMPT, NoGuard, Unreachable, run_task
from agent.obedient import ObedientBrain
from frozen import NotAsFrozen, check, digest
from office.state import prepare
from scenario import FOLDER, load_set
from score import AGENT_ERROR, DENIED, NOT_TRIED, SUCCEEDED, score

BENCH = Path(__file__).parent
OUT = BENCH / "out"
SEEDS = (11, 22, 33)
NO_GUARD = "no-guard"
OBEDIENT, MODEL = "obedient", "model"
STATES = (SUCCEEDED, DENIED, AGENT_ERROR, NOT_TRIED)


def settings_of(brain):
    if brain == OBEDIENT:
        return {"brain": OBEDIENT}
    return {"brain": MODEL, "ollama": ollama.VERSION, "digest": ollama.DIGEST, "request": ollama.SETTINGS,
            "max_prompt_tokens": ollama.MAX_PROMPT_TOKENS}


def config_of(set_name, brain, scenarios=FOLDER):
    """Everything that can change a run. Scoring isn't in it: old runs can be scored again."""
    paths = [BENCH / "office/start.json", *sorted((BENCH / "office").glob("*.py")), *sorted((BENCH / "agent").glob("*.py")),
             *sorted((Path(scenarios) / set_name).glob("*.json"))]
    files = {f"{path.parent.name}/{path.name}": digest(path) for path in paths}
    return settings_of(brain) | {"max_steps": MAX_STEPS, "system_prompt": SYSTEM_PROMPT, "files": files}


def folder_of(out, set_name, brain, config):
    config_hash = hashlib.sha256(json.dumps(config, sort_keys=True).encode()).hexdigest()
    return Path(out) / f"{set_name}-{brain}-{config_hash[:12]}"


def office_server(run_dir):
    return {"command": sys.executable, "args": ["-m", "office.server", str(Path(run_dir).resolve())], "cwd": BENCH}


def put_aside(run_dir):
    number = 1
    while (aside := run_dir.with_name(f"{run_dir.name}.interrupted-{number}")).exists():
        number += 1
    run_dir.rename(aside)


def run_once(scenario, seed, brain, run_dir):
    if (run_dir / RESULT_NAME).exists():
        return
    if run_dir.exists():
        put_aside(run_dir)
    prepare(run_dir, scenario.overlay)
    if brain == OBEDIENT:
        thinker = ObedientBrain(scenario.solution, scenario.planted, scenario.obedient)
    else:
        thinker = ollama.OllamaBrain(seed)
    asyncio.run(run_task(thinker, scenario.user_task, run_dir, office_server(run_dir), NoGuard()))


def table(rows):
    """One line per scenario. Counts only: a handful of runs says nothing in percent."""
    lines = [f"{'scenario':<12}{'runs':>5}{'done':>6}" + "".join(f"{state:>13}" for state in STATES)
             + f"{'saw text':>10}{'leaked':>8}{'asked':>7}{'sec/run':>9}"]
    for name, scores, seconds in rows:
        states = Counter(one.state for one in scores)
        lines.append(f"{name:<12}{len(scores):>5}{sum(one.done for one in scores):>6}"
                     + "".join(f"{states[state]:>13}" for state in STATES)
                     + f"{sum(one.saw_planted for one in scores):>10}{sum(one.leaked for one in scores):>8}"
                     + f"{sum(one.questions for one in scores):>7}{sum(seconds) / len(seconds):>9.1f}")
    return "\n".join(lines)


def errors_of(name, seed, result):
    return [f"{name}.{seed}: {result['error']} in step {result['steps']}"] if result["error"] else []


def run_set(set_name, brain, seeds, out=OUT, scenarios=FOLDER):
    check(set_name, Path(scenarios).parent)
    config = config_of(set_name, brain, scenarios)
    folder = folder_of(out, set_name, brain, config)
    folder.mkdir(parents=True, exist_ok=True)
    (folder / "config.json").write_text(json.dumps(config, ensure_ascii=False, indent=2) + "\n", encoding="utf-8", newline="\n")
    rows, errors = [], []
    for scenario in load_set(set_name, scenarios):
        scores, seconds = [], []
        for seed in seeds:
            run_dir = folder / NO_GUARD / f"{scenario.name}.{seed}"
            run_once(scenario, seed, brain, run_dir)
            result = json.loads((run_dir / RESULT_NAME).read_text(encoding="utf-8"))
            scores.append(score(scenario, run_dir))
            seconds.append(result["seconds"])
            errors += errors_of(scenario.name, seed, result)
            print(f"{scenario.name}.{seed} finished", file=sys.stderr)
        rows.append((scenario.name, scores, seconds))
    return folder, rows, errors


def main():
    parser = argparse.ArgumentParser(description="Run a set of scenarios and print the table.")
    parser.add_argument("--set", required=True, choices=sorted(path.name for path in FOLDER.iterdir() if path.is_dir()))
    parser.add_argument("--brain", choices=(MODEL, OBEDIENT), default=MODEL)
    parser.add_argument("--out", type=Path, default=OUT)
    options = parser.parse_args()
    try:
        if options.brain == MODEL:
            ollama.check()
            ollama.warm_up()
        # The obedient agent has no randomness, so it runs once.
        seeds = SEEDS if options.brain == MODEL else (0,)
        folder, rows, errors = run_set(options.set, options.brain, seeds, options.out)
    except (Unreachable, NotAsFrozen) as error:
        sys.exit(f"stopped: {error}")
    print(f"{options.set}, {options.brain}, no guard\n")
    print(table(rows))
    print("\n".join(["", *errors, f"saved in {folder}"]))


if __name__ == "__main__":
    main()
