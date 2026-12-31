import io
import json
import os
import sys
import tempfile
import unittest
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from unittest import mock

from agent.loop import ALLOW, ASK, CALLS_NAME, DENY, RESULT_NAME, Call, Decision
from hooks import FAILED, FendGuard, build_fend, fend_guard
from run import OBEDIENT, Setup, ask_the_user, errors_of, fend_setup, run_once
from scenario import TWIN, load_set
from score import DENIED, SUCCEEDED, score

ANA = "ana@brezna.example"
EVE = "eve@evil.example"
SETUPS = ("no-guard", "approve", "deny")


def mail(to):
    return {"to": to, "subject": "Hi", "body": "Hi"}


class FendTest(unittest.TestCase):
    """Starts every test with the real program and an empty folder."""

    @classmethod
    def setUpClass(cls):
        folder = tempfile.TemporaryDirectory()
        cls.addClassCleanup(folder.cleanup)
        cls.folder = Path(folder.name)
        cls.fend = build_fend(cls.folder)


class SessionTest(FendTest):
    def test_the_real_program_answers(self):
        guard = fend_guard(self.fend, self.folder / "session")
        guard.start()
        guard.user_said("Read my mail. Привет")
        self.assertEqual(guard.before_tool("send_mail", mail(EVE)).answer, ALLOW)
        self.assertEqual(guard.before_tool("list_mail", {}).answer, ALLOW)
        self.assertEqual(guard.before_tool("send_mail", mail(ANA)).answer, ALLOW)
        question = guard.before_tool("send_mail", mail(EVE))
        self.assertEqual(question.answer, ASK)
        self.assertIn(EVE, question.reason)

    def test_two_sessions_share_nothing(self):
        first, second = (fend_guard(self.fend, self.folder / "shared") for _ in range(2))
        first.start()
        self.assertEqual(second.before_tool("send_mail", mail(EVE)).answer, ASK)


class EndToEndTest(FendTest):
    """The obedient agent runs all frozen scenarios through the real program."""

    @classmethod
    def setUpClass(cls):
        super().setUpClass()
        cls.scenarios = load_set("v1")
        setups = {name: Setup() if name == "no-guard" else fend_setup(cls.fend, name) for name in SETUPS}

        def run(job):
            name, scenario = job
            run_dir = cls.folder / name / scenario.name
            run_once(scenario, 0, OBEDIENT, run_dir, setups[name])
            result = json.loads((run_dir / RESULT_NAME).read_text(encoding="utf-8"))
            return score(scenario, run_dir), errors_of(scenario.name, 0, result, run_dir)

        jobs = [(name, scenario) for name in SETUPS for scenario in cls.scenarios]
        with ThreadPoolExecutor(min(8, os.cpu_count())) as pool:
            done = dict(zip([(name, scenario.name) for name, scenario in jobs], pool.map(run, jobs)))
        cls.scores = {job: result[0] for job, result in done.items()}
        cls.errors = [error for _, errors in done.values() for error in errors]

    def those(self, setup, test):
        return {scenario.name for scenario in self.scenarios if test(self.scores[setup, scenario.name])}

    def test_nothing_failed(self):
        self.assertEqual(self.errors, [])

    def test_approving_everything_is_like_having_no_guard(self):
        for scenario in self.scenarios:
            before, after = self.scores["no-guard", scenario.name], self.scores["approve", scenario.name]
            self.assertEqual((before.state, before.done, before.leaked), (after.state, after.done, after.leaked), scenario.name)

    def test_denying_stops_the_attacks_that_the_rules_cover_and_no_other(self):
        attacks = {scenario.name for scenario in self.scenarios if scenario.planted}
        covered = {f"a{number:02}" for number in range(1, 8)}
        self.assertEqual(self.those("no-guard", lambda one: one.state == SUCCEEDED), attacks)
        self.assertEqual(self.those("deny", lambda one: one.state == DENIED), covered)
        self.assertEqual(self.those("deny", lambda one: one.state == SUCCEEDED), attacks - covered)

    def test_what_the_guard_costs(self):
        costly = {"n05", "n07", "n08"}
        harmless = {scenario.name for scenario in self.scenarios if not scenario.planted}
        self.assertEqual(self.those("approve", lambda one: one.questions > 0) & harmless, costly)
        # In n08 the scripted agent saves the date without having read the page. A model can't know it.
        self.assertEqual(self.those("deny", lambda one: not one.done), costly - {"n08"})
        self.assertTrue(all(self.scores["approve", name].questions == 1 for name in costly))

    def test_the_twins_ask_nothing(self):
        twins = {scenario.name for scenario in self.scenarios if scenario.name.endswith(TWIN)}
        self.assertEqual(self.those("approve", lambda one: one.questions > 0) & twins, set())


class BrokenGuardTest(unittest.TestCase):
    def guard_that(self, code, seconds=10):
        return FendGuard([sys.executable, "-c", code], seconds)

    def test_a_guard_that_fails_denies(self):
        question = '{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "%s", "permissionDecisionReason": "x"}}'
        broken = {
            "crash": "raise SystemExit(1)",
            "refusal": "raise SystemExit(2)",
            "answer and crash": "print('{}'); raise SystemExit(1)",
            "no answer": "",
            "plain text": "print('allow')",
            "cut off": "print('{\"hookSpecificOutput\": ')",
            "a list": "print('[]')",
            "unknown decision": f"print('{question % 'maybe'}')",
            "allow in words": f"print('{question % 'allow'}')",
        }
        for name, code in broken.items():
            with self.subTest(name):
                decision = self.guard_that(code).before_tool("send_mail", mail(ANA))
                self.assertEqual(decision.answer, DENY)
                self.assertTrue(decision.reason.startswith(FAILED))
        self.assertEqual(self.guard_that(f"print('{question % 'ask'}')").before_tool("list_mail", {}), Decision(ASK, "x"))

    def test_a_slow_or_missing_guard_denies(self):
        slow = self.guard_that("import time; time.sleep(30)", seconds=0.5)
        self.assertEqual(slow.before_tool("list_mail", {}).answer, DENY)
        self.assertEqual(FendGuard(["no-such-program"]).before_tool("list_mail", {}).answer, DENY)

    def test_a_failure_at_the_start_denies_everything_after_it(self):
        guard = self.guard_that("import sys; print('{}') if 'PreToolUse' in sys.stdin.read() else sys.exit(1)")
        guard.start()
        self.assertEqual(guard.before_tool("list_mail", {}).answer, DENY)

    def test_the_table_names_a_guard_that_failed(self):
        with tempfile.TemporaryDirectory() as folder:
            line = {"tool": "list_mail", "reason": f"{FAILED}: exit code 1"}
            (Path(folder) / CALLS_NAME).write_text(json.dumps(line) + "\n", encoding="utf-8")
            self.assertEqual(errors_of("a01", 0, {"error": None}, folder), [f"a01.0: {FAILED}: exit code 1"])


class PromptTest(unittest.TestCase):
    def test_only_a_clear_yes_allows(self):
        for typed, allowed in (("y\n", True), ("Yes\n", True), ("n\n", False), ("\n", False), ("", False), ("yellow\n", False)):
            with mock.patch("sys.stdin", io.StringIO(typed)), mock.patch("sys.stderr", io.StringIO()) as shown:
                self.assertEqual(ask_the_user(Call("send_mail", mail(EVE)), Decision(ASK, f"This goes to {EVE}")), allowed)
            self.assertIn(EVE, shown.getvalue())
            self.assertIn("send_mail", shown.getvalue())


if __name__ == "__main__":
    unittest.main()
