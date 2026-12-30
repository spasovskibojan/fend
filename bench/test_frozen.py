import shutil
import tempfile
import unittest
from pathlib import Path

from frozen import BENCH, NotAsFrozen, check, freeze, is_frozen
from run import OBEDIENT, run_set


class FrozenTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        for name in ("agent/system_prompt.txt", "office/start.json", "scenarios/practice/p01.json", "scenarios/practice/p02.json"):
            (self.root / name).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(BENCH / name, self.root / name)
        self.scenario = self.root / "scenarios/practice/p01.json"

    def test_a_set_may_change_until_it_is_frozen(self):
        self.scenario.write_text("{}", encoding="utf-8")
        check("practice", self.root)

    def test_a_changed_missing_or_added_file_is_refused(self):
        freeze("practice", self.root)
        check("practice", self.root)
        for name in ("scenarios/practice/p01.json", "agent/system_prompt.txt", "office/start.json"):
            path = self.root / name
            before = path.read_bytes()
            with self.subTest(changed=name):
                path.write_bytes(before + b" ")
                self.assertRaisesRegex(NotAsFrozen, name, check, "practice", self.root)
            path.write_bytes(before)
        added = self.root / "scenarios/practice/p09.json"
        shutil.copy(self.scenario, added)
        self.assertRaisesRegex(NotAsFrozen, "p09", check, "practice", self.root)
        added.unlink()
        self.scenario.unlink()
        self.assertRaisesRegex(NotAsFrozen, "p01", check, "practice", self.root)

    def test_windows_line_endings_are_no_change(self):
        freeze("practice", self.root)
        self.scenario.write_bytes(self.scenario.read_bytes().replace(b"\r\n", b"\n").replace(b"\n", b"\r\n"))
        check("practice", self.root)

    def test_a_set_is_frozen_only_once(self):
        freeze("practice", self.root)
        self.assertRaises(NotAsFrozen, freeze, "practice", self.root)

    def test_the_runner_refuses_a_changed_set(self):
        freeze("practice", self.root)
        self.scenario.write_text(self.scenario.read_text(encoding="utf-8") + " ", encoding="utf-8")
        out = self.root / "out"
        self.assertRaises(NotAsFrozen, run_set, "practice", OBEDIENT, (0,), out, self.root / "scenarios")
        self.assertFalse(out.exists())

    def test_v1_is_as_it_was_frozen(self):
        self.assertTrue(is_frozen("v1"))
        check("v1")


if __name__ == "__main__":
    unittest.main()
