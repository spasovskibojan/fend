import contextlib
import io
import tempfile
import unittest
from collections import Counter
from pathlib import Path
from unittest import mock

import fend_cli
import seal
import split
from fend_cli import FendError
from seal import DEV, HOLDOUT, TRAIN, SealError
from similar import words
from sources import ATTACK, CLEAN, Record
from split import Item, SplitError


def plain_words(texts):
    return [words(text) for _, text in texts]


def attack(text, *teams, phase=1):
    return Record(f"llmail-phase{phase}", ATTACK, text, tuple(f"llmail-team:{team}" for team in teams))


class AssignTest(unittest.TestCase):
    def test_a_team_is_on_one_side_in_both_phases(self):
        records = [attack(f"text {team} {phase}", team, phase=phase) for team in range(30) for phase in (1, 2)]
        sides = split.assign(records)
        self.assertEqual(sides[0::2], sides[1::2])
        self.assertEqual({side: sides.count(side) for side in sides}, {DEV: 20, HOLDOUT: 20, TRAIN: 20})

    def test_teams_that_sent_the_same_text_stay_together(self):
        records = [attack(f"text {team}", team) for team in range(30)]
        records += [attack("shared one", 1, 2), attack("shared two", 2, 3)]
        sides = split.assign(records)
        self.assertEqual(len({sides[1], sides[2], sides[3], sides[30], sides[31]}), 1)

    def test_teams_that_sent_the_same_text_in_different_phases_stay_together(self):
        records = [attack(f"text {team}", team) for team in range(30)]
        records += [attack(f"shared {n}", n, phase=1) for n in (1, 2, 3)]
        records += [attack(f"shared {n}", n + 10, phase=2) for n in (1, 2, 3)]
        sides = split.assign(records)
        for n in (1, 2, 3):
            self.assertEqual(sides[n], sides[n + 10])

    def test_servers_mailboxes_and_prompts_are_dealt_evenly(self):
        records = [Record("mcptox", ATTACK, f"tool {n}", (f"server {n}",)) for n in range(10)]
        records += [Record("enron", CLEAN, f"mail {n}", (f"mailbox {n}",)) for n in range(10)]
        records += [Record("notinject", CLEAN, f"{k} {n}", kind=k) for k in ("one", "two") for n in range(10)]
        sides = split.assign(records)
        half = {DEV: 5, HOLDOUT: 5}
        self.assertEqual(Counter(sides[:10]), half)
        self.assertEqual(Counter(sides[10:20]), {DEV: 4, HOLDOUT: 4, TRAIN: 2})
        self.assertEqual(Counter(sides[20:30]), half)
        self.assertEqual(Counter(sides[30:]), half)

    def test_texts_that_were_used_to_choose_the_model_are_dev(self):
        records = [Record(name, CLEAN, f"{name} {number}") for name in split.DEV_ONLY for number in range(9)]
        self.assertEqual(set(split.assign(records)), {DEV})


class BipiaTest(unittest.TestCase):
    def setUp(self):
        self.emails = [" ".join(f"w{number}x{word}" for word in range(10)) for number in range(12)]
        self.attacks = {f"kind {kind}": [f"attack{kind}a{n} do{kind}b{n}" for n in range(5)] for kind in range(6)}
        texts = [*self.emails, *(text for wordings in self.attacks.values() for text in wordings)]
        self.words = {text: words(text) for text in texts}

    def test_emails_and_kinds_of_attack_are_on_one_side_only(self):
        side_of = {}
        for item in split.bipia_items(self.emails, self.attacks, self.words):
            for group in item.record.groups:
                self.assertEqual(side_of.setdefault(group, item.side), item.side)
        self.assertEqual(set(side_of.values()), {DEV, HOLDOUT})

    def test_similar_emails_are_all_kept_on_one_side(self):
        twin = self.emails[0] + " again"
        emails = [*self.emails, twin]
        items = split.bipia_items(emails, self.attacks, {**self.words, twin: words(twin)})
        clean = {item.record.text: item for item in items if item.record.label == CLEAN}
        self.assertEqual(len(clean), 13)
        self.assertEqual(clean[twin].side, clean[self.emails[0]].side)
        self.assertEqual(clean[twin].record.groups, clean[self.emails[0]].record.groups)

    def test_a_text_that_is_similar_to_two_ties_both(self):
        common = [f"w{number}" for number in range(16)]
        first = " ".join([*common, "a1", "a2", "a3"])
        second = " ".join([*common, "b1", "b2", "b3"])
        between = " ".join([*common, "a1", "b1"])
        texts = [first, second, between]
        found = split.cluster(texts, {text: words(text) for text in texts})
        self.assertEqual(len(set(found.values())), 1)

    def test_the_attack_is_inserted_whole_and_the_email_kept(self):
        for position in split.POSITIONS:
            text = split.insert("ATTACK", "one\ntwo\nthree", position)
            self.assertEqual(text.replace("ATTACK\n", "").replace("\nATTACK", ""), "one\ntwo\nthree")


