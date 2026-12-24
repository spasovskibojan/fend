import contextlib
import io
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import download
from download import DatasetError, read_lock, sync


class SyncTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        root = Path(folder.name)
        self.upstream = root / "upstream.json"
        self.upstream.write_bytes(b"first version")
        self.data = root / "data"
        self.lock = root / "datasets.lock"
        self.sources = {"set/a.json": self.upstream.as_uri()}
        self.local = self.data / "set" / "a.json"

    def sync(self, **options):
        with contextlib.redirect_stdout(io.StringIO()):
            return sync(self.sources, self.data, self.lock, **options)

    def test_two_runs_give_the_same_lock(self):
        self.sync(pin=True)
        first = self.lock.read_bytes()
        self.local.unlink()
        self.sync(pin=True)
        self.assertEqual(self.lock.read_bytes(), first)
        self.assertEqual(self.sync(), 1)

    def test_a_changed_byte_on_disk_is_refused_and_kept(self):
        self.sync(pin=True)
        self.local.write_bytes(b"First version")
        for pin in (False, True):
            with self.assertRaisesRegex(DatasetError, "expected sha256"):
                self.sync(pin=pin)
        self.assertEqual(self.local.read_bytes(), b"First version")

    def test_a_file_changed_upstream_is_refused_and_not_saved(self):
        self.sync(pin=True)
        pinned = self.lock.read_bytes()
        self.local.unlink()
        self.upstream.write_bytes(b"second version")
        for pin in (False, True):
            with self.assertRaisesRegex(DatasetError, "expected sha256"):
                self.sync(pin=pin)
        self.assertEqual(list(self.local.parent.iterdir()), [])
        self.assertEqual(self.lock.read_bytes(), pinned)

    def test_a_broken_write_keeps_the_old_lock(self):
        self.sync(pin=True)
        pinned = self.lock.read_bytes()
        with mock.patch.object(Path, "replace", side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                self.sync(pin=True)
        self.assertEqual(self.lock.read_bytes(), pinned)

    def test_a_file_without_a_pin_is_refused(self):
        with self.assertRaisesRegex(DatasetError, "--pin"):
            self.sync()
        self.assertFalse(self.data.exists())

    def test_a_pin_without_a_source_is_refused(self):
        self.sync(pin=True)
        self.sources.clear()
        with self.assertRaisesRegex(DatasetError, "not in SOURCES"):
            self.sync()

    def test_a_broken_download_leaves_nothing_behind(self):
        whole = download.urllib.request.urlopen

        def cut_off(url, timeout):
            source = whole(url, timeout=timeout)
            source.headers.replace_header("Content-Length", "999")
            return source

        with mock.patch.object(download.urllib.request, "urlopen", side_effect=cut_off) as opened:
            with self.assertRaisesRegex(DatasetError, "got 13 of 999 bytes"):
                self.sync(pin=True)
        self.assertEqual(opened.call_count, download.ATTEMPTS)
        self.assertEqual(list(self.local.parent.iterdir()), [])


class LockTest(unittest.TestCase):
    def test_the_lock_names_every_source_once(self):
        self.assertEqual(read_lock(download.LOCK).keys(), download.SOURCES.keys())


if __name__ == "__main__":
    unittest.main()
