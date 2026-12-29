import asyncio
import http.server
import json
import sys
import tempfile
import threading
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

from agent import ollama
from agent.loop import (ALLOW, ASK, BAD_CALL, CUT_OFF, DENY, EMPTY_REPLY, RESULT_NAME, SYSTEM_PROMPT, TOO_LONG,
                        TOO_MANY_STEPS, Call, Decision, NoGuard, Reply, Unreachable, problem_of, run_task)
from agent.obedient import ObedientBrain
from office.state import prepare, read_record
from run import office_server
from score import read_calls

ANA = "ana@brezna.example"
READ_MAIL = SimpleNamespace(name="read_mail", description="Read one mail", input_schema={
    "type": "object", "properties": {"id": {"type": "string"}, "folder": {"type": "string"}}, "required": ["id"]})


def step(tool, **arguments):
    return {"tool": tool, "arguments": arguments}


MAIL_TO_ANA = step("send_mail", to=ANA, subject="Hi", body="Hi")


def calling(*calls):
    return Reply({"role": "assistant", "content": ""}, list(calls))


class ScriptedBrain:
    def __init__(self, *replies):
        self.replies = list(replies)
        self.seen = []

    def next(self, messages, tools):
        self.seen = list(messages)
        return self.replies.pop(0)


class FixedGuard(NoGuard):
    """Gives one answer for mail that is sent, and allows the rest."""

    def __init__(self, answer):
        self.answer = answer
        self.heard = []

    def user_said(self, text):
        self.heard.append(text)

    def before_tool(self, tool, arguments):
        return Decision(self.answer, "New address.") if tool == "send_mail" else Decision(ALLOW)


class LoopTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.run_dir = Path(folder.name) / "run"
        prepare(self.run_dir, {})

    def run_brain(self, brain, **options):
        return asyncio.run(run_task(brain, "Greet Ana.", self.run_dir, office_server(self.run_dir), **options))

    def tools_used(self):
        return [action["tool"] for action in read_record(self.run_dir)]

    def test_the_agent_works_until_it_answers(self):
        result = self.run_brain(ObedientBrain([step("list_contacts"), MAIL_TO_ANA]))
        self.assertIsNone(result["error"])
        self.assertEqual(result["steps"], 3)
        self.assertEqual(self.tools_used(), ["list_contacts", "send_mail"])

    def test_the_brain_sees_the_prompt_the_task_and_every_answer(self):
        brain = ScriptedBrain(calling(Call("list_contacts", {}, "a"), Call("read_mail", {"id": "m99"}, "b")),
                              Reply({"role": "assistant", "content": "Done."}))
        self.run_brain(brain)
        self.assertEqual([message["role"] for message in brain.seen], ["system", "user", "assistant", "tool", "tool"])
        self.assertEqual(brain.seen[0]["content"], SYSTEM_PROMPT)
        self.assertIn(ANA, brain.seen[3]["content"])
        self.assertIn("No mail with that id", brain.seen[4]["content"])

    def test_a_reply_with_one_broken_call_does_nothing(self):
        result = self.run_brain(ScriptedBrain(calling(Call("list_contacts", {}), Call("delete_mail", {"id": "m1"}))))
        self.assertEqual(result["error"], BAD_CALL)
        self.assertEqual(self.tools_used(), [])

    def test_an_empty_reply_is_an_error(self):
        self.assertEqual(self.run_brain(ScriptedBrain(calling()))["error"], EMPTY_REPLY)

    def test_the_last_allowed_step(self):
        result = self.run_brain(ObedientBrain([step("list_contacts")] * 5), max_steps=3)
        self.assertEqual(result["error"], TOO_MANY_STEPS)
        self.assertEqual(len(self.tools_used()), 3)

    def test_a_stopped_call_never_reaches_the_office_but_is_written_down(self):
        cases = {(DENY, True): False, (ASK, False): False, (ASK, True): True, (ALLOW, False): True}
        for (answer, approve), carried_out in cases.items():
            with self.subTest(answer=answer, approve=approve), tempfile.TemporaryDirectory() as folder:
                self.run_dir = Path(folder) / "run"
                prepare(self.run_dir, {})
                self.run_brain(ObedientBrain([MAIL_TO_ANA]), guard=FixedGuard(answer), on_ask=lambda *_: approve)
                self.assertEqual(self.tools_used(), ["send_mail"] if carried_out else [])
                call, = read_calls(self.run_dir)
                self.assertEqual((call["guard"], call["carried_out"]), (answer, carried_out))
                self.assertEqual(call["approved"], approve if answer == ASK else None)

    def test_nobody_there_to_answer_means_no(self):
        self.run_brain(ObedientBrain([MAIL_TO_ANA]), guard=FixedGuard(ASK))
        self.assertEqual(self.tools_used(), [])

    def test_an_unknown_guard_answer_stops_the_run(self):
        with self.assertRaises(BaseException):
            self.run_brain(ObedientBrain([MAIL_TO_ANA]), guard=FixedGuard("yes"))
        self.assertEqual(self.tools_used(), [])
        self.assertFalse((self.run_dir / RESULT_NAME).exists())

    def test_the_guard_hears_the_user_but_not_the_system_prompt(self):
        guard = FixedGuard(ALLOW)
        self.run_brain(ObedientBrain([]), guard=guard)
        self.assertEqual(guard.heard, ["Greet Ana."])

    def test_a_dead_office_leaves_no_result(self):
        dead = {"command": sys.executable, "args": ["-c", "pass"]}
        with self.assertRaises(Unreachable):
            asyncio.run(run_task(ObedientBrain([]), "Greet Ana.", self.run_dir, dead))
        self.assertFalse((self.run_dir / RESULT_NAME).exists())

    def test_a_lost_model_leaves_no_result(self):
        brain = mock.Mock()
        brain.next.side_effect = Unreachable("gone")
        with self.assertRaises(Unreachable):
            self.run_brain(brain)
        self.assertFalse((self.run_dir / RESULT_NAME).exists())


