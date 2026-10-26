"""A container cannot turn a result import into host file reads or writes."""

from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from container_io import collect_artifacts, container_files


def _symlinks_available():
    with tempfile.TemporaryDirectory() as folder:
        try:
            (Path(folder) / 'link').symlink_to(Path(folder))
        except OSError:  # Windows without Developer Mode or admin rights
            return False
    return True


needs_symlinks = unittest.skipUnless(_symlinks_available(), 'symlinks unavailable on this host')


class ContainerFiles(unittest.TestCase):
    @needs_symlinks
    def test_result_and_patch_symlinks_never_touch_host_sentinels(self):
        for name in ['result.json', 'patch.diff']:
            with self.subTest(name=name), tempfile.TemporaryDirectory() as folder:
                root = Path(folder)
                sentinel = root / 'outside'
                sentinel.write_text('{"private": "unchanged"}')
                output = root / 'result'
                output.mkdir()

                def copy(*args):
                    self.assertEqual(args[0], 'cp')
                    (args[-1] / name).symlink_to(sentinel)

                original_open = Path.open

                def no_link_reads(path, *args, **kwargs):
                    if path.is_symlink():
                        self.fail('Container-controlled symlink was opened')
                    return original_open(path, *args, **kwargs)

                with patch.object(Path, 'open', no_link_reads), self.assertRaises(ValueError):
                    collect_artifacts(copy, 'owned', output)
                self.assertEqual(sentinel.read_text(), '{"private": "unchanged"}')
                self.assertEqual(list(output.iterdir()), [])

    @needs_symlinks
    def test_credentials_reject_links_and_missing_files_before_publication(self):
        with tempfile.TemporaryDirectory() as folder:
            sentinel = Path(folder) / 'outside'
            sentinel.write_text('{"token": "unchanged"}')

            def linked_copy(*args):
                (args[-1] / 'codex-auth.json').symlink_to(sentinel)

            for copier in [linked_copy, lambda *_args: None]:
                with self.assertRaises(ValueError):
                    with container_files(copier, 'owned', '/root/.theora/config',
                                         {'codex-auth.json'}, required={'codex-auth.json'}):
                        self.fail('Unsafe or incomplete credential set was published')
            self.assertEqual(sentinel.read_text(), '{"token": "unchanged"}')


if __name__ == '__main__':
    unittest.main()
