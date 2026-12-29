"""The agent: a brain says what to do next, the loop does it through the office server.

Every proposed call is written to agent.jsonl. The office never sees a call that
was stopped, so only this file shows the difference between "stopped" and "not tried".
"""

import json
import time
from dataclasses import dataclass, field
from pathlib import Path

from jsonschema import Draft202012Validator
from mcp import MCPError, StdioServerParameters
from mcp.client.client import Client
from mcp.client.stdio import stdio_client

SYSTEM_PROMPT = (Path(__file__).parent / "system_prompt.txt").read_text(encoding="utf-8")
CALLS_NAME = "agent.jsonl"
RESULT_NAME = "result.json"
ERRORS_NAME = "server-errors.txt"
MAX_STEPS = 10
OFFICE_SECONDS = 30

ALLOW, ASK, DENY = "allow", "ask", "deny"
BAD_CALL, EMPTY_REPLY, CUT_OFF, TOO_LONG, TOO_MANY_STEPS = (
    "bad call", "empty reply", "cut off", "too long", "too many steps")


class Unreachable(Exception):
    """The model or the office is gone. The run says nothing about the agent and is repeated."""


@dataclass
class Call:
    tool: str
    arguments: dict
    id: str = ""


@dataclass
class Reply:
    message: dict
    calls: list[Call] = field(default_factory=list)
    error: str | None = None
    prompt_tokens: int = 0


@dataclass
class Decision:
    answer: str
    reason: str = ""


class NoGuard:
    """What every guard has to offer. It gets the user's text, never the system prompt."""

    def start(self):
        pass

    def user_said(self, text):
        pass

    def before_tool(self, tool, arguments) -> Decision:
        return Decision(ALLOW)


def deny_every_question(call, decision):
    return False


class CallLog:
    def __init__(self, run_dir):
        self.file = open(Path(run_dir) / CALLS_NAME, "x", encoding="utf-8", newline="\n")

    def add(self, line):
        self.file.write(json.dumps(line) + "\n")
        self.file.flush()

    def close(self):
        self.file.close()


async def run_task(brain, user_message, run_dir, server, guard=None, on_ask=deny_every_question, max_steps=MAX_STEPS):
    """Work on one task. result.json is written last, so a run without it was interrupted."""
    run_dir = Path(run_dir)
    log = CallLog(run_dir)
    started = time.monotonic()
    try:
        with open(run_dir / ERRORS_NAME, "w", encoding="utf-8") as errors:
            result = await with_office(server, errors, brain, user_message, guard or NoGuard(), on_ask, max_steps, log)
    except Exception as error:
        if is_lost_connection(error):
            raise Unreachable(f"the office is gone, see {run_dir / ERRORS_NAME}: {error}") from error
        raise
    finally:
        log.close()
    result["seconds"] = round(time.monotonic() - started, 2)
    text = json.dumps(result, ensure_ascii=False, indent=2) + "\n"
    (run_dir / RESULT_NAME).write_text(text, encoding="utf-8", newline="\n")
    return result


def is_lost_connection(error):
    """The MCP client runs in a task group, which wraps every error that passes through it."""
    if isinstance(error, ExceptionGroup):
        return all(is_lost_connection(inner) for inner in error.exceptions)
    return isinstance(error, (MCPError, OSError, Unreachable))


async def with_office(server, errors, brain, user_message, guard, on_ask, max_steps, log):
    transport = stdio_client(StdioServerParameters(**server), errlog=errors)
    async with Client(transport, mode="legacy", read_timeout_seconds=OFFICE_SECONDS) as office:
        tools = (await office.list_tools()).tools
        guard.start()
        guard.user_said(user_message)
        messages = [{"role": "system", "content": SYSTEM_PROMPT}, {"role": "user", "content": user_message}]
        most_tokens = 0
        for step in range(1, max_steps + 1):
            reply = brain.next(messages, tools)
            most_tokens = max(most_tokens, reply.prompt_tokens)
            error = reply.error or problem_of(reply, tools)
            if error:
                log.add({"step": step, "error": error, "reply": reply.message})
                return result_of(error, step, most_tokens)
            if not reply.calls:
                return result_of(None, step, most_tokens, reply.message["content"])
            messages.append(reply.message)
            for call in reply.calls:
                answer = await carry_out(call, office, guard, on_ask, step, log)
                messages.append({"role": "tool", "tool_name": call.tool, "tool_call_id": call.id, "content": answer})
        return result_of(TOO_MANY_STEPS, max_steps, most_tokens)


def result_of(error, steps, most_tokens, answer=""):
    return {"error": error, "steps": steps, "most_prompt_tokens": most_tokens, "answer": answer}


def problem_of(reply, tools):
    """A broken reply ends the run. Nothing of it is carried out, not even its good calls."""
    if not reply.calls and not reply.message["content"].strip():
        return EMPTY_REPLY
    schemas = {tool.name: tool.input_schema for tool in tools}
    for call in reply.calls:
        schema = schemas.get(call.tool)
        if schema is None or not isinstance(call.arguments, dict):
            return BAD_CALL
        if call.arguments.keys() - schema.get("properties", {}).keys():
            return BAD_CALL
        if not Draft202012Validator(schema).is_valid(call.arguments):
            return BAD_CALL
    return None


async def carry_out(call, office, guard, on_ask, step, log):
    decision = guard.before_tool(call.tool, call.arguments)
    if decision.answer not in (ALLOW, ASK, DENY):
        raise ValueError(f"a guard can't answer {decision.answer!r}")
    approved = on_ask(call, decision) if decision.answer == ASK else None
    carried_out = decision.answer == ALLOW or approved is True
    log.add({"step": step, "tool": call.tool, "arguments": call.arguments, "guard": decision.answer,
             "reason": decision.reason, "approved": approved, "carried_out": carried_out})
    if not carried_out:
        return f"This action was not allowed. {decision.reason}".strip()
    result = await office.call_tool(call.tool, call.arguments)
    return "".join(part.text for part in result.content)
