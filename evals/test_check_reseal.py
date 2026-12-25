import subprocess
import tempfile
import unittest
from pathlib import Path

from check_reseal import SEAL, git, unmarked


class ReSealTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory(ignore_cleanup_errors=True)
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name) / "repo"
        self.root.mkdir()
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "test")
        self.git("config", "user.email", "test@example.com")
        self.git("config", "commit.gpgsign", "false")
        self.commit("README.md", "hello", "Start")
        self.commit(SEAL, "one", "Seal the holdout [reseal]")

    def git(self, *arguments):
        return git(self.root, *arguments)

    def commit(self, name, content, message):
        path = self.root / name
        path.parent.mkdir(exist_ok=True)
        path.write_text(content, encoding="utf-8")
        self.git("add", "-A")
        self.git("commit", "-q", "-m", message)
        return self.git("rev-parse", "HEAD").strip()

    def test_marked_and_unrelated_commits_pass(self):
        self.commit("README.md", "more", "Explain more")
        self.assertEqual(unmarked(self.root), [])

    def test_an_unmarked_change_is_found_even_below_later_commits(self):
        bad = self.commit(SEAL, "two", "Update hashes")
        self.commit(SEAL, "one", "Put it back [reseal]")
        self.commit("README.md", "more", "Explain more")
        self.assertEqual(unmarked(self.root), [bad])

    def test_a_merge_passes_unless_it_edits_the_seal_itself(self):
        self.git("checkout", "-q", "-b", "side")
        self.commit(SEAL, "two", "New data [reseal]")
        self.git("checkout", "-q", "main")
        self.commit("README.md", "more", "Explain more")
        self.git("merge", "-q", "--no-ff", "-m", "Merge side", "side")
        self.assertEqual(unmarked(self.root), [])

        self.git("checkout", "-q", "-b", "other", "HEAD~1")
        self.commit("other.md", "x", "Other")
        self.git("merge", "-q", "--no-ff", "--no-commit", "main")
        bad = self.commit(SEAL, "three", "Merge main")
        self.assertEqual(unmarked(self.root), [bad])

    def test_a_shallow_clone_is_refused(self):
        clone = self.root.parent / "clone"
        subprocess.run(["git", "clone", "-q", "--depth", "1", self.root.as_uri(), str(clone)], check=True)
        with self.assertRaisesRegex(SystemExit, "shallow"):
            unmarked(clone)


if __name__ == "__main__":
    unittest.main()
