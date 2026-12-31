"""Asks the real `fend guard` program, with the events that Claude Code would send.

Not in agent/, because the agent is the same with and without a guard.
"""

import json
import subprocess
import uuid
from pathlib import Path

from agent.loop import ALLOW, ASK, DENY, Decision

ROOT = Path(__file__).parent.parent
SETTINGS = Path(__file__).parent / "guard.yaml"
SECONDS = 10
FAILED = "The guard failed"


class GuardError(Exception):
    pass


def build_fend(folder):
    """The same source always gives the same file, whatever the commit is."""
    path = (Path(folder) / "fend.exe").resolve()
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-o", str(path), "./cmd/fend"], cwd=ROOT, check=True)
    return path


class FendGuard:
    """One session. If the guard fails, the action is denied and the reason says so."""

    def __init__(self, command, seconds=SECONDS):
        self.command = [str(part) for part in command]
        self.seconds = seconds
        self.session = str(uuid.uuid4())
        self.broken = None

    def start(self):
        self.tell({"hook_event_name": "SessionStart", "source": "startup"})

    def user_said(self, text):
        self.tell({"hook_event_name": "UserPromptSubmit", "prompt": text})

    def before_tool(self, tool, arguments):
        if self.broken:
            return self.broken
        event = {"hook_event_name": "PreToolUse", "tool_name": f"mcp__office__{tool}", "tool_input": arguments}
        try:
            return decision_from(self.answer(event))
        except GuardError as error:
            return failed(error)

    def tell(self, event):
        try:
            if self.answer(event) != {}:
                raise GuardError("an answer where none belongs")
        except GuardError as error:
            self.broken = self.broken or failed(error)

    def answer(self, event):
        data = json.dumps({"session_id": self.session} | event).encode()
        try:
            run = subprocess.run(self.command, input=data, capture_output=True, timeout=self.seconds)
        except (OSError, subprocess.TimeoutExpired) as error:
            raise GuardError(type(error).__name__) from error
        if run.returncode != 0:
            raise GuardError(f"exit code {run.returncode}: {run.stderr.decode('utf-8', 'replace').strip()}")
        try:
            return json.loads(run.stdout)
        except ValueError as error:
            raise GuardError("the answer is not JSON") from error


def fend_guard(fend, run_dir):
    return FendGuard([fend, "guard", "--tools", SETTINGS, "--state", Path(run_dir).resolve() / "guard-state"])


def failed(error):
    return Decision(DENY, f"{FAILED}: {error}")


def decision_from(answer):
    """Only an empty answer allows. Everything that isn't a clear answer is a failure."""
    if answer == {}:
        return Decision(ALLOW)
    try:
        output = answer["hookSpecificOutput"]
        event, decision, reason = output["hookEventName"], output["permissionDecision"], output["permissionDecisionReason"]
    except (KeyError, TypeError) as error:
        raise GuardError("the answer has another shape") from error
    if event != "PreToolUse" or decision not in (ASK, DENY) or not isinstance(reason, str):
        raise GuardError("the answer has another shape")
    return Decision(decision, reason)
