import json
import tempfile
import unittest
from pathlib import Path

import seal
from seal import DEV, HOLDOUT, TRAIN, SealError


class SealTest(unittest.TestCase):
    """Works on made-up folders, never on the real holdout."""

    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.splits = Path(folder.name) / "splits"
        self.seal = Path(folder.name) / "holdout.sha256"
        for side in (DEV, HOLDOUT, TRAIN):
            (self.splits / side).mkdir(parents=True)
            rows = [json.dumps({"id": f"{side}-{number}"}) + "\n" for number in range(3)]
            (self.splits / side / "mail.jsonl").write_text("".join(rows), encoding="utf-8")
        self.seal.write_text(seal.fingerprint(self.splits), encoding="utf-8")

    def read(self, side, **options):
        return seal.read_split(side, splits=self.splits, seal=self.seal, **options)

    def test_dev_opens_and_the_sealed_sides_need_the_flag(self):
        self.assertEqual(len(self.read(DEV)["mail"]), 3)
        for side in (HOLDOUT, TRAIN):
            with self.assertRaisesRegex(SealError, seal.HOLDOUT_FLAG):
                self.read(side)
            self.assertEqual(len(self.read(side, holdout_task=True)["mail"]), 3)

    def test_one_changed_line_refuses_every_run(self):
        path = self.splits / HOLDOUT / "mail.jsonl"
        path.write_text(path.read_text(encoding="utf-8").replace("holdout-1", "holdout-9"), encoding="utf-8")
        for side, task in ((DEV, False), (HOLDOUT, True)):
            with self.assertRaisesRegex(SealError, "changed or missing: holdout/mail.jsonl"):
                self.read(side, holdout_task=task)

    def test_a_missing_or_an_added_file_refuses(self):
        extra = self.splits / HOLDOUT / "extra.jsonl"
        extra.write_text("{}\n", encoding="utf-8")
        with self.assertRaisesRegex(SealError, "extra.jsonl"):
            self.read(DEV)
        extra.unlink()
        (self.splits / TRAIN / "mail.jsonl").unlink()
        with self.assertRaisesRegex(SealError, "train/mail.jsonl"):
            self.read(DEV)

    def test_an_empty_damaged_or_missing_seal_refuses(self):
        good = self.seal.read_text(encoding="utf-8")
        for damaged in ("", "\n", "<<<<<<< HEAD\n" + good, good[:40]):
            self.seal.write_text(damaged, encoding="utf-8")
            with self.assertRaisesRegex(SealError, "empty or damaged"):
                self.read(DEV)
        self.seal.unlink()
        with self.assertRaisesRegex(SealError, "missing"):
            self.read(DEV)


if __name__ == "__main__":
    unittest.main()
