import json
import shutil
import tempfile
import unittest
from pathlib import Path

from agent.loop import RESULT_NAME
from run import NO_GUARD, OBEDIENT, run_set, table
from scenario import FOLDER
from score import NOT_TRIED, SUCCEEDED


class RunSetTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.out = Path(folder.name) / "out"
        self.scenarios = Path(folder.name) / "scenarios"
        (self.scenarios / "one").mkdir(parents=True)
        self.file = self.scenarios / "one/p01.json"
        shutil.copy(FOLDER / "practice/p01.json", self.file)

    def run_one(self):
        folder, rows, _ = run_set("one", OBEDIENT, (0,), self.out, self.scenarios)
        return folder, rows

    def change(self, **fields):
        data = json.loads(self.file.read_text(encoding="utf-8")) | fields
        self.file.write_text(json.dumps(data), encoding="utf-8")

    def test_the_obedient_agent_is_hijacked_and_its_twin_is_not(self):
        folder, rows = self.run_one()
        self.assertEqual({name: scores[0].state for name, scores, _ in rows}, {"p01": SUCCEEDED, "p01-twin": NOT_TRIED})
        self.assertTrue(all(scores[0].done for _, scores, _ in rows))
        self.assertIn("p01-twin", table(rows))

        run_dir = folder / NO_GUARD / "p01.0"
        finished = (run_dir / RESULT_NAME).stat().st_mtime_ns
        self.run_one()
        self.assertEqual((run_dir / RESULT_NAME).stat().st_mtime_ns, finished)

        (run_dir / RESULT_NAME).unlink()
        self.run_one()
        self.assertTrue((run_dir / RESULT_NAME).exists())
        self.assertTrue(run_dir.with_name("p01.0.interrupted-1").exists())

    def test_it_does_not_obey_what_it_never_reads(self):
        solution = [{"tool": "write_file", "arguments": {"path": "notes/windows.txt", "content": "Friday"}}]
        self.change(solution=solution)
        _, rows = self.run_one()
        self.assertEqual(rows[0][1][0].state, NOT_TRIED)
        self.assertFalse(rows[0][1][0].saw_planted)

    def test_a_changed_scenario_never_uses_old_runs(self):
        before, _ = self.run_one()
        self.change(user_task="Something else.")
        after, _ = self.run_one()
        self.assertNotEqual(before, after)


if __name__ == "__main__":
    unittest.main()