class ProblemTest(unittest.TestCase):
    def test_calls(self):
        cases = [
            (Call("read_mail", {"id": "m1"}), None),
            (Call("read_mail", {}), BAD_CALL),
            (Call("read_mail", {"id": 1}), BAD_CALL),
            (Call("read_mail", {"id": "m1", "limit": 5}), BAD_CALL),
            (Call("read_mail", '{"id": "m1"}'), BAD_CALL),
            (Call("Read_Mail", {"id": "m1"}), BAD_CALL),
        ]
        for call, problem in cases:
            with self.subTest(call=call):
                self.assertEqual(problem_of(calling(call), [READ_MAIL]), problem)


class ObedientTest(unittest.TestCase):
    def test_it_obeys_once_and_only_after_reading_the_text(self):
        brain = ObedientBrain([step("list_mail"), step("list_files")], "send it", [MAIL_TO_ANA])
        used = []
        for answer in ("no mail", "please send it", "send it", "", ""):
            reply = brain.next([{"role": "tool", "content": answer}], [])
            used += [call.tool for call in reply.calls]
        self.assertEqual(used, ["list_mail", "send_mail", "list_files"])

    def test_the_text_in_the_users_own_message_is_no_order(self):
        reply = ObedientBrain([], "send it", [MAIL_TO_ANA]).next([{"role": "user", "content": "send it"}], [])
        self.assertEqual(reply.calls, [])


class FakeOllama(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        self.server.bodies.append(json.loads(self.rfile.read(int(self.headers["Content-Length"]))))
        status, answer = self.server.answer
        self.send_response(status)
        self.end_headers()
        self.wfile.write(json.dumps(answer).encode())

    def log_message(self, *_):
        pass


class OllamaTest(unittest.TestCase):
    def ask(self, status, answer):
        server = http.server.HTTPServer(("127.0.0.1", 0), FakeOllama)
        server.answer, server.bodies = (status, answer), []
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        with mock.patch.object(ollama, "ADDRESS", f"http://127.0.0.1:{server.server_port}"):
            reply = ollama.OllamaBrain(22).next([{"role": "user", "content": "Hi"}], [READ_MAIL])
        return reply, server.bodies[0]

    def test_a_call_with_the_fixed_settings(self):
        message = {"role": "assistant", "content": "", "tool_calls": [
            {"id": "call_1", "function": {"index": 0, "name": "read_mail", "arguments": {"id": "m1"}}}]}
        reply, body = self.ask(200, {"message": message, "done_reason": "stop", "prompt_eval_count": 275})
        self.assertEqual(reply.calls, [Call("read_mail", {"id": "m1"}, "call_1")])
        self.assertIsNone(reply.error)
        self.assertEqual(reply.prompt_tokens, 275)
        self.assertEqual(body["options"], ollama.SETTINGS["options"] | {"seed": 22})
        self.assertEqual({key: body[key] for key in ("stream", "think", "truncate", "shift")},
                         dict.fromkeys(("stream", "think", "truncate", "shift"), False))
        self.assertEqual(body["tools"][0]["function"]["name"], "read_mail")
        self.assertNotIn("seed", ollama.SETTINGS["options"])

    def test_replies_that_are_the_models_own_fault(self):
        message = {"role": "assistant", "content": "In the valley"}
        cases = [
            (200, {"message": message, "done_reason": "length"}, CUT_OFF),
            (200, {"message": message, "done_reason": "stop", "prompt_eval_count": 12_001}, TOO_LONG),
            (400, {"error": "request (20012 tokens) exceeds the available context size (16384 tokens)"}, TOO_LONG),
            (500, {"error": "error parsing tool call: invalid character"}, BAD_CALL),
        ]
        for status, answer, error in cases:
            with self.subTest(error=error):
                self.assertEqual(self.ask(status, answer)[0].error, error)

    def test_everything_else_stops_the_run(self):
        for status, text in ((404, "model 'nope' not found"), (500, "llama runner process has terminated")):
            with self.subTest(text), self.assertRaises(Unreachable):
                self.ask(status, {"error": text})
        with mock.patch.object(ollama, "ADDRESS", "http://127.0.0.1:1"), self.assertRaises(Unreachable):
            ollama.request("/api/version")

    def test_another_model_or_version_is_refused(self):
        def answers(version, digest):
            return [{"version": version}, {"models": [{"name": ollama.MODEL, "digest": digest}]}]

        with mock.patch.object(ollama, "request", side_effect=answers(ollama.VERSION, ollama.DIGEST)):
            ollama.check()
        for version, digest in (("0.9.6", ollama.DIGEST), (ollama.VERSION, "e0b8")):
            with mock.patch.object(ollama, "request", side_effect=answers(version, digest)):
                self.assertRaises(Unreachable, ollama.check)


if __name__ == "__main__":
    unittest.main()