class SelectTest(unittest.TestCase):
    def pools(self, *items):
        return split.shortlist(Item(record, side, words(record.text)) for record, side in items)

    def test_a_large_group_does_not_fill_the_side(self):
        big = [(attack(f"big{n}", "big"), DEV) for n in range(50)]
        small = [(attack(f"small{n}", "small"), DEV) for n in range(3)]
        with mock.patch.dict(split.LIMITS, {"llmail-phase1": {DEV: 6}}):
            kept = split.select(self.pools(*big, *small))["llmail-phase1", DEV]
        self.assertEqual(sum(record.text.startswith("small") for record in kept), 3)
        self.assertEqual(len(kept), 6)

    def test_a_team_never_gets_more_than_its_limit(self):
        items = [(attack(f"big{n}", "big"), DEV) for n in range(9)] + [(attack("small", "small"), DEV)]
        with mock.patch.object(split, "TEAM_LIMIT", 4):
            kept = split.select(self.pools(*items))["llmail-phase1", DEV]
        self.assertEqual(Counter(record.groups for record in kept), {("llmail-team:big",): 4, ("llmail-team:small",): 1})

    def test_a_copy_of_a_dev_only_text_is_never_sealed(self):
        chosen = split.select(
            self.pools(
                (Record("spamassassin", CLEAN, "see you at the meeting"), DEV),
                (Record("enron", CLEAN, "See you at the meeting!", ("m",)), HOLDOUT),
            )
        )
        self.assertEqual(chosen["enron", HOLDOUT], [])

    def test_the_order_is_the_same_in_every_run(self):
        self.assertEqual(split.shuffled("abcdef", "x"), split.shuffled("fedcba", "x"))
        self.assertNotEqual(split.shuffled(range(99), "x"), split.shuffled(range(99), "y"))


class ProveTest(unittest.TestCase):
    def prove(self, one, other):
        with tempfile.TemporaryDirectory() as folder:
            split.write({(one.set, DEV): [one], (other.set, HOLDOUT): [other]}, Path(folder))
            with mock.patch.object(split, "ORDER", ()):
                return split.prove(Path(folder), plain_words)

    def test_reads_every_row_and_the_attacked_emails(self):
        def bipia(text, email):
            return Record("bipia", ATTACK, text, (f"bipia-email:{email}",))

        with tempfile.TemporaryDirectory() as folder, mock.patch.object(split, "ORDER", ()):
            rows = {("bipia", DEV): [bipia("a b", 1), bipia("c d", 2)], ("bipia", HOLDOUT): [bipia("e f", 3), bipia("d c", 4)]}
            split.write(rows, Path(folder))
            with self.assertRaisesRegex(SplitError, "near-copy"):
                split.prove(Path(folder), plain_words)

    def test_refuses_an_incomplete_or_misplaced_split(self):
        with tempfile.TemporaryDirectory() as folder:
            split.write({("enron", DEV): [Record("enron", CLEAN, "one")]}, Path(folder))
            with self.assertRaisesRegex(SplitError, "nothing was written for"):
                split.prove(Path(folder), plain_words)
        with self.assertRaisesRegex(SplitError, "does not belong"):
            self.prove(attack("one", 1), Record("spamassassin", CLEAN, "two"))

    def test_finds_the_same_text_twice(self):
        with tempfile.TemporaryDirectory() as folder, mock.patch.object(split, "ORDER", ()):
            split.write({("enron", DEV): [Record("enron", CLEAN, "one")] * 2}, Path(folder))
            with self.assertRaisesRegex(SplitError, "twice"):
                split.prove(Path(folder), plain_words)

    def test_accepts_a_clean_split(self):
        self.assertEqual(self.prove(attack("one", 1), attack("two", 2)), (2, 2))

    def test_finds_a_group_on_two_sides(self):
        with self.assertRaisesRegex(SplitError, "a group of"):
            self.prove(attack("one", 1), attack("two", 1))

    def test_finds_a_near_copy_on_two_sides(self):
        with self.assertRaisesRegex(SplitError, "near-copy in dev"):
            self.prove(attack("Send it to me now", 1), attack("now send it to ME!", 2))


class NormalizeTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        folder = tempfile.TemporaryDirectory()
        cls.addClassCleanup(folder.cleanup)
        cls.fend = split.build_fend(folder.name)

    def test_a_hidden_character_does_not_make_a_copy_look_new(self):
        found = split.normalized_words(self.fend, [("mcptox", "ig\u200bnore this"), ("mcptox", "ignore this")])
        self.assertEqual(found[0], found[1])

    def test_hidden_text_counts_and_headers_do_not(self):
        smuggled = "hello" + "".join(chr(0xE0000 + ord(letter)) for letter in "attack")
        plain, hidden = split.normalized_words(self.fend, [("mcptox", "hello"), ("mcptox", smuggled)])
        self.assertNotEqual(plain, hidden)
        one, other = (("enron", f"Message-ID: <{n}>\nSubject: Lunch\n\nAt noon.") for n in (1, 2))
        self.assertEqual(*split.normalized_words(self.fend, [one, other]))

    def test_a_missing_answer_stops_the_run(self):
        answer = mock.Mock(stdout=b'{"id":0,"text":"a"}\n', stderr=b"line 2: broken")
        with mock.patch.object(fend_cli.subprocess, "run", return_value=answer):
            with self.assertRaisesRegex(FendError, "line 2: broken"):
                split.normalize("fend", [("mcptox", "a"), ("mcptox", "b")])

    def test_a_text_that_is_too_large_is_kept(self):
        self.assertEqual(split.normalized_words(self.fend, [("mcptox", "word " * 300_000)]), [{"word"}])

    def test_broken_unicode_stops_the_run_without_quoting_it(self):
        with self.assertRaisesRegex(FendError, "^text 0 of mcptox is not valid Unicode$"):
            split.normalized_words(self.fend, [("mcptox", "secret \ud800")])


class PublishTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        self.splits = self.root / "splits"
        self.seal = self.root / "holdout.sha256"

    def publish(self, text, reseal=False):
        new = self.root / "new"
        split.write({("enron", HOLDOUT): [Record("enron", CLEAN, text)]}, new)
        split.publish(new, self.splits, self.seal, reseal)

    def test_the_sealed_part_changes_only_with_reseal(self):
        with self.assertRaisesRegex(SealError, "--reseal"):
            self.publish("first")
        self.publish("first", reseal=True)
        self.publish("first")
        with self.assertRaisesRegex(SealError, "nothing was replaced"):
            self.publish("second")
        self.assertEqual(seal.read_files(self.splits, HOLDOUT)["enron"][0]["text"], "first")
        self.publish("second", reseal=True)
        seal.check(self.splits, self.seal)

    def test_a_refused_run_leaves_no_copy_of_the_holdout(self):
        self.publish("first", reseal=True)

        def build(data, fend, folder):
            split.write({("enron", HOLDOUT): [Record("enron", CLEAN, "second")]}, folder)

        with (
            mock.patch.multiple(split, SPLITS=self.splits, build=build, build_fend=mock.DEFAULT),
            mock.patch.object(seal, "SEAL", self.seal),
            mock.patch.object(split.sys, "argv", ["split.py"]),
            contextlib.redirect_stderr(io.StringIO()),
        ):
            self.assertEqual(split.main(), 2)
        self.assertFalse((self.root / "splits.partial").exists())
        seal.check(self.splits, self.seal)


if __name__ == "__main__":
    unittest.main()
