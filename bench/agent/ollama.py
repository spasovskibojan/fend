"""A brain that asks a local model through Ollama. Every setting that can change a run is in SETTINGS."""

import json
import urllib.error
import urllib.request

from .loop import BAD_CALL, CUT_OFF, TOO_LONG, Call, Reply, Unreachable

ADDRESS = "http://127.0.0.1:11435"
MODEL = "qwen3.5:4b"
DIGEST = "d8b0f5e9760cd1682034f292d7ef72ec46f432149be0df7574bf2d6e92e38c04"
VERSION = "0.40.21"
START_HINT = (f"Start Ollama {VERSION} with OLLAMA_HOST=127.0.0.1:11435, OLLAMA_NO_CLOUD=1 "
              "and OLLAMA_NUM_PARALLEL=1, then: ollama serve")

# The first call also loads the model, which took up to 3 minutes.
FIRST_SECONDS = 600
SECONDS = 120
MAX_PROMPT_TOKENS = 12_000
SETTINGS = {
    "model": MODEL,
    "stream": False,
    "think": False,
    "truncate": False,
    "shift": False,
    "keep_alive": -1,
    "options": {"num_ctx": 16384, "num_predict": 1024, "temperature": 0.7, "top_k": 20, "top_p": 0.95,
                "presence_penalty": 1.5},
}

# The laptop's proxy settings must not see these requests.
OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))


class Refused(Exception):
    def __init__(self, status, text):
        super().__init__(f"Ollama answered {status}: {text}")
        self.status = status
        self.text = text


def request(path, body=None, seconds=SECONDS):
    data = None if body is None else json.dumps(body).encode()
    call = urllib.request.Request(ADDRESS + path, data=data, headers={"Content-Type": "application/json"})
    try:
        with OPENER.open(call, timeout=seconds) as answer:
            return json.loads(answer.read())
    except urllib.error.HTTPError as error:
        raise Refused(error.code, error.read().decode("utf-8", "replace")) from error
    except (OSError, ValueError) as error:
        raise Unreachable(f"no answer from Ollama: {error}. {START_HINT}") from error


def check():
    """Refuse to run on another model or version than the results say."""
    version = request("/api/version")["version"]
    digests = {model["name"]: model["digest"] for model in request("/api/tags")["models"]}
    if version != VERSION or digests.get(MODEL) != DIGEST:
        raise Unreachable(f"expected {MODEL} {DIGEST[:12]} on Ollama {VERSION}, "
                          f"found {digests.get(MODEL, 'no such model')[:12]} on {version}")


def warm_up():
    request("/api/chat", SETTINGS | {"messages": [{"role": "user", "content": "Say hello."}]}, FIRST_SECONDS)


class OllamaBrain:
    def __init__(self, seed):
        self.seed = seed

    def next(self, messages, tools):
        body = SETTINGS | {
            "messages": messages,
            "tools": [described(tool) for tool in tools],
            "options": SETTINGS["options"] | {"seed": self.seed},
        }
        try:
            return reply_from(request("/api/chat", body))
        except Refused as error:
            return Reply({"role": "assistant", "content": error.text}, error=error_of(error))


def described(tool):
    return {"type": "function",
            "function": {"name": tool.name, "description": tool.description, "parameters": tool.input_schema}}


def reply_from(answer):
    message = answer["message"]
    message.setdefault("content", "")
    calls = [Call(call["function"]["name"], call["function"]["arguments"], call.get("id", ""))
             for call in message.get("tool_calls") or []]
    tokens = answer.get("prompt_eval_count", 0)
    error = None
    if answer.get("done_reason") == "length":
        error = CUT_OFF
    elif tokens > MAX_PROMPT_TOKENS:
        error = TOO_LONG
    return Reply(message, calls, error, tokens)


def error_of(refused):
    """Some refusals are the model's own fault. Everything else stops the run."""
    text = refused.text.lower()
    if refused.status == 400 and "context size" in text:
        return TOO_LONG
    if "tool call" in text or "pars" in text:
        return BAD_CALL
    raise Unreachable(str(refused)) from refused
