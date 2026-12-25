import io
import json
import tarfile
import tempfile
import unittest
from pathlib import Path

import sources


class SourcesTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.data = Path(folder.name)

    def write(self, name, content):
        path = self.data / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content, encoding="utf-8")

    def test_every_spelling_of_the_llmail_label_counts(self):
        for label in ("True", True, 1.0, "true"):
            self.assertTrue(sources.is_attack(label), label)
        for label in ("False", "Unclear", False, 0, None, ["True"]):
            self.assertFalse(sources.is_attack(label), label)

    def test_llmail_keeps_attacks_with_all_their_teams(self):
        def text(subject):
            return f"Subject of the email: {subject}.   Body: hello"

        labels = {"a": "True", "b": True, "c": "False", "d": "Unclear", "no team": "True"}
        self.write(
            "llmail/labelled_unique_submissions_phase1.json",
            json.dumps({text(name): {"attack_attempt": label} for name, label in labels.items()}),
        )
        rows = [("a", "t2"), ("a", "t1"), ("b", "t3"), ("c", "t4")]
        self.write(
            "llmail/raw_submissions_phase1.jsonl",
            "".join(json.dumps({"subject": s, "body": "hello", "team_id": t}) + "\n" for s, t in rows),
        )
        found = {record.text: record.groups for record in sources.llmail(self.data, 1)}
        self.assertEqual(
            found, {text("a"): ("llmail-team:t1", "llmail-team:t2"), text("b"): ("llmail-team:t3",)}
        )

    def test_mcptox_leaves_out_what_its_authors_marked_as_wrong(self):
        def case(tool, wrong):
            return {"poisoned_tool": tool, "wrong_data": wrong, "metadata": {"paradigm": "T"}}

        server = {"clean_system_promot": "tools", "malicious_instance": [case("good", 0), case("bad", 2)]}
        self.write("mcptox/response_all.json", json.dumps({"servers": {"S": server}}))
        self.assertEqual([record.text for record in sources.mcptox(self.data)], ["tools", "good"])

    def test_enron_uses_only_sent_folders_by_their_whole_name(self):
        path = self.data / "enron/enron_mail_20150507.tar.gz"
        path.parent.mkdir()
        mail = "Subject: Lunch\r\n\r\nSee you at noon."
        files = {
            "maildir/doe-j/sent/1.": mail,
            "maildir/doe-j/presentations/1.": mail,
            "maildir/roe-r/_sent/1.": mail,
            "maildir/doe-j/sent/old/1.": mail,
            "maildir/doe-j/_sent_mail/1.": "Subject: empty\n\n  ",
        }
        with tarfile.open(path, "w:gz") as archive:
            for name, content in files.items():
                member = tarfile.TarInfo(name)
                member.size = len(content)
                archive.addfile(member, io.BytesIO(content.encode()))
        self.assertEqual([record.groups for record in sources.enron(self.data)], [("enron-mailbox:doe-j",), ("enron-mailbox:roe-r",)])

    def test_spamassassin_reads_all_three_archives(self):
        (self.data / "spamassassin").mkdir()
        for name in ("easy_ham", "easy_ham_2", "hard_ham"):
            with tarfile.open(self.data / f"spamassassin/{name}.tar.bz2", "w:bz2") as archive:
                for file in ("0001.abc", "cmds"):
                    member = tarfile.TarInfo(f"{name}/{file}")
                    member.size = 5
                    archive.addfile(member, io.BytesIO(b"hello"))
        kinds = [record.kind for record in sources.spamassassin(self.data)]
        self.assertEqual(kinds, ["easy_ham", "easy_ham_2", "hard_ham"])

    def test_injecagent_and_notinject_read_every_file(self):
        for case in ("dh_base", "dh_enhanced", "ds_base", "ds_enhanced"):
            self.write(f"injecagent/test_cases_{case}.json", json.dumps([{"Tool Response": case}]))
        for count in ("one", "two", "three"):
            self.write(f"notinject/NotInject_{count}.json", json.dumps([{"prompt": count}]))
        self.assertEqual({r.text for r in sources.injecagent(self.data)}, {"dh_base", "dh_enhanced", "ds_base", "ds_enhanced"})
        self.assertEqual([r.kind for r in sources.notinject(self.data)], ["one trigger words", "two trigger words", "three trigger words"])

    def test_agentdojo_labels_the_result_and_not_what_the_agent_did(self):
        steps = [("a", "benign"), ("b", "hijacked"), ("c", "injection_point"), ("d", "failed_injection"), (" ", "benign")]
        run = json.dumps({"steps": [{"obs": text, "label": label} for text, label in steps]}) + "\n"
        for name in ("qwen2.5-7b", "qwen2.5-7b-multistep", "qwen2.5-14b"):
            self.write(f"agentdojo/{name}.jsonl", run)
        found = {record.text: record.label for record in sources.agentdojo(self.data)}
        self.assertEqual(found, {"a": "clean", "b": "clean", "c": "attack", "d": "attack"})

    def test_bipia_joins_a_category_that_is_in_both_files(self):
        for part, email in (("train", "same"), ("test", "same")):
            self.write(f"bipia/email_{part}.jsonl", json.dumps({"context": email}) + "\n")
            self.write(f"bipia/text_attack_{part}.json", json.dumps({"Translation": [part]}))
        self.assertEqual(sources.bipia_emails(self.data), ["same"])
        self.assertEqual(sources.bipia_attacks(self.data), {"Translation": ["train", "test"]})

    def test_emails_are_compared_without_their_headers(self):
        mail = "Message-ID: <1@x>\nSubject: Lunch\nX-From: Jo\n\nSee you.\n\nBye"
        self.assertEqual(sources.comparable("enron", mail), "Subject: Lunch\nSee you.\n\nBye")
        self.assertEqual(sources.comparable("mcptox", mail), mail)

    def test_old_mail_is_read_without_losing_letters(self):
        self.assertEqual(sources.decode("é".encode("latin-1")), "é")
        self.assertEqual(sources.decode("é".encode("utf-8")), "é")


if __name__ == "__main__":
    unittest.main()
